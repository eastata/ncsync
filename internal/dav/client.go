// Package dav is a minimal WebDAV client for Nextcloud (PROPFIND + GET only).
package dav

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ncsync/internal/controller"
	"ncsync/internal/resource"
)

// ErrAuth is returned on HTTP 401.
var ErrAuth = errors.New("authentication failed (401): check NC_USER and use an APP PASSWORD (not your login password or a TOTP code)")

// ErrInvalidEncoding means a download response is not the identity byte
// representation requested by the caller.
var ErrInvalidEncoding = errors.New("invalid download content encoding")

// StatusError is an unexpected HTTP status.
type StatusError struct {
	Method     string
	Path       string
	Code       int
	Status     string
	RetryDelay time.Duration
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %q: unexpected status %s", e.Method, e.Path, e.Status)
}

// RetryAfter returns the server-directed delay, when present.
func (e *StatusError) RetryAfter() time.Duration { return e.RetryDelay }

// RequestError keeps the network cause available for errors.Is/As while
// omitting the request URL and any URL userinfo from its rendered message.
type RequestError struct {
	Method string
	Path   string
	Cause  error
}

func (e *RequestError) Error() string {
	return fmt.Sprintf("%s %q: request failed", e.Method, e.Path)
}

func (e *RequestError) Unwrap() error { return e.Cause }

// Entry describes one remote file or directory. Path is relative to the sync
// root, without leading or trailing slash ("" is the root itself).
type Entry struct {
	Path      string `json:"p"`
	IsDir     bool   `json:"d,omitempty"`
	ETag      string `json:"e"`
	HTTPETag  string `json:"he,omitempty"` // raw PROPFIND validator, including quotes and W/ prefix
	Size      int64  `json:"s"`            // -1 if the server did not report it
	MTime     int64  `json:"m,omitempty"`
	Checksum  string `json:"c,omitempty"` // raw oc:checksums, e.g. "SHA1:abc.. MD5:def.."
	FileID    string `json:"i,omitempty"`
	Perms     string `json:"pm,omitempty"`
	Encrypted bool   `json:"enc,omitempty"`
}

// Options configure the client.
type Options struct {
	BaseURL        string // https://cloud.example.com
	User           string
	Password       string
	RemotePath     string // optional sub-folder
	Conns          int    // expected parallelism (sizes the idle connection pool)
	IdleTimeout    time.Duration
	InsecureTLS    bool
	PasswordSource func(context.Context) (string, error)
	DialContext    func(context.Context, string, string) (net.Conn, error)
	Admission      *resource.Admission
}

// Client talks to /remote.php/dav/files/<user>/.
type Client struct {
	hc             *http.Client
	root           string // full URL of the sync root, no trailing slash
	rootPath       string // decoded URL path of the sync root
	rootIdentity   string // credential-free root URL used to scope local partials
	user, pw       string
	passwordSource func(context.Context) (string, error)
	idle           time.Duration
	admission      *resource.Admission
}

// New builds a client.
func New(o Options) (*Client, error) {
	if o.Conns < 1 {
		o.Conns = 4
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 60 * time.Second
	}
	baseURL, err := url.Parse(o.BaseURL)
	if err != nil {
		return nil, err
	}
	escapedPath := strings.TrimRight(baseURL.EscapedPath(), "/") + "/remote.php/dav/files/" + url.PathEscape(o.User)
	if o.RemotePath != "" {
		escapedPath += "/" + escapePath(o.RemotePath)
	}
	rootURL := *baseURL
	rootURL.Path, err = url.PathUnescape(escapedPath)
	if err != nil {
		return nil, err
	}
	rootURL.RawPath = escapedPath
	root := rootURL.String()
	identityURL := rootURL
	identityURL.User = nil
	identityURL.RawQuery = ""
	identityURL.ForceQuery = false
	identityURL.Fragment = ""
	dialContext := o.DialContext
	if o.Admission != nil {
		if dialContext == nil {
			dialContext = o.Admission.DialContext
		} else {
			dialContext = o.Admission.TrackDialContext(dialContext)
		}
	} else if dialContext == nil {
		dialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          o.Conns * 2,
		MaxIdleConnsPerHost:   o.Conns,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	if o.InsecureTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicit opt-in
	}
	return &Client{
		hc:             &http.Client{Transport: tr}, // no global timeout (large files); idle timeout is used instead
		root:           root,
		rootPath:       rootURL.Path,
		rootIdentity:   strings.TrimRight(identityURL.String(), "/"),
		user:           o.User,
		pw:             o.Password,
		passwordSource: o.PasswordSource,
		idle:           o.IdleTimeout,
		admission:      o.Admission,
	}, nil
}

