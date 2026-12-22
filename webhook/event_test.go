package webhook

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	payonify "github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/internal/wire"
)

// signed reads a fixture and signs its exact bytes with the 3.1 test secret.
func signed(t *testing.T, file string) (body []byte, header string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "events", file))
	if err != nil {
		t.Fatal(err)
	}
	return b, signBody(b)
}

func signBody(b []byte) string { return "t=" + testT + ", v1=" + sign(testSecret, testT, b) }

func construct(t *testing.T, file string) *Event {
	t.Helper()
	b, h := signed(t, file)
	ev, err := ConstructEvent(b, h, testSecret, at(testTime()))
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return ev
}

func asAny(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := wire.Decode(b, &v); err != nil {
		t.Fatalf("decode %q: %v", b, err)
	}
	return v
}

func TestConstructEventFixtures(t *testing.T) {
	created := time.Unix(1797708483, 0).UTC()
	cases := []struct {
		file     string
		id       string
		typ      EventType
		livemode payonify.Bool
	}{
		{"charge_failed.json", "evt_test_0001", EventChargeFailed, false},
		{"charge_succeeded.json", "evt_test_0002", EventChargeSucceeded, false},
		{"charge_requires_action.json", "evt_test_0003", EventChargeRequiresAction, false},
		{"refund_succeeded.json", "evt_test_0004", EventRefundSucceeded, false},
		{"unknown_type.json", "evt_test_0005", "charge.disputed", false},
		{"livemode_bool.json", "evt_test_0006", EventChargeSucceeded, true},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			ev := construct(t, c.file)
			if ev.ID != c.id || ev.Type != c.typ || ev.Object != "event" || ev.Livemode != c.livemode {
				t.Errorf("got id=%q type=%q object=%q livemode=%v", ev.ID, ev.Type, ev.Object, ev.Livemode)
			}
			if !ev.Created.Equal(created) || ev.Created.Location() != time.UTC {
				t.Errorf("Created = %v, want %v UTC", ev.Created, created)
			}
			b, _ := signed(t, c.file)
			var env struct {
				Data struct {
					Object any `json:"object"`
				} `json:"data"`
			}
			if err := wire.Decode(b, &env); err != nil {
				t.Fatal(err)
			}
			if got := asAny(t, ev.RawObject()); !reflect.DeepEqual(got, env.Data.Object) {
				t.Errorf("RawObject = %v, want %v", got, env.Data.Object)
			}
		})
	}
}

func TestChargeAccessor(t *testing.T) {
	ch, err := construct(t, "charge_failed.json").Charge()
	if err != nil {
		t.Fatal(err)
	}
	if ch.ID != "ch_test_0001" || ch.Status != payonify.ChargeStatusFailed || ch.FailureCode != "payment_failed" {
		t.Errorf("got %q %q %q", ch.ID, ch.Status, ch.FailureCode)
	}
	if ch.Amount != (payonify.Amount{Value: 100, Currency: "usd"}) {
		t.Errorf("Amount = %+v", ch.Amount)
	}
	if ch.PaymentMethodDetails == nil || ch.PaymentMethodDetails.MobileMoney == nil ||
		ch.PaymentMethodDetails.MobileMoney.CustomerNumber != "771111111" {
		t.Errorf("details = %+v", ch.PaymentMethodDetails)
	}
	if string(ch.ClientSecret) != "ch_test_0001_secret_LEAKCANARY01" {
		t.Errorf("ClientSecret = %q", string(ch.ClientSecret))
	}
	if got := fmt.Sprint(ch.ClientSecret); got != "[redacted]" {
		t.Errorf("Sprint(ClientSecret) = %q", got)
	}
	if ch.LastResponse != nil {
		t.Error("LastResponse must be nil")
	}
	ch2, err := construct(t, "charge_failed.json").Charge()
	if err != nil || ch2 == ch {
		t.Errorf("Charge must return a new *Charge each call (err=%v)", err)
	}

	ev := construct(t, "charge_failed.json")
	a, _ := ev.Charge()
	b, _ := ev.Charge()
	if a == b {
		t.Error("two calls on one event returned the same pointer")
	}
	a.ID = "changed"
	if c, _ := ev.Charge(); c.ID != "ch_test_0001" {
		t.Errorf("mutating a result changed the next: %q", c.ID)
	}
}

