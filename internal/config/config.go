// Package config loads validated immutable configuration generations. Config and
// Load retain the disconnected proof-of-concept engine settings used by its tests;
// the command-line entry point uses Generation and LoadGeneration instead.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// PushMode controls whether the service uses the Nextcloud Client Push listener.
type PushMode string

const (
	PushModeAuto     PushMode = "auto"
	PushModeOff      PushMode = "off"
	PushModeRequired PushMode = "required"
)

// Config holds legacy proof-of-concept engine settings. It is not used by the
// explicit command dispatcher.
type Config struct {
	URL        string // Nextcloud base URL, e.g. https://cloud.example.com (no trailing slash)
	User       string // login name
	Password   string // APP PASSWORD (works with TOTP/2FA enabled)
	RemotePath string // optional sub-folder to mirror, "" = whole account

	Dest      string // local mirror directory
	StatePath string // state file (keep it on the same disk as Dest)

	Poll        time.Duration // interval between root-etag checks
	PushMode    PushMode      // auto, off, or required
	Reconcile   time.Duration // optional periodic etag check while push is healthy; 0 disables
	IdleTimeout time.Duration // abort a request if no bytes flow for this long
	Downloads   int           // parallel file downloads
	Listers     int           // parallel PROPFIND requests
	MemLimitMB  int64         // soft Go memory limit, 0 = off

	Once           bool  // run a single pass and exit
	Delete         bool  // mirror remote deletions locally
	SkipE2EE       bool  // skip end-to-end encrypted folders
	Verify         bool  // verify downloads against server checksums when available
	Resume         bool  // preserve and resume eligible large downloads
	ResumeMinBytes int64 // minimum remote file size eligible for resume
	InsecureTLS    bool  // skip TLS verification (testing only!)

	LogLevel slog.Level
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// Load reads legacy proof-of-concept settings from the environment. Production
// commands use LoadGeneration, which applies the versioned configuration contract.
func Load() (*Config, error) {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	getInt := func(key string, def, min, max int) int {
		v := env(key, strconv.Itoa(def))
		n, err := strconv.Atoi(v)
		if err != nil || n < min || n > max {
			bad("%s must be an integer in [%d,%d], got %q", key, min, max, v)
			return def
		}
		return n
	}
	getBool := func(key string, def bool) bool {
		v := env(key, strconv.FormatBool(def))
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad("%s must be true/false, got %q", key, v)
			return def
		}
		return b
	}
	getNonNegativeInt64 := func(key, def string) int64 {
		v := env(key, def)
		if v == "" || strings.Trim(v, "0123456789") != "" {
			bad("%s must be a nonnegative decimal int64, got %q", key, v)
			return 0
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			bad("%s must be a nonnegative decimal int64, got %q", key, v)
			return 0
		}
		return n
	}
	getDur := func(key, def string) time.Duration {
		v := env(key, def)
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			bad("%s must be a positive duration like 30s or 5m, got %q", key, v)
			d, _ = time.ParseDuration(def)
		}
		return d
	}
	getNonNegativeDur := func(key, def string) time.Duration {
		v := env(key, def)
		if v == "0" {
			return 0
		}
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			bad("%s must be zero or a positive duration like 30s or 5m, got %q", key, v)
			return 0
		}
		return d
	}

	c := &Config{
		URL:        trimURLPathSlash(env("NC_URL", "")),
		User:       env("NC_USER", ""),
		Password:   os.Getenv("NC_APP_PASSWORD"), // not trimmed: keep exactly as given
		RemotePath: strings.Trim(env("NC_REMOTE_PATH", ""), "/"),
		Dest:       env("NC_DEST", "/data"),
		StatePath:  env("NC_STATE", "/state/ncsync.state"),
	}
	c.Poll = getDur("NC_POLL", "60s")
	switch mode := env("NC_PUSH", string(PushModeAuto)); PushMode(mode) {
	case PushModeAuto, PushModeOff, PushModeRequired:
		c.PushMode = PushMode(mode)
	default:
		bad("NC_PUSH must be auto/off/required, got %q", mode)
		c.PushMode = PushModeAuto
	}
	c.Reconcile = getNonNegativeDur("NC_RECONCILE", "0")
	c.IdleTimeout = getDur("NC_IDLE_TIMEOUT", "60s")
	c.Downloads = getInt("NC_DOWNLOADS", 6, 1, 64)
	c.Listers = getInt("NC_LISTERS", 4, 1, 32)
	c.MemLimitMB = int64(getInt("NC_MEMLIMIT_MB", 256, 0, 1<<20))
	c.Once = getBool("NC_ONCE", false)
	c.Delete = getBool("NC_DELETE", true)
	c.SkipE2EE = getBool("NC_SKIP_E2EE", true)
	c.Verify = getBool("NC_VERIFY", true)
	c.Resume = getBool("NC_RESUME", true)
	c.ResumeMinBytes = getNonNegativeInt64("NC_RESUME_MIN_BYTES", "67108864")
	c.InsecureTLS = getBool("NC_INSECURE_TLS", false)

	if err := c.LogLevel.UnmarshalText([]byte(env("NC_LOG_LEVEL", "info"))); err != nil {
		bad("NC_LOG_LEVEL must be debug/info/warn/error")
	}

	if c.URL == "" {
		bad("NC_URL is required (e.g. https://cloud.example.com)")
	} else if u, err := url.Parse(c.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		bad("NC_URL must be a valid http(s) URL, got %q", c.URL)
	}
	if c.User == "" {
		bad("NC_USER is required")
	}
	if c.Password == "" {
		bad("NC_APP_PASSWORD is required (create one in Nextcloud: Settings > Security)")
	}
	return c, errors.Join(errs...)
}

func trimURLPathSlash(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.TrimRight(raw, "/")
	}
	escapedPath := strings.TrimRight(u.EscapedPath(), "/")
	u.Path, err = url.PathUnescape(escapedPath)
	if err != nil {
		return raw
	}
	u.RawPath = escapedPath
	return u.String()
}

// String is a log-safe description (never includes the password).
func (c *Config) String() string {
	return fmt.Sprintf("url=%s user=%s remote=/%s dest=%s state=%s poll=%s push=%s reconcile=%s downloads=%d listers=%d delete=%t skipE2EE=%t verify=%t resume=%t resumeMinBytes=%d once=%t",
		safeURL(c.URL), c.User, c.RemotePath, c.Dest, c.StatePath, c.Poll, c.PushMode, c.Reconcile, c.Downloads, c.Listers, c.Delete, c.SkipE2EE, c.Verify, c.Resume, c.ResumeMinBytes, c.Once)
}

func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[invalid-url]"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}
