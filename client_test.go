package payonify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	testPK = "pk_test_abc123"
	testSK = "sk_test_LEAKCANARY77x"
	livePK = "pk_live_abc123"
	liveSK = "sk_live_LEAKCANARY77x"
)

var defaultUA = "payonify-go/" + Version + " " + runtime.Version()

func mustNew(t *testing.T, opts ...Option) *Client {
	t.Helper()
	c, err := New(testPK, testSK, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c == nil || c.cfg == nil {
		t.Fatal("New returned a nil client or config")
	}
	return c
}

func asConfigErr(t *testing.T, err error) *ConfigError {
	t.Helper()
	ce, ok := errors.AsType[*ConfigError](err)
	if !ok {
		t.Fatalf("want *ConfigError, got %T (%v)", err, err)
	}
	return ce
}

func TestNewDefaults(t *testing.T) {
	for _, tc := range []struct {
		pk, sk string
		mode   Mode
	}{{testPK, testSK, ModeTest}, {livePK, liveSK, ModeLive}} {
		c, err := New(tc.pk, tc.sk)
		if err != nil {
			t.Fatalf("New(%s): %v", tc.pk, err)
		}
		if c.Mode() != tc.mode || c.cfg.mode != tc.mode {
			t.Errorf("mode = %q/%q, want %q", c.Mode(), c.cfg.mode, tc.mode)
		}
		cfg := c.cfg
		if cfg.pk != tc.pk || string(cfg.sk) != tc.sk {
			t.Errorf("keys not stored")
		}
		if cfg.baseURL != "https://api.payonify.com" {
			t.Errorf("baseURL = %q", cfg.baseURL)
		}
		hc, ok := cfg.doer.(*http.Client)
		if !ok || hc == nil {
			t.Fatalf("doer = %T, want non-nil *http.Client", cfg.doer)
		}
		if hc == http.DefaultClient {
			t.Error("doer is http.DefaultClient")
		}
		if hc.Timeout != 0 {
			t.Errorf("doer Timeout = %v, want 0", hc.Timeout)
		}
		if hc.CheckRedirect == nil || hc.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
			t.Error("default doer follows redirects")
		}
		if cfg.maxRetries != 2 {
			t.Errorf("maxRetries = %d", cfg.maxRetries)
		}
		if cfg.attemptTimeout != 30*time.Second {
			t.Errorf("attemptTimeout = %v", cfg.attemptTimeout)
		}
		if cfg.userAgent != defaultUA {
			t.Errorf("userAgent = %q, want %q", cfg.userAgent, defaultUA)
		}
	}
	if Version != "0.1.0-dev" || ModeTest != "test" || ModeLive != "live" {
		t.Error("constants changed")
	}
	a, _ := New(testPK, testSK)
	b, _ := New(testPK, testSK)
	if a.cfg.doer == b.cfg.doer {
		t.Error("two clients share one default doer")
	}
}

