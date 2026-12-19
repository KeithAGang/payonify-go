package payonify

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func testClient(t *testing.T, opts ...Option) *Client {
	t.Helper()
	c, err := New("pk_test_pub", "sk_test_sec", opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustCall(t *testing.T, c *Client, method, path string, q url.Values, params any, opts ...RequestOption) *call {
	t.Helper()
	k, err := c.newCall("Charges.Create", method, path, q, params, opts)
	if err != nil {
		t.Fatalf("newCall: %v", err)
	}
	return k
}

func mustReq(t *testing.T, c *Client, k *call) *http.Request {
	t.Helper()
	r, err := c.httpRequest(context.Background(), k)
	if err != nil {
		t.Fatalf("httpRequest: %v", err)
	}
	return r
}

func readAll(t *testing.T, r io.Reader) string {
	t.Helper()
	if r == nil {
		t.Fatal("body is nil")
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type chargeParams struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Note     string `json:"note,omitempty"`
}

func TestRequestURL(t *testing.T) {
	tests := []struct {
		name  string
		opts  []Option
		path  string
		query url.Values
		want  string
	}{
		{"default base", nil, "/charges", nil, "https://api.payonify.com/v1/charges"},
		{"query sorted by key", nil, "/charges",
			url.Values{"status": {"succeeded"}, "currency": {"usd"}},
			"https://api.payonify.com/v1/charges?currency=usd&status=succeeded"},
		{"empty query has no question mark", nil, "/charges", url.Values{}, "https://api.payonify.com/v1/charges"},
		{"path prefix", []Option{WithBaseURL("https://proxy.example/payonify")}, "/charges", nil,
			"https://proxy.example/payonify/v1/charges"},
		{"trailing slash", []Option{WithBaseURL("https://proxy.example/payonify/")}, "/charges", nil,
			"https://proxy.example/payonify/v1/charges"},
		{"trailing slash on bare host", []Option{WithBaseURL("https://proxy.example/")}, "/charges/ch_1", nil,
			"https://proxy.example/v1/charges/ch_1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := testClient(t, tt.opts...)
			r := mustReq(t, c, mustCall(t, c, "GET", tt.path, tt.query, nil))
			if got := r.URL.String(); got != tt.want {
				t.Errorf("URL = %q, want %q", got, tt.want)
			}
			if r.Method != "GET" {
				t.Errorf("Method = %q, want GET", r.Method)
			}
		})
	}
}

func TestRequestHeaders(t *testing.T) {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("pk_test_pub:sk_test_sec"))

	t.Run("get", func(t *testing.T) {
		c := testClient(t)
		r := mustReq(t, c, mustCall(t, c, "GET", "/charges", nil, nil))
		want := http.Header{
			"Authorization": {auth},
			"Accept":        {"application/json"},
			"User-Agent":    {c.cfg.userAgent},
		}
		if len(r.Header) != len(want) {
			t.Errorf("headers = %v, want exactly %v", r.Header, want)
		}
		for k, v := range want {
			if got := r.Header.Values(k); len(got) != 1 || got[0] != v[0] {
				t.Errorf("%s = %q, want %q", k, got, v)
			}
		}
		for _, h := range []string{"Content-Type", "Idempotency-Key"} {
			if _, ok := r.Header[h]; ok {
				t.Errorf("GET has a %s header: %v", h, r.Header[h])
			}
		}
	})

	t.Run("user agent prefix", func(t *testing.T) {
		c := testClient(t, WithUserAgent("myapp/2.0"))
		r := mustReq(t, c, mustCall(t, c, "GET", "/charges", nil, nil))
		want := "myapp/2.0 payonify-go/" + Version + " "
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, want) || got != c.cfg.userAgent {
			t.Errorf("User-Agent = %q, want prefix %q and the configured value", got, want)
		}
	})

	t.Run("post with body", func(t *testing.T) {
		c := testClient(t)
		r := mustReq(t, c, mustCall(t, c, "POST", "/charges", nil, chargeParams{Amount: 100, Currency: "usd"}))
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != auth {
			t.Errorf("Authorization = %q, want %q", got, auth)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Error("POST has no Idempotency-Key")
		}
	})

	t.Run("post without body", func(t *testing.T) {
		c := testClient(t)
		r := mustReq(t, c, mustCall(t, c, "POST", "/charges/ch_1/capture", nil, nil))
		if _, ok := r.Header["Content-Type"]; ok {
			t.Errorf("bodiless POST has Content-Type %q", r.Header["Content-Type"])
		}
		if r.Header.Get("Idempotency-Key") == "" {
			t.Error("bodiless POST has no Idempotency-Key")
		}
	})
}

