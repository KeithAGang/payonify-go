package payonify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRedactKey(t *testing.T) {
	tests := []struct{ in, want string }{
		{"sk_live_abc", "sk_live_…"},
		{"pk_test_x", "pk_test_…"},
		{"sk_xxsecret", "sk_…"},
		{"secret", "…"},
		{"", ""},
		{"sk_test_" + strings.Repeat("a", 40), "sk_test_…"},
		// Malformed keys keep nothing but a known prefix.
		{"Xk9f2Qm_restofsecret", "…"},
		{"sk_li_secret", "sk_…"},
		{"pk_", "pk_…"},
		{"sk", "…"},
	}
	for _, tt := range tests {
		if got := redactKey(tt.in); got != tt.want {
			t.Errorf("redactKey(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestConfigErrorMessage(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"empty got", configErr("secret key", "is required", ""), "payonify: New: secret key is required"},
		{"key got", keyErr("secret key", "must start with sk_test_ or sk_live_", "sk_xxsecret"),
			`payonify: New: secret key must start with sk_test_ or sk_live_, got "sk_…"`},
		{"base url", configErr("base URL", "must use https", "http://example.com/v1"),
			`payonify: New: base URL must use https, got "http://example.com/v1"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNoKeyLeak(t *testing.T) {
	const canary = "LEAKCANARY9f3b2"
	err := keyErr("secret key", "is invalid", "sk_test_"+canary)
	outs := []string{
		err.Error(),
		fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err),
		fmt.Sprintf("%#v", err), fmt.Sprintf("%s", err),
	}
	for i, o := range outs {
		if o == "" || strings.Contains(o, canary) {
			t.Errorf("output %d = %q: empty or leaks the key", i, o)
		}
	}
}

func TestValidationErrorMessage(t *testing.T) {
	tests := []struct {
		name string
		err  *ValidationError
		want string
	}{
		{"one with got", &ValidationError{Op: "Charges.Create", Problems: []Problem{{Param: "amount", Rule: "must be positive", Got: "0"}}},
			"payonify: Charges.Create: amount must be positive, got 0"},
		{"one without got", &ValidationError{Op: "Charges.Create", Problems: []Problem{{Param: "currency", Rule: "is required"}}},
			"payonify: Charges.Create: currency is required"},
		{"three", &ValidationError{Op: "Charges.Create", Problems: []Problem{
			{Param: "amount", Rule: "must be positive", Got: "0"}, {Param: "currency", Rule: "is required"}, {Param: "phone", Rule: "is invalid", Got: `"abc"`}}},
			"payonify: Charges.Create: amount must be positive, got 0 (and 2 more)"},
		{"empty op", &ValidationError{Problems: []Problem{{Param: "amount", Rule: "must be positive", Got: "0"}}},
			"payonify: amount must be positive, got 0"},
		{"no problems", &ValidationError{Op: "Charges.Create"}, "payonify: Charges.Create: invalid request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAPIErrorFromJSON(t *testing.T) {
	h := http.Header{}
	h.Set("X-Request-Id", "req_123")
	body := []byte(`{"error":{"type":"invalid_request_error","code":"parameter_invalid","message":"amount must be positive","param":"amount","doc_url":"https://docs.payonify.com/errors#parameter_invalid"}}`)
	e := newAPIError("Charges.Create", "POST", "/v1/charges", 400, h, body)
	want := Error{
		Op: "Charges.Create", Method: "POST", Path: "/v1/charges", HTTPStatus: 400,
		Type: ErrorTypeInvalidRequest, Code: CodeParameterInvalid, Message: "amount must be positive",
		Param: "amount", DocURL: "https://docs.payonify.com/errors#parameter_invalid", RequestID: "req_123",
	}
	if *e != want {
		t.Errorf("got %+v, want %+v", *e, want)
	}
	if got, w := e.Error(), "payonify: Charges.Create: 400 parameter_invalid at amount: amount must be positive"; got != w {
		t.Errorf("Error() = %q, want %q", got, w)
	}

	t.Run("param null", func(t *testing.T) {
		e := newAPIError("Charges.Get", "GET", "/v1/charges/x", 404, nil,
			[]byte(`{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no such charge","param":null}}`))
		if e.Param != "" || e.Code != CodeResourceMissing || e.RequestID != "" {
			t.Errorf("got %+v", *e)
		}
		if got, w := e.Error(), "payonify: Charges.Get: 404 resource_missing: no such charge"; got != w {
			t.Errorf("Error() = %q, want %q", got, w)
		}
	})
	t.Run("unknown type and code", func(t *testing.T) {
		e := newAPIError("Op", "GET", "/", 418, nil, []byte(`{"error":{"type":"teapot_error","code":"short_and_stout","message":"m"}}`))
		if e.Type != "teapot_error" || e.Code != "short_and_stout" || e.Message != "m" || e.Body != "" {
			t.Errorf("got %+v", *e)
		}
	})
}

func TestAPIErrorFromSpecExample(t *testing.T) {
	// Copied from components.responses.Unauthorized.examples.missing_credentials in api/openapi.yaml.
	body := []byte(`{"error":{"type":"authentication_error","code":"missing_credentials","message":"Authorization header is missing or malformed. Use Basic authentication with your publishable key and secret key.","param":"authorization","doc_url":"https://docs.payonify.com/errors#missing_credentials"}}`)
	e := newAPIError("Charges.List", "GET", "/v1/charges", 401, nil, body)
	if e.Type != ErrorTypeAuthentication || e.Code != "missing_credentials" || e.Param != "authorization" ||
		e.Message != "Authorization header is missing or malformed. Use Basic authentication with your publishable key and secret key." ||
		e.DocURL != "https://docs.payonify.com/errors#missing_credentials" || e.HTTPStatus != 401 {
		t.Errorf("got %+v", *e)
	}
}

func TestAPIErrorNonJSON(t *testing.T) {
	tests := []struct {
		name, body, wantBody, wantMsg string
	}{
		{"html", "<html>Bad Gateway</html>", "<html>Bad Gateway</html>", "payonify: Op: 502 with a non-JSON body: <html>Bad Gateway</html>"},
		{"empty", "", "", "payonify: Op: 502 with an empty body"},
		{"json no code", `{"foo":1}`, `{"foo":1}`, `payonify: Op: 502 with a non-JSON body: {"foo":1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newAPIError("Op", "GET", "/", 502, nil, []byte(tt.body))
			if e.Code != "" || e.Type != "" || e.Message != "" || e.Body != tt.wantBody {
				t.Errorf("got %+v", *e)
			}
			if got := e.Error(); got != tt.wantMsg {
				t.Errorf("Error() = %q, want %q", got, tt.wantMsg)
			}
		})
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("a", 300)
	// 255 ASCII bytes then a 3-byte rune occupying bytes 255..257: straddles 256.
	straddle := strings.Repeat("a", 255) + "€" + "tail"
	tests := []struct{ name, in, want string }{
		{"short", "hello", "hello"},
		{"long", long, strings.Repeat("a", 256) + "…"},
		{"straddle", straddle, strings.Repeat("a", 255) + "…"},
		{"invalid utf8", "a\xffb", "a�b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := snippet([]byte(tt.in)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTransportErrorMessage(t *testing.T) {
	tests := []struct {
		name string
		err  *TransportError
		want string
	}{
		{"timeout", &TransportError{Op: "Do", Kind: TransportAttemptTimeout, Attempts: 3, Err: context.DeadlineExceeded},
			"payonify: Do: attempt timed out after 3 attempts: context deadline exceeded"},
		{"canceled", &TransportError{Op: "Do", Kind: TransportCanceled, Attempts: 1, Err: context.Canceled},
			"payonify: Do: canceled after 1 attempt: context canceled"},
		{"connection", &TransportError{Op: "Do", Kind: TransportConnection, Attempts: 2, Err: errors.New("dial tcp: refused")},
			"payonify: Do: connection failed after 2 attempts: dial tcp: refused"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	if !errors.Is(tests[0].err, context.DeadlineExceeded) {
		t.Error("errors.Is DeadlineExceeded failed")
	}
	if !errors.Is(tests[1].err, context.Canceled) {
		t.Error("errors.Is Canceled failed")
	}
}

func TestDecodeErrorMessage(t *testing.T) {
	inner := errors.New("unexpected end of JSON input")
	tests := []struct {
		name string
		err  *DecodeError
		want string
	}{
		{"field want got", &DecodeError{Op: "Charges.Get", Field: "amount", Want: "integer", Got: "string"},
			"payonify: Charges.Get: decode response at amount: want integer, got string"},
		{"field err", &DecodeError{Op: "Charges.Get", Field: "amount", Err: inner},
			"payonify: Charges.Get: decode response at amount: unexpected end of JSON input"},
		{"err only", &DecodeError{Op: "Charges.Get", Err: inner},
			"payonify: Charges.Get: decode response: unexpected end of JSON input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	if !errors.Is(tests[2].err, inner) {
		t.Error("errors.Is did not reach Err")
	}
}

func TestHelpers(t *testing.T) {
	mk := func(c ErrorCode) error { return fmt.Errorf("op: %w", &Error{Code: c}) }
	if !IsCode(mk("x"), "x") || IsCode(mk("x"), "y") {
		t.Error("IsCode")
	}
	for _, c := range []ErrorCode{CodeResourceMissing, CodeNotFound} {
		if !IsNotFound(mk(c)) {
			t.Errorf("IsNotFound(%s) = false", c)
		}
	}
	for _, c := range []ErrorCode{CodeParameterInvalid, CodeInvalidParam} {
		if !IsInvalidParam(mk(c)) {
			t.Errorf("IsInvalidParam(%s) = false", c)
		}
	}
	if IsNotFound(mk(CodeInvalidParam)) || IsInvalidParam(mk(CodeNotFound)) {
		t.Error("cross-match")
	}
	for _, err := range []error{nil, &ValidationError{Op: "x"}, errors.New("plain")} {
		if IsCode(err, "x") || IsNotFound(err) || IsInvalidParam(err) {
			t.Errorf("helper true for %v", err)
		}
	}
}

func TestAsType(t *testing.T) {
	check := func(name string, ok bool) {
		if !ok {
			t.Errorf("%s not found", name)
		}
	}
	wrap := func(e error) error { return fmt.Errorf("outer: %w", e) }
	_, ok := errors.AsType[*ConfigError](wrap(configErr("f", "r", "")))
	check("ConfigError", ok)
	_, ok = errors.AsType[*ValidationError](wrap(&ValidationError{}))
	check("ValidationError", ok)
	_, ok = errors.AsType[*Error](wrap(&Error{}))
	check("Error", ok)
	_, ok = errors.AsType[*TransportError](wrap(&TransportError{}))
	check("TransportError", ok)
	_, ok = errors.AsType[*DecodeError](wrap(&DecodeError{}))
	check("DecodeError", ok)
}

// Seen live on 2026-12-21: a checkout validation 422 sent "message":{} instead of a string. The code, type
// and param must still come through, so IsCode and IsInvalidParam work.
func TestAPIErrorNonStringMessage(t *testing.T) {
	tests := []struct {
		name, message, wantMsg, wantErr string
	}{
		{"empty object (live)", `{}`, "", "payonify: Op: 422 parameter_invalid at line_items"},
		{"null", `null`, "", "payonify: Op: 422 parameter_invalid at line_items"},
		{"number", `42`, "", "payonify: Op: 422 parameter_invalid at line_items"},
		{"array", `["a","b"]`, "", "payonify: Op: 422 parameter_invalid at line_items"},
		{"string", `"too short"`, "too short", "payonify: Op: 422 parameter_invalid at line_items: too short"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"error":{"code":"parameter_invalid","message":` + tt.message +
				`,"type":"invalid_request_error","param":"line_items","doc_url":"https://docs.payonify.com/errors#parameter_invalid"}}`
			e := newAPIError("Op", "POST", "/v1/checkout/sessions", 422, nil, []byte(body))
			if e.Code != CodeParameterInvalid || e.Type != ErrorTypeInvalidRequest || e.Param != "line_items" ||
				e.DocURL != "https://docs.payonify.com/errors#parameter_invalid" || e.Message != tt.wantMsg || e.Body != "" {
				t.Errorf("got %+v", *e)
			}
			if !IsInvalidParam(e) || e.Hint != hints[CodeParameterInvalid] {
				t.Errorf("IsInvalidParam = %v, hint %q", IsInvalidParam(e), e.Hint)
			}
			if got := e.Error(); got != tt.wantErr {
				t.Errorf("Error() = %q, want %q", got, tt.wantErr)
			}
		})
	}
}
