package payonify

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Version is the SDK version, sent in the User-Agent.
const Version = "0.1.0-dev"

// Mode says whether a client uses test or live keys.
type Mode string

const (
	ModeTest Mode = "test"
	ModeLive Mode = "live"
)

// Doer is what the client sends requests with. *http.Client satisfies it.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// secret holds the secret key. It prints as [redacted] under every verb, in slog and in JSON.
// Only the request code in 1.4 reads the raw value, by conversion to string.
type secret string

func (secret) Format(s fmt.State, _ rune)   { _, _ = s.Write([]byte("[redacted]")) }
func (secret) LogValue() slog.Value         { return slog.StringValue("[redacted]") }
func (secret) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

type config struct {
	pk             string
	sk             secret
	mode           Mode
	baseURL        string
	doer           Doer
	maxRetries     int
	attemptTimeout time.Duration
	userAgent      string
	jitter         func(max time.Duration) time.Duration // full jitter for retry waits; tests replace it
}

// Format keeps the key out even when a config is printed directly: fmt cannot call secret's Format
// on an unexported field.
func (c config) Format(s fmt.State, _ rune) { Client{cfg: &c}.Format(s, 'v') }

// Client is the front door to the API. It holds the config behind a pointer and the resource services,
// and it prints without the keys. A Client and its services are safe for concurrent use.
type Client struct {
	cfg       *config
	Charges   *ChargeService
	Refunds   *RefundService
	Payouts   *PayoutService
	Transfers *TransferService
	Reversals *ReversalService
	// Checkout holds the hosted checkout calls.
	Checkout CheckoutService
}

// Option changes one setting of a client. It returns a *ConfigError if the value is bad.
type Option func(*config) error

// New checks both keys and every option before anything can be sent. It returns the first failure.
func New(publishableKey, secretKey string, opts ...Option) (*Client, error) {
	if err := checkKeys(publishableKey, secretKey); err != nil {
		return nil, err
	}
	cfg := &config{
		pk: publishableKey, sk: secret(secretKey), mode: ModeTest,
		baseURL: "https://api.payonify.com", doer: &http.Client{CheckRedirect: noRedirect},
		maxRetries: 2, attemptTimeout: 30 * time.Second,
		userAgent: "payonify-go/" + Version + " " + runtime.Version(),
		jitter: func(d time.Duration) time.Duration {
			if d <= 0 {
				return 0
			}
			return rand.N(d)
		},
	}
	if strings.HasPrefix(publishableKey, "pk_live_") {
		cfg.mode = ModeLive
	}
	for _, o := range opts {
		if o == nil {
			continue
		}
		if err := o(cfg); err != nil {
			return nil, err
		}
	}
	c := &Client{cfg: cfg}
	c.Charges = &ChargeService{c: c}
	c.Refunds = &RefundService{c: c}
	c.Payouts = &PayoutService{c: c}
	c.Transfers = &TransferService{c: c}
	c.Reversals = &ReversalService{c: c}
	c.Checkout.Sessions = &CheckoutSessionService{c: c, recent: newRecentSessions()}
	return c, nil
}

func checkKeys(pk, sk string) error {
	keys := []struct{ field, v string }{{"publishable key", pk}, {"secret key", sk}}
	for _, k := range keys {
		if k.v == "" {
			return configErr(k.field, "is required", "")
		}
	}
	for _, k := range keys {
		if strings.ContainsAny(k.v, " \t\r\n") {
			return keyErr(k.field, "must not contain spaces or line breaks (check how it was pasted or loaded)", k.v)
		}
	}
	if strings.HasPrefix(pk, "sk_") && strings.HasPrefix(sk, "pk_") {
		return configErr("keys", "are swapped: New takes the publishable key first, then the secret key", "")
	}
	if !hasKeyBody(pk, "pk_test_", "pk_live_") {
		return keyErr("publishable key", "must start with pk_test_ or pk_live_, followed by the key", pk)
	}
	if !hasKeyBody(sk, "sk_test_", "sk_live_") {
		return keyErr("secret key", "must start with sk_test_ or sk_live_, followed by the key", sk)
	}
	if strings.HasPrefix(pk, "pk_test_") != strings.HasPrefix(sk, "sk_test_") {
		return configErr("keys", "must both be test keys or both be live keys", redactKey(pk)+" with "+redactKey(sk))
	}
	return nil
}