func TestRequestBody(t *testing.T) {
	c := testClient(t)

	t.Run("exact bytes and omitempty", func(t *testing.T) {
		k := mustCall(t, c, "POST", "/charges", nil, chargeParams{Amount: 2500, Currency: "usd"})
		if got, want := string(k.body), `{"amount":2500,"currency":"usd"}`; got != want {
			t.Errorf("body = %s, want %s", got, want)
		}
		k = mustCall(t, c, "POST", "/charges", nil, chargeParams{Amount: 1, Currency: "zwg", Note: "hi"})
		if got, want := string(k.body), `{"amount":1,"currency":"zwg","note":"hi"}`; got != want {
			t.Errorf("body = %s, want %s", got, want)
		}
	})

	t.Run("replayable", func(t *testing.T) {
		k := mustCall(t, c, "POST", "/charges", nil, chargeParams{Amount: 2500, Currency: "usd"})
		want := `{"amount":2500,"currency":"usd"}`
		r1, r2 := mustReq(t, c, k), mustReq(t, c, k)
		if r1 == r2 {
			t.Fatal("httpRequest returned the same *http.Request twice")
		}
		if got := readAll(t, r1.Body); got != want {
			t.Errorf("first body = %s", got)
		}
		if got := readAll(t, r2.Body); got != want {
			t.Errorf("second body = %s", got)
		}
		if r1.ContentLength != int64(len(want)) || r2.ContentLength != int64(len(want)) {
			t.Errorf("ContentLength = %d, %d, want %d", r1.ContentLength, r2.ContentLength, len(want))
		}
		if r1.GetBody == nil {
			t.Fatal("GetBody is nil")
		}
		b, err := r1.GetBody()
		if err != nil {
			t.Fatal(err)
		}
		if got := readAll(t, b); got != want {
			t.Errorf("GetBody = %s", got)
		}
		if string(k.body) != want {
			t.Errorf("call body changed to %s", k.body)
		}
	})

	t.Run("no params", func(t *testing.T) {
		k := mustCall(t, c, "POST", "/charges/ch_1/capture", nil, nil)
		if k.body != nil {
			t.Errorf("body = %q, want nil", k.body)
		}
		r := mustReq(t, c, k)
		if r.Body != nil && r.Body != http.NoBody {
			t.Errorf("Body = %v, want nil", r.Body)
		}
		if r.ContentLength != 0 {
			t.Errorf("ContentLength = %d, want 0", r.ContentLength)
		}
	})
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestIdempotencyKeyFormat(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for range 1000 {
		k := newIdempotencyKey()
		if !uuidV4.MatchString(k) {
			t.Fatalf("key %q is not a lowercase UUIDv4", k)
		}
		if seen[k] {
			t.Fatalf("key %q repeated", k)
		}
		seen[k] = true
	}
}

func TestIdempotencyKeyStablePerCall(t *testing.T) {
	c := testClient(t)
	k1 := mustCall(t, c, "POST", "/charges", nil, chargeParams{Amount: 1, Currency: "usd"})
	k2 := mustCall(t, c, "POST", "/charges", nil, chargeParams{Amount: 1, Currency: "usd"})
	a, b := mustReq(t, c, k1).Header.Get("Idempotency-Key"), mustReq(t, c, k1).Header.Get("Idempotency-Key")
	if a == "" || a != b {
		t.Errorf("keys from one call: %q and %q, want equal and non-empty", a, b)
	}
	if a != k1.idemKey {
		t.Errorf("header %q != call key %q", a, k1.idemKey)
	}
	if k1.idemKey == k2.idemKey {
		t.Errorf("two calls share key %q", k1.idemKey)
	}
	if g := mustCall(t, c, "GET", "/charges", nil, nil); g.idemKey != "" {
		t.Errorf("GET has key %q", g.idemKey)
	}
}

func TestWithIdempotencyKey(t *testing.T) {
	c := testClient(t)

	t.Run("used", func(t *testing.T) {
		k := mustCall(t, c, "POST", "/charges", nil, nil, WithIdempotencyKey("order-42"))
		if got := mustReq(t, c, k).Header.Get("Idempotency-Key"); got != "order-42" {
			t.Errorf("key = %q", got)
		}
	})
	t.Run("last wins", func(t *testing.T) {
		k := mustCall(t, c, "POST", "/charges", nil, nil, WithIdempotencyKey("first"), WithIdempotencyKey("second"))
		if k.idemKey != "second" {
			t.Errorf("key = %q, want second", k.idemKey)
		}
	})
	t.Run("boundary lengths are valid", func(t *testing.T) {
		for _, key := range []string{"a", strings.Repeat("a", 255), "!~"} {
			if k := mustCall(t, c, "POST", "/charges", nil, nil, WithIdempotencyKey(key)); k.idemKey != key {
				t.Errorf("key = %q, want %q", k.idemKey, key)
			}
		}
	})

	const rule = "must be 1 to 255 printable ASCII characters with no spaces"
	bad := []struct{ name, key, want string }{
		{"empty", "", `payonify: Charges.Create: Idempotency-Key ` + rule + `, got ""`},
		{"256 bytes", strings.Repeat("a", 256),
			`payonify: Charges.Create: Idempotency-Key ` + rule + `, got "` + strings.Repeat("a", 39) + `…`},
		{"space", "a b", `payonify: Charges.Create: Idempotency-Key ` + rule + `, got "a b"`},
		{"non-ASCII", "é", `payonify: Charges.Create: Idempotency-Key ` + rule + `, got "é"`},
		{"newline", "a\nb", `payonify: Charges.Create: Idempotency-Key ` + rule + `, got "a\nb"`},
		{"300 bytes", strings.Repeat("b", 300),
			`payonify: Charges.Create: Idempotency-Key ` + rule + `, got "` + strings.Repeat("b", 39) + `…`},
		{"DEL", "a\x7f", `payonify: Charges.Create: Idempotency-Key ` + rule + `, got "a\x7f"`},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			k, err := c.newCall("Charges.Create", "POST", "/charges", nil, nil, []RequestOption{WithIdempotencyKey(tt.key)})
			if k != nil {
				t.Errorf("call = %+v, want nil", k)
			}
			ve, ok := errors.AsType[*ValidationError](err)
			if !ok {
				t.Fatalf("err = %v (%T), want *ValidationError", err, err)
			}
			if got := err.Error(); got != tt.want {
				t.Errorf("message:\n got %s\nwant %s", got, tt.want)
			}
			if len(ve.Problems) != 1 || ve.Problems[0].Param != "Idempotency-Key" || ve.Op != "Charges.Create" {
				t.Errorf("error = %+v", ve)
			}
		})
	}

	t.Run("a later valid key does not hide an earlier bad one", func(t *testing.T) {
		// Last one wins, so a bad first key followed by a good one is fine.
		k, err := c.newCall("Charges.Create", "POST", "/charges", nil, nil,
			[]RequestOption{WithIdempotencyKey("a b"), WithIdempotencyKey("good")})
		if err != nil || k.idemKey != "good" {
			t.Errorf("k = %+v, err = %v", k, err)
		}
	})

	t.Run("GET", func(t *testing.T) {
		k, err := c.newCall("Charges.List", "GET", "/charges", nil, nil, []RequestOption{WithIdempotencyKey("x")})
		if k != nil {
			t.Errorf("call = %+v, want nil", k)
		}
		ve, ok := errors.AsType[*ValidationError](err)
		if !ok {
			t.Fatalf("err = %v (%T), want *ValidationError", err, err)
		}
		want := "payonify: Charges.List: Idempotency-Key only applies to POST requests"
		if got := err.Error(); got != want {
			t.Errorf("message:\n got %s\nwant %s", got, want)
		}
		if len(ve.Problems) != 1 || ve.Problems[0].Got != "" {
			t.Errorf("problems = %+v", ve.Problems)
		}
	})
}

