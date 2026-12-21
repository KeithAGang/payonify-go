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
)

func readCheckoutFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "checkout", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func checkoutFixtures() map[string]CheckoutSession {
	return map[string]CheckoutSession{
		"open.json": {
			ID: "cs_test_open0000000000000001", Object: "checkout_session",
			Status: CheckoutSessionStatusOpen, Mode: CheckoutModePayment,
			Metadata: Metadata{"order_id": "15", "product": "Testing"}, Currency: CurrencyUSD,
			URL: "https://checkout.example.com/pay/OPENURLCANARY", Livemode: false,
			PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodEcoCash, CheckoutPaymentMethodOneMoney,
				CheckoutPaymentMethodCard, CheckoutPaymentMethodZimswitch},
			ClientSecret: "ch_test_open0000000000000001_secret_LEAKCANARY",
			AmountTotal:  34973, AmountSubtotal: 34973,
			ClientReferenceID: "ref-REFCANARY-1", ExpiresAt: ts(1746609752), ChargeReference: "ch_test_open0000000000000001",
			Created: ts(1746523352), CancelURL: "https://example.com/cancel", CustomerEmail: "buyer-EMAILCANARY@example.com",
			PaymentStatus: CheckoutPaymentStatusRequiresPaymentMethod,
			SuccessURL:    "https://example.com/success?cs={CHECKOUT_SESSION_ID}", SubmitType: SubmitTypePay,
			Shipping: &Shipping{
				Name: "Lelah", Carrier: "Fedex", TrackingNumber: "rzn1ip1xhlssc65zum9m", Phone: "772111111",
				Address: Address{Line1: "2245 Rosanna Creek", Line2: "Apt. 408", City: "Harare", Province: "Harare", Country: "ZW"},
			},
			LineItems: []LineItem{
				{ID: "li_test_0001", Name: "Pants", Description: "Practical Granite Car", Quantity: 41, UnitAmount: 853,
					Images: []string{"https://example.com/img/1.png", "https://example.com/img/2.png"}},
				{Name: "Hat", Quantity: 1, Images: []string{}},
			},
		},
		"create_no_items.json": {
			ID: "cs_test_create000000000000001", Object: "checkout_session",
			Status: CheckoutSessionStatusOpen, Mode: CheckoutModePayment, Metadata: Metadata{}, Currency: CurrencyZWG,
			URL: "https://checkout.example.com/pay/CREATEURL", Livemode: false,
			PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodEcoCash},
			ClientSecret:       "ch_test_create000000000000001_secret_LEAKCANARY",
			AmountTotal:        5000, AmountSubtotal: 5000,
			ExpiresAt: ts(1746609752), ChargeReference: "ch_test_create000000000000001", Created: ts(1746523352),
			CancelURL: "https://example.com/cancel", PaymentStatus: CheckoutPaymentStatusRequiresPaymentMethod,
			SuccessURL: "https://example.com/success",
		},
		"complete.json": {
			ID: "cs_test_complete0000000000001", Object: "checkout_session",
			Status: CheckoutSessionStatusComplete, Mode: CheckoutModePayment, Metadata: Metadata{"order_id": "16"},
			Currency: CurrencyUSD, URL: "https://checkout.example.com/pay/COMPLETEURL", Livemode: true,
			PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodCard},
			ClientSecret:       "ch_test_complete0000000000001_secret_LEAKCANARY",
			AmountTotal:        1250, AmountSubtotal: 1250, ClientReferenceID: "order-16",
			ExpiresAt: ts(1746609752), ChargeReference: "ch_test_complete0000000000001", Created: ts(1746523352),
			CancelURL: "https://example.com/cancel", PaymentLink: "plink_test_0001", CustomerEmail: "buyer@example.com",
			PaymentStatus: CheckoutPaymentStatusSucceeded, SuccessURL: "https://example.com/success", SubmitType: SubmitTypeDonate,
			LineItems: []LineItem{{ID: "li_test_0002", Name: "Donation", Description: "Thank you", Quantity: 1, UnitAmount: 1250, Images: []string{}}},
		},
		"expired_nulls.json": {
			ID: "cs_test_expired0000000000001", Object: "checkout_session",
			Status: CheckoutSessionStatusExpired, Mode: CheckoutModePayment, Currency: CurrencyUSD,
			URL: "https://checkout.example.com/pay/EXPIREDURL", Livemode: false,
			PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodEcoCash, CheckoutPaymentMethodInnBucks, CheckoutPaymentMethodOmari},
			ClientSecret:       "ch_test_expired0000000000001_secret_LEAKCANARY",
			AmountTotal:        900, AmountSubtotal: 900,
			ExpiresAt: ts(1746609752), ChargeReference: "ch_test_expired0000000000001", Created: ts(1746523352),
			CancelURL: "https://example.com/cancel", PaymentStatus: CheckoutPaymentStatusFailed, SuccessURL: "https://example.com/success",
			LineItems: []LineItem{{Name: "Mug", Quantity: 3, UnitAmount: 300, Images: []string{}}},
		},
		"unknown.json": {
			ID: "cs_test_unknown0000000000001", Object: "checkout_session",
			Status: "paused", Mode: "subscription", Metadata: Metadata{"k": "v"}, Currency: "eur",
			URL: "https://checkout.example.com/pay/UNKNOWNURL", Livemode: false,
			PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodEcoCash, "bitcoin"},
			ClientSecret:       "ch_test_unknown0000000000001_secret_LEAKCANARY",
			AmountTotal:        100, AmountSubtotal: 100, ClientReferenceID: "u1",
			ExpiresAt: ts(1746609752), ChargeReference: "ch_test_unknown0000000000001", Created: ts(1746523352),
			CancelURL: "https://example.com/cancel", CustomerEmail: "u@example.com", PaymentStatus: "refunded",
			FailureCode: "payment_failed", FailureReason: "declined", SuccessURL: "https://example.com/success", SubmitType: "tip",
			LineItems: []LineItem{},
		},
	}
}

