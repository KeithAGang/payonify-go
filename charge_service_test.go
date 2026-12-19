package payonify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type seen struct {
	method, path, escaped, query, key, ctype string
	body                                     string
}

type fakeAPI struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []seen
}

// newAPI starts a server that answers each request with handle (which gets the request number, from 1).
func newAPI(t *testing.T, handle func(n int, w http.ResponseWriter)) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, seen{r.Method, r.URL.Path, r.URL.EscapedPath(), r.URL.RawQuery,
			r.Header.Get("Idempotency-Key"), r.Header.Get("Content-Type"), string(b)})
		n := len(f.reqs)
		f.mu.Unlock()
		handle(n, w)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *fakeAPI) only(t *testing.T) seen {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 1 {
		t.Fatalf("server saw %d requests, want 1", len(f.reqs))
	}
	return f.reqs[0]
}

func serve(t *testing.T, status int, body string) *fakeAPI {
	return newAPI(t, func(_ int, w http.ResponseWriter) {
		w.Header().Set("X-Request-Id", "req_svc")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

func svcClient(t *testing.T, f *fakeAPI, opts ...Option) *Client {
	t.Helper()
	return testClient(t, append([]Option{WithBaseURL(f.srv.URL), WithMaxRetries(0)}, opts...)...)
}

func fixtureCharge(t *testing.T, name string) (string, Charge) {
	t.Helper()
	raw := readFixture(t, name)
	var ch Charge
	if err := decodeJSON(raw, &ch); err != nil {
		t.Fatal(err)
	}
	return string(raw), ch
}

func jsonEq(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("body %q is not JSON: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func checkPost(t *testing.T, s seen, path string) {
	t.Helper()
	if s.method != http.MethodPost || s.path != "/v1"+path {
		t.Errorf("request = %s %s, want POST /v1%s", s.method, s.path, path)
	}
	if !uuidV4.MatchString(s.key) {
		t.Errorf("Idempotency-Key = %q, want a UUIDv4", s.key)
	}
	if s.ctype != "application/json" {
		t.Errorf("Content-Type = %q", s.ctype)
	}
}

func checkGet(t *testing.T, s seen, path, query string) {
	t.Helper()
	if s.method != http.MethodGet || s.path != "/v1"+path || s.query != query {
		t.Errorf("request = %s %s?%s, want GET /v1%s?%s", s.method, s.path, s.query, path, query)
	}
	if s.key != "" {
		t.Errorf("a GET sent Idempotency-Key %q", s.key)
	}
}

func checkResult(t *testing.T, got, want *Charge) {
	t.Helper()
	if got == nil {
		t.Fatal("result is nil")
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != 200 {
		t.Errorf("LastResponse = %+v", got.LastResponse)
	}
	g := *got
	g.LastResponse = nil
	if !reflect.DeepEqual(g, *want) {
		t.Errorf("result = %+v\nwant   %+v", g, *want)
	}
}

func TestChargesCreate(t *testing.T) {
	raw, want := fixtureCharge(t, "full_mobile_money.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Charges.Create(context.Background(), &ChargeCreateParams{
		Amount: 6896, Currency: CurrencyUSD, Source: SourceWeb, PaymentMethod: EcoCash("+263 77 211 1111"),
		Confirm: true, Metadata: Metadata{"order_id": "5"},
		Shipping: &Shipping{Name: "Lelah", Address: Address{Line1: "1 Main", City: "Harare", Country: "ZW"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/charges")
	jsonEq(t, s.body, `{"amount":6896,"currency":"usd","source":"web","confirm":true,
		"payment_method":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}},
		"metadata":{"order_id":"5"},
		"shipping":{"name":"Lelah","address":{"line1":"1 Main","city":"Harare","country":"ZW"}}}`)
	checkResult(t, got, &want)
}

func TestChargesCreateSimple(t *testing.T) {
	raw, _ := fixtureCharge(t, "card.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 100, Currency: CurrencyZWG, Source: SourcePOS}); err != nil {
		t.Fatal(err)
	}
	jsonEq(t, f.only(t).body, `{"amount":100,"currency":"zwg","source":"pos"}`)
}

func TestChargesConfirm(t *testing.T) {
	raw, want := fixtureCharge(t, "omari_otp.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Charges.Confirm(context.Background(), "ch_abc", &ChargeConfirmParams{PaymentMethod: OmariOTP("123456", "OTP123456")})
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/charges/ch_abc/confirm")
	if s.body != `{"payment_method":{"mobile_money":{"omari":{"otp":"123456","otp_reference":"OTP123456"}}}}` {
		t.Errorf("body = %s", s.body)
	}
	checkResult(t, got, &want)
}

func TestChargesCancel(t *testing.T) {
	raw, want := fixtureCharge(t, "unknown.json")
	for _, tc := range []struct {
		name string
		p    *ChargeCancelParams
		body string
	}{
		{"nil", nil, `{}`},
		{"empty", &ChargeCancelParams{}, `{}`},
		{"reason", &ChargeCancelParams{CancellationReason: "abandoned"}, `{"cancellation_reason":"abandoned"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, 200, raw)
			c := svcClient(t, f)
			got, err := c.Charges.Cancel(context.Background(), "ch_abc", tc.p)
			if err != nil {
				t.Fatal(err)
			}
			s := f.only(t)
			checkPost(t, s, "/charges/ch_abc/cancel")
			if s.body != tc.body {
				t.Errorf("body = %q, want %q", s.body, tc.body)
			}
			checkResult(t, got, &want)
		})
	}
}

func TestChargesGet(t *testing.T) {
	raw, want := fixtureCharge(t, "nulls.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Charges.Get(context.Background(), "ch_abc")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/charges/ch_abc", "")
	if s.body != "" {
		t.Errorf("GET body = %q", s.body)
	}
	checkResult(t, got, &want)
}

func TestChargesGetEscapesID(t *testing.T) {
	raw, _ := fixtureCharge(t, "card.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Charges.Get(context.Background(), "ch_a/b"); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.escaped != "/v1/charges/ch_a%2Fb" {
		t.Errorf("escaped path = %q", s.escaped)
	}
}

func listBody(t *testing.T) (string, []Charge) {
	a, ca := fixtureCharge(t, "card.json")
	b, cb := fixtureCharge(t, "full_mobile_money.json")
	body := `{"object":"list","data":[` + a + `,` + b + `],"paging":{"has_previous_page":false,"has_next_page":true,` +
		`"start_cursor":"s1","end_cursor":"e1","page_size":2}}`
	return body, []Charge{ca, cb}
}

func checkList(t *testing.T, got *List[Charge], want []Charge) {
	t.Helper()
	if got == nil {
		t.Fatal("result is nil")
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != 200 {
		t.Errorf("LastResponse = %+v", got.LastResponse)
	}
	if got.Object != "list" || got.Paging != (Paging{HasNextPage: true, StartCursor: "s1", EndCursor: "e1", PageSize: 2}) {
		t.Errorf("object/paging = %q %+v", got.Object, got.Paging)
	}
	if !reflect.DeepEqual(got.Data, want) {
		t.Errorf("data = %+v\nwant %+v", got.Data, want)
	}
}

func TestChargesListNilParams(t *testing.T) {
	body, want := listBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Charges.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/charges", "")
	checkList(t, got, want)
}

func TestChargesListFilters(t *testing.T) {
	body, want := listBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	p := &ChargeListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: ChargeStatusSucceeded, Currency: CurrencyUSD,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	}
	got, err := c.Charges.List(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/charges", "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=succeeded")
	checkList(t, got, want)
}

func TestChargesRefuseBeforeSending(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		call func(c *Client) (any, error)
		op   string
		want []Problem
	}{
		{"create nil", func(c *Client) (any, error) { return c.Charges.Create(ctx, nil) }, "Charges.Create",
			[]Problem{{Param: "params", Rule: "is required"}}},
		{"create amount 0", func(c *Client) (any, error) {
			return c.Charges.Create(ctx, &ChargeCreateParams{Currency: CurrencyUSD, Source: SourceWeb})
		}, "Charges.Create", (&ChargeCreateParams{Currency: CurrencyUSD, Source: SourceWeb}).validate()},
		{"confirm nil", func(c *Client) (any, error) { return c.Charges.Confirm(ctx, "ch_1", nil) }, "Charges.Confirm",
			[]Problem{{Param: "payment_method", Rule: "is required"}}},
		{"confirm empty id and nil", func(c *Client) (any, error) { return c.Charges.Confirm(ctx, "", nil) }, "Charges.Confirm",
			[]Problem{{Param: "id", Rule: "is required"}, {Param: "payment_method", Rule: "is required"}}},
		{"cancel re_", func(c *Client) (any, error) { return c.Charges.Cancel(ctx, "re_123", nil) }, "Charges.Cancel",
			[]Problem{{Param: "id", Rule: "must start with ch_", Got: `"re_123"`}}},
		{"get balance", func(c *Client) (any, error) { return c.Charges.Get(ctx, "balance") }, "Charges.Get",
			[]Problem{{Param: "id", Rule: "must start with ch_", Got: `"balance"`}}},
		{"get ch_", func(c *Client) (any, error) { return c.Charges.Get(ctx, "ch_") }, "Charges.Get",
			[]Problem{{Param: "id", Rule: "must have characters after ch_", Got: `"ch_"`}}},
		{"list processing", func(c *Client) (any, error) {
			return c.Charges.List(ctx, &ChargeListParams{Status: ChargeStatusProcessing})
		}, "Charges.List", (&ChargeListParams{Status: ChargeStatusProcessing}).validate()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, 200, `{}`)
			c := svcClient(t, f)
			res, err := tc.call(c)
			if len(tc.want) == 0 {
				t.Fatal("test has no expected problems")
			}
			want := &ValidationError{Op: tc.op, Problems: tc.want}
			var ve *ValidationError
			if !errors.As(err, &ve) || !reflect.DeepEqual(ve, want) {
				t.Errorf("err = %#v, want %#v", err, want)
			}
			if rv := reflect.ValueOf(res); !rv.IsNil() {
				t.Errorf("result = %v, want nil", res)
			}
			if n := f.count(); n != 0 {
				t.Errorf("server saw %d requests", n)
			}
		})
	}
	t.Run("create amount 0 names amount", func(t *testing.T) {
		p := (&ChargeCreateParams{Currency: CurrencyUSD, Source: SourceWeb}).validate()
		if len(p) != 1 || p[0].Param != "amount" {
			t.Errorf("problems = %+v", p)
		}
	})
}

func TestChargesBadIdempotencyKeyOnGet(t *testing.T) {
	f := serve(t, 200, `{}`)
	c := svcClient(t, f)
	got, err := c.Charges.Get(context.Background(), "ch_1", WithIdempotencyKey("k"))
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Op != "Charges.Get" || got != nil || f.count() != 0 {
		t.Errorf("err = %v, got = %v, requests = %d", err, got, f.count())
	}
}

func TestChargesErrorsPassThrough(t *testing.T) {
	t.Run("422", func(t *testing.T) {
		f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"parameter_invalid","message":"must be greater than 0","param":"amount","doc_url":"https://docs.payonify.com/errors#parameter_invalid"}}`)
		c := svcClient(t, f)
		got, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 1, Currency: CurrencyUSD, Source: SourceWeb})
		e, ok := err.(*Error)
		if !ok {
			t.Fatalf("err = %T %v, want *Error unwrapped", err, err)
		}
		if e.Op != "Charges.Create" || e.Code != "parameter_invalid" || e.Param != "amount" || e.HTTPStatus != 422 || got != nil {
			t.Errorf("err = %+v, got = %v", e, got)
		}
	})
	t.Run("decode", func(t *testing.T) {
		f := serve(t, 200, `not json`)
		c := svcClient(t, f)
		got, err := c.Charges.Get(context.Background(), "ch_1")
		e, ok := err.(*DecodeError)
		if !ok || e.Op != "Charges.Get" || got != nil {
			t.Errorf("err = %T %v, got = %v", err, err, got)
		}
	})
	t.Run("list decode", func(t *testing.T) {
		f := serve(t, 200, `not json`)
		c := svcClient(t, f)
		got, err := c.Charges.List(context.Background(), nil)
		if _, ok := err.(*DecodeError); !ok || got != nil {
			t.Errorf("err = %T %v, got = %v", err, err, got)
		}
	})
	t.Run("transport", func(t *testing.T) {
		f := serve(t, 200, `{}`)
		c := svcClient(t, f)
		f.srv.Close()
		got, err := c.Charges.Cancel(context.Background(), "ch_1", nil)
		if _, ok := err.(*TransportError); !ok || got != nil {
			t.Errorf("err = %T %v, got = %v", err, err, got)
		}
	})
}

func TestChargesRetryReusesKey(t *testing.T) {
	raw, _ := fixtureCharge(t, "card.json")
	f := newAPI(t, func(n int, w http.ResponseWriter) {
		if n == 1 {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, raw)
	})
	c := svcClient(t, f, WithMaxRetries(1))
	c.cfg.jitter = func(time.Duration) time.Duration { return 0 }
	if _, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 5, Currency: CurrencyUSD, Source: SourceWeb}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 2 || f.reqs[0].key == "" || f.reqs[0].key != f.reqs[1].key || f.reqs[0].body != f.reqs[1].body {
		t.Errorf("requests = %+v", f.reqs)
	}
}

func TestChargesCallerIdempotencyKey(t *testing.T) {
	raw, _ := fixtureCharge(t, "card.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 5, Currency: CurrencyUSD, Source: SourceWeb},
		WithIdempotencyKey("order-42")); err != nil {
		t.Fatal(err)
	}
	if k := f.only(t).key; k != "order-42" {
		t.Errorf("key = %q", k)
	}
}

func TestChargesAndClientNeverPrintSecret(t *testing.T) {
	c := mustNew(t)
	const want = "payonify.Client{mode: test, base: https://api.payonify.com}"
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		if got := fmt.Sprintf(verb, c); got != want {
			t.Errorf("client %s = %q", verb, got)
		}
		for name, v := range map[string]any{"*ChargeService": c.Charges, "ChargeService": *c.Charges,
			"struct": struct{ S *ChargeService }{c.Charges}} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, "LEAKCANARY77x") || strings.Contains(out, "sk_test_") {
				t.Errorf("%s %s leaks: %s", name, verb, out)
			}
		}
	}
	text, js := slogOut(c.Charges)
	for _, out := range []string{text, js} {
		if strings.Contains(out, "LEAKCANARY77x") || strings.Contains(out, "sk_test_") {
			t.Errorf("slog leaks: %s", out)
		}
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("m", "client", c)
	if !strings.Contains(buf.String(), "base_url=https://api.payonify.com") || strings.Contains(buf.String(), "Charges") {
		t.Errorf("slog client = %s", buf.String())
	}
	if j, _ := json.Marshal(c); string(j) != `{"mode":"test","base_url":"https://api.payonify.com"}` {
		t.Errorf("json = %s", j)
	}
	if c.Charges == nil || c.Charges.c != c {
		t.Error("Charges is not wired to its client")
	}
}

func TestChargesConcurrent(t *testing.T) {
	raw, _ := fixtureCharge(t, "card.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 5, Currency: CurrencyUSD, Source: SourceWeb})
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := c.Charges.Get(context.Background(), "ch_1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	keys := map[string]bool{}
	f.mu.Lock()
	defer f.mu.Unlock()
	posts := 0
	for _, s := range f.reqs {
		if s.method == http.MethodPost {
			posts++
			keys[s.key] = true
		}
	}
	if posts != 20 || len(keys) != 20 {
		t.Errorf("posts = %d, distinct keys = %d", posts, len(keys))
	}
}
