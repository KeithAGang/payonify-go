package payonify

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/errors")

const testKey = "8e03978e-40d5-43e8-bc93-6894a57f9324"

const clientSecretCanary = "ch_1_secret_LEAKCANARY4c1d"

func goldenCases() map[string]error {
	return map[string]error{
		"api_error_full": &Error{
			Op: "Charges.Create", Method: "POST", Path: "/v1/charges", HTTPStatus: 422,
			Type: ErrorTypeInvalidRequest, Code: CodeParameterInvalid,
			Message: "amount must be positive", Param: "amount",
			DocURL: "https://docs.payonify.example/errors#parameter_invalid", RequestID: "req_123",
			Attempts: 3, Hint: "send the amount in minor units, greater than 0", Body: `{"error":"x"}`,
		},
		"api_error_code_only": &Error{Op: "Charges.Get", HTTPStatus: 404, Code: CodeResourceMissing},
		"api_error_non_json": &Error{
			Op: "Charges.Get", HTTPStatus: 502, Body: "<html><body>Bad Gateway</body></html>",
		},
		"api_error_empty_body":             &Error{Op: "Charges.Get", HTTPStatus: 500},
		"api_error_attempts_no_request_id": &Error{Op: "Charges.Get", HTTPStatus: 503, Attempts: 1},
		"validation_one": &ValidationError{Op: "Charges.Create", Problems: []Problem{
			{Param: "amount", Rule: "must be greater than 0", Got: "-5"},
		}},
		"validation_many": &ValidationError{Op: "Charges.Create", Problems: []Problem{
			{Param: "amount", Rule: "must be greater than 0", Got: "-5", Hint: "use minor units"},
			{Param: "currency", Rule: "is required"},
			{Param: "payment_method.mobile_money.ecocash.mobile_number", Rule: "must be 9 digits in local form", Got: "0771"},
		}},
		"validation_charge_create": &ValidationError{Op: "Charges.Create", Problems: ChargeCreateParams{
			Amount: 0, Source: SourcePOS, PaymentMethod: EcoCash("+27 82 123 4567"), Description: "abc",
		}.validate()},
		"validation_charge_confirm_omari": &ValidationError{Op: "Charges.Confirm", Problems: ChargeConfirmParams{
			PaymentMethod: &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{OTPReference: "OTP123456"}}},
		}.validate()},
		"validation_refund_create": &ValidationError{Op: "Refunds.Create", Problems: RefundCreateParams{
			Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"},
		}.validate()},
		"validation_payout_create": &ValidationError{Op: "Payouts.Create", Problems: PayoutCreateParams{
			Description: rep("x", 151), Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"},
			Destination: EcoCashDestination("+27 82 123 4567"),
		}.validate()},
		"validation_transfer_create": &ValidationError{Op: "Transfers.Create", Problems: TransferCreateParams{
			ApplicationFeeAmount: -1,
		}.validate()},
		"validation_reversal_create": &ValidationError{Op: "Reversals.Create", Problems: ReversalCreateParams{
			Payout: "po_1", Transfer: "tr_1",
		}.validate()},
		"validation_checkout_create": &ValidationError{Op: "Checkout.Sessions.Create", Problems: everyCheckoutProblem().validate()},
		"validation_no_op": &ValidationError{Problems: []Problem{
			{Param: "amount", Rule: "must be greater than 0", Got: "0"},
		}},
		"validation_no_problems": &ValidationError{Op: "Charges.Create"},
		"config_key":             keyErr("secret key", "must start with sk_test_ or sk_live_", "sk_xxsecret"),
		"config_no_got":          configErr("secret key", "is required", ""),
		"transport_timeout_one_attempt": &TransportError{
			Op: "Charges.Get", Kind: TransportAttemptTimeout, Attempts: 1, Err: errors.New("context deadline exceeded"),
		},
		"transport_connection": &TransportError{
			Op: "Charges.Get", Kind: TransportConnection, Attempts: 3, Err: errors.New("dial tcp: lookup api.payonify.com: no such host"),
		},
		"api_error_hinted": newAPIError("Charges.Create", "POST", "/v1/charges", 401,
			http.Header{"X-Request-Id": []string{"req_77"}},
			[]byte(`{"error":{"type":"authentication_error","code":"ip_not_allowed","message":"IP not allowed","param":null,"doc_url":"https://docs.payonify.example/errors#ip_not_allowed"}}`)),
		"api_error_redirect": newAPIError("Charges.Create", "POST", "/v1/charges", 302,
			http.Header{"X-Request-Id": []string{"req_302"}}, nil),
		"transport_body_read": &TransportError{
			Op: "Charges.Create", Kind: TransportConnection, Attempts: 3, IdempotencyKey: testKey,
			Err: fmt.Errorf("reading the HTTP 200 response (request id req_r): %w", io.ErrUnexpectedEOF),
		},
		"transport_canceled": &TransportError{
			Op: "Charges.Get", Kind: TransportCanceled, Attempts: 2, Err: errors.New("context canceled"),
		},
		"decode_field_want_got": &DecodeError{
			Op: "Charges.Get", Field: "amount", Want: "an integer", Got: "a string",
			Snippet: `{"amount":"12"}`, Err: errors.New("json: cannot unmarshal string"), RequestID: "req_9",
		},
		"decode_client_secret": &DecodeError{
			Op: "Charges.Get", Field: "amount", Want: "payonify.Amount", Got: "JSON string", RequestID: "req_5",
			Snippet: snippet([]byte(`{"id":"ch_1","amount":"oops","client_secret":"` + clientSecretCanary + `"}`)),
			Err:     errors.New("json: cannot unmarshal string into Go struct field Charge.amount of type payonify.Amount"),
		},
		"decode_cause_only": &DecodeError{Op: "Charges.Get", Err: errors.New("unexpected end of JSON input")},
		"api_error_with_key": &Error{
			Op: "Charges.Create", Method: "POST", Path: "/v1/charges", HTTPStatus: 503,
			RequestID: "req_8", Attempts: 4, IdempotencyKey: testKey, OutcomeUnknown: true,
		},
		"api_error_refused_with_key": &Error{
			Op: "Charges.Create", Method: "POST", Path: "/v1/charges", HTTPStatus: 422,
			Type: ErrorTypeInvalidRequest, Code: CodeInsufficientFunds, RequestID: "req_8", Attempts: 1, IdempotencyKey: testKey,
		},
		"transport_with_key": &TransportError{
			Op: "Charges.Create", Kind: TransportConnection, Attempts: 4,
			Err: errors.New("read tcp: connection reset by peer"), IdempotencyKey: testKey,
		},
		"paging_cursor_missing": &PagingError{
			Op: "Charges.All", Page: 3, Items: 250, Reason: PagingCursorMissing, RequestID: "req_abc",
		},
		"paging_cursor_repeated": &PagingError{
			Op: "Charges.All", Page: 1, Items: 1, Reason: PagingCursorRepeated, RequestID: "req_def",
		},
		"paging_no_request_id": &PagingError{Op: "Refunds.All", Page: 2, Items: 100, Reason: PagingCursorMissing},
		"decode_with_key": &DecodeError{
			Op: "Charges.Create", Field: "amount", Want: "payonify.Amount", Got: "JSON string",
			Err: errors.New("bad amount"), RequestID: "req_9", IdempotencyKey: testKey,
		},
	}
}

