package push

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"net"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultDialTimeout         = 15 * time.Second
	defaultAuthenticationLimit = 10 * time.Second
	defaultWriteLimit          = 5 * time.Second
	defaultLivenessLimit       = 90 * time.Second
	defaultUnavailableRetry    = 5 * time.Minute
	defaultReconnectMin        = time.Second
	defaultReconnectMax        = time.Minute
	defaultStableConnection    = 30 * time.Second
	maxPushMessageBytes        = 64 << 10
)

// ListenerOptions configures a reconnecting Nextcloud Client Push listener.
// Discovery credentials are used only for the OCS request and the two
// authenticated-protocol text frames; the WebSocket upgrade has no auth header.
// Non-positive timing values select bounded defaults.
type ListenerOptions struct {
	Discovery             DiscoveryOptions
	Dialer                *websocket.Dialer
	Logger                *slog.Logger
	DialTimeout           time.Duration
	AuthenticationTimeout time.Duration
	WriteTimeout          time.Duration
	LivenessTimeout       time.Duration
	UnavailableRetry      time.Duration
	ReconnectMin          time.Duration
	ReconnectMax          time.Duration
	StableConnection      time.Duration
	// Jitter, when set, maps a reconnect delay to its jittered delay. It is
	// primarily useful for deterministic lifecycle tests.
	Jitter func(time.Duration) time.Duration
}

// Listener runs the push connection independently of synchronization. Hints
// are coalesced; Ready is the authoritative current readiness state, while
// StatusChanges is a capacity-one stream of the latest state transitions.
type Listener struct {
	hints       chan struct{}
	status      chan bool
	initial     chan error
	done        chan struct{}
	ready       atomic.Bool
	initialOnce sync.Once
	options     ListenerOptions
}

// Start creates and starts a listener. It reconnects until ctx is canceled;
// cancellation closes any active socket and waits for listener goroutines to
// finish before Done is closed.
func Start(ctx context.Context, options ListenerOptions) *Listener {
	listener := &Listener{
		hints:   make(chan struct{}, 1),
		status:  make(chan bool, 1),
		initial: make(chan error, 1),
		done:    make(chan struct{}),
		options: options.withDefaults(),
	}
	go func() {
		defer close(listener.done)
		defer close(listener.status)
		defer listener.reportInitial(context.Canceled)
		listener.reconnect(ctx)
	}()
	return listener
}

// Hints returns the capacity-one channel of coalesced requests for a normal
// sync pass. The listener never waits for the consumer to receive a hint.
func (l *Listener) Hints() <-chan struct{} { return l.hints }

// StatusChanges returns a capacity-one stream of readiness changes. If the
// consumer falls behind, the buffered value is replaced with the latest state;
// Ready remains authoritative even if a transition is not observed here.
func (l *Listener) StatusChanges() <-chan bool { return l.status }

// InitialResult reports whether the first discovery and authentication attempt
// succeeded. It resolves exactly once, making required-mode startup decisions
// independent of lossy readiness status notifications.
func (l *Listener) InitialResult() <-chan error { return l.initial }

// Ready reports the listener's latest authenticated-connection state.
func (l *Listener) Ready() bool { return l.ready.Load() }

// Done closes after cancellation has closed the socket and listener goroutines
// have exited.
func (l *Listener) Done() <-chan struct{} { return l.done }

func (o ListenerOptions) withDefaults() ListenerOptions {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Dialer == nil {
		o.Dialer = NewWebSocketDialer(o.Discovery.InsecureTLS)
	} else {
		dialer := *o.Dialer
		o.Dialer = &dialer
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = defaultDialTimeout
	}
	if o.AuthenticationTimeout <= 0 {
		o.AuthenticationTimeout = defaultAuthenticationLimit
	}
	if o.WriteTimeout <= 0 {
		o.WriteTimeout = defaultWriteLimit
	}
	if o.LivenessTimeout <= 0 {
		o.LivenessTimeout = defaultLivenessLimit
	}
	if o.UnavailableRetry <= 0 {
		o.UnavailableRetry = defaultUnavailableRetry
	}
	if o.ReconnectMin <= 0 {
		o.ReconnectMin = defaultReconnectMin
	}
	if o.ReconnectMax <= 0 || o.ReconnectMax < o.ReconnectMin {
		o.ReconnectMax = defaultReconnectMax
		if o.ReconnectMax < o.ReconnectMin {
			o.ReconnectMax = o.ReconnectMin
		}
	}
	if o.StableConnection <= 0 {
		o.StableConnection = defaultStableConnection
	}
	return o
}