func TestChargeOtherFixtures(t *testing.T) {
	cases := []struct {
		file   string
		id     string
		status payonify.ChargeStatus
		paid   bool
		fc     string
		live   bool
	}{
		{"charge_succeeded.json", "ch_test_0002", payonify.ChargeStatusSucceeded, true, "", false},
		{"charge_requires_action.json", "ch_test_0003", payonify.ChargeStatusRequiresAuthorization, false, "", false},
		{"unknown_type.json", "ch_test_0005", payonify.ChargeStatusFailed, false, "payment_failed", false},
		{"livemode_bool.json", "ch_test_0006", payonify.ChargeStatusSucceeded, true, "", true},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			ch, err := construct(t, c.file).Charge()
			if err != nil {
				t.Fatal(err)
			}
			if ch.ID != c.id || ch.Status != c.status || bool(ch.Paid) != c.paid || ch.FailureCode != c.fc || bool(ch.Livemode) != c.live {
				t.Errorf("got %q %q paid=%v fc=%q live=%v", ch.ID, ch.Status, ch.Paid, ch.FailureCode, ch.Livemode)
			}
		})
	}
}

func TestConstructEventVerifiesFirst(t *testing.T) {
	body, good := signed(t, "charge_failed.json")
	type tc struct {
		name, header, secret string
		body                 []byte
		opts                 []Option
	}
	var cases []tc
	for _, c := range malformedCases() {
		cases = append(cases, tc{"malformed " + c.name, c.header, testSecret, body, nil})
	}
	cases = append(cases,
		tc{"mismatch", good, testSecret, append([]byte(nil), append(body, ' ')...), nil},
		tc{"wrong secret", good, "whsec_other", body, nil},
		tc{"invalid json bad signature", "t=" + testT + ", v1=" + sign(testSecret, testT, []byte("x")), testSecret, []byte("not json"), nil},
		tc{"empty secret", good, "", body, nil},
		tc{"prefix", good, "sk_test_abc", body, nil},
		tc{"whitespace", good, " " + testSecret, body, nil},
		tc{"tolerance option", good, testSecret, body, []Option{WithTolerance(0)}},
		tc{"past", good, testSecret, body, []Option{WithTolerance(time.Second), withNow(func() time.Time { return testTime().Add(time.Minute) })}},
		tc{"future", good, testSecret, body, []Option{WithTolerance(time.Second), withNow(func() time.Time { return testTime().Add(-time.Minute) })}},
	)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := append([]Option{at(testTime())}, c.opts...)
			vErr := Verify(c.body, c.header, c.secret, opts...)
			if vErr == nil {
				t.Fatal("Verify passed; case is not a failure case")
			}
			ev, err := ConstructEvent(c.body, c.header, c.secret, opts...)
			if ev != nil {
				t.Error("event must be nil on error")
			}
			ve, _ := errors.AsType[*Error](vErr)
			ce, ok := errors.AsType[*Error](err)
			if !ok {
				t.Fatalf("want *Error, got %T %v", err, err)
			}
			if ce.Op != "ConstructEvent" || ce.Kind != ve.Kind || ce.Rule != ve.Rule {
				t.Errorf("got op=%q kind=%v rule=%q; Verify gave kind=%v rule=%q", ce.Op, ce.Kind, ce.Rule, ve.Kind, ve.Rule)
			}
		})
	}
	t.Run("bad signature on invalid JSON is a mismatch", func(t *testing.T) {
		_, err := ConstructEvent([]byte("not json"), good, testSecret, at(testTime()))
		wantErr(t, err, KindSignatureMismatch, "no v1 signature matches the body")
		if _, ok := errors.AsType[*payonify.DecodeError](err); ok {
			t.Error("got a DecodeError")
		}
	})
}

func replaced(t *testing.T, file, old, repl string) []byte {
	t.Helper()
	b, _ := signed(t, file)
	if !bytes.Contains(b, []byte(old)) {
		t.Fatalf("%s has no %q", file, old)
	}
	return bytes.Replace(b, []byte(old), []byte(repl), 1)
}

