package payonify_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/KeithAGang/payonify-go"
)

// New checks both keys before any request can go out. Load real keys from the
// environment, never from source code.
func ExampleNew() {
	c, err := payonify.New("pk_test_example", "sk_test_example",
		payonify.WithMaxRetries(3),
		payonify.WithAttemptTimeout(20*time.Second),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(c.Mode())
	fmt.Println(c) // the client never prints its keys
	// Output:
	// test
	// payonify.Client{mode: test, base: https://api.payonify.com}
}

// A bad setup is a *ConfigError. Its message shows only a key's prefix.
func ExampleNew_mixedModes() {
	_, err := payonify.New("pk_test_example", "sk_live_example")
	fmt.Println(err)
	// Output:
	// payonify: New: keys must both be test keys or both be live keys, got "pk_test_… with sk_live_…"
}

// Branch on the error's type with errors.AsType, then print it with %+v for the
// full, rustc-style view. Find the type first: once an error is wrapped with %w,
// %+v and slog only see the one-line message.
func ExampleConfigError() {
	_, err := payonify.New("sk_test_example", "pk_test_example")
	err = fmt.Errorf("starting checkout: %w", err)

	if ce, ok := errors.AsType[*payonify.ConfigError](err); ok {
		fmt.Printf("%+v\n", ce)
	}
	// Output:
	// payonify: New: invalid config
	//   --> field: keys
	//    = rule: are swapped: New takes the publishable key first, then the secret key
}

// The SDK's errors fall into five types. A type switch through errors.AsType
// tells the caller what kind of failure happened, without matching strings.
func Example_errorHandling() {
	describe := func(err error) string {
		if e, ok := errors.AsType[*payonify.Error](err); ok {
			switch {
			case payonify.IsNotFound(e):
				return "no such object"
			case payonify.IsCode(e, payonify.CodeInsufficientFunds):
				return "top up the balance"
			case payonify.IsOutcomeUnknown(e):
				return "it may have gone through; retry with the same idempotency key"
			}
			return "Payonify said no: " + string(e.Code)
		}
		if _, ok := errors.AsType[*payonify.ValidationError](err); ok {
			return "fix the request; nothing was sent"
		}
		if _, ok := errors.AsType[*payonify.TransportError](err); ok {
			return "network trouble; retry with the same idempotency key"
		}
		return "unexpected: " + err.Error()
	}

	fmt.Println(describe(&payonify.Error{Code: payonify.CodeResourceMissing}))
	fmt.Println(describe(&payonify.Error{Code: payonify.CodeInsufficientFunds}))
	fmt.Println(describe(&payonify.Error{Code: payonify.CodeGatewayError, OutcomeUnknown: true}))
	fmt.Println(describe(&payonify.ValidationError{}))
	// Output:
	// no such object
	// top up the balance
	// it may have gone through; retry with the same idempotency key
	// fix the request; nothing was sent
}

// DateOf turns an instant into the calendar day Payonify's list filters use,
// which is the day in UTC+2.
func ExampleDateOf() {
	t := time.Date(2026, 12, 18, 22, 30, 0, 0, time.UTC)
	fmt.Println(payonify.DateOf(t))
	// Output:
	// 2026-12-19
}

// Create a charge with your own idempotency key, made for this one operation. If you don't know whether
// the call worked, try again with the same key so the customer is never charged twice.
func ExampleChargeService_Create() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"ch_123","object":"charge","status":"requires_authorization","amount":{"value":1000,"currency":"usd"}}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	ch, err := c.Charges.Create(context.Background(), &payonify.ChargeCreateParams{
		Amount: 1000, Currency: payonify.CurrencyUSD, Source: payonify.SourceWeb,
		PaymentMethod: payonify.EcoCash("0772 111 111"), Confirm: true,
	}, payonify.WithIdempotencyKey("order-1042/charge/1"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(ch.ID, ch.Status)
	// Output: ch_123 requires_authorization
}

// A refund returns everything the customer paid, fee included, so its amount can be more than the
// charge's. After an unknown outcome, calling Create again is safe: a charge can be refunded only once.
func ExampleRefundService_Create() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"re_123","object":"refund","charge":"ch_123","status":"processing","amount":{"value":1030,"currency":"usd"}}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	r, err := c.Refunds.Create(context.Background(), &payonify.RefundCreateParams{Charge: "ch_123", Reason: "duplicate order"})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(r.Status, r.Amount.Value, r.Amount.Currency)
	// Output: processing 1030 usd
}

