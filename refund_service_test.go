package payonify

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func fixtureRefund(t *testing.T, name string) (string, Refund) {
	t.Helper()
	raw := readRefundFixture(t, name)
	var r Refund
	if err := decodeJSON(raw, &r); err != nil {
		t.Fatal(err)
	}
	return string(raw), r
}

func checkRefundResult(t *testing.T, got, want *Refund) {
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

func TestRefundsCreate(t *testing.T) {
	raw, want := fixtureRefund(t, "mobile_money.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Refunds.Create(context.Background(), &RefundCreateParams{
		Charge: "ch_jy4nesczed5icttce7csk76e", Reason: "not good", Metadata: Metadata{"order_id": "5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/refunds")
	jsonEq(t, s.body, `{"charge":"ch_jy4nesczed5icttce7csk76e","reason":"not good","metadata":{"order_id":"5"}}`)
	checkRefundResult(t, got, &want)
}

func TestRefundsCreateMinimal(t *testing.T) {
	raw, _ := fixtureRefund(t, "card.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Refunds.Create(context.Background(), &RefundCreateParams{Charge: "ch_1"}); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.body != `{"charge":"ch_1"}` {
		t.Errorf("body = %s", s.body)
	}
}

func TestRefundsCallerIdempotencyKey(t *testing.T) {
	raw, _ := fixtureRefund(t, "card.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Refunds.Create(context.Background(), &RefundCreateParams{Charge: "ch_1"}, WithIdempotencyKey("refund-42")); err != nil {
		t.Fatal(err)
	}
	if k := f.only(t).key; k != "refund-42" {
		t.Errorf("key = %q", k)
	}
}

func TestRefundsCreateAlreadyRefunded(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"charge_already_refunded","message":"already refunded","param":"charge"}}`)
	c := svcClient(t, f)
	got, err := c.Refunds.Create(context.Background(), &RefundCreateParams{Charge: "ch_1"})
	e, ok := err.(*Error)
	if !ok || got != nil {
		t.Fatalf("err = %T %v, got = %v", err, err, got)
	}
	if !IsCode(err, CodeChargeAlreadyRefunded) || e.Op != "Refunds.Create" || e.HTTPStatus != 422 {
		t.Errorf("err = %+v", e)
	}
	if !uuidV4.MatchString(e.IdempotencyKey) || e.IdempotencyKey != f.only(t).key {
		t.Errorf("IdempotencyKey = %q, sent %q", e.IdempotencyKey, f.only(t).key)
	}
}

func TestRefundsGet(t *testing.T) {
	raw, want := fixtureRefund(t, "nulls.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Refunds.Get(context.Background(), "re_1")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/refunds/re_1", "")
	if s.body != "" {
		t.Errorf("GET body = %q", s.body)
	}
	checkRefundResult(t, got, &want)
}

func TestRefundsGetNotFound(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no such refund"}}`)
	c := svcClient(t, f)
	got, err := c.Refunds.Get(context.Background(), "re_nope")
	if !IsNotFound(err) || got != nil {
		t.Errorf("err = %v, got = %v", err, got)
	}
	if e, ok := err.(*Error); !ok || e.Op != "Refunds.Get" {
		t.Errorf("err = %#v", err)
	}
}

func refundListBody(t *testing.T) (string, []Refund) {
	a, ra := fixtureRefund(t, "card.json")
	b, rb := fixtureRefund(t, "failed.json")
	body := `{"object":"list","data":[` + a + `,` + b + `],"paging":{"has_previous_page":false,"has_next_page":true,` +
		`"start_cursor":"s1","end_cursor":"e1","page_size":2}}`
	return body, []Refund{ra, rb}
}

