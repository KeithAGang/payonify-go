package webhook

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/internal/wire"
)

// checkoutEvent signs and constructs a checkout.succeeded event whose data.object is object.
func checkoutEvent(t *testing.T, object string) *Event {
	t.Helper()
	b := []byte(`{"id":"evt_x","type":"checkout.succeeded","data":{"object":` + object + `}}`)
	ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func session(t *testing.T, ev *Event) *payonify.CheckoutSession {
	t.Helper()
	s, err := ev.CheckoutSession()
	if err != nil || s == nil {
		t.Fatalf("CheckoutSession() = %v, %v", s, err)
	}
	return s
}

// The shape on Payonify's webhooks page. checkout_failed_docs.json is made up from it: the page has no
// failed example.
func TestCheckoutSessionDocumentedShape(t *testing.T) {
	cases := []struct {
		file, code, reason string
		status             payonify.CheckoutSessionStatus
		pay                payonify.CheckoutPaymentStatus
	}{
		{"checkout_succeeded_docs.json", "", "", payonify.CheckoutSessionStatusComplete, payonify.CheckoutPaymentStatusSucceeded},
		{"checkout_failed_docs.json", "payment_declined", "The customer has insufficient funds",
			payonify.CheckoutSessionStatusOpen, payonify.CheckoutPaymentStatusFailed},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			ev := construct(t, c.file)
			s := session(t, ev)
			want := &payonify.CheckoutSession{
				ID: "cs_igdqtivdc7opstfjxfl4fdzd", Object: "checkout_session", Status: c.status, PaymentStatus: c.pay,
				AmountTotal: 7500, Currency: payonify.CurrencyUSD, PaymentLink: "plink_4o72s5sy4avni6t6aldiza4i",
				FailureCode: c.code, FailureReason: c.reason,
			}
			if !reflect.DeepEqual(s, want) {
				t.Errorf("got  %#v\nwant %#v", s, want)
			}
			for _, field := range []string{`"paid"`, `"payment_method"`, `"collected_information"`} {
				if !bytes.Contains(ev.RawObject(), []byte(field)) {
					t.Errorf("RawObject has no %s", field)
				}
			}
			var log bytes.Buffer
			slog.New(slog.NewJSONHandler(&log, nil)).Info("m", "session", s)
			for _, secret := range []string{"rudo@example.com", "Rudo Moyo", "Moyo family"} {
				if strings.Contains(log.String(), secret) {
					t.Errorf("log line holds %q: %s", secret, log.String())
				}
			}
		})
	}
}

// The API's session shape decodes as a plain CheckoutSession.
func TestCheckoutSessionAPIShapeUnchanged(t *testing.T) {
	for _, f := range []string{"checkout_succeeded.json", "checkout_failed.json"} {
		t.Run(f, func(t *testing.T) {
			ev := construct(t, f)
			var want payonify.CheckoutSession
			if err := wire.Decode(ev.RawObject(), &want); err != nil {
				t.Fatal(err)
			}
			if got := session(t, ev); !reflect.DeepEqual(got, &want) {
				t.Errorf("got  %#v\nwant %#v", got, &want)
			}
		})
	}
}

func TestCheckoutSessionFieldMapping(t *testing.T) {
	type got struct {
		status   payonify.CheckoutSessionStatus
		pay      payonify.CheckoutPaymentStatus
		total    int64
		currency payonify.Currency
	}
	cases := []struct {
		name, object string
		want         got
	}{
		{"payment_status wins over status",
			`{"status":"succeeded","payment_status":"pending","checkout_status":"complete"}`, got{status: "complete", pay: "pending"}},
		{"amount_total wins",
			`{"amount_total":10,"currency":"zwg","amount":{"value":7500,"currency":"usd"}}`, got{total: 10, currency: "zwg"}},
		{"amount_total of 0 wins", `{"amount_total":0,"amount":{"value":7500,"currency":"usd"}}`, got{currency: "usd"}},
		{"amount alone", `{"amount":{"value":7500,"currency":"usd"}}`, got{total: 7500, currency: "usd"}},
		{"amount null", `{"status":"open","amount":null}`, got{status: "open"}},
		{"checkout_status null", `{"status":"succeeded","checkout_status":null}`, got{status: "succeeded"}},
		{"checkout_status empty", `{"status":"succeeded","checkout_status":""}`, got{status: "succeeded"}},
		{"checkout_status missing", `{"status":"succeeded"}`, got{status: "succeeded"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := session(t, checkoutEvent(t, c.object))
			if g := (got{s.Status, s.PaymentStatus, s.AmountTotal, s.Currency}); g != c.want {
				t.Errorf("got %+v, want %+v", g, c.want)
			}
		})
	}
}

func TestCheckoutSessionDocumentedShapeIsFresh(t *testing.T) {
	ev := construct(t, "checkout_succeeded_docs.json")
	a := session(t, ev)
	a.Status, a.PaymentStatus, a.AmountTotal, a.Currency = "x", "x", 1, "x"
	b := session(t, ev)
	if a == b || b.Status != "complete" || b.PaymentStatus != "succeeded" || b.AmountTotal != 7500 || b.Currency != "usd" {
		t.Errorf("second call got %#v", b)
	}
}

func TestCheckoutSessionDecodeErrorsHideTypesAndCustomers(t *testing.T) {
	const info = `"collected_information":{"email":"LEAKCANARY@example.com","custom":{"table":"LEAKCANARY"}}`
	cases := []struct{ name, fields, field, want string }{
		{"checkout_status", `"checkout_status":7`, "checkout_status", "payonify.CheckoutSessionStatus"},
		{"amount.value", `"amount":{"value":"7500"}`, "amount.value", "int64"},
		{"amount", `"amount":"7500"`, "amount", "a JSON object"},
		{"amount.currency", `"amount":{"currency":7}`, "amount.currency", "payonify.Currency"},
		{"a field of the session", `"amount_total":"7500"`, "amount_total", "int64"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := checkoutEvent(t, "{"+info+","+c.fields+"}").CheckoutSession()
			if s != nil {
				t.Errorf("session = %v, want nil", s)
			}
			de, ok := errors.AsType[*payonify.DecodeError](err)
			if !ok {
				t.Fatalf("got %T %v", err, err)
			}
			if de.Op != "webhook.Event.CheckoutSession" || de.Field != c.field || de.Want != c.want || de.Err == nil || de.Snippet == "" {
				t.Errorf("got Op=%q Field=%q Want=%q Err=%v Snippet=%q", de.Op, de.Field, de.Want, de.Err, de.Snippet)
			}
			noCanary(t, err)
			var log bytes.Buffer
			slog.New(slog.NewTextHandler(&log, nil)).Info("m", "err", err)
			all := fmt.Sprintf("%v\n%+v\n%#v\n%v\n%s", err, err, err, de.Err, log.String())
			for _, name := range []string{"checkoutExtra", "checkoutAmount"} {
				if strings.Contains(all, name) {
					t.Errorf("output names the unexported type %s:\n%s", name, all)
				}
			}
		})
	}
}