func TestNewKeyErrors(t *testing.T) {
	const p = "payonify: New: "
	for _, tc := range []struct {
		name, pk, sk string
		want         string
		field, rule  string
		got          string
	}{
		{"empty pk", "", testSK, p + "publishable key is required", "publishable key", "is required", ""},
		{"empty sk", testPK, "", p + "secret key is required", "secret key", "is required", ""},
		{"empty pk and bad sk reports pk", "", "garbage", p + "publishable key is required", "publishable key", "is required", ""},
		{"empty pk and empty sk reports pk", "", "", p + "publishable key is required", "publishable key", "is required", ""},
		{"pk trailing newline", testPK + "\n", testSK,
			p + `publishable key must not contain spaces or line breaks (check how it was pasted or loaded), got "pk_test_…"`,
			"publishable key", "must not contain spaces or line breaks (check how it was pasted or loaded)", "pk_test_…"},
		{"sk trailing newline", testPK, testSK + "\n",
			p + `secret key must not contain spaces or line breaks (check how it was pasted or loaded), got "sk_test_…"`,
			"secret key", "must not contain spaces or line breaks (check how it was pasted or loaded)", "sk_test_…"},
		{"sk space", testPK, "sk_test_ab cd",
			p + `secret key must not contain spaces or line breaks (check how it was pasted or loaded), got "sk_test_…"`,
			"secret key", "must not contain spaces or line breaks (check how it was pasted or loaded)", "sk_test_…"},
		{"pk tab", "pk_test_ab\tcd", testSK,
			p + `publishable key must not contain spaces or line breaks (check how it was pasted or loaded), got "pk_test_…"`,
			"publishable key", "must not contain spaces or line breaks (check how it was pasted or loaded)", "pk_test_…"},
		{"pk CR", "pk_test_ab\rcd", testSK,
			p + `publishable key must not contain spaces or line breaks (check how it was pasted or loaded), got "pk_test_…"`,
			"publishable key", "must not contain spaces or line breaks (check how it was pasted or loaded)", "pk_test_…"},
		{"space in pk beats swapped", "sk_test_a b", "pk_test_x",
			p + `publishable key must not contain spaces or line breaks (check how it was pasted or loaded), got "sk_test_…"`,
			"publishable key", "must not contain spaces or line breaks (check how it was pasted or loaded)", "sk_test_…"},
		{"swapped", testSK, testPK,
			p + "keys are swapped: New takes the publishable key first, then the secret key",
			"keys", "are swapped: New takes the publishable key first, then the secret key", ""},
		{"swapped live", liveSK, livePK,
			p + "keys are swapped: New takes the publishable key first, then the secret key",
			"keys", "are swapped: New takes the publishable key first, then the secret key", ""},
		{"pk wrong prefix", "xx_test_abc", testSK,
			p + `publishable key must start with pk_test_ or pk_live_, followed by the key, got "…"`,
			"publishable key", "must start with pk_test_ or pk_live_, followed by the key", "…"},
		{"pk prefix only", "pk_test_", testSK,
			p + `publishable key must start with pk_test_ or pk_live_, followed by the key, got "pk_test_…"`,
			"publishable key", "must start with pk_test_ or pk_live_, followed by the key", "pk_test_…"},
		{"pk bare pk_", "pk_abc", testSK,
			p + `publishable key must start with pk_test_ or pk_live_, followed by the key, got "pk_…"`,
			"publishable key", "must start with pk_test_ or pk_live_, followed by the key", "pk_…"},
		{"sk wrong prefix", testPK, "zz_test_abc",
			p + `secret key must start with sk_test_ or sk_live_, followed by the key, got "…"`,
			"secret key", "must start with sk_test_ or sk_live_, followed by the key", "…"},
		{"sk prefix only", testPK, "sk_test_",
			p + `secret key must start with sk_test_ or sk_live_, followed by the key, got "sk_test_…"`,
			"secret key", "must start with sk_test_ or sk_live_, followed by the key", "sk_test_…"},
		{"sk live prefix only", livePK, "sk_live_",
			p + `secret key must start with sk_test_ or sk_live_, followed by the key, got "sk_live_…"`,
			"secret key", "must start with sk_test_ or sk_live_, followed by the key", "sk_live_…"},
		{"bad pk and bad sk reports pk", "bad", "worse",
			p + `publishable key must start with pk_test_ or pk_live_, followed by the key, got "…"`,
			"publishable key", "must start with pk_test_ or pk_live_, followed by the key", "…"},
		{"pk is sk-ish only", "sk_test_abc", "sk_test_abc",
			p + `publishable key must start with pk_test_ or pk_live_, followed by the key, got "sk_test_…"`,
			"publishable key", "must start with pk_test_ or pk_live_, followed by the key", "sk_test_…"},
		{"test pk with live sk", testPK, liveSK,
			p + `keys must both be test keys or both be live keys, got "pk_test_… with sk_live_…"`,
			"keys", "must both be test keys or both be live keys", "pk_test_… with sk_live_…"},
		{"live pk with test sk", livePK, testSK,
			p + `keys must both be test keys or both be live keys, got "pk_live_… with sk_test_…"`,
			"keys", "must both be test keys or both be live keys", "pk_live_… with sk_test_…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(tc.pk, tc.sk)
			if err == nil {
				t.Fatal("want an error, got nil")
			}
			if c != nil {
				t.Error("want a nil client on error")
			}
			if err.Error() != tc.want {
				t.Errorf("Error()\n got: %s\nwant: %s", err.Error(), tc.want)
			}
			ce := asConfigErr(t, err)
			if ce.Field != tc.field || ce.Rule != tc.rule || ce.Got != tc.got {
				t.Errorf("fields = %q/%q/%q, want %q/%q/%q", ce.Field, ce.Rule, ce.Got, tc.field, tc.rule, tc.got)
			}
		})
	}
}

