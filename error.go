package payonify

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/KeithAGang/payonify-go/internal/wire"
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
	// when OutcomeUnknown is true. Empty for GETs.
	IdempotencyKey string
	// OutcomeUnknown says that a POST may have taken effect even though this error came back: the status is
	// 409 or 5xx, or an earlier attempt in the same call got a 5xx or no complete answer.
	OutcomeUnknown bool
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
		if e.Message == "" {
			return s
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
			Type    ErrorType     `json:"type"`
			Code    ErrorCode     `json:"code"`
			Message lenientString `json:"message"`
			Param   *string       `json:"param"`
			DocURL  string        `json:"doc_url"`
		} `json:"error"`
	}
	if decodeJSON(body, &env) != nil || env.Error.Code == "" {
		e.Body = snippet(body)
		e.redirectHint()
		return e
	}
	e.Type, e.Code, e.Message, e.DocURL = env.Error.Type, env.Error.Code, string(env.Error.Message), env.Error.DocURL
	e.Hint = hints[e.Code]
	if env.Error.Param != nil {
		e.Param = *env.Error.Param
	}
	e.redirectHint()
	return e
}

// redirectHint explains a 3xx that has no hint of its own.
func (e *Error) redirectHint() {
	if e.Hint == "" && e.HTTPStatus >= 300 && e.HTTPStatus <= 399 {
		e.Hint = "Payonify's API never redirects, and the SDK doesn't follow redirects because they could expose your keys; check WithBaseURL and any proxy"
	}
}

// lenientString decodes a JSON string as itself and any other JSON value as "". Payonify has sent
// "message":{} on a 422 (seen live 2026-12-21), and that must not hide the error's code.
type lenientString string

func (l *lenientString) UnmarshalJSON(data []byte) error {
	var s string
	if decodeJSON(data, &s) != nil {
		*l = ""
		return nil
	}
	*l = lenientString(s)
	return nil
}

// TransportKind says why a request got no API answer, or only part of one.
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

// TransportError reports a request that failed before the API answered, or whose answer didn't arrive in full.
// It also reports a call whose context ended while it waited to retry; errors.As then reaches the last
// attempt's *Error or *TransportError too.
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

// ErrBrokenCursor matches, through errors.Is, a *PagingError: an All walk stopped because Payonify sent a
// page whose cursor can't be followed. Two states cause it: has_next_page is true but end_cursor is
// null or empty (PagingCursorMissing), or end_cursor is the cursor that was just sent, which would loop
// forever (PagingCursorRepeated). The items yielded before the error are valid.
var ErrBrokenCursor = errors.New("payonify: broken paging cursor")

// PagingReason says why a cursor can't be followed.
type PagingReason int

const (
	PagingCursorMissing PagingReason = iota + 1
	PagingCursorRepeated
)

func (r PagingReason) String() string {
	switch r {
	case PagingCursorMissing:
		return "has_next_page is true but end_cursor is null"
	case PagingCursorRepeated:
		return "end_cursor is the cursor that was just sent"
	}
	return "unknown"
}

// PagingError reports an All walk that stopped on a page whose cursor can't be followed. It never holds
// a cursor. errors.Is(err, ErrBrokenCursor) matches it.
type PagingError struct {
	Op        string // "Charges.All"
	Page      int    // the page whose paging was broken, counting from 1
	Items     int    // items already yielded to the loop, that page's included
	Reason    PagingReason
	RequestID string // that page's X-Request-Id
}

func (e *PagingError) Error() string {
	return fmt.Sprintf("payonify: %s: broken cursor on page %d: %s", e.Op, e.Page, e.Reason)
}

// Is makes errors.Is(err, ErrBrokenCursor) true. There is no Unwrap.
func (e *PagingError) Is(target error) bool { return target == ErrBrokenCursor }

// IsCode reports whether err is, or wraps, an *Error with the given code.
func IsCode(err error, code ErrorCode) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Code == code
}

// IsOutcomeUnknown reports whether the request behind err may have taken effect, so money may have moved. Retry
// it with the same idempotency key. When it is false, Payonify refused the request or it was never sent.
func IsOutcomeUnknown(err error) bool {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.OutcomeUnknown
	}
	// Only a POST has a key.
	if e, ok := errors.AsType[*TransportError](err); ok {
		return e.IdempotencyKey != ""
	}
	if e, ok := errors.AsType[*DecodeError](err); ok {
		return e.IdempotencyKey != ""
	}
	return false
}

func IsNotFound(err error) bool {
	return IsCode(err, CodeResourceMissing) || IsCode(err, CodeNotFound)
}

func IsInvalidParam(err error) bool {
	return IsCode(err, CodeParameterInvalid) || IsCode(err, CodeInvalidParam)
}

// snippet returns a scrubbed, bounded view of b. See wire.Snippet.
func snippet(b []byte) string { return wire.Snippet(b) }