func TestGolden(t *testing.T) {
	for name, err := range goldenCases() {
		t.Run(name, func(t *testing.T) {
			got := fmt.Sprintf("%+v", err)
			path := filepath.Join("testdata", "errors", name+".golden")
			if *update {
				if e := os.MkdirAll(filepath.Dir(path), 0o755); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(path, []byte(got), 0o644); e != nil {
					t.Fatal(e)
				}
			}
			want, e := os.ReadFile(path)
			if e != nil {
				t.Fatalf("read golden: %v", e)
			}
			if got != string(want) {
				t.Errorf("%s differs\n got:\n%s\nwant:\n%s", name, got, want)
			}
		})
	}
}

func verbCases() map[string]struct {
	err   error
	field string
} {
	return map[string]struct {
		err   error
		field string
	}{
		"Error":           {&Error{Op: "Charges.Get", HTTPStatus: 404, Code: CodeNotFound, Message: "nope"}, `Message:"nope"`},
		"ValidationError": {&ValidationError{Op: "Op", Problems: []Problem{{Param: "amount", Rule: "bad"}}}, `Param:"amount"`},
		"ConfigError":     {configErr("base URL", "must use https", "http://x"), `Field:"base URL"`},
		"TransportError":  {&TransportError{Op: "Op", Attempts: 2, Err: errors.New("boom")}, `Attempts:2`},
		"DecodeError":     {&DecodeError{Op: "Op", Field: "amount", Want: "int", Got: "string"}, `Field:"amount"`},
		"PagingError":     {&PagingError{Op: "Charges.All", Page: 2, Items: 5, Reason: PagingCursorRepeated, RequestID: "req_1"}, `Page:2`},
	}
}

