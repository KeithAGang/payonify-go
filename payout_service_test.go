package payonify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func fixturePayout(t *testing.T, name string) (string, Payout) {
	t.Helper()
	raw := readPayoutFixture(t, name)
	var p Payout
	if err := decodeJSON(raw, &p); err != nil {
		t.Fatal(err)
	}
	return string(raw), p
}

func checkPayoutResult(t *testing.T, got *Payout, want *Payout, status int) {
	t.Helper()
	if got == nil {
		t.Fatal("result is nil")
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != status {
		t.Errorf("LastResponse = %+v, want status %d", got.LastResponse, status)
	}
	g := *got
	g.LastResponse = nil
	if !reflect.DeepEqual(g, *want) {
		t.Errorf("result = %+v\nwant   %+v", g, *want)
	}
}

const payoutCreateBody = `{"amount":5000,"currency":"usd","description":"Monthly salary payment","metadata":{"employee_id":"12345"},` +
	`"destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}`

func payoutParams() *PayoutCreateParams {
	return &PayoutCreateParams{Amount: 5000, Currency: CurrencyUSD, Description: "Monthly salary payment",
		Metadata: Metadata{"employee_id": "12345"}, Destination: EcoCashDestination("+263 77 211 1111")}
}

func TestPayoutsCreate(t *testing.T) {
	raw, want := fixturePayout(t, "pending.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	got, err := c.Payouts.Create(context.Background(), payoutParams())
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/payouts")
	jsonEq(t, s.body, payoutCreateBody)
	checkPayoutResult(t, got, &want, 201)
}

func TestPayoutsCreateSendsBasicAuth(t *testing.T) {
	raw, _ := fixturePayout(t, "pending.json")
	var user, pass string
	var ok bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok = r.BasicAuth()
		w.WriteHeader(201)
		_, _ = io.WriteString(w, raw)
	}))
	defer srv.Close()
	c, err := New("pk_test_pub", "sk_test_sec", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Payouts.Create(context.Background(), payoutParams()); err != nil {
		t.Fatal(err)
	}
	if !ok || user != "pk_test_pub" || pass != "sk_test_sec" {
		t.Errorf("basic auth = %q %q %v", user, pass, ok)
	}
}

func TestPayoutsCreateCallerKey(t *testing.T) {
	raw, _ := fixturePayout(t, "pending.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	if _, err := c.Payouts.Create(context.Background(), payoutParams(), WithIdempotencyKey("payout-7731")); err != nil {
		t.Fatal(err)
	}
	if k := f.only(t).key; k != "payout-7731" {
		t.Errorf("key = %q", k)
	}
}

func TestPayoutsCreateErrorsCarryKey(t *testing.T) {
	f := serve(t, 403, `{"error":{"type":"invalid_request_error","code":"relay_payout_not_allowed","message":"Relay project"}}`)
	c := svcClient(t, f)
	got, err := c.Payouts.Create(context.Background(), payoutParams())
	e, ok := err.(*Error) // unwrapped
	if !ok || got != nil {
		t.Fatalf("err = %T %v, got = %v", err, err, got)
	}
	if !IsCode(err, CodeRelayPayoutNotAllowed) || e.Op != "Payouts.Create" || e.HTTPStatus != 403 {
		t.Errorf("err = %+v", e)
	}
	if e.Hint != hints[CodeRelayPayoutNotAllowed] || e.Hint == "" {
		t.Errorf("Hint = %q", e.Hint)
	}
	if !uuidV4.MatchString(e.IdempotencyKey) || e.IdempotencyKey != f.only(t).key {
		t.Errorf("IdempotencyKey = %q, sent %q", e.IdempotencyKey, f.only(t).key)
	}
}