// When a Create fails with a *TransportError, the charge may already exist. The error carries the
// Idempotency-Key the SDK generated, so the retry reuses it and can't charge twice.
func ExampleTransportError_retry() {
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		n := len(keys)
		mu.Unlock()
		if n == 1 { // drop the connection without an answer
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		_, _ = io.WriteString(w, `{"id":"ch_123","object":"charge","status":"requires_authorization","amount":{"value":1000,"currency":"usd"}}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example",
		payonify.WithBaseURL(srv.URL), payonify.WithMaxRetries(0))
	if err != nil {
		fmt.Println(err)
		return
	}
	params := &payonify.ChargeCreateParams{
		Amount: 1000, Currency: payonify.CurrencyUSD, Source: payonify.SourceWeb,
		PaymentMethod: payonify.EcoCash("0772 111 111"), Confirm: true,
	}
	ch, err := c.Charges.Create(context.Background(), params)
	if te, ok := errors.AsType[*payonify.TransportError](err); ok {
		ch, err = c.Charges.Create(context.Background(), params, payonify.WithIdempotencyKey(te.IdempotencyKey))
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	fmt.Println(ch.ID, len(keys), keys[0] == keys[1])
	// Output: ch_123 2 true
}

// A checkout session creates a charge, so pass a key made for this one operation and reuse it on every retry.
func ExampleCheckoutSessionService_Create() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"cs_test_123","object":"checkout_session","status":"open","url":"https://checkout.payonify.com/c/cs_test_123"}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	s, err := c.Checkout.Sessions.Create(context.Background(), &payonify.CheckoutSessionCreateParams{
		LineItems:  []payonify.LineItemParams{{Name: "T-shirt", UnitAmount: 1500, Quantity: 2}},
		SuccessURL: "https://shop.example/thanks", CancelURL: "https://shop.example/cart", Currency: payonify.CurrencyUSD,
	}, payonify.WithIdempotencyKey("order-1042/checkout/1"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(s.Status, s.URL)
	// Output: open https://checkout.payonify.com/c/cs_test_123
}

// A payout pays the recipient: a second Create with a different key pays again. Make the key from your own
// payout ID and the attempt, and check the name behind the number first.
func ExamplePayoutService_Create() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/payouts/validate" {
			_, _ = io.WriteString(w, `{"valid":true,"recipient":{"first_name":"John","last_name":"Doe","account_status":"active","mobile_number":"772111111"}}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"po_123","object":"payout","status":"pending","amount":{"value":5000,"currency":"usd"}}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	dest := payonify.EcoCashDestination("0772 111 111")
	who, err := c.Payouts.ValidateRecipient(context.Background(), dest)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(who.Recipient.FirstName, who.Recipient.LastName, who.Recipient.AccountStatus)
	p, err := c.Payouts.Create(context.Background(), &payonify.PayoutCreateParams{
		Amount: 5000, Currency: payonify.CurrencyUSD, Description: "Monthly salary", Destination: dest,
	}, payonify.WithIdempotencyKey("payout-7731/1"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(p.ID, p.Status, p.Amount.Value, p.Amount.Currency)
	// Output:
	// John Doe active
	// po_123 pending 5000 usd
}

// A Relay merchant checks the balance, then pays a seller and keeps a commission. The key comes from your own
// transfer ID and the attempt: a second Create with a different key pays the seller again.
func ExampleTransferService_Create() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"tr_123","object":"transfer","status":"pending","amount":{"value":5000,"currency":"usd"},`+
			`"net_amount":{"value":5000,"currency":"usd"},"application_fee_amount":500}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	tr, err := c.Transfers.Create(context.Background(), &payonify.TransferCreateParams{
		Amount: 5000, Currency: payonify.CurrencyUSD, ApplicationFeeAmount: 500, Description: "Driver payout - trip 8841",
		Destination: payonify.EcoCashDestination("0772 111 111"),
	}, payonify.WithIdempotencyKey("transfer-8841/1"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(tr.ID, tr.Status, tr.NetAmount.Value, tr.ApplicationFeeAmount)
	// Output: tr_123 pending 5000 500
}

// Balance shows what you can transfer now (available), what is still held (pending) and what is set aside for
// transfers in flight (reserved), for each provider and currency.
func ExampleTransferService_Balance() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"object":"balance","livemode":"false","balances":[`+
			`{"provider":"ecocash","currency":"usd","available":12000,"pending":3000,"reserved":0}]}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	b, err := c.Transfers.Balance(context.Background())
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, p := range b.Balances {
		fmt.Println(p.Provider, p.Currency, p.Available, p.Pending, p.Reserved)
	}
	// Output: ecocash usd 12000 3000 0
}

// A reversal pulls a succeeded payout back. A payout can be reversed once, so the key comes from your own payout
// ID: a retry returns the original answer.
func ExampleReversalService_Create() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"rev_123","object":"reversal","status":"processing","amount":{"value":5000,"currency":"usd"},"payout":"po_123"}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	rev, err := c.Reversals.Create(context.Background(), &payonify.ReversalCreateParams{
		Payout: "po_123", Reason: "Order cancelled by the customer",
	}, payonify.WithIdempotencyKey("payout-7731/reversal/1"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(rev.ID, rev.Status, rev.Amount.Value, rev.Amount.Currency, rev.Payout)
	// Output: rev_123 processing 5000 usd po_123
}

// Loop over every succeeded charge, newest first, without handling pages yourself. The walk stops at
// the first error. A broken cursor means Payonify sent a page that can't be followed: the charges seen
// so far are valid, so keep them and try again later.
func ExampleChargeService_All() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"ch_2"},{"id":"ch_1"}],"paging":{"has_next_page":false,"end_cursor":"c2"}}`)
	}))
	defer srv.Close()
	c, err := payonify.New("pk_test_example", "sk_test_example", payonify.WithBaseURL(srv.URL))
	if err != nil {
		fmt.Println(err)
		return
	}
	params := &payonify.ChargeListParams{Status: payonify.ChargeStatusSucceeded}
	for ch, err := range c.Charges.All(context.Background(), params) {
		if errors.Is(err, payonify.ErrBrokenCursor) {
			fmt.Println("paging broke; keep what we have and retry later:", err)
			break
		}
		if err != nil {
			fmt.Println(err)
			break
		}
		fmt.Println(ch.ID)
	}
	// Output:
	// ch_2
	// ch_1
}