func TestVerbs(t *testing.T) {
	for name, tc := range verbCases() {
		t.Run(name, func(t *testing.T) {
			want := tc.err.Error()
			for _, f := range []string{"%v", "%s", "%d"} {
				if got := fmt.Sprintf(f, tc.err); got != want {
					t.Errorf("%s = %q, want %q", f, got, want)
				}
			}
			if got, w := fmt.Sprintf("%q", tc.err), strconv.Quote(want); got != w {
				t.Errorf("%%q = %q, want %q", got, w)
			}
			if got := fmt.Sprintf("%#v", tc.err); !strings.Contains(got, tc.field) {
				t.Errorf("%%#v = %q, want it to contain %q", got, tc.field)
			}
		})
	}
}

func logLine(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	h := slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if len(g) == 0 && (a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey) {
			return slog.Attr{}
		}
		return a
	}})
	slog.New(h).Info("m", "err", v)
	return strings.TrimSpace(b.String())
}

func TestLogValue(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
		not  string
	}{
		{"Error", &Error{
			Op: "Charges.Create", Method: "POST", Path: "/v1/charges", HTTPStatus: 422,
			Type: ErrorTypeInvalidRequest, Code: CodeParameterInvalid, Message: "bad amount", Param: "amount",
			DocURL: "https://d/x", RequestID: "req_1", Attempts: 2, Body: "PHONE+263771234567",
		}, `err.op=Charges.Create err.http_status=422 err.type=invalid_request_error err.code=parameter_invalid err.param=amount err.message="bad amount" err.method=POST err.path=/v1/charges err.doc_url=https://d/x err.request_id=req_1 err.attempts=2`, "PHONE"},
		{"Error sparse", &Error{Op: "Op", HTTPStatus: 500, Body: "SECRETBODY"}, `err.op=Op err.http_status=500`, "SECRETBODY"},
		{"ValidationError", &ValidationError{Op: "Charges.Create", Problems: []Problem{
			{Param: "mobile_number", Rule: "must be 9 digits", Got: "CUSTPHONE0771"}, {Param: "currency", Rule: "is required"},
		}}, `err.op=Charges.Create err.count=2 err.problems="mobile_number: must be 9 digits; currency: is required"`, "CUSTPHONE"},
		{"Error with key", &Error{Op: "Op", HTTPStatus: 503, IdempotencyKey: testKey}, `err.op=Op err.http_status=503 err.idempotency_key=` + testKey, ""},
		{"Error with unknown outcome", &Error{Op: "Op", HTTPStatus: 503, IdempotencyKey: testKey, OutcomeUnknown: true},
			`err.op=Op err.http_status=503 err.idempotency_key=` + testKey + ` err.outcome_unknown=true`, ""},
		{"TransportError with key", &TransportError{Op: "Op", Kind: TransportCanceled, Attempts: 2, Err: errors.New("context canceled"), IdempotencyKey: testKey},
			`err.op=Op err.kind=canceled err.attempts=2 err.cause="context canceled" err.idempotency_key=` + testKey, ""},
		{"DecodeError with key", &DecodeError{Op: "Op", Err: errors.New("bad"), RequestID: "req_2", IdempotencyKey: testKey},
			`err.op=Op err.cause=bad err.request_id=req_2 err.idempotency_key=` + testKey, ""},
		{"PagingError", &PagingError{Op: "Charges.All", Page: 3, Items: 250, Reason: PagingCursorMissing, RequestID: "req_abc"},
			`err.op=Charges.All err.page=3 err.items=250 err.reason="has_next_page is true but end_cursor is null" err.request_id=req_abc`, ""},
		{"PagingError unknown reason", &PagingError{Op: "Op", Page: 1, Reason: PagingReason(99)},
			`err.op=Op err.page=1 err.reason=unknown`, ""},
		{"ConfigError", keyErr("secret key", "is invalid", "sk_xxsecret"), `err.field="secret key" err.rule="is invalid" err.got=sk_…`, ""},
		{"TransportError", &TransportError{Op: "Op", Kind: TransportCanceled, Attempts: 2, Err: errors.New("context canceled")},
			`err.op=Op err.kind=canceled err.attempts=2 err.cause="context canceled"`, ""},
		{"DecodeError", &DecodeError{Op: "Op", Field: "amount", Want: "int", Got: "string", Snippet: "CUSTOMERNAME",
			Err: errors.New("bad"), RequestID: "req_2"},
			`err.op=Op err.field=amount err.want=int err.got=string err.cause=bad err.request_id=req_2`, "CUSTOMERNAME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := logLine(t, tt.err)
			if got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			if tt.not != "" && strings.Contains(got, tt.not) {
				t.Errorf("log line contains caller or body data %q: %s", tt.not, got)
			}
		})
	}
}