func escapePath(rel string) string {
	segs := strings.Split(rel, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func (c *Client) urlFor(rel string) string {
	u, err := url.Parse(c.root)
	if err != nil {
		return c.root
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	if rel == "" {
		path += "/"
	} else {
		path += "/" + escapePath(rel)
	}
	u.Path, err = url.PathUnescape(path)
	if err != nil {
		return c.root
	}
	u.RawPath = path
	return u.String()
}

// idleBody cancels the request if a single Read blocks for longer than idle.
type idleBody struct {
	io.ReadCloser
	timer     *time.Timer
	cancel    context.CancelFunc
	idle      time.Duration
	ctx       context.Context
	admission *resource.Admission
	release   func()
}

func (b *idleBody) Read(p []byte) (int, error) {
	if b.admission != nil && len(p) > b.admission.ReadChunkLimit() {
		p = p[:b.admission.ReadChunkLimit()]
	}
	b.timer.Reset(b.idle)
	n, err := b.ReadCloser.Read(p)
	b.timer.Stop()
	if n > 0 && b.admission != nil {
		if waitErr := b.admission.WaitNetwork(b.ctx, int64(n)); waitErr != nil {
			return n, waitErr
		}
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	err := b.ReadCloser.Close()
	b.cancel()
	if b.release != nil {
		b.release()
	}
	return err
}

// do performs one request. Dependency retries belong to the controller so
// parallel workers and a whole-pass retry do not multiply request retries.
func (c *Client) do(ctx context.Context, method, rel string, hdr map[string]string, body string) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if body != "" && c.admission != nil {
		if err := c.admission.WaitNetwork(ctx, int64(len(body))); err != nil {
			return nil, err
		}
	}
	var releaseRequest func()
	if c.admission != nil {
		var err error
		releaseRequest, err = c.admission.AcquireDataRequest(ctx)
		if err != nil {
			return nil, err
		}
	}
	keepRequestPermit := false
	defer func() {
		if !keepRequestPermit && releaseRequest != nil {
			releaseRequest()
		}
	}()
	password := c.pw
	if c.passwordSource != nil {
		var err error
		password, err = c.passwordSource(ctx)
		if err != nil {
			return nil, errors.New("refresh DAV password failed")
		}
	}
	rctx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(c.idle, cancel) // covers connect + waiting for headers
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(rctx, method, c.urlFor(rel), rd)
	if err != nil {
		timer.Stop()
		cancel()
		return nil, err
	}
	req.SetBasicAuth(c.user, password)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	timer.Stop()
	if err != nil {
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c.hc.CloseIdleConnections()
		return nil, &RequestError{Method: method, Path: rel, Cause: err}
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		_ = resp.Body.Close() // Discarded response; authentication is the actionable error.
		cancel()
		return nil, ErrAuth
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		delay := controller.HTTPRetryAfter(resp.Header, time.Now())
		_ = resp.Body.Close()
		cancel()
		return nil, &StatusError{Method: method, Path: rel, Code: resp.StatusCode, Status: resp.Status, RetryDelay: delay}
	}
	resp.Body = &idleBody{
		ReadCloser: resp.Body, timer: timer, cancel: cancel, idle: c.idle,
		ctx: rctx, admission: c.admission, release: releaseRequest,
	}
	keepRequestPermit = true
	return resp, nil
}

// CloseIdleConnections retires stale pooled connections after dependency
// failures or a credential generation change. Active transfers are unaffected.
func (c *Client) CloseIdleConnections() { c.hc.CloseIdleConnections() }

const propfindBody = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns" xmlns:nc="http://nextcloud.org/ns"><d:prop>
<d:getetag/><d:getcontentlength/><d:getlastmodified/><d:resourcetype/>
<oc:checksums/><oc:fileid/><oc:permissions/><nc:is-encrypted/>
</d:prop></d:propfind>`

type multistatus struct {
	Responses []struct {
		Href      string `xml:"href"`
		Propstats []struct {
			Status string `xml:"status"`
			Prop   struct {
				ETag         string `xml:"getetag"`
				Length       string `xml:"getcontentlength"`
				Modified     string `xml:"getlastmodified"`
				ResourceType struct {
					Collection *struct{} `xml:"collection"`
				} `xml:"resourcetype"`
				Checksums string `xml:"checksums>checksum"`
				FileID    string `xml:"fileid"`
				Perms     string `xml:"permissions"`
				Encrypted string `xml:"is-encrypted"`
			} `xml:"prop"`
		} `xml:"propstat"`
	} `xml:"response"`
}

func statusOK(s string) bool {
	f := strings.Fields(s)
	return len(f) >= 2 && f[1] == "200"
}

// relFromHref converts a multistatus href into a root-relative decoded path.
func (c *Client) relFromHref(href string) (string, bool) {
	u, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	p := strings.Trim(u.Path, "/")
	base := strings.Trim(c.rootPath, "/")
	switch {
	case p == base:
		return "", true
	case strings.HasPrefix(p, base+"/"):
		return p[len(base)+1:], true
	}
	return "", false
}

// List runs PROPFIND with depth 0 or 1. The entry for rel itself is included
// (Path == rel).
func (c *Client) List(ctx context.Context, rel string, depth int) ([]Entry, error) {
	resp, err := c.do(ctx, "PROPFIND", rel, map[string]string{
		"Depth":        strconv.Itoa(depth),
		"Content-Type": "application/xml; charset=utf-8",
	}, propfindBody)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() // Read-only body; decoding/status errors take precedence.
	if resp.StatusCode != http.StatusMultiStatus {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, &StatusError{Method: "PROPFIND", Path: rel, Code: resp.StatusCode, Status: resp.Status}
	}
	var ms multistatus
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, fmt.Errorf("PROPFIND %q: bad XML: %w", rel, err)
	}
	out := make([]Entry, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		p, ok := c.relFromHref(r.Href)
		if !ok {
			continue
		}
		e := Entry{Path: p, Size: -1}
		got := false
		for _, ps := range r.Propstats {
			if !statusOK(ps.Status) {
				continue
			}
			got = true
			pr := ps.Prop
			if t := strings.TrimSpace(pr.ETag); t != "" {
				e.HTTPETag = t
				e.ETag = strings.Trim(strings.TrimPrefix(t, "W/"), `"`)
			}
			if pr.ResourceType.Collection != nil {
				e.IsDir = true
			}
			if n, err := strconv.ParseInt(strings.TrimSpace(pr.Length), 10, 64); err == nil {
				e.Size = n
			}
			if t, err := http.ParseTime(strings.TrimSpace(pr.Modified)); err == nil {
				e.MTime = t.Unix()
			}
			if s := strings.TrimSpace(pr.Checksums); s != "" {
				e.Checksum = s
			}
			if s := strings.TrimSpace(pr.FileID); s != "" {
				e.FileID = s
			}
			if s := strings.TrimSpace(pr.Perms); s != "" {
				e.Perms = s
			}
			if strings.TrimSpace(pr.Encrypted) == "1" {
				e.Encrypted = true
			}
		}
		if got {
			out = append(out, e)
		}
	}
	return out, nil
}

