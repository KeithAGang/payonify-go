package payonify

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func fixtureTransfer(t *testing.T, name string) (string, Transfer) {
	t.Helper()
	raw := readTransferFixture(t, name)
	var tr Transfer
	if err := decodeJSON(raw, &tr); err != nil {
		t.Fatal(err)
	}
	return string(raw), tr
}

func checkTransferResult(t *testing.T, got *Transfer, want *Transfer, status int) {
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

const transferCreateBody = `{"amount":5000,"currency":"usd","application_fee_amount":500,"description":"Driver payout - trip 8841",` +
	`"destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}`

func transferParams() *TransferCreateParams {
	return &TransferCreateParams{Amount: 5000, Currency: CurrencyUSD, ApplicationFeeAmount: 500,
		Description: "Driver payout - trip 8841", Destination: EcoCashDestination("+263 77 211 1111")}
}

func TestTransfersCreate(t *testing.T) {
	raw, want := fixtureTransfer(t, "pending.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	got, err := c.Transfers.Create(context.Background(), transferParams())
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/transfers")
	jsonEq(t, s.body, transferCreateBody)
	checkTransferResult(t, got, &want, 201)
}

func TestTransfersCreateFeeZeroLeftOut(t *testing.T) {
	raw, _ := fixtureTransfer(t, "pending.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	_, err := c.Transfers.Create(context.Background(), &TransferCreateParams{Amount: 5000, Currency: CurrencyUSD,
		Destination: EcoCashDestination("772111111")})
	if err != nil {
		t.Fatal(err)
	}
	if b := f.only(t).body; b != `{"amount":5000,"currency":"usd","destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}` {
		t.Errorf("body = %s", b)
	}
}

func TestTransfersCreateCallerKey(t *testing.T) {
	raw, _ := fixtureTransfer(t, "pending.json")
	f := serve(t, 201, raw)
	c := svcClient(t, f)
	if _, err := c.Transfers.Create(context.Background(), transferParams(), WithIdempotencyKey("transfer-7731")); err != nil {
		t.Fatal(err)
	}
	if k := f.only(t).key; k != "transfer-7731" {
		t.Errorf("key = %q", k)
	}
}

func TestTransfersCreateRelayNotEnabled(t *testing.T) {
	f := serve(t, 403, `{"error":{"type":"invalid_request_error","code":"relay_not_enabled","message":"Relay transfers are not enabled for this project.","param":"project"}}`)
	c := svcClient(t, f)
	got, err := c.Transfers.Create(context.Background(), transferParams())
	e, ok := err.(*Error) // unwrapped
	if !ok || got != nil {
		t.Fatalf("err = %T %v, got = %v", err, err, got)
	}
	if !IsCode(err, CodeRelayNotEnabled) || e.Op != "Transfers.Create" || e.HTTPStatus != 403 {
		t.Errorf("err = %+v", e)
	}
	if e.Hint != hints[CodeRelayNotEnabled] || e.Hint == "" {
		t.Errorf("Hint = %q", e.Hint)
	}
	if !uuidV4.MatchString(e.IdempotencyKey) || e.IdempotencyKey != f.only(t).key {
		t.Errorf("IdempotencyKey = %q, sent %q", e.IdempotencyKey, f.only(t).key)
	}
}

func TestTransfersCreateGatewayError422NotRetried(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"api_error","code":"gateway_error","message":"EcoCash unreachable"}}`)
	c := svcClient(t, f, WithMaxRetries(3))
	c.cfg.jitter = func(time.Duration) time.Duration { return 0 }
	got, err := c.Transfers.Create(context.Background(), transferParams())
	e, ok := err.(*Error)
	if !ok || got != nil || !IsCode(err, CodeGatewayError) || e.Type != ErrorTypeAPI || e.HTTPStatus != 422 || e.Attempts != 1 {
		t.Fatalf("err = %#v, got = %v", err, got)
	}
	if n := f.count(); n != 1 {
		t.Errorf("a 4xx must not be retried: server saw %d requests", n)
	}
}

func TestTransfersRetryReusesKey(t *testing.T) {
	raw, _ := fixtureTransfer(t, "pending.json")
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
	if _, err := c.Transfers.Create(context.Background(), transferParams()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 2 || f.reqs[0].key == "" || f.reqs[0].key != f.reqs[1].key || f.reqs[0].body != f.reqs[1].body {
		t.Errorf("requests = %+v", f.reqs)
	}
}

func TestTransfersValidateRecipient(t *testing.T) {
	raw := string(readTransferFixture(t, "validate_ok.json"))
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Transfers.ValidateRecipient(context.Background(), EcoCashDestination("0772 111 111"))
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/transfers/validate")
	if s.body != `{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}` {
		t.Errorf("body = %s: mobile_money must be at the top level, with no destination key", s.body)
	}
	if got == nil || !got.Valid || got.Recipient == nil || got.Recipient.FirstName != "John" || got.Recipient.LastName != "Doe" ||
		got.Recipient.AccountStatus != "active" || got.Recipient.MobileNumber != "772111111" {
		t.Errorf("result = %+v", got)
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != 200 {
		t.Errorf("LastResponse = %+v", got.LastResponse)
	}
}

func TestTransfersValidateRecipientNotFound(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"recipient_not_found","message":"no account"}}`)
	c := svcClient(t, f)
	got, err := c.Transfers.ValidateRecipient(context.Background(), EcoCashDestination("772111115"))
	e, ok := err.(*Error)
	if !ok || got != nil || !IsCode(err, CodeRecipientNotFound) || e.Op != "Transfers.ValidateRecipient" || e.HTTPStatus != 422 {
		t.Fatalf("err = %#v, got = %v", err, got)
	}
}