func TestNoLeakEverywhere(t *testing.T) {
	const canary = "LEAKCANARY9f3b2"
	base := keyErr("secret key", "must start with sk_test_ or sk_live_", "sk_test_"+canary)
	for name, err := range map[string]error{"direct": base, "wrapped": fmt.Errorf("x: %w", base)} {
		t.Run(name, func(t *testing.T) {
			outs := []string{}
			for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
				outs = append(outs, fmt.Sprintf(f, err))
			}
			var tb, jb bytes.Buffer
			slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
			slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", err)
			outs = append(outs, tb.String(), jb.String())
			for i, o := range outs {
				if strings.Contains(o, canary) {
					t.Errorf("output %d leaks the key: %s", i, o)
				}
			}
		})
	}
}

func TestNoLeakOTPInValidation(t *testing.T) {
	const canary = "OTPCANARY7d1e"
	pm := Omari("771234567")
	pm.MobileMoney.Omari.OTP = canary
	pm.MobileMoney.Omari.OTPReference = "REFCANARY"
	problems := ChargeCreateParams{Amount: 1, Currency: CurrencyUSD, Source: SourcePOS, PaymentMethod: pm, Description: "abc"}.validate()
	if len(problems) != 3 {
		t.Fatalf("want 3 problems (otp, otp_reference, description), got %#v", problems)
	}
	for _, p := range problems {
		if strings.Contains(p.Param+p.Rule+p.Got+p.Hint, canary) {
			t.Errorf("problem carries the otp: %#v", p)
		}
	}
	err := &ValidationError{Op: "Charges.Create", Problems: problems}
	outs := []string{}
	for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
		outs = append(outs, fmt.Sprintf(f, err), fmt.Sprintf(f, fmt.Errorf("x: %w", err)))
	}
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", err)
	outs = append(outs, tb.String(), jb.String())
	for i, o := range outs {
		if strings.Contains(o, canary) {
			t.Errorf("output %d leaks the otp: %s", i, o)
		}
	}
}

func TestNoLeakClientSecretInDecodeError(t *testing.T) {
	err := goldenCases()["decode_client_secret"]
	outs := []string{}
	for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
		outs = append(outs, fmt.Sprintf(f, err))
	}
	var tb, jb bytes.Buffer
	slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
	slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", err)
	outs = append(outs, tb.String(), jb.String())
	for i, o := range outs {
		if strings.Contains(o, "LEAKCANARY4c1d") {
			t.Errorf("output %d leaks the client secret: %s", i, o)
		}
	}
}

func TestAsTypeStillWorks(t *testing.T) {
	check := func(name string, ok bool) {
		if !ok {
			t.Errorf("errors.AsType failed for %s", name)
		}
	}
	w := func(e error) error { return fmt.Errorf("wrap: %w", e) }
	_, ok := errors.AsType[*Error](w(&Error{}))
	check("Error", ok)
	_, ok = errors.AsType[*ValidationError](w(&ValidationError{}))
	check("ValidationError", ok)
	_, ok = errors.AsType[*ConfigError](w(configErr("a", "b", "")))
	check("ConfigError", ok)
	_, ok = errors.AsType[*TransportError](w(&TransportError{}))
	check("TransportError", ok)
	_, ok = errors.AsType[*DecodeError](w(&DecodeError{}))
	check("DecodeError", ok)
	_, ok = errors.AsType[*PagingError](w(&PagingError{}))
	check("PagingError", ok)
}
