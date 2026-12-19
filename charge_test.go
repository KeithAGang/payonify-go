package payonify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func ts(sec int64) Timestamp { return Timestamp{time.Unix(sec, 0).UTC()} }

func tsp(sec int64) *Timestamp { t := ts(sec); return &t }

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "charges", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func chargeFixtures() map[string]Charge {
	return map[string]Charge{
		"full_mobile_money.json": {
			ID: "ch_qtagfvjjpm3bja3fkekgm5u7", Object: "charge",
			Amount: Amount{Value: 6896, Currency: CurrencyUSD}, Livemode: false, Created: ts(1746702317), Paid: true,
			Metadata:      Metadata{"order_description": "Ergonomic Fresh Mouse", "order_id": "5"},
			ClientSecret:  "ch_qtagfvjjpm3bja3fkekgm5u7_secret_4qx6i4xj7rwuypu3gfbdpem5vyg645lu",
			PaymentMethod: PaymentMethodTypeMobileMoney, Description: "Awesome Cotton Gloves",
			ReceiptEmail: "Jefferey50@yahoo.com", ReturnURL: "http://kaden.name", StatementDescriptor: "directional",
			Shipping: &Shipping{
				Name: "Lelah", Carrier: "Fedex", TrackingNumber: "rzn1ip1xhlssc65zum9m", Phone: "759.728.6676 x259",
				Address: Address{Line1: "2245 Rosanna Creek", Line2: "Apt. 408", City: "Port Jerryburgh", Province: "North Dakota", Country: "ZW"},
			},
			RefundReference: "re_abc123", Status: ChargeStatusCancelled,
			FailureCode: "insufficient_funds", FailureReason: "The customer had too little money",
			CancelledAt: tsp(1746702999), CancellationReason: CancellationReasonRequestedByCustomer,
			PaymentMethodDetails: &PaymentMethodDetails{
				Type: PaymentMethodTypeMobileMoney,
				MobileMoney: &MobileMoneyDetails{
					Brand: "EcoCash", Reference: "MP250101.1234.A12345", CustomerNumber: "772111111",
					MerchantCode: "019919", MerchantNumber: "783361344", MerchantName: "Test Merchant",
					HeadName: "Company Head Merchant", Type: "c2b", Network: "Econet",
				},
			},
		},
		"innbucks_payment_code.json": {
			ID: "ch_innbucks00000000000000001", Object: "charge",
			Amount: Amount{Value: 1500, Currency: CurrencyUSD}, Created: ts(1794321000),
			ClientSecret: "ch_innbucks00000000000000001_secret_aaaa", PaymentMethod: PaymentMethodTypeMobileMoney,
			Status: ChargeStatusRequiresAuthorization,
			PaymentMethodDetails: &PaymentMethodDetails{
				Type: PaymentMethodTypeMobileMoney,
				MobileMoney: &MobileMoneyDetails{
					Brand: "InnBucks", CustomerNumber: "772111111", Type: "c2b", Network: "InnBucks",
					PaymentCode: &PaymentCode{
						Value: "123456789", QRImage: "data:image/png;base64,iVBORw0KGgo=",
						AppURL: "innbucks://pay?code=123456789", ExpiresAt: ts(1794321112),
					},
				},
			},
		},
		"omari_otp.json": {
			ID: "ch_omari000000000000000001", Object: "charge",
			Amount: Amount{Value: 2500, Currency: CurrencyZWG}, Livemode: true, Created: ts(1794321000), Metadata: Metadata{},
			ClientSecret: "ch_omari000000000000000001_secret_bbbb", PaymentMethod: PaymentMethodTypeMobileMoney,
			Status: ChargeStatusRequiresAuthorization,
			PaymentMethodDetails: &PaymentMethodDetails{
				Type: PaymentMethodTypeMobileMoney,
				MobileMoney: &MobileMoneyDetails{
					Brand: "O'mari", CustomerNumber: "772111111", Type: "c2b", Network: "O'mari",
					OTP: &OTP{Reference: "OTP123456", SentAt: ts(1794321112)},
				},
			},
		},
		"card.json": {
			ID: "ch_card0000000000000000001", Object: "charge",
			Amount: Amount{Value: 10000, Currency: CurrencyUSD}, Created: ts(1746702317), Paid: true,
			ClientSecret: "ch_card0000000000000000001_secret_cccc", PaymentMethod: PaymentMethodTypeCard,
			Status: ChargeStatusSucceeded,
			PaymentMethodDetails: &PaymentMethodDetails{
				Type: PaymentMethodTypeCard,
				Card: &CardDetails{
					Brand: "VISA", Last4: "0000", ExpMonth: "12", ExpYear: "2025", Holder: "John Doe", Country: "zw",
					Network: "zimswitch", Funding: "debit", Issuer: "XYZ Bank", ThreeDSecure: "authenticated",
					Reference: "8ac7a4a18f0a6ccf018f0b5178880fc1", CustomerEmail: "customer@example.com",
				},
			},
		},
		"nulls.json": {
			ID: "ch_nulls0000000000000000001", Object: "charge",
			Amount: Amount{Value: 100, Currency: CurrencyUSD}, Created: ts(1746702317),
			Status: ChargeStatusRequiresPaymentMethod,
		},
		"unknown.json": {
			ID: "ch_unknown000000000000000001", Object: "charge",
			Amount: Amount{Value: 4200, Currency: CurrencyUSD}, Livemode: false, Created: ts(1746702317), Paid: true,
			Metadata:      Metadata{"k": "v"},
			ClientSecret:  "ch_unknown000000000000000001_secret_dddd",
			PaymentMethod: "bank", Status: "on_hold", CancelledAt: tsp(1746702400), CancellationReason: "expired",
			PaymentMethodDetails: &PaymentMethodDetails{Type: "bank"},
		},
	}
}

