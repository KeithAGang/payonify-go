package payonify

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readTransferFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "transfers", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func transferFixtures() map[string]Transfer {
	ecocash := func(ref, name, number string) *TransferDestinationDetails {
		return &TransferDestinationDetails{Type: "mobile_money", MobileMoney: &TransferMobileMoneyDetails{
			Brand: "EcoCash", Reference: ref, RecipientNumber: number, RecipientName: name, Network: "Econet",
		}}
	}
	return map[string]Transfer{
		"pending.json": {
			ID: "tr_pending000000000000000001", Object: "transfer", Amount: Amount{Value: 5000, Currency: CurrencyUSD},
			NetAmount: Amount{Value: 5000, Currency: CurrencyUSD}, ApplicationFeeAmount: 500,
			Description: "Driver payout - trip 8841", Status: TransferStatusPending, Created: ts(1763144144),
			DestinationDetails: ecocash("", "", "772111111"),
		},
		"succeeded.json": {
			ID: "tr_succeeded0000000000000001", Object: "transfer", Amount: Amount{Value: 5000, Currency: CurrencyZWG},
			NetAmount: Amount{Value: 4700, Currency: CurrencyZWG}, ApplicationFeeAmount: 500,
			Description: "Driver payout - trip 8842", Status: TransferStatusSucceeded, Created: ts(1763144200),
			DestinationDetails: ecocash("MS260628.1203.C56125", "John Doe", "772111111"),
		},
		"failed.json": {
			ID: "tr_failed00000000000000001", Object: "transfer", Amount: Amount{Value: 2500, Currency: CurrencyUSD},
			NetAmount: Amount{Value: 2500, Currency: CurrencyUSD}, Status: TransferStatusFailed, Created: ts(1763144300),
			DestinationDetails: ecocash("", "", "772111113"),
			FailureCode:        "gateway_error", FailureMessage: "The provider could not complete the transfer",
		},
		"details_null.json": {
			ID: "tr_nulls000000000000000001", Object: "transfer", Amount: Amount{Value: 100, Currency: CurrencyUSD},
			NetAmount: Amount{Value: 100, Currency: CurrencyUSD}, Status: TransferStatusPending, Created: ts(1763144400),
		},
		"unknown.json": {
			ID: "tr_unknown00000000000000001", Object: "transfer", Amount: Amount{Value: 4200, Currency: CurrencyUSD},
			NetAmount: Amount{Value: 4000, Currency: CurrencyUSD}, ApplicationFeeAmount: 100, Description: "x",
			Status: "on_hold", Livemode: true, Created: ts(1763144500),
			DestinationDetails: &TransferDestinationDetails{Type: "bank"},
		},
	}
}