func checkRefundList(t *testing.T, got *List[Refund], want []Refund) {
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

func TestRefundsListNilParams(t *testing.T) {
	body, want := refundListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Refunds.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/refunds", "")
	checkRefundList(t, got, want)
}

func TestRefundsListFilters(t *testing.T) {
	body, want := refundListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Refunds.List(context.Background(), &RefundListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: RefundStatusFailed, Currency: CurrencyUSD,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/refunds", "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=failed")
	checkRefundList(t, got, want)
}

func TestRefundsRefuseBeforeSending(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		call func(c *Client) (any, error)
		op   string
		want []Problem
	}{
		{"create nil", func(c *Client) (any, error) { return c.Refunds.Create(ctx, nil) }, "Refunds.Create",
			[]Problem{{Param: "params", Rule: "is required"}}},
		{"create no charge", func(c *Client) (any, error) { return c.Refunds.Create(ctx, &RefundCreateParams{}) }, "Refunds.Create",
			[]Problem{{Param: "charge", Rule: "is required"}}},
		{"create re_", func(c *Client) (any, error) { return c.Refunds.Create(ctx, &RefundCreateParams{Charge: "re_123"}) }, "Refunds.Create",
			[]Problem{{Param: "charge", Rule: "must start with ch_", Got: `"re_123"`}}},
		{"get ch_", func(c *Client) (any, error) { return c.Refunds.Get(ctx, "ch_1") }, "Refunds.Get",
			[]Problem{{Param: "id", Rule: "must start with re_", Got: `"ch_1"`}}},
		{"get re_", func(c *Client) (any, error) { return c.Refunds.Get(ctx, "re_") }, "Refunds.Get",
			[]Problem{{Param: "id", Rule: "must have characters after re_", Got: `"re_"`}}},
		{"get empty", func(c *Client) (any, error) { return c.Refunds.Get(ctx, "") }, "Refunds.Get",
			[]Problem{{Param: "id", Rule: "is required"}}},
		{"list bogus", func(c *Client) (any, error) { return c.Refunds.List(ctx, &RefundListParams{Status: "bogus"}) }, "Refunds.List",
			[]Problem{{Param: "status", Rule: refundStatusRule, Got: `"bogus"`}}},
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

func TestRefundsRetryReusesKey(t *testing.T) {
	raw, _ := fixtureRefund(t, "card.json")
	f := newAPI(t, func(n int, w http.ResponseWriter) {
		if n == 1 {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(raw))
	})
	c := svcClient(t, f, WithMaxRetries(1))
	c.cfg.jitter = func(d time.Duration) time.Duration { return 0 }
	if _, err := c.Refunds.Create(context.Background(), &RefundCreateParams{Charge: "ch_1"}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 2 || f.reqs[0].key == "" || f.reqs[0].key != f.reqs[1].key {
		t.Errorf("requests = %+v", f.reqs)
	}
}

func TestRefundsWiredToClient(t *testing.T) {
	c := mustNew(t)
	if c.Refunds == nil || c.Refunds.c != c {
		t.Error("Refunds is not wired to its client")
	}
}

func TestRefundsListError(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no"}}`)
	c := svcClient(t, f)
	got, err := c.Refunds.List(context.Background(), nil)
	if got != nil || !IsNotFound(err) {
		t.Fatalf("List = %v, %v; want nil and a not-found *Error", got, err)
	}
}

func TestRefundsGetEscapesID(t *testing.T) {
	body, _ := fixtureRefund(t, "mobile_money.json")
	f := serve(t, 200, body)
	c := svcClient(t, f)
	if _, err := c.Refunds.Get(context.Background(), "re_a/b"); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.escaped != "/v1/refunds/re_a%2Fb" {
		t.Errorf("escaped path = %q, want /v1/refunds/re_a%%2Fb", s.escaped)
	}
}

func TestRefundCreateSendsSixMetadataKeys(t *testing.T) {
	f := serve(t, 200, `{"id":"re_1"}`)
	c := svcClient(t, f)
	_, err := c.Refunds.Create(context.Background(), &RefundCreateParams{
		Charge: "ch_1", Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"},
	})
	if err != nil {
		t.Fatal(err)
	}
	jsonEq(t, f.only(t).body, `{"charge":"ch_1","metadata":{"a":"1","b":"2","c":"3","d":"4","e":"5","f":"6"}}`)
}