// RootIdentity returns the credential-free DAV sync root URL. URL userinfo,
// query parameters, and fragments are excluded so secrets are never persisted.
func (c *Client) RootIdentity() string { return c.rootIdentity }

// StrongETag accepts one syntactically valid, quoted HTTP entity-tag and
// returns it unchanged. Weak tags and header/list syntax are not resumable.
func StrongETag(raw string) (string, bool) {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.HasPrefix(raw, "W/") || len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", false
	}
	for _, b := range []byte(raw[1 : len(raw)-1]) {
		// RFC 9110 etagc: %x21 / %x23-7E / obs-text. Quotes, controls,
		// spaces, and DEL are excluded.
		if b != 0x21 && (b < 0x23 || b > 0x7e) && b < 0x80 {
			return "", false
		}
	}
	return raw, true
}

// DownloadOptions controls a full or resumed GET. ETag must be a validated
// strong entity-tag when supplied.
type DownloadOptions struct {
	Offset int64
	ETag   string
}

// ContentRange describes a single satisfied byte range.
type ContentRange struct{ Start, End, Total int64 }

// DownloadResponse owns Body, which the caller must close.
type DownloadResponse struct {
	Body          io.ReadCloser
	StatusCode    int
	Status        string
	ETag          string
	ContentLength int64 // -1 when not supplied
	ContentRange  *ContentRange
}

var contentRangeRE = regexp.MustCompile(`^bytes ([0-9]+)-([0-9]+)/([0-9]+)$`)

