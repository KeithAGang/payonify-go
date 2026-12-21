package payonify

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func fixtureReversal(t *testing.T, name string) (string, Reversal) {
	t.Helper()
	raw := readReversalFixture(t, name)
	var r Reversal
	if err := decodeJSON(raw, &r); err != nil {
		t.Fatal(err)
	}
	return string(raw), r
}

func checkReversalResult(t *testing.T, got *Reversal, want *Reversal, status int) {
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

func TestReversalsCreatePayout(t *testing.T) {
	raw, want := fixtureReversal(t, "payout_processing.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	got, err := c.Reversals.Create(context.Background(), &ReversalCreateParams{Payout: "po_paid00000000000000000001", Reason: "Order cancelled by the customer"})
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/reversals")
	jsonEq(t, s.body, `{"payout":"po_paid00000000000000000001","reason":"Order cancelled by the customer"}`)
	checkReversalResult(t, got, &want, 201)
}

func TestReversalsCreateTransfer(t *testing.T) {
	raw, want := fixtureReversal(t, "transfer_succeeded.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	got, err := c.Reversals.Create(context.Background(), &ReversalCreateParams{Transfer: "tr_1"}, WithIdempotencyKey("reversal-7731"))
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	if s.method != "POST" || s.path != "/v1/reversals" || s.body != `{"transfer":"tr_1"}` || s.key != "reversal-7731" {
		t.Errorf("request = %s %s, body = %s, key = %q", s.method, s.path, s.body, s.key)
	}
	checkReversalResult(t, got, &want, 201)
}

func TestReversalsCreateInvalidState(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"reversal_invalid_state","message":"Cannot reverse a payout with status: pending","param":"payout"}}`)
	c := svcClient(t, f)
	got, err := c.Reversals.Create(context.Background(), &ReversalCreateParams{Payout: "po_1"})
	e, ok := err.(*Error) // unwrapped
	if !ok || got != nil {
		t.Fatalf("err = %T %v, got = %v", err, err, got)
	}
	if !IsCode(err, CodeReversalInvalidState) || e.Op != "Reversals.Create" || e.HTTPStatus != 422 || e.Param != "payout" {
		t.Errorf("err = %+v", e)
	}
	if e.Hint != hints[CodeReversalInvalidState] || e.Hint == "" {
		t.Errorf("Hint = %q", e.Hint)
	}
	if n := f.count(); n != 1 {
		t.Errorf("a 422 must not be retried: server saw %d requests", n)
	}
}

func TestReversalsCreateAlreadyReversed(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"already_reversed","message":"This transfer has already been reversed.","param":"transfer"}}`)
	c := svcClient(t, f)
	_, err := c.Reversals.Create(context.Background(), &ReversalCreateParams{Transfer: "tr_1"})
	e, ok := err.(*Error)
	if !ok || !IsCode(err, CodeAlreadyReversed) || e.Hint != hints[CodeAlreadyReversed] || e.Hint == "" {
		t.Fatalf("err = %#v", err)
	}
}

func TestReversalsCreateNotFound(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"not_found","message":"Payout not found.","param":"payout"}}`)
	c := svcClient(t, f)
	got, err := c.Reversals.Create(context.Background(), &ReversalCreateParams{Payout: "po_nope"})
	if e, ok := err.(*Error); !IsNotFound(err) || got != nil || !ok || e.Op != "Reversals.Create" {
		t.Errorf("err = %#v, got = %v", err, got)
	}
}

func TestReversalsGet(t *testing.T) {
	raw, want := fixtureReversal(t, "failed.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Reversals.Get(context.Background(), "rev_1")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/reversals/rev_1", "")
	if s.body != "" || s.key != "" {
		t.Errorf("GET sent body %q and key %q", s.body, s.key)
	}
	checkReversalResult(t, got, &want, 200)
	if got.FailureCode != "gateway_error" || got.FailureMessage == "" {
		t.Errorf("failure = %q %q", got.FailureCode, got.FailureMessage)
	}
}

func TestReversalsGetEscapesID(t *testing.T) {
	raw, _ := fixtureReversal(t, "failed.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Reversals.Get(context.Background(), "rev_a/b"); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.escaped != "/v1/reversals/rev_a%2Fb" {
		t.Errorf("escaped path = %q, want /v1/reversals/rev_a%%2Fb", s.escaped)
	}
}

func TestReversalsGetNotFound(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"not_found","message":"no such reversal"}}`)
	c := svcClient(t, f)
	got, err := c.Reversals.Get(context.Background(), "rev_nope")
	if e, ok := err.(*Error); !IsNotFound(err) || got != nil || !ok || e.Op != "Reversals.Get" {
		t.Errorf("err = %#v, got = %v", err, got)
	}
}