func TestPayoutsRetryReusesKey(t *testing.T) {
	raw, _ := fixturePayout(t, "pending.json")
	f := newAPI(t, func(n int, w http.ResponseWriter) {
		if n == 1 {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(201)
		_, _ = w.Write([]byte(raw))
	})
	c := svcClient(t, f, WithMaxRetries(1))
	c.cfg.jitter = func(time.Duration) time.Duration { return 0 }
	if _, err := c.Payouts.Create(context.Background(), payoutParams()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 2 || f.reqs[0].key == "" || f.reqs[0].key != f.reqs[1].key || f.reqs[0].body != f.reqs[1].body {
		t.Errorf("requests = %+v", f.reqs)
	}
}

func TestPayoutsValidateRecipient(t *testing.T) {
	raw := string(readPayoutFixture(t, "validate_ok.json"))
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Payouts.ValidateRecipient(context.Background(), EcoCashDestination("0772 111 111"))
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/payouts/validate")
	if s.body != `{"destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}` {
		t.Errorf("body = %s", s.body)
	}
	if got == nil || !got.Valid || got.Recipient == nil || got.Recipient.FirstName != "John" || got.Recipient.LastName != "Doe" ||
		got.Recipient.AccountStatus != "active" || got.Recipient.MobileNumber != "772111111" {
		t.Errorf("result = %+v", got)
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != 200 {
		t.Errorf("LastResponse = %+v", got.LastResponse)
	}
}

func TestPayoutsValidateRecipientNotFound(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"recipient_not_found","message":"no account"}}`)
	c := svcClient(t, f)
	got, err := c.Payouts.ValidateRecipient(context.Background(), EcoCashDestination("772111115"))
	e, ok := err.(*Error)
	if !ok || got != nil || !IsCode(err, CodeRecipientNotFound) || e.Op != "Payouts.ValidateRecipient" || e.HTTPStatus != 422 {
		t.Fatalf("err = %#v, got = %v", err, got)
	}
}

func TestPayoutsValidateRecipientGatewayErrorRetried(t *testing.T) {
	f := serve(t, 502, `{"error":{"type":"api_error","code":"gateway_error","message":"EcoCash unreachable"}}`)
	c := svcClient(t, f, WithMaxRetries(2))
	c.cfg.jitter = func(time.Duration) time.Duration { return 0 }
	got, err := c.Payouts.ValidateRecipient(context.Background(), EcoCashDestination("772111111"))
	e, ok := err.(*Error)
	if !ok || got != nil || !IsCode(err, CodeGatewayError) || e.HTTPStatus != 502 || e.Attempts != 3 {
		t.Fatalf("err = %#v, got = %v", err, got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 3 || e.IdempotencyKey == "" {
		t.Fatalf("requests = %d, key = %q", len(f.reqs), e.IdempotencyKey)
	}
	for _, r := range f.reqs {
		if r.key != e.IdempotencyKey {
			t.Errorf("attempt key %q, error key %q", r.key, e.IdempotencyKey)
		}
	}
}

func TestPayoutsGet(t *testing.T) {
	raw, want := fixturePayout(t, "paid.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Payouts.Get(context.Background(), "po_1")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/payouts/po_1", "")
	if s.body != "" {
		t.Errorf("GET body = %q", s.body)
	}
	checkPayoutResult(t, got, &want, 200)
}

func TestPayoutsGetEscapesID(t *testing.T) {
	raw, _ := fixturePayout(t, "paid.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Payouts.Get(context.Background(), "po_a/b"); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.escaped != "/v1/payouts/po_a%2Fb" {
		t.Errorf("escaped path = %q, want /v1/payouts/po_a%%2Fb", s.escaped)
	}
}

func TestPayoutsGetNotFound(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no such payout"}}`)
	c := svcClient(t, f)
	got, err := c.Payouts.Get(context.Background(), "po_nope")
	if e, ok := err.(*Error); !IsNotFound(err) || got != nil || !ok || e.Op != "Payouts.Get" {
		t.Errorf("err = %#v, got = %v", err, got)
	}
}

