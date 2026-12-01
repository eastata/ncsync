// Package push discovers the Nextcloud Client Push endpoint and provides
// transport settings shared by discovery and the WebSocket listener.
package push

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultRequestTimeout = 15 * time.Second
	defaultResponseLimit  = 1 << 20
)

var (
	// ErrUnavailable means the server does not advertise a usable push endpoint.
	ErrUnavailable = errors.New("push capability unavailable")
	// ErrAuthentication means Nextcloud rejected OCS or WebSocket-protocol authentication.
	ErrAuthentication = errors.New("push discovery authentication rejected")
	// ErrMalformed means the server returned invalid OCS data or an invalid endpoint.
	ErrMalformed = errors.New("malformed push discovery response")
	// ErrTransient means discovery failed for a retryable HTTP or transport reason.
	ErrTransient = errors.New("transient push discovery failure")
)

// DiscoveryOptions configures an OCS capabilities request. HTTPClient can be
// supplied to inject a test transport; it is copied before redirect handling
// is applied. Timeout and MaxResponseBytes default to bounded values.
type DiscoveryOptions struct {
	BaseURL          string
	Username         string
	Password         string
	InsecureTLS      bool
	HTTPClient       *http.Client
	Timeout          time.Duration
	MaxResponseBytes int64
}

// Discover finds the advertised WebSocket endpoint. It never includes
// credentials, response bodies, or the endpoint URL in returned errors.
func Discover(ctx context.Context, opts DiscoveryOptions) (endpoint *url.URL, resultErr error) {
	defer func() {
		if resultErr != nil {
			slog.Debug("Nextcloud push endpoint discovery failed", "class", discoveryErrorClass(resultErr))
		}
	}()

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	limit := opts.MaxResponseBytes
	if limit <= 0 {
		limit = defaultResponseLimit
	}

	capabilitiesURL, source, err := capabilitiesURL(opts.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid Nextcloud base URL", ErrMalformed)
	}

	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, capabilitiesURL.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: could not create OCS request", ErrMalformed)
	}
	req.SetBasicAuth(opts.Username, opts.Password)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("OCS-APIRequest", "true")

	client := discoveryHTTPClient(opts.HTTPClient, opts.InsecureTLS)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if requestCtx.Err() != nil {
			return nil, fmt.Errorf("%w: request timed out", ErrTransient)
		}
		return nil, fmt.Errorf("%w: request failed", ErrTransient)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrAuthentication
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: OCS returned HTTP %d", ErrTransient, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: could not read OCS response", ErrTransient)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%w: OCS response exceeds size limit", ErrMalformed)
	}

	var payload ocsResponse
	if err := json.Unmarshal(body, &payload); err != nil || payload.OCS == nil {
		return nil, fmt.Errorf("%w: invalid OCS JSON", ErrMalformed)
	}
	if payload.OCS.Meta == nil || strings.TrimSpace(payload.OCS.Meta.Status) == "" || payload.OCS.Meta.StatusCode == 0 {
		return nil, fmt.Errorf("%w: missing OCS metadata", ErrMalformed)
	}
	if payload.OCS.Meta.StatusCode == 401 || payload.OCS.Meta.StatusCode == 403 || payload.OCS.Meta.StatusCode == 997 || payload.OCS.Meta.StatusCode == 998 {
		return nil, ErrAuthentication
	}
	if !strings.EqualFold(payload.OCS.Meta.Status, "ok") || (payload.OCS.Meta.StatusCode != 100 && payload.OCS.Meta.StatusCode != http.StatusOK) {
		return nil, fmt.Errorf("%w: OCS reported failure", ErrTransient)
	}
	if payload.OCS.Data == nil || payload.OCS.Data.Capabilities == nil || payload.OCS.Data.Capabilities.NotifyPush == nil {
		return nil, ErrUnavailable
	}
	pushCapability := payload.OCS.Data.Capabilities.NotifyPush
	if pushCapability.Endpoints == nil || pushCapability.Endpoints.WebSocket == "" {
		return nil, ErrUnavailable
	}

	endpoint, err = validateEndpoint(source, pushCapability.Endpoints.WebSocket)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid advertised WebSocket URL", ErrMalformed)
	}
	return endpoint, nil
}

