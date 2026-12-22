package webhook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
)

// strictObject decodes data.object of a fixture into out, refusing unknown fields. Test-only.
func strictObject(t *testing.T, file string, out any) {
	t.Helper()
	ev := construct(t, file)
	dec := json.NewDecoder(bytes.NewReader(ev.RawObject()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		t.Fatalf("%s: strict decode: %v", file, err)
	}
}

func TestNewFixturesDecodeStrictly(t *testing.T) {
	for _, f := range []string{"refund_succeeded.json", "refund_failed.json"} {
		t.Run(f, func(t *testing.T) { strictObject(t, f, new(payonify.Refund)) })
	}
	for _, f := range []string{"checkout_succeeded.json", "checkout_failed.json"} {
		t.Run(f, func(t *testing.T) { strictObject(t, f, new(payonify.CheckoutSession)) })
	}
}

func TestRefundAccessor(t *testing.T) {
	t.Run("succeeded", func(t *testing.T) {
		r, err := construct(t, "refund_succeeded.json").Refund()
		if err != nil || r == nil {
			t.Fatalf("Refund() = %v, %v", r, err)
		}
		if r.ID != "re_test_0004" || r.Object != "refund" || r.Charge != "ch_test_0001" ||
			r.Status != payonify.RefundStatusSucceeded || r.Amount.Value != 103 || r.Amount.Currency != "usd" ||
			r.FailureCode != "" || r.FailureReason != "" || r.Reason != "requested_by_customer" ||
			r.Metadata["order_id"] != "7" || r.LastResponse != nil {
			t.Errorf("got %+v", r)
		}
		d := r.RefundDetails
		if d == nil || d.Type != "mobile_money" || d.Card != nil || d.MobileMoney == nil ||
			d.MobileMoney.RefundReference != "TC-TEST-0004" || d.MobileMoney.Brand != "EcoCash" {
			t.Errorf("RefundDetails = %+v", d)
		}
	})
	t.Run("failed", func(t *testing.T) {
		r, err := construct(t, "refund_failed.json").Refund()
		if err != nil || r == nil {
			t.Fatalf("Refund() = %v, %v", r, err)
		}
		if r.ID != "re_test_0007" || r.Status != payonify.RefundStatusFailed || r.Amount.Value != 103 ||
			r.FailureCode != "refund_failed" || r.FailureReason != "The network rejected the refund" ||
			r.RefundDetails != nil || r.LastResponse != nil {
			t.Errorf("got %+v", r)
		}
	})
}

func TestCheckoutSessionAccessor(t *testing.T) {
	cases := []struct {
		file, id string
		status   payonify.CheckoutSessionStatus
		pay      payonify.CheckoutPaymentStatus
		code     string
	}{
		{"checkout_succeeded.json", "cs_test_0008", payonify.CheckoutSessionStatusComplete, payonify.CheckoutPaymentStatusSucceeded, ""},
		{"checkout_failed.json", "cs_test_0009", payonify.CheckoutSessionStatusOpen, payonify.CheckoutPaymentStatusFailed, "payment_failed"},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			s, err := construct(t, c.file).CheckoutSession()
			if err != nil || s == nil {
				t.Fatalf("CheckoutSession() = %v, %v", s, err)
			}
			if s.ID != c.id || s.Status != c.status || s.PaymentStatus != c.pay || s.FailureCode != c.code ||
				s.ChargeReference != "ch_test_0009" || s.AmountTotal != 1250 || s.LastResponse != nil {
				t.Errorf("got %+v", s)
			}
			if len(s.LineItems) != 2 || s.LineItems[0].Name != "Mug" || s.LineItems[0].Quantity != 2 ||
				s.LineItems[1].UnitAmount != 250 {
				t.Errorf("LineItems = %+v", s.LineItems)
			}
			if string(s.ClientSecret) != "ch_test_0009_secret_LEAKCANARY" {
				t.Errorf("ClientSecret = %q", string(s.ClientSecret))
			}
			if got := fmt.Sprint(s.ClientSecret); got != "[redacted]" {
				t.Errorf("Sprint(ClientSecret) = %q", got)
			}
		})
	}
}

