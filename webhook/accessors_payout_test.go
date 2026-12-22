package webhook

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
)

func TestPayoutFamilyFixturesDecodeStrictly(t *testing.T) {
	for _, f := range []string{"payout_succeeded.json", "payout_failed.json"} {
		t.Run(f, func(t *testing.T) { strictObject(t, f, new(payonify.Payout)) })
	}
	strictObject(t, "transfer_succeeded.json", new(payonify.Transfer))
	strictObject(t, "reversal_succeeded.json", new(payonify.Reversal))
}

func TestPayoutAccessor(t *testing.T) {
	t.Run("succeeded carries status paid", func(t *testing.T) {
		p, err := construct(t, "payout_succeeded.json").Payout()
		if err != nil || p == nil {
			t.Fatalf("Payout() = %v, %v", p, err)
		}
		if p.ID != "po_test_0010" || p.Object != "payout" || p.Status != payonify.PayoutStatusPaid ||
			p.Amount.Value != 12000 || p.Amount.Currency != "zwg" || p.Description != "Invoice 88" ||
			p.Metadata["invoice"] != "88" || p.FailureCode != "" || p.FailureMessage != "" || p.LastResponse != nil {
			t.Errorf("got %+v", p)
		}
		m := p.DestinationDetails.MobileMoney
		if p.DestinationDetails.Type != "mobile_money" || m == nil || m.Brand != "EcoCash" ||
			m.Reference != "PO-TEST-0010" || m.RecipientNumber != "771111111" {
			t.Errorf("DestinationDetails = %+v", p.DestinationDetails)
		}
	})
	t.Run("failed", func(t *testing.T) {
		p, err := construct(t, "payout_failed.json").Payout()
		if err != nil || p == nil {
			t.Fatalf("Payout() = %v, %v", p, err)
		}
		if p.ID != "po_test_0011" || p.Status != payonify.PayoutStatusFailed || p.Amount.Value != 2500 ||
			p.Amount.Currency != "usd" || p.FailureCode != "insufficient_funds" ||
			p.FailureMessage != "The wallet had too little money" || p.Description != "" || p.LastResponse != nil {
			t.Errorf("got %+v", p)
		}
	})
}

func TestTransferAccessor(t *testing.T) {
	tr, err := construct(t, "transfer_succeeded.json").Transfer()
	if err != nil || tr == nil {
		t.Fatalf("Transfer() = %v, %v", tr, err)
	}
	if tr.ID != "tr_test_0012" || tr.Object != "transfer" || tr.Status != payonify.TransferStatusSucceeded ||
		tr.Amount.Value != 5000 || tr.NetAmount.Value != 4700 || tr.NetAmount.Currency != "zwg" ||
		tr.ApplicationFeeAmount != 300 || tr.Description != "Driver payout" || tr.Metadata["trip"] != "8842" ||
		tr.FailureCode != "" || tr.LastResponse != nil {
		t.Errorf("got %+v", tr)
	}
	if m := tr.DestinationDetails.MobileMoney; m == nil || m.Reference != "TR-TEST-0012" || m.RecipientName != "Test Driver" {
		t.Errorf("DestinationDetails = %+v", tr.DestinationDetails)
	}
}

func TestReversalAccessor(t *testing.T) {
	r, err := construct(t, "reversal_succeeded.json").Reversal()
	if err != nil || r == nil {
		t.Fatalf("Reversal() = %v, %v", r, err)
	}
	if r.ID != "rev_test_0013" || r.Object != "reversal" || r.Status != payonify.ReversalStatusSucceeded ||
		r.Amount.Value != 5000 || r.Amount.Currency != "usd" || r.Payout != "po_test_0010" || r.Transfer != "" ||
		r.Reason != "Order cancelled" || r.FailureCode != "" || r.LastResponse != nil {
		t.Errorf("got %+v", r)
	}
	if m := r.ReversalDetails.MobileMoney; m == nil || m.Reference != "RV-TEST-0013" || m.OriginalReference != "PO-TEST-0010" {
		t.Errorf("ReversalDetails = %+v", r.ReversalDetails)
	}
}

func TestPayoutFamilyFreshValues(t *testing.T) {
	p := construct(t, "payout_failed.json")
	a, _ := p.Payout()
	b, _ := p.Payout()
	if a == nil || b == nil || a == b {
		t.Error("Payout returned a shared or nil pointer")
	}
	tr := construct(t, "transfer_succeeded.json")
	c, _ := tr.Transfer()
	d, _ := tr.Transfer()
	if c == nil || d == nil || c == d {
		t.Error("Transfer returned a shared or nil pointer")
	}
	r := construct(t, "reversal_succeeded.json")
	e, _ := r.Reversal()
	f, _ := r.Reversal()
	if e == nil || f == nil || e == f {
		t.Error("Reversal returned a shared or nil pointer")
	}
}

func TestPayoutFamilyWrongTypes(t *testing.T) {
	cases := []struct {
		name, file, rule, op string
		call                 func(*Event) error
	}{
		{"Payout on transfer", "transfer_succeeded.json", "event type is transfer.succeeded, not a payout.* event", "Event.Payout",
			func(e *Event) error { _, err := e.Payout(); return err }},
		{"Transfer on payout", "payout_succeeded.json", "event type is payout.succeeded, not a transfer.* event", "Event.Transfer",
			func(e *Event) error { _, err := e.Transfer(); return err }},
		{"Reversal on charge", "charge_failed.json", "event type is charge.failed, not a reversal.* event", "Event.Reversal",
			func(e *Event) error { _, err := e.Reversal(); return err }},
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

func TestPayoutFamilyDecodeErrors(t *testing.T) {
	cases := []struct {
		name, file, old, op string
		call                func(*Event) (bool, error) // reports whether the value was nil
	}{
		{"payout", "payout_succeeded.json", `"amount": {"value": 12000, "currency": "zwg"}`, "webhook.Event.Payout",
			func(e *Event) (bool, error) { v, err := e.Payout(); return v == nil, err }},
		{"transfer", "transfer_succeeded.json", `"amount": {"value": 5000, "currency": "zwg"}`, "webhook.Event.Transfer",
			func(e *Event) (bool, error) { v, err := e.Transfer(); return v == nil, err }},
		{"reversal", "reversal_succeeded.json", `"amount": {"value": 5000, "currency": "usd"}`, "webhook.Event.Reversal",
			func(e *Event) (bool, error) { v, err := e.Reversal(); return v == nil, err }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := replaced(t, c.file, c.old, `"client_secret": "x_LEAKCANARY", "amount": "oops"`)
			ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
			if err != nil {
				t.Fatal(err)
			}
			isNil, err := c.call(ev)
			if !isNil {
				t.Error("value is not nil")
			}
			de, ok := errors.AsType[*payonify.DecodeError](err)
			if !ok {
				t.Fatalf("got %T %v", err, err)
			}
			if de.Op != c.op || de.Field != "amount" || de.Err == nil || de.Snippet == "" {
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