func TestTransfersBalance(t *testing.T) {
	raw := string(readTransferFixture(t, "balance.json"))
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Transfers.Balance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/transfers/balance", "")
	if s.body != "" || s.key != "" {
		t.Errorf("GET sent body %q and key %q", s.body, s.key)
	}
	if got == nil || got.Object != "balance" || len(got.Balances) != 2 {
		t.Fatalf("result = %+v", got)
	}
	if p := got.Balances[0]; p != (RelayBalancePool{Provider: "ecocash", Currency: CurrencyUSD, Available: 12000, Pending: 3000}) {
		t.Errorf("pool 0 = %+v", p)
	}
	if p := got.Balances[1]; p != (RelayBalancePool{Provider: "ecocash", Currency: CurrencyZWG, Available: 450000, Reserved: 2500}) {
		t.Errorf("pool 1 = %+v", p)
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != 200 {
		t.Errorf("LastResponse = %+v", got.LastResponse)
	}
}

func TestTransfersBalanceError(t *testing.T) {
	f := serve(t, 403, `{"error":{"type":"invalid_request_error","code":"relay_not_enabled","message":"no"}}`)
	c := svcClient(t, f)
	got, err := c.Transfers.Balance(context.Background())
	e, ok := err.(*Error)
	if !ok || got != nil || !IsCode(err, CodeRelayNotEnabled) || e.Op != "Transfers.Balance" {
		t.Fatalf("err = %#v, got = %v", err, got)
	}
}

func TestTransfersGet(t *testing.T) {
	raw, want := fixtureTransfer(t, "succeeded.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Transfers.Get(context.Background(), "tr_1")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/transfers/tr_1", "")
	if s.body != "" {
		t.Errorf("GET body = %q", s.body)
	}
	checkTransferResult(t, got, &want, 200)
}

func TestTransfersGetEscapesID(t *testing.T) {
	raw, _ := fixtureTransfer(t, "succeeded.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Transfers.Get(context.Background(), "tr_a/b"); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.escaped != "/v1/transfers/tr_a%2Fb" {
		t.Errorf("escaped path = %q, want /v1/transfers/tr_a%%2Fb", s.escaped)
	}
}

func TestTransfersGetNotFound(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"not_found","message":"no such transfer"}}`)
	c := svcClient(t, f)
	got, err := c.Transfers.Get(context.Background(), "tr_nope")
	if e, ok := err.(*Error); !IsNotFound(err) || got != nil || !ok || e.Op != "Transfers.Get" {
		t.Errorf("err = %#v, got = %v", err, got)
	}
}

func transferListBody(t *testing.T) (string, []Transfer) {
	a, ta := fixtureTransfer(t, "pending.json")
	b, tb := fixtureTransfer(t, "failed.json")
	body := `{"object":"list","data":[` + a + `,` + b + `],"paging":{"has_previous_page":false,"has_next_page":true,` +
		`"start_cursor":"s1","end_cursor":"e1","page_size":2}}`
	return body, []Transfer{ta, tb}
}

func checkTransferList(t *testing.T, got *List[Transfer], want []Transfer) {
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

func TestTransfersListNilParams(t *testing.T) {
	body, want := transferListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Transfers.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/transfers", "")
	checkTransferList(t, got, want)
}

func TestTransfersListFilters(t *testing.T) {
	body, want := transferListBody(t)
	f := serve(t, 200, body)
	c := svcClient(t, f)
	got, err := c.Transfers.List(context.Background(), &TransferListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: TransferStatusSucceeded, Currency: CurrencyZWG,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	checkGet(t, f.only(t), "/transfers", "after=cur&currency=zwg&end_date=2026-03-04&first=5&start_date=2026-01-02&status=succeeded")
	checkTransferList(t, got, want)
}

func TestTransfersListError(t *testing.T) {
	f := serve(t, 404, `{"error":{"type":"invalid_request_error","code":"not_found","message":"no"}}`)
	c := svcClient(t, f)
	got, err := c.Transfers.List(context.Background(), nil)
	if got != nil || !IsNotFound(err) {
		t.Fatalf("List = %v, %v; want nil and a not-found *Error", got, err)
	}
	if e, ok := err.(*Error); !ok || e.Op != "Transfers.List" {
		t.Errorf("err = %#v", err)
	}
}

func TestTransfersRefuseBeforeSending(t *testing.T) {
	ctx := context.Background()
	numProblem := Problem{Param: "destination.mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"12345"`, Hint: numberHint}
	vNumProblem := Problem{Param: "mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"12345"`, Hint: numberHint}
	tests := []struct {
		name string
		call func(c *Client) (any, error)
		op   string
		want []Problem
	}{
		{"create nil", func(c *Client) (any, error) { return c.Transfers.Create(ctx, nil) }, "Transfers.Create",
			[]Problem{{Param: "params", Rule: "is required"}}},
		{"create empty", func(c *Client) (any, error) { return c.Transfers.Create(ctx, &TransferCreateParams{}) }, "Transfers.Create",
			[]Problem{{Param: "amount", Rule: "must be at least 1", Got: "0", Hint: "amounts are in minor units: 100 is 1.00"},
				{Param: "currency", Rule: "is required"}, {Param: "destination", Rule: "is required"}}},
		{"create bad number", func(c *Client) (any, error) {
			return c.Transfers.Create(ctx, &TransferCreateParams{Amount: 5, Currency: CurrencyUSD, Destination: EcoCashDestination("12345")})
		}, "Transfers.Create", []Problem{numProblem}},
		{"validate nil", func(c *Client) (any, error) { return c.Transfers.ValidateRecipient(ctx, nil) }, "Transfers.ValidateRecipient",
			[]Problem{{Param: "mobile_money", Rule: "is required"}}},
		{"validate no mobile_money", func(c *Client) (any, error) { return c.Transfers.ValidateRecipient(ctx, &Destination{}) },
			"Transfers.ValidateRecipient", []Problem{{Param: "mobile_money", Rule: "is required"}}},
		{"validate no ecocash", func(c *Client) (any, error) {
			return c.Transfers.ValidateRecipient(ctx, &Destination{MobileMoney: &DestinationMobileMoney{}})
		}, "Transfers.ValidateRecipient", []Problem{{Param: "mobile_money.ecocash", Rule: "is required"}}},
		{"validate bad number", func(c *Client) (any, error) { return c.Transfers.ValidateRecipient(ctx, EcoCashDestination("12345")) },
			"Transfers.ValidateRecipient", []Problem{vNumProblem}},
		{"get wrong prefix", func(c *Client) (any, error) { return c.Transfers.Get(ctx, "po_1") }, "Transfers.Get",
			[]Problem{{Param: "id", Rule: "must start with tr_", Got: `"po_1"`}}},
		{"get balance", func(c *Client) (any, error) { return c.Transfers.Get(ctx, "balance") }, "Transfers.Get",
			[]Problem{{Param: "id", Rule: "must start with tr_", Got: `"balance"`}}},
		{"get tr_", func(c *Client) (any, error) { return c.Transfers.Get(ctx, "tr_") }, "Transfers.Get",
			[]Problem{{Param: "id", Rule: "must have characters after tr_", Got: `"tr_"`}}},
		{"get empty", func(c *Client) (any, error) { return c.Transfers.Get(ctx, "") }, "Transfers.Get",
			[]Problem{{Param: "id", Rule: "is required"}}},
		{"list bogus", func(c *Client) (any, error) { return c.Transfers.List(ctx, &TransferListParams{Status: "bogus"}) }, "Transfers.List",
			[]Problem{{Param: "status", Rule: transferStatusRule, Got: `"bogus"`}}},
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

func TestTransfersWiredToClient(t *testing.T) {
	c := mustNew(t)
	if c.Transfers == nil || c.Transfers.c != c {
		t.Error("Transfers is not wired to its client")
	}
}
