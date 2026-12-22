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

func readRefundFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "refunds", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func refundFixtures() map[string]Refund {
	return map[string]Refund{
		"mobile_money.json": {
			ID: "re_j4tjfin5hn6qyctsb5rqsco6", Object: "refund",
			Amount: Amount{Value: 9021, Currency: CurrencyUSD}, Created: ts(1746781753),
			Charge: "ch_jy4nesczed5icttce7csk76e", Reason: "not good", Status: RefundStatusProcessing,
			Metadata: Metadata{"order_id": "5"},
			RefundDetails: &RefundDetails{
				Type: PaymentMethodTypeMobileMoney,
				MobileMoney: &RefundMobileMoneyDetails{
					Type: "refund", RefundReference: "TC2025.2345.B23452", OriginalReference: "MP250506.1546.F11307",
					Brand: "EcoCash", CustomerNumber: "772111111", MerchantCode: "019919", MerchantNumber: "783361344",
					MerchantName: "Test Merchant", HeadName: "Company Head Merchant", Network: "Econet",
				},
			},
		},
		"card.json": {
			ID: "re_card0000000000000000001", Object: "refund",
			Amount: Amount{Value: 10000, Currency: CurrencyZWG}, Created: ts(1746781800),
			Charge: "ch_card0000000000000000001", Reason: "duplicate order", Status: RefundStatusSucceeded,
			Metadata: Metadata{},
			RefundDetails: &RefundDetails{
				Type: PaymentMethodTypeCard,
				Card: &RefundCardDetails{
					Brand: "VISA", Last4: "0000", ExpMonth: "12", ExpYear: "2025", Holder: "John Doe", Country: "zw",
					Network: "zimswitch", Funding: "debit", Issuer: "XYZ Bank",
					OriginalReference: "8ac7a4a18f0a6ccf018f0b5178880fc1", RefundReference: "8ac7a4a18f0a6ccf018f0b5290120fd2",
					ThreeDSecure: "authenticated",
				},
			},
		},
		"nulls.json": {
			ID: "re_nulls0000000000000000001", Object: "refund",
			Amount: Amount{Value: 1500, Currency: CurrencyUSD}, Created: ts(1746781900),
			Charge: "ch_omari000000000000000001", Status: RefundStatusSucceeded,
		},
		"failed.json": {
			ID: "re_failed000000000000000001", Object: "refund",
			Amount: Amount{Value: 2500, Currency: CurrencyUSD}, Created: ts(1746782000),
			Charge: "ch_failed000000000000000001", Reason: "customer asked", Status: RefundStatusFailed,
			FailureCode: "insufficient_funds", FailureReason: "The merchant account had too little money",
			RefundDetails: &RefundDetails{
				Type: PaymentMethodTypeMobileMoney,
				MobileMoney: &RefundMobileMoneyDetails{
					Type: "refund", OriginalReference: "MP250506.1546.F11307", Brand: "OneMoney",
					MerchantCode: "019919", MerchantNumber: "783361344", MerchantName: "Test Merchant",
					HeadName: "Company Head Merchant", Network: "Netone",
				},
			},
		},
		"unknown.json": {
			ID: "re_unknown000000000000000001", Object: "refund",
			Amount: Amount{Value: 4200, Currency: CurrencyUSD}, Created: ts(1746782100),
			Charge: "ch_unknown000000000000000001", Reason: "x", Status: "on_hold", Metadata: Metadata{"k": "v"},
			RefundDetails: &RefundDetails{Type: "bank"},
		},
	}
}