func TestOptions(t *testing.T) {
	const p = "payonify: New: "
	const baseRule = "must be an https URL with no query, fragment or user info (plain http only for localhost, or for a mock server when using test keys)"
	baseErr := func(raw string) string { return fmt.Sprintf("%sbase URL %s, got %q", p, baseRule, raw) }

	t.Run("base URL", func(t *testing.T) {
		for _, tc := range []struct{ raw, want string }{
			{"http://127.0.0.1:8080", "http://127.0.0.1:8080"},
			{"http://localhost", "http://localhost"},
			{"http://[::1]:9", "http://[::1]:9"},
			{"https://a.com/", "https://a.com"},
			{"https://a.com", "https://a.com"},
			{"https://a.com:8443/v1/", "https://a.com:8443/v1"},
		} {
			c := mustNew(t, WithBaseURL(tc.raw))
			if c.cfg.baseURL != tc.want {
				t.Errorf("WithBaseURL(%q) = %q, want %q", tc.raw, c.cfg.baseURL, tc.want)
			}
		}
		for _, raw := range []string{
			"ftp://x", "https://a.com?x=1", "https://a.com#f",
			"https://u:p@a.com", "https://", "::bad", "https://a.com?", "https://a.com#",
			"https://user@a.com",
		} {
			c, err := New(testPK, testSK, WithBaseURL(raw))
			if err == nil || c != nil {
				t.Errorf("WithBaseURL(%q): want an error and a nil client, got %v, %v", raw, c, err)
				continue
			}
			if err.Error() != baseErr(raw) {
				t.Errorf("WithBaseURL(%q)\n got: %s\nwant: %s", raw, err.Error(), baseErr(raw))
			}
			ce := asConfigErr(t, err)
			if ce.Field != "base URL" || ce.Rule != baseRule || ce.Got != raw {
				t.Errorf("WithBaseURL(%q) fields = %+v", raw, *ce)
			}
		}
	})

	mocks := []string{
		"http://mock:8080", "http://mock.ci.svc.cluster.local", "http://10.0.0.5:8080", "http://notpayonify.com",
	}
	payonifys := []string{
		"http://api.payonify.com", "http://API.Payonify.com", "http://api.payonify.com.", "http://payonify.com",
	}
	refused := func(t *testing.T, pk, sk, raw string) {
		t.Helper()
		c, err := New(pk, sk, WithBaseURL(raw))
		if err == nil || c != nil {
			t.Errorf("WithBaseURL(%q): want an error and a nil client, got %v, %v", raw, c, err)
			return
		}
		if err.Error() != baseErr(raw) {
			t.Errorf("WithBaseURL(%q)\n got: %s\nwant: %s", raw, err.Error(), baseErr(raw))
		}
	}

	t.Run("plain http with test keys", func(t *testing.T) {
		for _, raw := range mocks {
			if c := mustNew(t, WithBaseURL(raw)); c.cfg.baseURL != raw {
				t.Errorf("WithBaseURL(%q) = %q", raw, c.cfg.baseURL)
			}
		}
		for _, raw := range payonifys {
			refused(t, testPK, testSK, raw)
		}
	})

	t.Run("plain http with live keys", func(t *testing.T) {
		for _, raw := range append(append([]string{
			"http://example.com", "http://localhost.evil.com", "http://127.0.0.1.evil.com",
		}, mocks...), payonifys...) {
			refused(t, livePK, liveSK, raw)
		}
		for _, raw := range []string{"http://localhost", "http://127.0.0.1:8080", "http://[::1]:9", "https://a.com"} {
			if _, err := New(livePK, liveSK, WithBaseURL(raw)); err != nil {
				t.Errorf("WithBaseURL(%q): %v", raw, err)
			}
		}
	})

	t.Run("empty base URL", func(t *testing.T) {
		_, err := New(testPK, testSK, WithBaseURL(""))
		want := p + "base URL " + baseRule
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %q", err, want)
		}
	})

	t.Run("HTTP client", func(t *testing.T) {
		d := &http.Client{Timeout: time.Hour}
		hc, ok := mustNew(t, WithHTTPClient(d)).cfg.doer.(*http.Client)
		if !ok || hc == d || hc.Timeout != time.Hour {
			t.Errorf("want a copy of the *http.Client, got %v", hc)
		}
		custom := &nilDoer{}
		if c := mustNew(t, WithHTTPClient(custom)); c.cfg.doer != Doer(custom) {
			t.Error("custom doer not stored as it is")
		}
		var typedNil *http.Client
		for name, d := range map[string]Doer{"nil": nil, "typed nil": typedNil} {
			_, err := New(testPK, testSK, WithHTTPClient(d))
			want := p + "HTTP client must not be nil"
			if err == nil || err.Error() != want {
				t.Errorf("%s: got %v, want %q", name, err, want)
				continue
			}
			ce := asConfigErr(t, err)
			if ce.Field != "HTTP client" || ce.Rule != "must not be nil" || ce.Got != "" {
				t.Errorf("%s: fields %+v", name, *ce)
			}
		}
	})

	t.Run("max retries", func(t *testing.T) {
		for _, n := range []int{0, 1, 10} {
			if c := mustNew(t, WithMaxRetries(n)); c.cfg.maxRetries != n {
				t.Errorf("WithMaxRetries(%d) stored %d", n, c.cfg.maxRetries)
			}
		}
		for _, n := range []int{-1, 11} {
			_, err := New(testPK, testSK, WithMaxRetries(n))
			want := fmt.Sprintf("%smax retries must be between 0 and 10, got %q", p, fmt.Sprint(n))
			if err == nil || err.Error() != want {
				t.Errorf("WithMaxRetries(%d): got %v, want %q", n, err, want)
				continue
			}
			ce := asConfigErr(t, err)
			if ce.Field != "max retries" || ce.Rule != "must be between 0 and 10" || ce.Got != fmt.Sprint(n) {
				t.Errorf("fields %+v", *ce)
			}
		}
	})

	t.Run("attempt timeout", func(t *testing.T) {
		for _, d := range []time.Duration{time.Second, 5 * time.Second, 10 * time.Minute} {
			if c := mustNew(t, WithAttemptTimeout(d)); c.cfg.attemptTimeout != d {
				t.Errorf("WithAttemptTimeout(%v) stored %v", d, c.cfg.attemptTimeout)
			}
		}
		for _, tc := range []struct {
			d   time.Duration
			got string
		}{
			{999 * time.Millisecond, "999ms"}, {10*time.Minute + time.Second, "10m1s"},
			{0, "0s"}, {-time.Second, "-1s"},
		} {
			_, err := New(testPK, testSK, WithAttemptTimeout(tc.d))
			want := fmt.Sprintf("%sattempt timeout must be between 1s and 10m0s, got %q", p, tc.got)
			if err == nil || err.Error() != want {
				t.Errorf("WithAttemptTimeout(%v): got %v, want %q", tc.d, err, want)
				continue
			}
			ce := asConfigErr(t, err)
			if ce.Field != "attempt timeout" || ce.Rule != "must be between 1s and 10m0s" || ce.Got != tc.got {
				t.Errorf("fields %+v", *ce)
			}
		}
	})

	t.Run("user agent", func(t *testing.T) {
		c := mustNew(t, WithUserAgent("app/1.0"))
		if want := "app/1.0 " + defaultUA; c.cfg.userAgent != want {
			t.Errorf("userAgent = %q, want %q", c.cfg.userAgent, want)
		}
		if !strings.HasPrefix(c.cfg.userAgent, "app/1.0 payonify-go/0.1.0-dev go") {
			t.Errorf("userAgent = %q", c.cfg.userAgent)
		}
		for _, s := range []string{"", "a\nb", "a\rb", "a\x00b", "a\tb", "a\x7fb"} {
			_, err := New(testPK, testSK, WithUserAgent(s))
			want := fmt.Sprintf("%suser agent must be non-empty with no control characters, got %q", p, fmt.Sprintf("%q", s))
			if err == nil || err.Error() != want {
				t.Errorf("WithUserAgent(%q): got %v, want %q", s, err, want)
				continue
			}
			ce := asConfigErr(t, err)
			if ce.Field != "user agent" || ce.Rule != "must be non-empty with no control characters" || ce.Got != fmt.Sprintf("%q", s) {
				t.Errorf("fields %+v", *ce)
			}
		}
	})
}