// hasKeyBody reports whether k starts with one of the prefixes and has something after it.
func hasKeyBody(k string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(k, p) && len(k) > len(p) {
			return true
		}
	}
	return false
}

// Mode reports whether the client uses test or live keys.
func (c *Client) Mode() Mode { return c.cfg.mode }

// WithBaseURL sets the API address. It must be https. Plain http is allowed for localhost (for httptest),
// and with test keys also for a mock server on another host, but never for payonify.com or its
// subdomains. Live keys are stricter because keys travel in a header, and a live key sent over plain
// http could be read on the way and used to move real money.
func WithBaseURL(raw string) Option {
	return func(c *config) error {
		u, err := url.Parse(raw)
		ok := err == nil && u.Host != "" && u.User == nil && !strings.ContainsAny(raw, "?#")
		if ok {
			switch u.Hostname() {
			case "localhost", "127.0.0.1", "::1":
				ok = u.Scheme == "https" || u.Scheme == "http"
			default:
				ok = u.Scheme == "https" || u.Scheme == "http" && c.mode == ModeTest && !isPayonifyHost(u.Hostname())
			}
		}
		if !ok {
			return configErr("base URL", "must be an https URL with no query, fragment or user info (plain http only for localhost, or for a mock server when using test keys)", raw)
		}
		c.baseURL = strings.TrimRight(raw, "/")
		return nil
	}
}

// isPayonifyHost reports whether host is payonify.com or one of its subdomains.
func isPayonifyHost(host string) bool {
	h := strings.TrimRight(strings.ToLower(host), ".")
	return h == "payonify.com" || strings.HasSuffix(h, ".payonify.com")
}

// noRedirect hands a 3xx back as it is, so the keys are never sent to another address.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// WithHTTPClient sets what the client sends requests with. Redirects are never followed. An *http.Client is
// copied, so later changes to it have no effect. A custom Doer must not follow redirects itself.
func WithHTTPClient(d Doer) Option {
	return func(c *config) error {
		if d == nil || (reflect.ValueOf(d).Kind() == reflect.Pointer && reflect.ValueOf(d).IsNil()) {
			return configErr("HTTP client", "must not be nil", "")
		}
		if hc, ok := d.(*http.Client); ok {
			cp := *hc
			cp.CheckRedirect = noRedirect
			d = &cp
		}
		c.doer = d
		return nil
	}
}

// WithMaxRetries sets how many times a failed request is tried again, from 0 to 10.
func WithMaxRetries(n int) Option {
	return func(c *config) error {
		if n < 0 || n > 10 {
			return configErr("max retries", "must be between 0 and 10", strconv.Itoa(n))
		}
		c.maxRetries = n
		return nil
	}
}

// WithAttemptTimeout sets the time limit of one attempt, from 1 second to 10 minutes.
func WithAttemptTimeout(d time.Duration) Option {
	return func(c *config) error {
		if d < time.Second || d > 10*time.Minute {
			return configErr("attempt timeout", "must be between 1s and 10m0s", d.String())
		}
		c.attemptTimeout = d
		return nil
	}
}

// WithUserAgent puts s in front of the default User-Agent.
func WithUserAgent(s string) Option {
	return func(c *config) error {
		if s == "" || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return configErr("user agent", "must be non-empty with no control characters", strconv.Quote(s))
		}
		c.userAgent = s + " " + c.userAgent
		return nil
	}
}

// safe is the only view of a client that may leave the program: the mode and the base URL.
func (c Client) safe() (mode, base string) {
	if c.cfg == nil {
		return "", ""
	}
	return string(c.cfg.mode), c.cfg.baseURL
}

// Format prints the same line under every verb, for Client and *Client.
func (c Client) Format(s fmt.State, _ rune) {
	mode, base := c.safe()
	_, _ = fmt.Fprintf(s, "payonify.Client{mode: %s, base: %s}", mode, base)
}

func (c Client) LogValue() slog.Value {
	mode, base := c.safe()
	return slog.GroupValue(slog.String("mode", mode), slog.String("base_url", base))
}

func (c Client) MarshalJSON() ([]byte, error) {
	mode, base := c.safe()
	return []byte(`{"mode":` + strconv.Quote(mode) + `,"base_url":` + strconv.Quote(base) + `}`), nil
}