func TestRefundFixturesDecode(t *testing.T) {
	for name, want := range refundFixtures() {
		t.Run(name, func(t *testing.T) {
			var got Refund
			if err := decodeJSON(readRefundFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func TestRefundFixturesDecodeStrictly(t *testing.T) {
	for name := range refundFixtures() {
		if name == "unknown.json" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader(readRefundFixture(t, name)))
			dec.DisallowUnknownFields()
			var r Refund
			if err := dec.Decode(&r); err != nil {
				t.Fatalf("a fixture field has no Go field: %v", err)
			}
		})
	}
}

func TestRefundNulls(t *testing.T) {
	var r Refund
	if err := decodeJSON(readRefundFixture(t, "nulls.json"), &r); err != nil {
		t.Fatal(err)
	}
	if r.Reason != "" || r.FailureCode != "" || r.FailureReason != "" {
		t.Errorf("null strings should decode to empty strings: %#v", r)
	}
	if r.RefundDetails != nil || r.LastResponse != nil || r.Metadata != nil {
		t.Errorf("null objects should decode to nil: %#v", r)
	}
}

func TestRefundNullNestedStrings(t *testing.T) {
	var r Refund
	if err := decodeJSON(readRefundFixture(t, "failed.json"), &r); err != nil {
		t.Fatal(err)
	}
	mm := r.RefundDetails.MobileMoney
	if mm.RefundReference != "" || mm.CustomerNumber != "" || r.RefundDetails.Card != nil {
		t.Errorf("nested nulls: %#v", mm)
	}
}

func TestRefundUnknownValues(t *testing.T) {
	var r Refund
	if err := decodeJSON(readRefundFixture(t, "unknown.json"), &r); err != nil {
		t.Fatal(err)
	}
	if r.Status != "on_hold" || r.RefundDetails.Type != "bank" {
		t.Errorf("unknown enum values changed: %q %q", r.Status, r.RefundDetails.Type)
	}
}

// A refund returns what the customer paid, fee included, so it can be more than the charge's amount.
// Nothing in the SDK compares the two.
func TestRefundAmountCanExceedCharge(t *testing.T) {
	var r Refund
	if err := decodeJSON(readRefundFixture(t, "mobile_money.json"), &r); err != nil {
		t.Fatal(err)
	}
	var ch Charge
	if err := decodeJSON(readFixture(t, "full_mobile_money.json"), &ch); err != nil {
		t.Fatal(err)
	}
	if r.Amount.Value != 9021 || ch.Amount.Value != 6896 || r.Amount.Value <= ch.Amount.Value {
		t.Errorf("refund %d, charge %d", r.Amount.Value, ch.Amount.Value)
	}
}

func TestRefundStatusConstValues(t *testing.T) {
	for want, got := range map[string]string{
		"processing": string(RefundStatusProcessing),
		"succeeded":  string(RefundStatusSucceeded),
		"failed":     string(RefundStatusFailed),
	} {
		if got != want {
			t.Errorf("const = %q, want %q", got, want)
		}
	}
}

func TestRefundLogValue(t *testing.T) {
	r := Refund{
		ID: "re_1", Status: RefundStatusFailed, Amount: Amount{Value: 9021, Currency: CurrencyUSD},
		Charge: "ch_1", FailureCode: "insufficient_funds", FailureReason: "REASONCANARY1",
		Reason: "REASONCANARY2", Metadata: Metadata{"k": "METACANARY3"},
		RefundDetails: &RefundDetails{Type: PaymentMethodTypeMobileMoney,
			MobileMoney: &RefundMobileMoneyDetails{CustomerNumber: "NUMBERCANARY4", MerchantName: "NAMECANARY5"}},
	}
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if len(g) == 0 && (a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey) {
			return slog.Attr{}
		}
		return a
	}})).Info("m", "refund", r)
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "refund", &r)
	const want = "refund.id=re_1 refund.status=failed refund.amount=9021 refund.currency=usd refund.charge=ch_1 refund.failure_code=insufficient_funds\n"
	if tb.String() != want {
		t.Errorf("text = %q\nwant   %q", tb.String(), want)
	}
	for _, out := range []string{tb.String(), jb.String()} {
		if strings.Contains(out, "CANARY") {
			t.Errorf("log leaks free text or customer data: %s", out)
		}
	}
	if !strings.Contains(jb.String(), `"amount":9021`) {
		t.Errorf("json = %s", jb.String())
	}
}

// Payonify sends null when the payment went through its own line rather than the merchant's.
func TestNullMerchantFieldsDecodeToEmpty(t *testing.T) {
	const fields = `"merchant_code":null,"merchant_number":null`
	var rd RefundDetails
	if err := decodeJSON([]byte(`{"mobile_money":{`+fields+`}}`), &rd); err != nil {
		t.Fatal(err)
	}
	var ch PaymentMethodDetails
	if err := decodeJSON([]byte(`{"mobile_money":{`+fields+`}}`), &ch); err != nil {
		t.Fatal(err)
	}
	if m := rd.MobileMoney; m == nil || m.MerchantCode != "" || m.MerchantNumber != "" {
		t.Errorf("refund: %+v", m)
	}
	if m := ch.MobileMoney; m == nil || m.MerchantCode != "" || m.MerchantNumber != "" {
		t.Errorf("charge: %+v", m)
	}
}