func reversalListBody(t *testing.T) (string, []Reversal) {
	a, ra := fixtureReversal(t, "payout_processing.json")
	b, rb := fixtureReversal(t, "transfer_succeeded.json")
	body := `{"object":"list","data":[` + a + `,` + b + `],"paging":{"has_previous_page":false,"has_next_page":true,` +
		`"start_cursor":"s1","end_cursor":"e1","page_size":2}}`
	return body, []Reversal{ra, rb}
}

func checkReversalList(t *testing.T, got *List[Reversal], want []Reversal) {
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

func TestReversalsListNilParams(t *testing.T) {
	body, want := reversalListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Reversals.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/reversals", "")
	checkReversalList(t, got, want)
}

func TestReversalsListFilters(t *testing.T) {
	body, want := reversalListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Reversals.List(context.Background(), &ReversalListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: ReversalStatusSucceeded, Currency: CurrencyZWG,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/reversals", "after=cur&currency=zwg&end_date=2026-03-04&first=5&start_date=2026-01-02&status=succeeded")
	checkReversalList(t, got, want)
}

func TestReversalsListError(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"not_found","message":"no"}}`)
	c := svcClient(t, f)
	got, err := c.Reversals.List(context.Background(), nil)
	if got != nil || !IsNotFound(err) {
		t.Fatalf("List = %v, %v; want nil and a not-found *Error", got, err)
	}
	if e, ok := err.(*Error); !ok || e.Op != "Reversals.List" {
		t.Errorf("err = %#v", err)
	}
}

func TestReversalsRefuseBeforeSending(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		call func(c *Client) (any, error)
		op   string
		want []Problem
	}{
		{"create nil", func(c *Client) (any, error) { return c.Reversals.Create(ctx, nil) }, "Reversals.Create",
			[]Problem{{Param: "params", Rule: "is required"}}},
		{"create neither", func(c *Client) (any, error) { return c.Reversals.Create(ctx, &ReversalCreateParams{}) }, "Reversals.Create",
			[]Problem{{Param: "payout", Rule: "exactly one of payout or transfer is required"}}},
		{"create both", func(c *Client) (any, error) {
			return c.Reversals.Create(ctx, &ReversalCreateParams{Payout: "po_1", Transfer: "tr_1"})
		}, "Reversals.Create", []Problem{{Param: "transfer", Rule: "exactly one of payout or transfer is allowed, not both"}}},
		{"create payout wrong prefix", func(c *Client) (any, error) {
			return c.Reversals.Create(ctx, &ReversalCreateParams{Payout: "tr_1"})
		}, "Reversals.Create", []Problem{{Param: "payout", Rule: "must start with po_", Got: `"tr_1"`}}},
		{"get wrong prefix", func(c *Client) (any, error) { return c.Reversals.Get(ctx, "po_1") }, "Reversals.Get",
			[]Problem{{Param: "id", Rule: "must start with rev_", Got: `"po_1"`}}},
		{"get rev_", func(c *Client) (any, error) { return c.Reversals.Get(ctx, "rev_") }, "Reversals.Get",
			[]Problem{{Param: "id", Rule: "must have characters after rev_", Got: `"rev_"`}}},
		{"get empty", func(c *Client) (any, error) { return c.Reversals.Get(ctx, "") }, "Reversals.Get",
			[]Problem{{Param: "id", Rule: "is required"}}},
		{"list bogus", func(c *Client) (any, error) { return c.Reversals.List(ctx, &ReversalListParams{Status: "bogus"}) }, "Reversals.List",
			[]Problem{{Param: "status", Rule: reversalStatusRule, Got: `"bogus"`}}},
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

func TestReversalsWiredToClient(t *testing.T) {
	c := mustNew(t)
	if c.Reversals == nil || c.Reversals.c != c {
		t.Error("Reversals is not wired to its client")
	}
}