func TestCheckoutFixturesDecode(t *testing.T) {
	for name, want := range checkoutFixtures() {
		t.Run(name, func(t *testing.T) {
			var got CheckoutSession
			if err := decodeJSON(readCheckoutFixture(t, name), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %#v\nwant %#v", got, want)
			}
		})
	}
}

func TestCheckoutFixturesDecodeStrictly(t *testing.T) {
	for name := range checkoutFixtures() {
		if name == "unknown.json" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader(readCheckoutFixture(t, name)))
			dec.DisallowUnknownFields()
			var s CheckoutSession
			if err := dec.Decode(&s); err != nil {
				t.Fatalf("a fixture field has no Go field: %v", err)
			}
		})
	}
}

func TestCheckoutUnknownValuesAndFields(t *testing.T) {
	var s CheckoutSession
	if err := decodeJSON(readCheckoutFixture(t, "unknown.json"), &s); err != nil {
		t.Fatalf("collected_information must be ignored: %v", err)
	}
	if s.Status != "paused" || s.PaymentStatus != "refunded" || s.PaymentMethodTypes[1] != "bitcoin" ||
		s.Mode != "subscription" || s.SubmitType != "tip" {
		t.Errorf("unknown enum values changed: %#v", s)
	}
}

func TestCheckoutLineItems(t *testing.T) {
	var s CheckoutSession
	if err := decodeJSON(readCheckoutFixture(t, "create_no_items.json"), &s); err != nil {
		t.Fatal(err)
	}
	if s.LineItems != nil {
		t.Errorf("no line_items key: LineItems = %#v, want nil", s.LineItems)
	}
	if s.FailureCode != "" || s.FailureReason != "" {
		t.Errorf("absent failure fields: %q %q", s.FailureCode, s.FailureReason)
	}

	var o CheckoutSession
	if err := decodeJSON(readCheckoutFixture(t, "open.json"), &o); err != nil {
		t.Fatal(err)
	}
	if len(o.LineItems) != 2 {
		t.Fatalf("LineItems = %d, want 2", len(o.LineItems))
	}
	want := []LineItem{
		{ID: "li_test_0001", Name: "Pants", Description: "Practical Granite Car", Quantity: 41, UnitAmount: 853,
			Images: []string{"https://example.com/img/1.png", "https://example.com/img/2.png"}},
		{ID: "", Name: "Hat", Description: "", Quantity: 1, UnitAmount: 0, Images: []string{}},
	}
	if !reflect.DeepEqual(o.LineItems, want) {
		t.Errorf("got %#v\nwant %#v", o.LineItems, want)
	}

	var e CheckoutSession
	if err := decodeJSON([]byte(`{"id":"cs_test_1","line_items":[]}`), &e); err != nil {
		t.Fatal(err)
	}
	if e.LineItems == nil || len(e.LineItems) != 0 {
		t.Errorf(`"line_items": [] gave %#v, want a non-nil empty slice`, e.LineItems)
	}
}

func TestCheckoutNulls(t *testing.T) {
	var s CheckoutSession
	if err := decodeJSON(readCheckoutFixture(t, "expired_nulls.json"), &s); err != nil {
		t.Fatal(err)
	}
	if s.SubmitType != "" || s.ClientReferenceID != "" || s.CustomerEmail != "" || s.FailureCode != "" ||
		s.FailureReason != "" || s.PaymentLink != "" {
		t.Errorf("null strings should decode to empty strings: %#v", s)
	}
	if s.Shipping != nil || s.Metadata != nil || s.LastResponse != nil {
		t.Errorf("null objects should decode to nil: %#v", s)
	}
	if len(s.LineItems) != 1 {
		t.Fatalf("LineItems = %#v, want 1 item", s.LineItems)
	}
	if li := s.LineItems[0]; li.ID != "" || li.Description != "" {
		t.Errorf("null line item fields: %#v", li)
	}
}