func TestAccessorsReturnFreshValues(t *testing.T) {
	r := construct(t, "refund_failed.json")
	a, _ := r.Refund()
	b, _ := r.Refund()
	if a == nil || a == b {
		t.Error("Refund returned a shared pointer")
	}
	if a == nil || b == nil {
		t.Fatal("nil refund")
	}
	a.ID = "changed"
	if c, _ := r.Refund(); c.ID != "re_test_0007" {
		t.Errorf("mutation leaked: %q", c.ID)
	}
	e := construct(t, "checkout_failed.json")
	x, _ := e.CheckoutSession()
	y, _ := e.CheckoutSession()
	if x == nil || x == y {
		t.Error("CheckoutSession returned a shared pointer")
	}
	if y == nil {
		t.Fatal("nil session")
	}
	x.LineItems[0].Name = "changed"
	if z, _ := e.CheckoutSession(); z.LineItems[0].Name != "Mug" {
		t.Error("mutation leaked into a later call")
	}
}

func TestAccessorWrongTypes(t *testing.T) {
	cases := []struct {
		name, file, rule, op string
		call                 func(*Event) error
	}{
		{"Refund on charge", "charge_failed.json", "event type is charge.failed, not a refund.* event", "Event.Refund",
			func(e *Event) error { _, err := e.Refund(); return err }},
		{"Refund on checkout", "checkout_failed.json", "event type is checkout.failed, not a refund.* event", "Event.Refund",
			func(e *Event) error { _, err := e.Refund(); return err }},
		{"CheckoutSession on refund", "refund_succeeded.json", "event type is refund.succeeded, not a checkout.* event", "Event.CheckoutSession",
			func(e *Event) error { _, err := e.CheckoutSession(); return err }},
		{"Charge on checkout", "checkout_succeeded.json", "event type is checkout.succeeded, not a charge.* event", "Event.Charge",
			func(e *Event) error { _, err := e.Charge(); return err }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.call(construct(t, c.file))
			e := wantErr(t, err, KindWrongType, c.rule)
			if e.Op != c.op {
				t.Errorf("Op = %q, want %q", e.Op, c.op)
			}
			if !errors.Is(err, ErrWrongType) {
				t.Error("Is(ErrWrongType) false")
			}
			noCanary(t, err)
		})
	}
}

func TestAccessorDecodeErrors(t *testing.T) {
	cases := []struct {
		name, file, old, repl, op, field string
		call                             func(*Event) (any, error)
	}{
		{"refund", "refund_succeeded.json", `"amount": {"value": 103, "currency": "usd"}`,
			`"client_secret": "x_LEAKCANARY", "amount": "oops"`, "webhook.Event.Refund", "amount",
			func(e *Event) (any, error) { r, err := e.Refund(); return r, err }},
		{"checkout", "checkout_succeeded.json", `"amount_total": 1250`, `"amount_total": "oops"`,
			"webhook.Event.CheckoutSession", "amount_total",
			func(e *Event) (any, error) { s, err := e.CheckoutSession(); return s, err }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := replaced(t, c.file, c.old, c.repl)
			ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
			if err != nil {
				t.Fatal(err)
			}
			v, err := c.call(ev)
			if !isNilPtr(v) {
				t.Errorf("value = %v, want nil", v)
			}
			de, ok := errors.AsType[*payonify.DecodeError](err)
			if !ok {
				t.Fatalf("got %T %v", err, err)
			}
			if de.Op != c.op || de.Field != c.field || de.Err == nil || de.Snippet == "" {
				t.Errorf("got %+v", de)
			}
			noCanary(t, err)
			var tb bytes.Buffer
			slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
			if strings.Contains(tb.String(), "LEAKCANARY") {
				t.Error("log leaks the canary")
			}
		})
	}
}

func isNilPtr(v any) bool {
	switch p := v.(type) {
	case *payonify.Refund:
		return p == nil
	case *payonify.CheckoutSession:
		return p == nil
	}
	return false
}