func TestOptionOverride(t *testing.T) {
	c := mustNew(t, WithBaseURL("https://one.example"), WithBaseURL("https://two.example/"))
	if c.cfg.baseURL != "https://two.example" {
		t.Errorf("baseURL = %q, want the last one", c.cfg.baseURL)
	}
	c = mustNew(t, WithMaxRetries(5), WithMaxRetries(3))
	if c.cfg.maxRetries != 3 {
		t.Errorf("maxRetries = %d", c.cfg.maxRetries)
	}
	got, err := New(testPK, testSK, WithBaseURL("https://ok.example"), WithMaxRetries(99))
	if got != nil || err == nil || err.Error() != `payonify: New: max retries must be between 0 and 10, got "99"` {
		t.Errorf("failing option after a good one: %v, %v", got, err)
	}
	// the first failing option is the one returned
	_, err = New(testPK, testSK, WithMaxRetries(99), WithBaseURL("ftp://x"))
	if err == nil || asConfigErr(t, err).Field != "max retries" {
		t.Errorf("want the first failing option, got %v", err)
	}
	// a failing option does not fix itself by a later good one
	_, err = New(testPK, testSK, WithMaxRetries(99), WithMaxRetries(1))
	if err == nil {
		t.Error("a later good option must not hide an earlier failure")
	}
	// key errors come before option errors
	_, err = New("", testSK, WithMaxRetries(99))
	if err == nil || asConfigErr(t, err).Field != "publishable key" {
		t.Errorf("want the key error first, got %v", err)
	}
}