func payoutListBody(t *testing.T) (string, []Payout) {
	a, pa := fixturePayout(t, "pending.json")
	b, pb := fixturePayout(t, "failed.json")
	body := `{"object":"list","data":[` + a + `,` + b + `],"paging":{"has_previous_page":false,"has_next_page":true,` +
		`"start_cursor":"s1","end_cursor":"e1","page_size":2}}`
	return body, []Payout{pa, pb}
}

func checkPayoutList(t *testing.T, got *List[Payout], want []Payout) {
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

func TestPayoutsListNilParams(t *testing.T) {
	body, want := payoutListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Payouts.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/payouts", "")
	checkPayoutList(t, got, want)
}

func TestPayoutsListFilters(t *testing.T) {
	body, want := payoutListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Payouts.List(context.Background(), &PayoutListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: PayoutStatusFailed, Currency: CurrencyUSD,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/payouts", "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=failed")
	checkPayoutList(t, got, want)
}

func TestPayoutsListError(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no"}}`)
	c := svcClient(t, f)
	got, err := c.Payouts.List(context.Background(), nil)
	if got != nil || !IsNotFound(err) {
		t.Fatalf("List = %v, %v; want nil and a not-found *Error", got, err)
	}
	if e, ok := err.(*Error); !ok || e.Op != "Payouts.List" {
		t.Errorf("err = %#v", err)
	}
}

func TestPayoutsRefuseBeforeSending(t *testing.T) {
	ctx := context.Background()
	numProblem := Problem{Param: "destination.mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"12345"`, Hint: numberHint}
	tests := []struct {
		name string
		call func(c *Client) (any, error)
		op   string
		want []Problem
	}{
		{"create nil", func(c *Client) (any, error) { return c.Payouts.Create(ctx, nil) }, "Payouts.Create",
			[]Problem{{Param: "params", Rule: "is required"}}},
		{"create empty", func(c *Client) (any, error) { return c.Payouts.Create(ctx, &PayoutCreateParams{}) }, "Payouts.Create",
			[]Problem{{Param: "amount", Rule: "must be at least 1", Got: "0", Hint: "amounts are in minor units: 100 is 1.00"},
				{Param: "currency", Rule: "is required"}, {Param: "destination", Rule: "is required"}}},
		{"create bad number", func(c *Client) (any, error) {
			return c.Payouts.Create(ctx, &PayoutCreateParams{Amount: 5, Currency: CurrencyUSD, Destination: EcoCashDestination("12345")})
		}, "Payouts.Create", []Problem{numProblem}},
		{"validate nil", func(c *Client) (any, error) { return c.Payouts.ValidateRecipient(ctx, nil) }, "Payouts.ValidateRecipient",
			[]Problem{{Param: "destination", Rule: "is required"}}},
		{"validate bad number", func(c *Client) (any, error) { return c.Payouts.ValidateRecipient(ctx, EcoCashDestination("12345")) },
			"Payouts.ValidateRecipient", []Problem{numProblem}},
		{"get so_", func(c *Client) (any, error) { return c.Payouts.Get(ctx, "re_1") }, "Payouts.Get",
			[]Problem{{Param: "id", Rule: "must start with po_", Got: `"re_1"`}}},
		{"get po_", func(c *Client) (any, error) { return c.Payouts.Get(ctx, "po_") }, "Payouts.Get",
			[]Problem{{Param: "id", Rule: "must have characters after po_", Got: `"po_"`}}},
		{"get empty", func(c *Client) (any, error) { return c.Payouts.Get(ctx, "") }, "Payouts.Get",
			[]Problem{{Param: "id", Rule: "is required"}}},
		{"list bogus", func(c *Client) (any, error) { return c.Payouts.List(ctx, &PayoutListParams{Status: "bogus"}) }, "Payouts.List",
			[]Problem{{Param: "status", Rule: payoutStatusRule, Got: `"bogus"`}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, 200, `{}`)
			c := svcClient(t, f)
			res, err := tc.call(c)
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
}

func TestPayoutsWiredToClient(t *testing.T) {
	c := mustNew(t)
	if c.Payouts == nil || c.Payouts.c != c {
		t.Error("Payouts is not wired to its client")
	}
}