type ocsResponse struct {
	OCS *struct {
		Meta *struct {
			Status     string `json:"status"`
			StatusCode int    `json:"statuscode"`
		} `json:"meta"`
		Data *struct {
			Capabilities *struct {
				NotifyPush *struct {
					Endpoints *struct {
						WebSocket string `json:"websocket"`
					} `json:"endpoints"`
				} `json:"notify_push"`
			} `json:"capabilities"`
		} `json:"data"`
	} `json:"ocs"`
}

func capabilitiesURL(base string) (*url.URL, *url.URL, error) {
	baseURL, err := url.Parse(base)
	if err != nil || baseURL.Host == "" || (baseURL.Scheme != "http" && baseURL.Scheme != "https") || baseURL.User != nil {
		return nil, nil, errors.New("invalid base URL")
	}
	source := *baseURL
	baseURL.Path = strings.TrimRight(baseURL.Path, "/") + "/ocs/v2.php/cloud/capabilities"
	baseURL.RawPath = ""
	baseURL.RawQuery = ""
	baseURL.Fragment = ""
	return baseURL, &source, nil
}

func validateEndpoint(source *url.URL, raw string) (*url.URL, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Opaque != "" || endpoint.Host == "" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" {
		return nil, errors.New("invalid endpoint URL")
	}
	if endpoint.Scheme != "ws" && endpoint.Scheme != "wss" {
		return nil, errors.New("unsupported endpoint scheme")
	}
	if source.Scheme == "https" && endpoint.Scheme != "wss" {
		return nil, errors.New("insecure endpoint downgrade")
	}
	return endpoint, nil
}

func discoveryHTTPClient(injected *http.Client, insecureTLS bool) *http.Client {
	var client http.Client
	if injected != nil {
		client = *injected
		if insecureTLS {
			transport, ok := client.Transport.(*http.Transport)
			if client.Transport == nil {
				transport, ok = http.DefaultTransport.(*http.Transport)
			}
			if ok {
				transport = transport.Clone()
				if transport.TLSClientConfig == nil {
					transport.TLSClientConfig = &tls.Config{}
				} else {
					transport.TLSClientConfig = transport.TLSClientConfig.Clone()
				}
				transport.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // explicit opt-in
				client.Transport = transport
			}
		}
	} else {
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: defaultRequestTimeout,
		}
		if insecureTLS {
			transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicit opt-in
		}
		client.Transport = transport
	}

	previousRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) != 0 && !sameOrigin(via[len(via)-1].URL, req.URL) {
			req.Header.Del("Authorization")
			req.Header.Del("Proxy-Authorization")
		}
		if previousRedirect != nil {
			return previousRedirect(req, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return &client
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, "wss") {
		return "443"
	}
	return "80"
}

func discoveryErrorClass(err error) string {
	switch {
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	case errors.Is(err, ErrAuthentication):
		return "authentication"
	case errors.Is(err, ErrMalformed):
		return "malformed"
	case errors.Is(err, ErrTransient):
		return "transient"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "other"
	}
}

// NewWebSocketDialer returns a proxy-aware WebSocket dialer using the same
// explicit insecure-TLS opt-in as discovery. It intentionally adds no auth
// headers; credentials are sent only by the authenticated protocol frames.
func NewWebSocketDialer(insecureTLS bool) *websocket.Dialer {
	dialer := *websocket.DefaultDialer
	dialer.Proxy = http.ProxyFromEnvironment
	dialer.HandshakeTimeout = defaultRequestTimeout
	dialer.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if insecureTLS {
		dialer.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // explicit opt-in
	}
	return &dialer
}