func TestConstructEventDecodeErrors(t *testing.T) {
	const f = "charge_failed.json"
	canaryBody := func(extra string) []byte { // a body with a canary the snippet must scrub
		return []byte(`{"client_secret":"ch_x_secret_LEAKCANARY99",` + extra + `}`)
	}
	cases := []struct {
		name                string
		body                []byte
		field, want, got    string
		wantErrSet, snippet bool
	}{
		{"not json", []byte("not json"), "", "", "", true, true},
		{"array", []byte("[]"), "", "a JSON object (the event envelope)", "JSON array", true, true},
		{"empty object", []byte("{}"), "id", "a non-empty string", "nothing", true, true},
		{"empty id", replaced(t, f, `"evt_test_0001"`, `""`), "id", "a non-empty string", "nothing", true, true},
		{"no type", replaced(t, f, `"type": "charge.failed",`, ``), "type", "a non-empty string", "nothing", true, true},
		{"empty type", replaced(t, f, `"charge.failed"`, `""`), "type", "a non-empty string", "nothing", true, true},
		{"no data", canaryBody(`"id":"evt_1","type":"charge.failed"`), "data.object", "a JSON object", "nothing", true, true},
		{"data without object", canaryBody(`"id":"evt_1","type":"charge.failed","data":{}`), "data.object", "a JSON object", "nothing", true, true},
		{"object null", canaryBody(`"id":"evt_1","type":"charge.failed","data":{"object":null}`), "data.object", "a JSON object", "null", true, true},
		{"object array", canaryBody(`"id":"evt_1","type":"charge.failed","data":{"object":[1]}`), "data.object", "a JSON object", "another JSON type", true, true},
		{"object string", canaryBody(`"id":"evt_1","type":"charge.failed","data":{"object":"x"}`), "data.object", "a JSON object", "another JSON type", true, true},
		{"id before type", canaryBody(`"type":"","data":{}`), "id", "a non-empty string", "nothing", true, true},
		{"type before data", canaryBody(`"id":"evt_1","type":""`), "type", "a non-empty string", "nothing", true, true},
		{"created string", replaced(t, f, `"created": 1797708483`, `"created": "yesterday"`), "", "", "", true, true},
		{"livemode yes", replaced(t, f, `"livemode": "false",
  "data"`, `"livemode": "yes",
  "data"`), "", "", "", true, true},
		{"id wrong type", replaced(t, f, `"evt_test_0001"`, `5`), "id", "string", "JSON number", true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, err := ConstructEvent(c.body, signBody(c.body), testSecret, at(testTime()))
			if ev != nil {
				t.Error("event must be nil")
			}
			de, ok := errors.AsType[*payonify.DecodeError](err)
			if !ok {
				t.Fatalf("want *DecodeError, got %T %v", err, err)
			}
			if de.Op != "webhook.ConstructEvent" || de.Field != c.field || de.Want != c.want || de.Got != c.got {
				t.Errorf("got op=%q field=%q want=%q got=%q", de.Op, de.Field, de.Want, de.Got)
			}
			if de.Err == nil {
				t.Error("Err is nil")
			}
			if de.Snippet == "" || de.Snippet != wire.Snippet(c.body) {
				t.Errorf("Snippet = %q", de.Snippet)
			}
			if _, isWh := errors.AsType[*Error](err); isWh {
				t.Error("must not be a *webhook.Error")
			}
			noCanary(t, err)
		})
	}
}

// Payonify may change its id prefix, and a signed event must not be lost when it does.
func TestConstructEventAnyIDPrefix(t *testing.T) {
	b := replaced(t, "charge_failed.json", `"evt_test_0001"`, `"ch_1"`)
	ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
	if err != nil {
		t.Fatal(err)
	}
	if ev.ID != "ch_1" {
		t.Errorf("ID = %q", ev.ID)
	}
}

// noCanary checks every output form of err for the client secret canary and for an id echo.
func noCanary(t *testing.T, err error) {
	t.Helper()
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", err)
	outs := []string{fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err), fmt.Sprintf("%q", err), tb.String(), jb.String()}
	for _, o := range outs {
		if strings.Contains(o, "LEAKCANARY") {
			t.Errorf("output leaks the canary: %s", o)
		}
	}
	if de, ok := errors.AsType[*payonify.DecodeError](err); ok && strings.Contains(de.Snippet, "LEAKCANARY") {
		t.Errorf("snippet leaks: %s", de.Snippet)
	}
}

func TestDecodeErrorNeverEchoesID(t *testing.T) {
	b := []byte(`{"id":"ch_IDCANARY","data":{}}`) // no type, so it is refused
	_, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
	de, ok := errors.AsType[*payonify.DecodeError](err)
	if !ok {
		t.Fatalf("got %T", err)
	}
	for _, s := range []string{de.Field, de.Want, de.Got, de.Err.Error()} {
		if strings.Contains(s, "IDCANARY") {
			t.Errorf("echoes the id: %q", s)
		}
	}
}

func TestChargeErrors(t *testing.T) {
	t.Run("wrong type", func(t *testing.T) {
		ch, err := construct(t, "refund_succeeded.json").Charge()
		if ch != nil {
			t.Error("charge must be nil")
		}
		e := wantErr(t, err, KindWrongType, "event type is refund.succeeded, not a charge.* event")
		if e.Op != "Event.Charge" {
			t.Errorf("Op = %q", e.Op)
		}
		if !errors.Is(err, ErrWrongType) || errors.Is(err, ErrMalformedHeader) {
			t.Error("Is(ErrWrongType) wrong")
		}
	})
	t.Run("bad amount", func(t *testing.T) {
		b := replaced(t, "charge_failed.json", `"amount": {
        "value": 100,
        "currency": "usd"
      }`, `"amount": "oops"`)
		ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
		if err != nil {
			t.Fatal(err)
		}
		ch, err := ev.Charge()
		if ch != nil {
			t.Error("charge must be nil")
		}
		de, ok := errors.AsType[*payonify.DecodeError](err)
		if !ok {
			t.Fatalf("got %T %v", err, err)
		}
		if de.Op != "webhook.Event.Charge" || de.Field != "amount" || de.Err == nil || de.Snippet == "" {
			t.Errorf("got %+v", de)
		}
		if de.Snippet != wire.Snippet(ev.RawObject()) {
			t.Errorf("Snippet = %q", de.Snippet)
		}
		noCanary(t, err)
	})
	t.Run("object not a charge", func(t *testing.T) {
		b := []byte(`{"id":"evt_1","type":"charge.failed","created":1,"livemode":"false","data":{"object":{"id":5,"client_secret":"x_LEAKCANARY"}}}`)
		ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
		if err != nil {
			t.Fatal(err)
		}
		_, err = ev.Charge()
		if de, ok := errors.AsType[*payonify.DecodeError](err); !ok || de.Field != "id" {
			t.Fatalf("got %T %v", err, err)
		}
		noCanary(t, err)
	})
}

