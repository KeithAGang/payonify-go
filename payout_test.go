package payonify

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readPayoutFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "payouts", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func payoutFixtures() map[string]Payout {
	ecocash := func(ref, name, channel, number string) *PayoutDestinationDetails {
		return &PayoutDestinationDetails{Type: PaymentMethodTypeMobileMoney, MobileMoney: &PayoutMobileMoneyDetails{
			Brand: "EcoCash", Reference: ref, RecipientNumber: number, RecipientName: name, ChannelNumber: channel, Network: "Econet",
		}}
	}
	return map[string]Payout{
		"pending.json": {
			ID: "po_pending000000000000000001", Object: "payout", Amount: Amount{Value: 5000, Currency: CurrencyUSD},
			Created: ts(1746702317), Status: PayoutStatusPending, Description: "Monthly salary payment",
			Metadata: Metadata{"employee_id": "12345"}, DestinationDetails: ecocash("", "", "", "772111111"),
		},
		"paid.json": {
			ID: "po_paid0000000000000000001", Object: "payout", Amount: Amount{Value: 12000, Currency: CurrencyZWG},
			Created: ts(1746702400), Status: PayoutStatusPaid, Description: "Invoice 88",
			Metadata:           Metadata{"invoice": "88", "batch": "7"},
			DestinationDetails: ecocash("PO250508.1200.A00001", "John Doe", "789643586", "772111111"),
		},
		"failed.json": {
			ID: "po_failed000000000000000001", Object: "payout", Amount: Amount{Value: 2500, Currency: CurrencyUSD},
			Created: ts(1746702500), Status: PayoutStatusFailed, Metadata: Metadata{},
			DestinationDetails: ecocash("", "", "789643586", "772111113"),
			FailureCode:        "insufficient_funds", FailureMessage: "The B2C wallet had too little money",
		},
		"metadata_empty.json": {
			ID: "po_empty0000000000000000001", Object: "payout", Amount: Amount{Value: 100, Currency: CurrencyUSD},
			Created: ts(1746702600), Status: PayoutStatusPending, Metadata: Metadata{},
		},
		"unknown.json": {
			ID: "po_unknown000000000000000001", Object: "payout", Amount: Amount{Value: 4200, Currency: CurrencyUSD},
			Livemode: true, Created: ts(1746702700), Status: "on_hold", Description: "x", Metadata: Metadata{"k": "v"},
			DestinationDetails: &PayoutDestinationDetails{Type: "bank"},
		},
	}
}

func TestPayoutFixturesDecode(t *testing.T) {
	for name, want := range payoutFixtures() {
		t.Run(name, func(t *testing.T) {
			var got Payout
			if err := decodeJSON(readPayoutFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func TestPayoutFixturesDecodeStrictly(t *testing.T) {
	for name := range payoutFixtures() {
		if name == "unknown.json" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader(readPayoutFixture(t, name)))
			dec.DisallowUnknownFields()
			var p Payout
			if err := dec.Decode(&p); err != nil {
				t.Fatalf("a fixture field has no Go field: %v", err)
			}
		})
	}
	for _, name := range []string{"validate_ok.json", "validate_nulls.json"} {
		t.Run(name, func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader(readPayoutFixture(t, name)))
			dec.DisallowUnknownFields()
			var r RecipientCheck
			if err := dec.Decode(&r); err != nil {
				t.Fatalf("a fixture field has no Go field: %v", err)
			}
		})
	}
}

func TestPayoutMetadataEmptyIsNotNil(t *testing.T) {
	var p Payout
	if err := decodeJSON(readPayoutFixture(t, "metadata_empty.json"), &p); err != nil {
		t.Fatal(err)
	}
	if p.Metadata == nil || len(p.Metadata) != 0 || p.DestinationDetails != nil || p.Description != "" {
		t.Errorf("metadata {} must decode to an empty non-nil map, nulls to zero values: %#v", p)
	}
}

func TestPayoutNullNestedStrings(t *testing.T) {
	var p Payout
	if err := decodeJSON(readPayoutFixture(t, "pending.json"), &p); err != nil {
		t.Fatal(err)
	}
	mm := p.DestinationDetails.MobileMoney
	if mm.Reference != "" || mm.RecipientName != "" || mm.ChannelNumber != "" || p.FailureCode != "" || p.FailureMessage != "" {
		t.Errorf("nulls should decode to empty strings: %#v", mm)
	}
}