func jsonOut(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(b)
}

func slogOut(v any) (text, js string) {
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, nil)).Info("m", slog.Any("client", v))
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", slog.Any("client", v))
	return tb.String(), jb.String()
}

func TestClientNeverPrintsSecret(t *testing.T) {
	const canary = "LEAKCANARY77x"
	const want = "payonify.Client{mode: test, base: https://api.payonify.com}"
	c := mustNew(t)
	if c.cfg.sk != secret(testSK) {
		t.Fatal("secret not stored")
	}
	check := func(name, out string) {
		t.Helper()
		if strings.Contains(out, canary) {
			t.Errorf("%s leaks the secret: %s", name, out)
		}
		if strings.Contains(out, "sk_test_") {
			t.Errorf("%s shows a key prefix: %s", name, out)
		}
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		for name, v := range map[string]any{"*Client": c, "Client": *c} {
			out := fmt.Sprintf(verb, v)
			check(name+" "+verb, out)
			if verb == "%v" && out != want {
				t.Errorf("%s %%v = %q, want %q", name, out, want)
			}
		}
		check("struct{C Client} "+verb, fmt.Sprintf(verb, struct{ C Client }{*c}))
		check("struct{C *Client} "+verb, fmt.Sprintf(verb, struct{ C *Client }{c}))
		check("[]any "+verb, fmt.Sprintf(verb, []any{c, *c}))
		check("map "+verb, fmt.Sprintf(verb, map[string]*Client{"k": c}))
	}
	if got := fmt.Sprintf("%+v", struct{ C Client }{*c}); got != "{C:"+want+"}" {
		t.Errorf("nested %%+v = %q", got)
	}
	if got := fmt.Sprintf("%v", c); got != want {
		t.Errorf("%%v = %q", got)
	}
	// the config and its fields are safe on their own, too
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		check("config "+verb, fmt.Sprintf(verb, c.cfg))
		check("*config "+verb, fmt.Sprintf(verb, *c.cfg))
	}

	tx, js := slogOut(c)
	check("slog text *Client", tx)
	check("slog json *Client", js)
	tx, js = slogOut(*c)
	check("slog text Client", tx)
	check("slog json Client", js)
	if !strings.Contains(tx, "client.mode=test") || !strings.Contains(tx, "client.base_url=https://api.payonify.com") {
		t.Errorf("slog text = %s", tx)
	}
	if !strings.Contains(js, `"client":{"mode":"test","base_url":"https://api.payonify.com"}`) {
		t.Errorf("slog json = %s", js)
	}

	const wantJSON = `{"mode":"test","base_url":"https://api.payonify.com"}`
	if got := jsonOut(t, c); got != wantJSON {
		t.Errorf("json.Marshal(c) = %s", got)
	}
	if got := jsonOut(t, *c); got != wantJSON {
		t.Errorf("json.Marshal(*c) = %s", got)
	}
	if got := jsonOut(t, struct{ C *Client }{c}); got != `{"C":`+wantJSON+`}` {
		t.Errorf("nested json = %s", got)
	}
	if got := jsonOut(t, c.cfg); strings.Contains(got, canary) {
		t.Errorf("json of config leaks: %s", got)
	}

	live, err := New(livePK, liveSK, WithBaseURL("http://127.0.0.1:9/"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(live); got != "payonify.Client{mode: live, base: http://127.0.0.1:9}" {
		t.Errorf("live = %q", got)
	}
	if got := jsonOut(t, live); got != `{"mode":"live","base_url":"http://127.0.0.1:9"}` {
		t.Errorf("live json = %s", got)
	}

	// a zero Client must not panic
	var zero Client
	_ = fmt.Sprintf("%v %+v %#v", zero, &zero, zero)
	_, _ = json.Marshal(zero)
	var nilc *Client
	_ = fmt.Sprintf("%v", nilc)
}

func TestSecretType(t *testing.T) {
	s := secret("x-LEAKCANARY77x")
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		for name, v := range map[string]any{"value": s, "pointer": &s} {
			if got := fmt.Sprintf(verb, v); got != "[redacted]" {
				t.Errorf("%s %s = %q, want [redacted]", name, verb, got)
			}
		}
	}
	if got := fmt.Sprintf("%+v", struct{ S secret }{s}); got != "{S:[redacted]}" {
		t.Errorf("nested = %q", got)
	}
	if got := fmt.Sprintf("%#v", struct{ S secret }{s}); got != "struct { S payonify.secret }{S:[redacted]}" {
		t.Errorf("nested %%#v = %q", got)
	}
	tx, js := slogOut(s)
	if !strings.Contains(tx, "client=[redacted]") || strings.Contains(tx, "LEAKCANARY") {
		t.Errorf("slog text = %s", tx)
	}
	if !strings.Contains(js, `"client":"[redacted]"`) || strings.Contains(js, "LEAKCANARY") {
		t.Errorf("slog json = %s", js)
	}
	if got := jsonOut(t, s); got != `"[redacted]"` {
		t.Errorf("json = %s", got)
	}
	if got := jsonOut(t, struct{ S secret }{s}); got != `{"S":"[redacted]"}` {
		t.Errorf("nested json = %s", got)
	}
	if got := jsonOut(t, map[string]secret{"k": s}); got != `{"k":"[redacted]"}` {
		t.Errorf("map json = %s", got)
	}
	if string(s) != "x-LEAKCANARY77x" {
		t.Error("raw value must stay readable by conversion")
	}
}

