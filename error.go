package payonify

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ErrorType is the API's error category. It is an open set: unknown values decode fine.
type ErrorType string

const (
	ErrorTypeInvalidRequest      ErrorType = "invalid_request_error"
	ErrorTypeAuthentication      ErrorType = "authentication_error"
	ErrorTypeAPI                 ErrorType = "api_error"
	ErrorTypeGateway             ErrorType = "gateway_error"
	ErrorTypeProviderUnavailable ErrorType = "provider_unavailable"
	ErrorTypeIdempotency         ErrorType = "idempotency_error"
	ErrorTypeRateLimit           ErrorType = "rate_limit_error"
)

// ErrorCode is the API's machine-readable error code. It is an open set.
type ErrorCode string

// ConfigError reports a bad client option. Got is always safe to print.
type ConfigError struct{ Field, Rule, Got string }

func (e *ConfigError) Error() string {
	s := "payonify: New: " + e.Field + " " + e.Rule
	if e.Got != "" {
		s += fmt.Sprintf(", got %q", e.Got)
	}
	return s
}

func configErr(field, rule, got string) *ConfigError { return &ConfigError{field, rule, got} }

// keyErr stores only the redacted key, never the raw one.
func keyErr(field, rule, key string) *ConfigError { return &ConfigError{field, rule, redactKey(key)} }

// keyPrefixes are the only parts of a key redactKey may show, longest first.
var keyPrefixes = []string{"sk_live_", "sk_test_", "pk_live_", "pk_test_", "sk_", "pk_"}

// redactKey keeps only a known key prefix and replaces the rest with "…".
// A malformed key shows nothing of itself.
func redactKey(k string) string {
	if k == "" {
		return ""
	}
	for _, p := range keyPrefixes {
		if strings.HasPrefix(k, p) {
			return p + "…"
		}
	}
	return "…"
}

// Problem is one broken rule in a request. Hint is for the 1.2b formatter.
type Problem struct{ Param, Rule, Got, Hint string }

// ValidationError reports every problem found in a request, before any network call.
type ValidationError struct {
	Op       string
	Problems []Problem
}

func (e *ValidationError) Error() string {
	s := "payonify: "
	if e.Op != "" {
		s += e.Op + ": "
	}
	if len(e.Problems) == 0 {
		return s + "invalid request"
	}
	p := e.Problems[0]
	s += p.Param + " " + p.Rule
	if p.Got != "" {
		s += ", got " + p.Got
	}
	if n := len(e.Problems) - 1; n > 0 {
		s += fmt.Sprintf(" (and %d more)", n)
	}
	return s
}

// Error is the API answering with a non-2xx status.
type Error struct {
	Op, Method, Path                  string
	HTTPStatus                        int
	Type                              ErrorType
	Code                              ErrorCode
	Message, Param, DocURL, RequestID string
	Attempts                          int
	// IdempotencyKey is the Idempotency-Key the call was sent with; reuse it with WithIdempotencyKey to retry
	// safely. Empty for GETs.
	IdempotencyKey string
	Hint           string
	Body           string
}

func (e *Error) Error() string {
	s := fmt.Sprintf("payonify: %s: %d", e.Op, e.HTTPStatus)
	switch {
	case e.Code != "":
		s += " " + string(e.Code)
		if e.Param != "" {
			s += " at " + e.Param
		}
		return s + ": " + e.Message
	case e.Body != "":
		return s + " with a non-JSON body: " + e.Body
	}
	return s + " with an empty body"
}

// newAPIError turns a non-2xx response into an *Error, whether or not the body is JSON.
func newAPIError(op, method, path string, status int, h http.Header, body []byte) *Error {
	e := &Error{Op: op, Method: method, Path: path, HTTPStatus: status, RequestID: h.Get("X-Request-Id")}
	var env struct {
		Error struct {
			Type    ErrorType `json:"type"`
			Code    ErrorCode `json:"code"`
			Message string    `json:"message"`
			Param   *string   `json:"param"`
			DocURL  string    `json:"doc_url"`
		} `json:"error"`
	}
	if decodeJSON(body, &env) != nil || env.Error.Code == "" {
		e.Body = snippet(body)
		return e
	}
	e.Type, e.Code, e.Message, e.DocURL = env.Error.Type, env.Error.Code, env.Error.Message, env.Error.DocURL
	e.Hint = hints[e.Code]
	if env.Error.Param != nil {
		e.Param = *env.Error.Param
	}
	return e
}

// TransportKind says why a request never got an API answer.
type TransportKind int

const (
	TransportAttemptTimeout TransportKind = iota
	TransportCanceled
	TransportConnection
)

func (k TransportKind) String() string {
	switch k {
	case TransportAttemptTimeout:
		return "attempt timed out"
	case TransportCanceled:
		return "canceled"
	}
	return "connection failed"
}

// TransportError reports a request that failed before the API answered.
type TransportError struct {
	Op       string
	Kind     TransportKind
	Attempts int
	Err      error
	// IdempotencyKey is the Idempotency-Key the call was sent with; reuse it with WithIdempotencyKey to retry
	// safely. Empty for GETs.
	IdempotencyKey string
}

func (e *TransportError) Error() string {
	noun := "attempts"
	if e.Attempts == 1 {
		noun = "attempt"
	}
	return fmt.Sprintf("payonify: %s: %s after %d %s: %v", e.Op, e.Kind, e.Attempts, noun, e.Err)
}

func (e *TransportError) Unwrap() error { return e.Err }

// DecodeError reports a 2xx body that didn't fit our struct.
type DecodeError struct {
	Op, Field, Want, Got, Snippet, RequestID string
	Err                                      error
	// IdempotencyKey is the Idempotency-Key the call was sent with; reuse it with WithIdempotencyKey to retry
	// safely. Empty for GETs.
	IdempotencyKey string
}

func (e *DecodeError) Error() string {
	s := "payonify: " + e.Op + ": decode response"
	if e.Field != "" {
		s += " at " + e.Field
	}
	if e.Want != "" {
		s += ": want " + e.Want + ", got " + e.Got
	} else if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *DecodeError) Unwrap() error { return e.Err }

// IsCode reports whether err is, or wraps, an *Error with the given code.
func IsCode(err error, code ErrorCode) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Code == code
}

func IsNotFound(err error) bool {
	return IsCode(err, CodeResourceMissing) || IsCode(err, CodeNotFound)
}

func IsInvalidParam(err error) bool {
	return IsCode(err, CodeParameterInvalid) || IsCode(err, CodeInvalidParam)
}

// clientSecretValue matches a "client_secret" string value, including one the input cuts off.
var clientSecretValue = regexp.MustCompile(`(?s)("client_secret"\s*:\s*")(?:[^"\\]|\\.?)*("?)`)

// snippet returns at most 256 bytes of b as valid UTF-8, cut on a rune boundary, with "…" if cut.
// Every client_secret value is replaced with [redacted] before the cut.
func snippet(b []byte) string {
	s := strings.ToValidUTF8(string(b), "�")
	s = clientSecretValue.ReplaceAllString(s, "${1}[redacted]${2}")
	if len(s) <= 256 {
		return s
	}
	cut := 256
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