func TestRawObjectIsACopy(t *testing.T) {
	ev := construct(t, "charge_failed.json")
	first := ev.RawObject()
	want := append([]byte(nil), first...)
	for i := range first {
		first[i] = 'X'
	}
	if got := ev.RawObject(); !bytes.Equal(got, want) {
		t.Error("mutating RawObject changed the next call")
	}
	if ch, err := ev.Charge(); err != nil || ch.ID != "ch_test_0001" {
		t.Errorf("Charge after mutation: %v %v", ch, err)
	}
}

// encoding/json hands UnmarshalJSON a slice of the caller's body. A merchant may reuse that buffer,
// so the event must keep its own copy.
func TestEventDoesNotAliasBody(t *testing.T) {
	body, header := signed(t, "charge_failed.json")
	ev, err := ConstructEvent(body, header, testSecret, at(testTime()))
	if err != nil {
		t.Fatal(err)
	}
	want := ev.RawObject()
	for i := range body {
		body[i] = ' '
	}
	if got := ev.RawObject(); !bytes.Equal(got, want) {
		t.Error("overwriting the body after ConstructEvent changed the event's data.object")
	}
	if ch, err := ev.Charge(); err != nil || ch.ID != "ch_test_0001" {
		t.Errorf("Charge after the body was overwritten: %v %v", ch, err)
	}
}

func TestEventTypes(t *testing.T) {
	want := map[EventType]string{
		EventChargeSucceeded: "charge.succeeded", EventChargeFailed: "charge.failed",
		EventChargeRequiresAction: "charge.requires_action",
		EventCheckoutSucceeded:    "checkout.succeeded", EventCheckoutFailed: "checkout.failed",
		EventRefundSucceeded: "refund.succeeded", EventRefundFailed: "refund.failed",
		EventPayoutSucceeded: "payout.succeeded", EventPayoutFailed: "payout.failed",
		EventTransferSucceeded: "transfer.succeeded", EventTransferFailed: "transfer.failed",
		EventReversalSucceeded: "reversal.succeeded", EventReversalFailed: "reversal.failed",
	}
	if len(want) != 13 {
		t.Fatalf("test lists %d distinct consts, want 13", len(want))
	}
	for c, s := range want {
		if string(c) != s {
			t.Errorf("%q != %q", c, s)
		}
	}
	if ev := construct(t, "unknown_type.json"); ev.Type != "charge.disputed" {
		t.Errorf("Type = %q", ev.Type)
	}
}

func TestUnknownEnvelopeFieldsAllowed(t *testing.T) {
	b := []byte(`{"id":"evt_1","type":"x.y","future":{"a":1},"data":{"object":{"k":1},"extra":2}}`)
	ev, err := ConstructEvent(b, signBody(b), testSecret, at(testTime()))
	if err != nil {
		t.Fatal(err)
	}
	if string(ev.RawObject()) != `{"k":1}` {
		t.Errorf("RawObject = %s", ev.RawObject())
	}
	if _, err := ev.Charge(); !errors.Is(err, ErrWrongType) {
		t.Errorf("err = %v", err)
	}
}

func TestNoLeakWrongType(t *testing.T) {
	_, err := construct(t, "refund_succeeded.json").Charge()
	if err == nil {
		t.Fatal("no error")
	}
	for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
		if o := fmt.Sprintf(f, err); strings.Contains(o, "LEAKCANARY") || strings.Contains(o, testSecret) {
			t.Errorf("%s leaks: %s", f, o)
		}
	}
	if o := logLine(t, err); !strings.Contains(o, `err.kind="wrong type"`) {
		t.Errorf("log line = %s", o)
	}
}

func TestKindWrongTypeString(t *testing.T) {
	if got := KindWrongType.String(); got != "wrong type" {
		t.Errorf("String = %q", got)
	}
	if ErrWrongType.Error() != "webhook: wrong event type" {
		t.Errorf("ErrWrongType = %q", ErrWrongType)
	}
}