func TestCheckoutEnumConstValues(t *testing.T) {
	for want, got := range map[string]string{
		"open":                    string(CheckoutSessionStatusOpen),
		"complete":                string(CheckoutSessionStatusComplete),
		"expired":                 string(CheckoutSessionStatusExpired),
		"requires_payment_method": string(CheckoutPaymentStatusRequiresPaymentMethod),
		"requires_authorization":  string(CheckoutPaymentStatusRequiresAuthorization),
		"pending":                 string(CheckoutPaymentStatusPending),
		"succeeded":               string(CheckoutPaymentStatusSucceeded),
		"failed":                  string(CheckoutPaymentStatusFailed),
		"cancelled":               string(CheckoutPaymentStatusCancelled),
		"ecocash":                 string(CheckoutPaymentMethodEcoCash),
		"onemoney":                string(CheckoutPaymentMethodOneMoney),
		"innbucks":                string(CheckoutPaymentMethodInnBucks),
		"omari":                   string(CheckoutPaymentMethodOmari),
		"card":                    string(CheckoutPaymentMethodCard),
		"zimswitch":               string(CheckoutPaymentMethodZimswitch),
		"pay":                     string(SubmitTypePay),
		"donate":                  string(SubmitTypeDonate),
		"book":                    string(SubmitTypeBook),
		"payment":                 string(CheckoutModePayment),
	} {
		if got != want {
			t.Errorf("const = %q, want %q", got, want)
		}
	}
}

const checkoutCanary = "LEAKCANARY"

func TestCheckoutClientSecretNeverPrints(t *testing.T) {
	var s CheckoutSession
	if err := decodeJSON(readCheckoutFixture(t, "open.json"), &s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(s.ClientSecret), checkoutCanary) {
		t.Fatalf("fixture lost its canary: %q", s.ClientSecret)
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		for name, v := range map[string]any{"CheckoutSession": s, "*CheckoutSession": &s} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, checkoutCanary) {
				t.Errorf("%s of %s leaks the secret: %s", verb, name, out)
			}
		}
	}
	if out := fmt.Sprint(s); strings.Contains(out, checkoutCanary) {
		t.Errorf("Sprint leaks: %s", out)
	}
	for _, v := range []any{s, &s} {
		var tb, jb bytes.Buffer
		slog.New(slog.NewTextHandler(&tb, nil)).Info("m", slog.Any("session", v))
		slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", slog.Any("session", v))
		for _, out := range []string{tb.String(), jb.String()} {
			if strings.Contains(out, checkoutCanary) {
				t.Errorf("slog output leaks the secret: %s", out)
			}
		}
	}
	b, err := encodeJSON(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"client_secret":"ch_test_open0000000000000001_secret_LEAKCANARY"`) {
		t.Errorf("encodeJSON(CheckoutSession) = %s, want the real client secret", b)
	}
}

func TestCheckoutDecodeSnippetNeverHasClientSecret(t *testing.T) {
	body := `{"id":"cs_test_1","amount_total":"oops","client_secret":"ch_test_1_secret_` + checkoutCanary + `"}`
	var s CheckoutSession
	err := decodeJSON([]byte(body), &s)
	if err == nil {
		t.Fatal("want a decode error")
	}
	field, want, got := decodeFailure(err)
	de := &DecodeError{Op: "Checkout.Sessions.Get", Field: field, Want: want, Got: got, Snippet: snippet([]byte(body)), RequestID: "req_5", Err: err}
	if !strings.Contains(de.Snippet, "amount_total") {
		t.Errorf("snippet lost the body: %q", de.Snippet)
	}
	for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
		if out := fmt.Sprintf(f, de); strings.Contains(out, checkoutCanary) {
			t.Errorf("%s leaks the client secret: %s", f, out)
		}
	}
}

func TestCheckoutLogValue(t *testing.T) {
	var s CheckoutSession
	if err := decodeJSON(readCheckoutFixture(t, "open.json"), &s); err != nil {
		t.Fatal(err)
	}
	s.PaymentStatus = CheckoutPaymentStatusSucceeded
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, &slog.HandlerOptions{ReplaceAttr: dropTime})).Info("m", "session", s)
	slog.New(slog.NewJSONHandler(&jb, &slog.HandlerOptions{ReplaceAttr: dropTime})).Info("m", "session", &s)
	wantText := `level=INFO msg=m session.id=cs_test_open0000000000000001 session.status=open session.payment_status=succeeded ` +
		`session.amount_total=34973 session.currency=usd session.livemode=false session.charge_reference=ch_test_open0000000000000001` + "\n"
	if tb.String() != wantText {
		t.Errorf("text line\n got  %q\n want %q", tb.String(), wantText)
	}
	wantJSON := `{"level":"INFO","msg":"m","session":{"id":"cs_test_open0000000000000001","status":"open","payment_status":"succeeded",` +
		`"amount_total":34973,"currency":"usd","livemode":false,"charge_reference":"ch_test_open0000000000000001"}}` + "\n"
	if jb.String() != wantJSON {
		t.Errorf("json line\n got  %q\n want %q", jb.String(), wantJSON)
	}
	for _, c := range []string{"EMAILCANARY", "REFCANARY", "OPENURLCANARY", "example.com", "Lelah", "Pants", "order_id", "LEAKCANARY", "success", "cancel"} {
		if strings.Contains(tb.String(), c) || strings.Contains(jb.String(), c) {
			t.Errorf("LogValue leaks %q", c)
		}
	}
}

func dropTime(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}