func TestNewErrorsNeverLeakKeys(t *testing.T) {
	const canary = "LEAKCANARY77x"
	type tc struct{ name, pk, sk string }
	cases := []tc{
		{"empty pk", "", "sk_test_" + canary},
		{"empty sk", "pk_test_" + canary, ""},
		{"pk newline", "pk_test_" + canary + "\n", "sk_test_" + canary},
		{"sk newline", "pk_test_" + canary, "sk_test_" + canary + "\n"},
		{"sk space", "pk_test_" + canary, "sk_test_ " + canary},
		{"swapped", "sk_test_" + canary, "pk_test_" + canary},
		{"pk bad prefix", "xx_" + canary, "sk_test_" + canary},
		{"pk bare pk_", "pk_" + canary, "sk_test_" + canary},
		{"sk bad prefix", "pk_test_" + canary, "zz_" + canary},
		{"sk bare sk_", "pk_test_" + canary, "sk_" + canary},
		{"sk prefix only", "pk_test_" + canary, "sk_test_"},
		{"pk is sk", "sk_live_" + canary, "sk_test_" + canary},
		{"mixed test live", "pk_test_" + canary, "sk_live_" + canary},
		{"mixed live test", "pk_live_" + canary, "sk_test_" + canary},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := New(c.pk, c.sk)
			if err == nil {
				t.Fatal("want an error")
			}
			asConfigErr(t, err)
			outs := []string{
				err.Error(),
				fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err),
				fmt.Sprintf("%s", err), fmt.Sprintf("%q", err),
			}
			tx, js := slogOut(err)
			outs = append(outs, tx, js, jsonOut(t, asConfigErr(t, err)))
			for i, o := range outs {
				if strings.Contains(o, canary) {
					t.Errorf("output %d leaks the key body: %s", i, o)
				}
			}
		})
	}
}

func TestNewSkipsNilOptions(t *testing.T) {
	c := mustNew(t, nil, WithMaxRetries(7), nil, WithAttemptTimeout(5*time.Second), nil)
	if c.cfg.maxRetries != 7 || c.cfg.attemptTimeout != 5*time.Second {
		t.Errorf("maxRetries=%d attemptTimeout=%v", c.cfg.maxRetries, c.cfg.attemptTimeout)
	}
}

func TestCallSkipsNilRequestOptions(t *testing.T) {
	ctx := context.Background()
	f := serve(t, 200, `{"id":"ch_1"}`)
	c := svcClient(t, f)
	if _, err := c.Charges.Get(ctx, "ch_1", nil); err != nil {
		t.Fatal(err)
	}
	k := mustCall(t, c, "POST", "/charges", nil, nil, nil, WithIdempotencyKey("key-1"), nil)
	if k.idemKey != "key-1" {
		t.Errorf("idemKey = %q", k.idemKey)
	}
}
