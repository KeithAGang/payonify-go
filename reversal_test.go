package payonify

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readReversalFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "reversals", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func reversalFixtures() map[string]Reversal {
	details := func(orig, ref, number, name string) *ReversalDetails {
		return &ReversalDetails{Type: "mobile_money", MobileMoney: &ReversalMobileMoneyDetails{
			Brand: "EcoCash", OriginalReference: orig, Reference: ref, CustomerNumber: number, CustomerName: name, Network: "Econet",
		}}
	}
	return map[string]Reversal{
		"payout_processing.json": {
			ID: "rev_processing0000000000001", Object: "reversal", Amount: Amount{Value: 5000, Currency: CurrencyUSD},
			Payout: "po_paid00000000000000000001", Status: ReversalStatusProcessing, Reason: "Order cancelled by the customer",
			ReversalDetails: details("CP260905.2255.T6355636", "", "772111111", "John Doe"), Created: ts(1763144144),
		},
		"transfer_succeeded.json": {
			ID: "rev_succeeded0000000000001", Object: "reversal", Amount: Amount{Value: 4700, Currency: CurrencyZWG},
			Transfer: "tr_succeeded0000000000000001", Status: ReversalStatusSucceeded, Reason: "Order cancelled by the customer",
			ReversalDetails: details("CP260905.2255.T6355636", "TC260905.2257.T6355638", "772111111", "John Doe"), Created: ts(1763144200),
		},
		"failed.json": {
			ID: "rev_failed00000000000000001", Object: "reversal", Amount: Amount{Value: 2500, Currency: CurrencyUSD},
			Payout: "po_paid00000000000000000002", Status: ReversalStatusFailed,
			ReversalDetails: details("", "", "772111111", ""), Created: ts(1763144300),
			FailureCode: "gateway_error", FailureMessage: "The provider could not complete the reversal",
		},
		"details_null.json": {
			ID: "rev_nulls000000000000000001", Object: "reversal", Amount: Amount{Value: 100, Currency: CurrencyUSD},
			Payout: "po_paid00000000000000000003", Status: ReversalStatusProcessing, Created: ts(1763144400),
		},
		"unknown.json": {
			ID: "rev_unknown00000000000000001", Object: "reversal", Amount: Amount{Value: 4200, Currency: CurrencyUSD},
			Transfer: "tr_x", Status: "on_hold", Reason: "x", Livemode: true, Created: ts(1763144500),
			ReversalDetails: &ReversalDetails{Type: "bank"},
		},
	}
}

func TestReversalFixturesDecode(t *testing.T) {
	for name, want := range reversalFixtures() {
		t.Run(name, func(t *testing.T) {
			var got Reversal
			if err := decodeJSON(readReversalFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func TestReversalFixturesDecodeStrictly(t *testing.T) {
	for name := range reversalFixtures() {
		if name == "unknown.json" {
			continue
		}
		t.Run(name, func(t *testing.T) { strictDecodeFixture(t, readReversalFixture(t, name), new(Reversal)) })
	}
}

func TestReversalNullsDecodeToZeroValues(t *testing.T) {
	var r Reversal
	if err := decodeJSON(readReversalFixture(t, "details_null.json"), &r); err != nil {
		t.Fatal(err)
	}
	if r.ReversalDetails != nil || r.Reason != "" || r.FailureCode != "" || r.FailureMessage != "" || r.Transfer != "" {
		t.Errorf("nulls and absent fields should decode to zero values: %#v", r)
	}
	if err := decodeJSON(readReversalFixture(t, "payout_processing.json"), &r); err != nil {
		t.Fatal(err)
	}
	if mm := r.ReversalDetails.MobileMoney; mm.Reference != "" {
		t.Errorf("null reference should be empty: %#v", mm)
	}
}

func TestReversalUnknownValues(t *testing.T) {
	var r Reversal
	if err := decodeJSON(readReversalFixture(t, "unknown.json"), &r); err != nil {
		t.Fatal(err)
	}
	if r.Status != "on_hold" || r.ReversalDetails.Type != "bank" || !bool(r.Livemode) {
		t.Errorf("unknown values changed: %q %q %v", r.Status, r.ReversalDetails.Type, r.Livemode)
	}
}

func TestReversalStatusConstValues(t *testing.T) {
	for want, got := range map[string]string{
		"processing": string(ReversalStatusProcessing),
		"succeeded":  string(ReversalStatusSucceeded),
		"failed":     string(ReversalStatusFailed),
	} {
		if got != want {
			t.Errorf("const = %q, want %q", got, want)
		}
	}
}

func TestReversalLogValue(t *testing.T) {
	r := Reversal{
		ID: "rev_1", Status: ReversalStatusFailed, Amount: Amount{Value: 4700, Currency: CurrencyUSD},
		Payout: "po_1", Transfer: "tr_1", FailureCode: "gateway_error", FailureMessage: "MESSAGECANARY1",
		Reason:          "REASONCANARY2",
		ReversalDetails: &ReversalDetails{Type: "mobile_money", MobileMoney: &ReversalMobileMoneyDetails{CustomerNumber: "NUMBERCANARY3", CustomerName: "NAMECANARY4"}},
	}
	text, js := logText(r, "reversal")
	const want = "reversal.id=rev_1 reversal.status=failed reversal.amount=4700 reversal.currency=usd reversal.payout=po_1 " +
		"reversal.transfer=tr_1 reversal.livemode=false reversal.failure_code=gateway_error\n"
	if text != want {
		t.Errorf("text = %q\nwant   %q", text, want)
	}
	_, js2 := logText(&r, "reversal")
	for _, out := range []string{text, js, js2} {
		if strings.Contains(out, "CANARY") {
			t.Errorf("log leaks customer data: %s", out)
		}
	}
	if !strings.Contains(js, `"amount":4700`) || !strings.Contains(js, `"livemode":false`) {
		t.Errorf("json = %s", js)
	}
}
