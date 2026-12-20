package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// SignatureHeader is the header Payonify signs deliveries with.
const SignatureHeader = "Payonify-Signature"

// DefaultTolerance is how far t may be from now, either way, when no WithTolerance is given.
const DefaultTolerance = 5 * time.Minute

const (
	minTolerance = time.Second
	maxTolerance = time.Hour
	secretPrefix = "whsec_"
)

// Option changes how a delivery is checked.
type Option func(*config) error

type config struct {
	tolerance time.Duration
	now       func() time.Time
}

// WithTolerance sets how far t may be from now, in either direction: 1 s to 1 h.
func WithTolerance(d time.Duration) Option {
	return func(c *config) error {
		if d < minTolerance || d > maxTolerance {
			return fmt.Errorf("tolerance must be between %v and %v, got %v", minTolerance, maxTolerance, d)
		}
		c.tolerance = d
		return nil
	}
}

func newConfig(op string, opts []Option) (*config, error) {
	cfg := &config{tolerance: DefaultTolerance, now: time.Now}
	for _, o := range opts {
		if o == nil {
			continue
		}
		if err := o(cfg); err != nil {
			return nil, &Error{Op: op, Kind: KindInvalidConfig, Rule: err.Error()}
		}
	}
	return cfg, nil
}

// Verify reports whether header is Payonify's valid signature of body, made with secret, within the
// tolerance. body must be the raw request body, exactly as received. It returns nil or a *Error.
func Verify(body []byte, header, secret string, opts ...Option) error {
	cfg, err := newConfig("Verify", opts)
	if err != nil {
		return err
	}
	return verify("Verify", cfg, body, header, secret)
}

func verify(op string, cfg *config, body []byte, header, secret string) error {
	fail := func(k Kind, rule string) *Error { return &Error{Op: op, Kind: k, Rule: rule} }
	if rule := secretRule(secret); rule != "" {
		return fail(KindInvalidConfig, rule)
	}
	t, ts, sigs, rule := parseHeader(header)
	if rule != "" {
		return fail(KindMalformedHeader, rule)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t + "."))
	mac.Write(body)
	want := mac.Sum(nil)
	matched := false
	for _, s := range sigs {
		if hmac.Equal(s, want) {
			matched = true
		}
	}
	if !matched {
		return fail(KindSignatureMismatch, "no v1 signature matches the body")
	}
	skew := cfg.now().Sub(time.Unix(0, ts))
	if skew > cfg.tolerance || skew < -cfg.tolerance {
		dir, d := "past", skew
		if skew < 0 {
			dir, d = "future", -skew
		}
		e := fail(KindOutsideTolerance, fmt.Sprintf("t is %v in the %s; tolerance is %v", d.Round(time.Millisecond), dir, cfg.tolerance))
		e.Skew, e.Tolerance = skew, cfg.tolerance
		return e
	}
	return nil
}

func secretRule(secret string) string {
	switch {
	case secret == "":
		return "secret is empty"
	case strings.IndexFunc(secret, unicode.IsSpace) >= 0:
		return "secret contains whitespace"
	case !strings.HasPrefix(secret, secretPrefix):
		return `secret must start with "whsec_"`
	case len(secret) == len(secretPrefix):
		return `secret has nothing after "whsec_"`
	}
	return ""
}

// parseHeader reads t and every v1 signature. A non-empty rule means the header is malformed;
// a rule never quotes the header.
func parseHeader(header string) (t string, ts int64, sigs [][]byte, rule string) {
	n := 0
	for _, part := range strings.Split(header, ",") {
		part = strings.Trim(part, " \t")
		if part == "" {
			continue
		}
		n++
		key, val, ok := strings.Cut(part, "=")
		if !ok {
			return "", 0, nil, fmt.Sprintf(`part %d has no "="`, n)
		}
		switch key {
		case "t":
			if t != "" {
				return "", 0, nil, "t appears more than once"
			}
			v, err := strconv.ParseInt(val, 10, 64)
			if len(val) < 1 || len(val) > 19 || strings.Trim(val, "0123456789") != "" || err != nil {
				return "", 0, nil, "t must be a Unix time in nanoseconds (1 to 19 digits)"
			}
			t, ts = val, v
		case "v1":
			sig, err := hex.DecodeString(val)
			if len(val) != 64 || err != nil {
				return "", 0, nil, "v1 must be 64 hex characters"
			}
			sigs = append(sigs, sig)
		}
	}
	switch {
	case n == 0:
		return "", 0, nil, "header is empty"
	case t == "":
		return "", 0, nil, "t is missing"
	case len(sigs) == 0:
		return "", 0, nil, "no v1 signature"
	}
	return t, ts, sigs, ""
}