func TestPayoutFailureMessageDecodes(t *testing.T) {
	var p Payout
	if err := decodeJSON(readPayoutFixture(t, "failed.json"), &p); err != nil {
		t.Fatal(err)
	}
	if p.FailureCode != "insufficient_funds" || p.FailureMessage != "The B2C wallet had too little money" {
		t.Errorf("failure = %q %q", p.FailureCode, p.FailureMessage)
	}
}

func TestPayoutUnknownValues(t *testing.T) {
	var p Payout
	if err := decodeJSON(readPayoutFixture(t, "unknown.json"), &p); err != nil {
		t.Fatal(err)
	}
	if p.Status != "on_hold" || p.DestinationDetails.Type != "bank" || !bool(p.Livemode) {
		t.Errorf("unknown values changed: %q %q %v", p.Status, p.DestinationDetails.Type, p.Livemode)
	}
}

func TestRecipientCheckDecode(t *testing.T) {
	for name, want := range map[string]RecipientCheck{
		"validate_ok.json": {Valid: true, Recipient: &Recipient{FirstName: "John", LastName: "Doe",
			AccountStatus: "active", MobileNumber: "772111111"}},
		"validate_nulls.json": {Valid: true, Recipient: &Recipient{AccountStatus: "inactive"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got RecipientCheck
			if err := decodeJSON(readPayoutFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func TestPayoutStatusConstValues(t *testing.T) {
	for want, got := range map[string]string{
		"pending": string(PayoutStatusPending),
		"paid":    string(PayoutStatusPaid),
		"failed":  string(PayoutStatusFailed),
	} {
		if got != want {
			t.Errorf("const = %q, want %q", got, want)
		}
	}
}

func logText(v any, key string) (text, jsonOut string) {
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if len(g) == 0 && (a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey) {
			return slog.Attr{}
		}
		return a
	}})).Info("m", key, v)
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", key, v)
	return tb.String(), jb.String()
}

func TestPayoutLogValue(t *testing.T) {
	p := Payout{
		ID: "po_1", Status: PayoutStatusFailed, Amount: Amount{Value: 2500, Currency: CurrencyUSD}, Livemode: false,
		FailureCode: "insufficient_funds", FailureMessage: "MESSAGECANARY1",
		Description: "DESCCANARY2", Metadata: Metadata{"k": "METACANARY3"},
		DestinationDetails: &PayoutDestinationDetails{Type: PaymentMethodTypeMobileMoney,
			MobileMoney: &PayoutMobileMoneyDetails{RecipientNumber: "NUMBERCANARY4", RecipientName: "NAMECANARY5"}},
	}
	text, js := logText(p, "payout")
	const want = "payout.id=po_1 payout.status=failed payout.amount=2500 payout.currency=usd payout.livemode=false payout.failure_code=insufficient_funds\n"
	if text != want {
		t.Errorf("text = %q\nwant   %q", text, want)
	}
	_, js2 := logText(&p, "payout")
	for _, out := range []string{text, js, js2} {
		if strings.Contains(out, "CANARY") {
			t.Errorf("log leaks recipient data: %s", out)
		}
	}
	if !strings.Contains(js, `"amount":2500`) || !strings.Contains(js, `"livemode":false`) {
		t.Errorf("json = %s", js)
	}
}

func TestRecipientCheckLogValue(t *testing.T) {
	r := RecipientCheck{Valid: true, Recipient: &Recipient{FirstName: "FIRSTCANARY", LastName: "LASTCANARY",
		AccountStatus: "active", MobileNumber: "NUMBERCANARY"}}
	text, js := logText(r, "check")
	const want = "check.valid=true check.account_status=active\n"
	if text != want {
		t.Errorf("text = %q\nwant   %q", text, want)
	}
	for _, out := range []string{text, js} {
		if strings.Contains(out, "CANARY") {
			t.Errorf("log leaks recipient data: %s", out)
		}
	}
	text, _ = logText(RecipientCheck{Valid: true}, "check")
	if text != "check.valid=true check.account_status=\n" && text != "check.valid=true check.account_status=\"\"\n" {
		t.Errorf("no recipient: %q", text)
	}
}