func (l *Listener) reconnect(ctx context.Context) {
	backoff := l.options.ReconnectMin
	for ctx.Err() == nil {
		endpoint, err := Discover(ctx, l.options.Discovery)
		if err != nil {
			l.reportInitial(err)
			if ctx.Err() != nil {
				break
			}
			if errors.Is(err, ErrUnavailable) {
				l.options.Logger.Info("push capability unavailable; retrying discovery", "retry_in", l.options.UnavailableRetry)
				if !waitContext(ctx, l.options.UnavailableRetry) {
					break
				}
				backoff = l.options.ReconnectMin
				continue
			}
			l.options.Logger.Warn("push discovery failed", "class", discoveryErrorClass(err), "retry_in", backoff)
			if !waitContext(ctx, l.jitter(backoff)) {
				break
			}
			backoff = nextBackoff(backoff, l.options.ReconnectMax)
			continue
		}

		started := time.Now()
		conn, err := l.connect(ctx, endpoint)
		if err == nil {
			l.setReady(true)
			l.enqueueHint()
			l.reportInitial(nil)
			l.options.Logger.Info("push listener authenticated")
			err = l.readConnection(ctx, conn)
			_ = conn.Close()
			l.setReady(false)
		} else {
			l.reportInitial(err)
		}
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			l.options.Logger.Warn("push connection ended", "class", listenerErrorClass(err))
		}
		if time.Since(started) >= l.options.StableConnection {
			backoff = l.options.ReconnectMin
		}
		delay := l.jitter(backoff)
		l.options.Logger.Info("reconnecting push listener", "retry_in", delay)
		if !waitContext(ctx, delay) {
			break
		}
		backoff = nextBackoff(backoff, l.options.ReconnectMax)
	}
	l.setReady(false)
}

func (l *Listener) reportInitial(err error) {
	l.initialOnce.Do(func() {
		l.initial <- err
		close(l.initial)
	})
}

func (l *Listener) connect(ctx context.Context, endpoint *url.URL) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, l.options.DialTimeout)
	defer cancel()
	conn, response, err := l.options.Dialer.DialContext(dialCtx, endpoint.String(), nil)
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrTransient
	}
	conn.SetReadLimit(maxPushMessageBytes)
	if err := l.authenticate(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (l *Listener) authenticate(ctx context.Context, conn *websocket.Conn) error {
	cancelled := make(chan struct{})
	stopClose := context.AfterFunc(ctx, func() {
		_ = conn.Close()
		close(cancelled)
	})
	defer func() {
		if !stopClose() {
			<-cancelled
		}
	}()

	writeDeadline := time.Now().Add(l.options.WriteTimeout)
	if err := conn.SetWriteDeadline(writeDeadline); err != nil {
		return ErrTransient
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(l.options.Discovery.Username)); err != nil {
		return ErrTransient
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(l.options.Discovery.Password)); err != nil {
		return ErrTransient
	}
	if err := conn.SetWriteDeadline(time.Time{}); err != nil {
		return ErrTransient
	}
	if err := conn.SetReadDeadline(time.Now().Add(l.options.AuthenticationTimeout)); err != nil {
		return ErrTransient
	}
	messageType, message, err := conn.ReadMessage()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return ErrTransient
		}
		var closeErr *websocket.CloseError
		if errors.As(err, &closeErr) && isAuthenticationClose(closeErr.Code) {
			return ErrAuthentication
		}
		return ErrTransient
	}
	if messageType != websocket.TextMessage || string(message) != "authenticated" {
		return ErrAuthentication
	}
	if err := conn.SetReadDeadline(time.Now().Add(l.options.LivenessTimeout)); err != nil {
		return ErrTransient
	}
	conn.SetPingHandler(func(data string) error {
		_ = conn.SetReadDeadline(time.Now().Add(l.options.LivenessTimeout))
		return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(l.options.WriteTimeout))
	})
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(l.options.LivenessTimeout))
	})
	conn.SetCloseHandler(func(code int, text string) error {
		return conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, text), time.Now().Add(l.options.WriteTimeout))
	})
	return nil
}

func (l *Listener) readConnection(ctx context.Context, conn *websocket.Conn) error {
	cancelled := make(chan struct{})
	stopClose := context.AfterFunc(ctx, func() {
		_ = conn.Close()
		close(cancelled)
	})
	defer func() {
		if !stopClose() {
			<-cancelled
		}
	}()
	for {
		messageType, message, err := conn.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrTransient
		}
		_ = conn.SetReadDeadline(time.Now().Add(l.options.LivenessTimeout))
		if messageType == websocket.TextMessage && string(message) == "notify_file" {
			l.enqueueHint()
		}
	}
}

func (l *Listener) enqueueHint() {
	select {
	case l.hints <- struct{}{}:
	default:
	}
}

func (l *Listener) setReady(ready bool) {
	if l.ready.Swap(ready) == ready {
		return
	}
	select {
	case l.status <- ready:
	default:
		select {
		case <-l.status:
		default:
		}
		select {
		case l.status <- ready:
		default:
		}
	}
}

func (l *Listener) jitter(delay time.Duration) time.Duration {
	if l.options.Jitter != nil {
		jittered := l.options.Jitter(delay)
		if jittered > 0 {
			return jittered
		}
		return time.Millisecond
	}
	// Spread reconnects across clients while keeping each delay near its base.
	factor := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(delay) * factor)
}

func nextBackoff(current, maximum time.Duration) time.Duration {
	if current >= maximum/2 {
		return maximum
	}
	return current * 2
}

func waitContext(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		delay = time.Millisecond
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func listenerErrorClass(err error) string {
	switch {
	case errors.Is(err, ErrAuthentication):
		return "authentication"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, ErrTransient):
		return "transient"
	default:
		return "other"
	}
}

func isAuthenticationClose(code int) bool {
	return code == websocket.ClosePolicyViolation || code == 4001 || code == 4003 || code == 4401 || code == 4403
}