func TestChargeFixturesDecode(t *testing.T) {
	for name, want := range chargeFixtures() {
		t.Run(name, func(t *testing.T) {
			var got Charge
			if err := decodeJSON(readFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func TestChargeFixturesDecodeStrictly(t *testing.T) {
	for name := range chargeFixtures() {
		if name == "unknown.json" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader(readFixture(t, name)))
			dec.DisallowUnknownFields()
			var c Charge
			if err := dec.Decode(&c); err != nil {
				t.Fatalf("a fixture field has no Go field: %v", err)
			}
		})
	}
}

func TestChargeNulls(t *testing.T) {
	var c Charge
	if err := decodeJSON(readFixture(t, "nulls.json"), &c); err != nil {
		t.Fatal(err)
	}
	if c.Description != "" || c.ReceiptEmail != "" || c.ReturnURL != "" || c.StatementDescriptor != "" ||
		c.RefundReference != "" || c.FailureCode != "" || c.FailureReason != "" || c.CancellationReason != "" ||
		c.PaymentMethod != "" || c.ClientSecret != "" {
		t.Errorf("null strings should decode to empty strings: %#v", c)
	}
	if c.Shipping != nil || c.CancelledAt != nil || c.PaymentMethodDetails != nil || c.LastResponse != nil {
		t.Errorf("null objects should decode to nil pointers: %#v", c)
	}
	if c.Metadata != nil {
		t.Errorf("Metadata = %#v, want nil", c.Metadata)
	}
	if c.Paid || c.Livemode {
		t.Errorf("Paid = %v, Livemode = %v, want false", c.Paid, c.Livemode)
	}
}

func TestChargeUnknownValues(t *testing.T) {
	var c Charge
	if err := decodeJSON(readFixture(t, "unknown.json"), &c); err != nil {
		t.Fatal(err)
	}
	if c.Status != "on_hold" || c.CancellationReason != "expired" || c.PaymentMethod != "bank" ||
		c.PaymentMethodDetails.Type != "bank" {
		t.Errorf("unknown enum values changed: %q %q %q", c.Status, c.CancellationReason, c.PaymentMethod)
	}
	if !c.Paid || c.Livemode {
		t.Errorf("Paid = %v (from \"true\"), Livemode = %v (from false)", c.Paid, c.Livemode)
	}
}

func TestEnumConstValues(t *testing.T) {
	for want, got := range map[string]string{
		"requires_payment_method": string(ChargeStatusRequiresPaymentMethod),
		"requires_confirmation":   string(ChargeStatusRequiresConfirmation),
		"requires_authorization":  string(ChargeStatusRequiresAuthorization),
		"processing":              string(ChargeStatusProcessing),
		"pending":                 string(ChargeStatusPending),
		"succeeded":               string(ChargeStatusSucceeded),
		"failed":                  string(ChargeStatusFailed),
		"cancelled":               string(ChargeStatusCancelled),
		"duplicate":               string(CancellationReasonDuplicate),
		"fraudulent":              string(CancellationReasonFraudulent),
		"abandoned":               string(CancellationReasonAbandoned),
		"requested_by_customer":   string(CancellationReasonRequestedByCustomer),
		"mobile_money":            string(PaymentMethodTypeMobileMoney),
		"card":                    string(PaymentMethodTypeCard),
	} {
		if got != want {
			t.Errorf("const = %q, want %q", got, want)
		}
	}
}

const canary = "CSCANARY7d41e"

func TestClientSecretNeverPrints(t *testing.T) {
	cs := ClientSecret(canary)
	ch := Charge{ID: "ch_1", ClientSecret: cs, Amount: Amount{Value: 5, Currency: CurrencyUSD}}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		for name, v := range map[string]any{"ClientSecret": cs, "Charge": ch, "*Charge": &ch} {
			out := fmt.Sprintf(verb, v)
			if strings.Contains(out, canary) {
				t.Errorf("%s of %s leaks the secret: %s", verb, name, out)
			}
		}
	}
	if got := fmt.Sprintf("%v", cs); got != "[redacted]" {
		t.Errorf("%%v of ClientSecret = %q", got)
	}
	if got := fmt.Sprintf("%#v", cs); got != "[redacted]" {
		t.Errorf("%%#v of ClientSecret = %q", got)
	}
	for _, v := range []any{ch, &ch, cs} {
		var tb, jb bytes.Buffer
		slog.New(slog.NewTextHandler(&tb, nil)).Info("m", slog.Any("charge", v), slog.Any("cs", ch.ClientSecret))
		slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", slog.Any("charge", v), slog.Any("cs", ch.ClientSecret))
		for _, out := range []string{tb.String(), jb.String()} {
			if strings.Contains(out, canary) {
				t.Errorf("slog output leaks the secret: %s", out)
			}
		}
	}
	if string(ch.ClientSecret) != canary {
		t.Errorf("string(ClientSecret) = %q", string(ch.ClientSecret))
	}
	b, err := encodeJSON(ch)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"client_secret":"`+canary+`"`) {
		t.Errorf("encodeJSON(Charge) = %s, want the real client secret", b)
	}
	b, err = encodeJSON(cs)
	if err != nil || string(b) != `"`+canary+`"` {
		t.Errorf("encodeJSON(ClientSecret) = %s, %v", b, err)
	}
}

// fillStrings sets every string in v to a distinct canary and returns canary by field path.
func fillStrings(v reflect.Value, path string, out map[string]string) {
	switch v.Kind() {
	case reflect.String:
		c := fmt.Sprintf("FIELDCANARY%02d", len(out))
		out[path] = c
		v.SetString(c)
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fillStrings(v.Elem(), path, out)
	case reflect.Map:
		c := fmt.Sprintf("FIELDCANARY%02d", len(out))
		out[path] = c
		v.Set(reflect.ValueOf(Metadata{c: c}))
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[Timestamp]() || v.Type() == reflect.TypeFor[LastResponse]() {
			return
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				fillStrings(v.Field(i), path+"."+f.Name, out)
			}
		}
	}
}

func TestChargeLogValue(t *testing.T) {
	var ch Charge
	canaries := map[string]string{}
	fillStrings(reflect.ValueOf(&ch).Elem(), "Charge", canaries)
	ch.Amount.Value = 987654
	ch.Paid, ch.Livemode = true, false
	allowed := map[string]bool{
		"Charge.ID": true, "Charge.Status": true, "Charge.Amount.Currency": true, "Charge.FailureCode": true,
	}
	for p := range allowed {
		if canaries[p] == "" {
			t.Fatalf("no canary for %s; paths: %v", p, canaries)
		}
	}
	if len(canaries) < 40 {
		t.Fatalf("only %d canaries, the tree walk missed fields", len(canaries))
	}
	for name, v := range map[string]any{"Charge": ch, "*Charge": &ch} {
		var tb, jb bytes.Buffer
		slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "charge", v)
		slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "charge", v)
		for hname, out := range map[string]string{"text": tb.String(), "json": jb.String()} {
			for p, c := range canaries {
				if got := strings.Contains(out, c); got != allowed[p] {
					t.Errorf("%s/%s: %s canary present = %v, want %v\n%s", name, hname, p, got, allowed[p], out)
				}
			}
			for _, want := range []string{"987654"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s/%s: missing %q in %s", name, hname, want, out)
				}
			}
		}
		for _, want := range []string{
			"charge.id=", "charge.status=", "charge.amount=987654", "charge.currency=", "charge.paid=true",
			"charge.livemode=false", "charge.failure_code=",
		} {
			if !strings.Contains(tb.String(), want) {
				t.Errorf("%s: text output lacks %q: %s", name, want, tb.String())
			}
		}
		if n := strings.Count(tb.String(), "charge."); n != 7 {
			t.Errorf("%s: text output has %d charge fields, want exactly 7: %s", name, n, tb.String())
		}
		if !strings.Contains(jb.String(), `"livemode":false`) || !strings.Contains(jb.String(), `"paid":true`) {
			t.Errorf("%s: json output: %s", name, jb.String())
		}
	}
}

func TestSnippetScrubsClientSecret(t *testing.T) {
	const R = "[redacted]"
	pad := strings.Repeat("p", 200)
	tests := []struct {
		name, in, want string
	}{
		{"plain", `{"client_secret":"abc"}`, `{"client_secret":"` + R + `"}`},
		{"spaces around colon", `{"client_secret" : "abc","x":1}`, `{"client_secret" : "` + R + `","x":1}`},
		{"newline and tab", "{\"client_secret\"\n:\t\"abc\"}", "{\"client_secret\"\n:\t\"" + R + "\"}"},
		{"escaped quote", `{"client_secret":"ab\"cd","x":"y"}`, `{"client_secret":"` + R + `","x":"y"}`},
		{"escaped backslash at end", `{"client_secret":"ab\\","x":"y"}`, `{"client_secret":"` + R + `","x":"y"}`},
		{"two keys", `{"client_secret":"one","n":{"client_secret":"two"}}`, `{"client_secret":"` + R + `","n":{"client_secret":"` + R + `"}}`},
		{"cut by end of input", `{"id":"x","client_secret":"abcdef`, `{"id":"x","client_secret":"` + R},
		{"cut after backslash", `{"client_secret":"abc\`, `{"client_secret":"` + R},
		{"null value untouched", `{"client_secret":null}`, `{"client_secret":null}`},
		{"no client_secret", `{"id":"ch_1","amount":{"value":5}}`, `{"id":"ch_1","amount":{"value":5}}`},
		{"other key with similar name", `{"my_client_secret_x":"abc"}`, `{"my_client_secret_x":"abc"}`},
		{"empty", ``, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := snippet([]byte(tt.in)); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
	t.Run("straddles the 256-byte cut", func(t *testing.T) {
		in := `{"x":"` + pad + `","client_secret":"` + strings.Repeat("S", 100) + canary + `"}`
		if len(in) < 300 || strings.Index(in, "SSSS") > 256 {
			t.Fatalf("fixture must start the value before byte 256 and end after it")
		}
		got := snippet([]byte(in))
		if strings.Contains(got, "S") || strings.Contains(got, canary) {
			t.Errorf("secret leaked across the cut: %q", got)
		}
		if want := `"client_secret":"` + R + `"}`; !strings.HasSuffix(got, want) {
			t.Errorf("got %q, want it to end with %q", got, want)
		}
	})
	t.Run("long body is scrubbed then cut", func(t *testing.T) {
		in := `{"client_secret":"` + canary + `","pad":"` + strings.Repeat("z", 400) + `"}`
		got := snippet([]byte(in))
		if strings.Contains(got, canary) || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, `{"client_secret":"`+R+`"`) {
			t.Errorf("got %q", got)
		}
		if len(got) > 256+len("…") {
			t.Errorf("len = %d", len(got))
		}
	})
}

func TestDecodeSnippetNeverHasClientSecret(t *testing.T) {
	err := decodeErrorFromBody(t, `{"id":"ch_1","amount":"oops","client_secret":"`+canary+`"}`)
	for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
		if out := fmt.Sprintf(f, err); strings.Contains(out, canary) {
			t.Errorf("%s leaks the client secret: %s", f, out)
		}
	}
}

func decodeErrorFromBody(t *testing.T, body string) *DecodeError {
	t.Helper()
	var c Charge
	err := decodeJSON([]byte(body), &c)
	if err == nil {
		t.Fatal("want a decode error")
	}
	field, want, got := decodeFailure(err)
	return &DecodeError{Op: "Charges.Get", Field: field, Want: want, Got: got, Snippet: snippet([]byte(body)), RequestID: "req_5", Err: err}
}