func TestNewCallInternalErrors(t *testing.T) {
	c := testClient(t)
	tests := []struct {
		name, method string
		params       any
		want         string
	}{
		{"delete", "DELETE", nil, "payonify: Charges.Create: internal: unsupported method DELETE"},
		{"get with params", "GET", chargeParams{}, "payonify: Charges.Create: internal: GET with a body"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k, err := c.newCall("Charges.Create", tt.method, "/charges", nil, tt.params, nil)
			if k != nil {
				t.Errorf("call = %+v, want nil", k)
			}
			if err == nil || err.Error() != tt.want {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}

	t.Run("unencodable", func(t *testing.T) {
		k, err := c.newCall("Charges.Create", "POST", "/charges", nil, struct{ C chan int }{}, nil)
		if k != nil {
			t.Errorf("call = %+v, want nil", k)
		}
		want := "payonify: Charges.Create: encode request: json: unsupported type: chan int"
		if err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %q", err, want)
		}
		if errors.Unwrap(err) == nil {
			t.Error("encode error does not wrap the cause")
		}
	})
}

func TestRequestOverTheWire(t *testing.T) {
	type seen struct {
		user, pass, method, path, rawQuery, body, key string
		basicOK                                       bool
	}
	got := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u, p, ok := r.BasicAuth()
		got <- seen{u, p, r.Method, r.URL.Path, r.URL.RawQuery, string(b), r.Header.Get("Idempotency-Key"), ok}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := testClient(t, WithBaseURL(srv.URL))
	k := mustCall(t, c, "POST", "/charges", url.Values{"expand": {"customer"}},
		chargeParams{Amount: 500, Currency: "usd"}, WithIdempotencyKey("wire-key-1"))
	req := mustReq(t, c, k)
	resp, err := c.cfg.doer.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	s := <-got
	want := seen{"pk_test_pub", "sk_test_sec", "POST", "/v1/charges", "expand=customer",
		`{"amount":500,"currency":"usd"}`, "wire-key-1", true}
	if s != want {
		t.Errorf("server saw\n %+v\nwant\n %+v", s, want)
	}
}

type ctxKey struct{}

func TestContextIsAttached(t *testing.T) {
	c := testClient(t)
	ctx := context.WithValue(context.Background(), ctxKey{}, "marker")
	r, err := c.httpRequest(ctx, mustCall(t, c, "GET", "/charges", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Context().Value(ctxKey{}); got != "marker" {
		t.Errorf("context value = %v, want marker", got)
	}
}

// A typed-nil params pointer, as a resource method may pass for optional params,
// must send no body, not the JSON literal null.
func TestTypedNilParamsSendNoBody(t *testing.T) {
	c, err := New("pk_test_pub", "sk_test_sec")
	if err != nil {
		t.Fatal(err)
	}
	type cancelParams struct {
		Reason string `json:"cancellation_reason,omitempty"`
	}
	var p *cancelParams
	k, err := c.newCall("Charges.Cancel", http.MethodPost, "/charges/ch_1/cancel", nil, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if k.body != nil {
		t.Fatalf("body = %q, want nil", k.body)
	}
	req, err := c.httpRequest(context.Background(), k)
	if err != nil {
		t.Fatal(err)
	}
	if req.Body != nil || req.ContentLength != 0 || req.Header.Get("Content-Type") != "" {
		t.Fatalf("Body = %v, ContentLength = %d, Content-Type = %q; want no body", req.Body, req.ContentLength, req.Header.Get("Content-Type"))
	}
	if req.Header.Get("Idempotency-Key") == "" {
		t.Fatal("a bodiless POST still needs an Idempotency-Key")
	}
}