func parseContentRange(v string) (*ContentRange, error) {
	m := contentRangeRE.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return nil, fmt.Errorf("invalid Content-Range %q", v)
	}
	vals := [3]int64{}
	for i := range vals {
		n, err := strconv.ParseInt(m[i+1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid Content-Range %q: %w", v, err)
		}
		vals[i] = n
	}
	if vals[0] > vals[1] || vals[1] >= vals[2] {
		return nil, fmt.Errorf("invalid Content-Range bounds %q", v)
	}
	return &ContentRange{Start: vals[0], End: vals[1], Total: vals[2]}, nil
}

// OpenDownload starts a GET and returns validated response metadata for the
// syncer to interpret. Non-success statuses (except 401 and retried 5xx) are
// returned with an owned body so the caller can distinguish 412 and 416.
func (c *Client) OpenDownload(ctx context.Context, rel string, opt DownloadOptions) (*DownloadResponse, error) {
	hdr := map[string]string{"Accept-Encoding": "identity"}
	if opt.ETag != "" {
		if _, ok := StrongETag(opt.ETag); !ok {
			return nil, fmt.Errorf("invalid strong ETag %q", opt.ETag)
		}
		hdr["If-Match"] = opt.ETag
	}
	if opt.Offset < 0 {
		return nil, fmt.Errorf("negative download offset %d", opt.Offset)
	}
	if opt.Offset > 0 {
		if opt.ETag == "" {
			return nil, errors.New("range request requires a strong ETag")
		}
		hdr["Range"] = fmt.Sprintf("bytes=%d-", opt.Offset)
		hdr["If-Range"] = opt.ETag
	}
	resp, err := c.do(ctx, "GET", rel, hdr, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return &DownloadResponse{Body: resp.Body, StatusCode: resp.StatusCode, Status: resp.Status, ContentLength: -1}, nil
	}
	closeRejected := func(err error) (*DownloadResponse, error) {
		return nil, errors.Join(err, resp.Body.Close())
	}
	encs := resp.Header.Values("Content-Encoding")
	for _, enc := range encs {
		if strings.TrimSpace(enc) != "" && !strings.EqualFold(strings.TrimSpace(enc), "identity") {
			return closeRejected(fmt.Errorf("GET %q: %w %q", rel, ErrInvalidEncoding, enc))
		}
	}
	if len(encs) > 1 {
		return closeRejected(fmt.Errorf("GET %q: duplicate Content-Encoding", rel))
	}
	var tag string
	tags := resp.Header.Values("ETag")
	if len(tags) > 1 {
		return closeRejected(fmt.Errorf("GET %q: duplicate ETag headers", rel))
	}
	if len(tags) == 1 {
		tag = strings.TrimSpace(tags[0])
	}
	length := int64(-1)
	lengths := resp.Header.Values("Content-Length")
	if len(lengths) > 1 {
		return closeRejected(fmt.Errorf("GET %q: duplicate Content-Length headers", rel))
	}
	if len(lengths) == 1 {
		n, parseErr := strconv.ParseInt(strings.TrimSpace(lengths[0]), 10, 64)
		if parseErr != nil || n < 0 {
			return closeRejected(fmt.Errorf("GET %q: invalid Content-Length %q", rel, lengths[0]))
		}
		length = n
	}
	var cr *ContentRange
	if resp.StatusCode == http.StatusPartialContent {
		ranges := resp.Header.Values("Content-Range")
		if len(ranges) > 1 {
			return closeRejected(fmt.Errorf("GET %q: duplicate Content-Range headers", rel))
		}
		if len(ranges) == 1 {
			cr, err = parseContentRange(ranges[0])
			if err != nil {
				return closeRejected(fmt.Errorf("GET %q: %w", rel, err))
			}
		}
	}
	return &DownloadResponse{Body: resp.Body, StatusCode: resp.StatusCode, Status: resp.Status, ETag: tag, ContentLength: length, ContentRange: cr}, nil
}

// Get starts a download. The caller must Close the returned body.
func (c *Client) Get(ctx context.Context, rel string) (io.ReadCloser, error) {
	resp, err := c.OpenDownload(ctx, rel, DownloadOptions{})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		closeErr := resp.Body.Close()
		return nil, errors.Join(&StatusError{Method: "GET", Path: rel, Code: resp.StatusCode, Status: resp.Status}, closeErr)
	}
	return resp.Body, nil
}