func TestTransferFixturesDecode(t *testing.T) {
	for name, want := range transferFixtures() {
		t.Run(name, func(t *testing.T) {
			var got Transfer
			if err := decodeJSON(readTransferFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func strictDecodeFixture(t *testing.T, raw []byte, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("a fixture field has no Go field: %v", err)
	}
}

func TestTransferFixturesDecodeStrictly(t *testing.T) {
	for name := range transferFixtures() {
		if name == "unknown.json" {
			continue
		}
		t.Run(name, func(t *testing.T) { strictDecodeFixture(t, readTransferFixture(t, name), new(Transfer)) })
	}
	t.Run("balance.json", func(t *testing.T) { strictDecodeFixture(t, readTransferFixture(t, "balance.json"), new(RelayBalance)) })
	t.Run("validate_ok.json", func(t *testing.T) {
		strictDecodeFixture(t, readTransferFixture(t, "validate_ok.json"), new(RecipientCheck))
	})
}

func TestTransferNullsDecodeToZeroValues(t *testing.T) {
	var tr Transfer
	if err := decodeJSON(readTransferFixture(t, "details_null.json"), &tr); err != nil {
		t.Fatal(err)
	}
	if tr.DestinationDetails != nil || tr.Metadata != nil || tr.Description != "" || tr.FailureCode != "" || tr.FailureMessage != "" {
		t.Errorf("nulls should decode to zero values: %#v", tr)
	}
	if err := decodeJSON(readTransferFixture(t, "pending.json"), &tr); err != nil {
		t.Fatal(err)
	}
	if mm := tr.DestinationDetails.MobileMoney; mm.Reference != "" || mm.RecipientName != "" {
		t.Errorf("null reference and name should be empty: %#v", mm)
	}
}

func TestTransferNetAmountDiffersFromAmount(t *testing.T) {
	var tr Transfer
	if err := decodeJSON(readTransferFixture(t, "succeeded.json"), &tr); err != nil {
		t.Fatal(err)
	}
	if tr.Amount.Value != 5000 || tr.NetAmount.Value != 4700 || tr.ApplicationFeeAmount != 500 {
		t.Errorf("amount %v net %v fee %v", tr.Amount, tr.NetAmount, tr.ApplicationFeeAmount)
	}
}

func TestTransferUnknownValues(t *testing.T) {
	var tr Transfer
	if err := decodeJSON(readTransferFixture(t, "unknown.json"), &tr); err != nil {
		t.Fatal(err)
	}
	if tr.Status != "on_hold" || tr.DestinationDetails.Type != "bank" || !bool(tr.Livemode) {
		t.Errorf("unknown values changed: %q %q %v", tr.Status, tr.DestinationDetails.Type, tr.Livemode)
	}
}

func TestRelayBalanceDecode(t *testing.T) {
	var b RelayBalance
	if err := decodeJSON(readTransferFixture(t, "balance.json"), &b); err != nil {
		t.Fatal(err)
	}
	want := RelayBalance{Object: "balance", Balances: []RelayBalancePool{
		{Provider: "ecocash", Currency: CurrencyUSD, Available: 12000, Pending: 3000, Reserved: 0},
		{Provider: "ecocash", Currency: CurrencyZWG, Available: 450000, Pending: 0, Reserved: 2500},
	}}
	if !reflect.DeepEqual(b, want) {
		t.Errorf("got  %#v\nwant %#v", b, want)
	}
}

func TestTransferStatusConstValues(t *testing.T) {
	for want, got := range map[string]string{
		"pending":   string(TransferStatusPending),
		"succeeded": string(TransferStatusSucceeded),
		"failed":    string(TransferStatusFailed),
	} {
		if got != want {
			t.Errorf("const = %q, want %q", got, want)
		}
	}
}

func TestTransferLogValue(t *testing.T) {
	tr := Transfer{
		ID: "tr_1", Status: TransferStatusFailed, Amount: Amount{Value: 5000, Currency: CurrencyUSD},
		NetAmount: Amount{Value: 4700, Currency: CurrencyUSD}, ApplicationFeeAmount: 500, Livemode: false,
		FailureCode: "gateway_error", FailureMessage: "MESSAGECANARY1",
		Description: "DESCCANARY2", Metadata: Metadata{"k": "METACANARY3"},
		DestinationDetails: &TransferDestinationDetails{Type: "mobile_money",
			MobileMoney: &TransferMobileMoneyDetails{RecipientNumber: "NUMBERCANARY4", RecipientName: "NAMECANARY5"}},
	}
	text, js := logText(tr, "transfer")
	const want = "transfer.id=tr_1 transfer.status=failed transfer.amount=5000 transfer.net_amount=4700 " +
		"transfer.application_fee_amount=500 transfer.currency=usd transfer.livemode=false transfer.failure_code=gateway_error\n"
	if text != want {
		t.Errorf("text = %q\nwant   %q", text, want)
	}
	_, js2 := logText(&tr, "transfer")
	for _, out := range []string{text, js, js2} {
		if strings.Contains(out, "CANARY") {
			t.Errorf("log leaks recipient data: %s", out)
		}
	}
	if !strings.Contains(js, `"net_amount":4700`) || !strings.Contains(js, `"livemode":false`) {
		t.Errorf("json = %s", js)
	}
}

func TestRelayBalanceLogValue(t *testing.T) {
	b := RelayBalance{Object: "balance", Balances: []RelayBalancePool{
		{Provider: "ecocash", Currency: CurrencyUSD, Available: 12000, Pending: 3000, Reserved: 0},
		{Provider: "ecocash", Currency: CurrencyZWG, Available: 450000, Pending: 0, Reserved: 2500},
	}}
	text, js := logText(b, "balance")
	const want = "balance.pools.0.provider=ecocash balance.pools.0.currency=usd balance.pools.0.available=12000 " +
		"balance.pools.0.pending=3000 balance.pools.0.reserved=0 balance.pools.1.provider=ecocash " +
		"balance.pools.1.currency=zwg balance.pools.1.available=450000 balance.pools.1.pending=0 balance.pools.1.reserved=2500\n"
	if text != want {
		t.Errorf("text = %q\nwant   %q", text, want)
	}
	if !strings.Contains(js, `"available":12000`) {
		t.Errorf("json = %s", js)
	}
	if text, _ := logText(RelayBalance{}, "balance"); text != "balance=\n" && text != "" {
		t.Logf("empty balance logs %q", text)
	}
}
