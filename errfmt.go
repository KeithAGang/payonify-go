package payonify

import (
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
)

// The rustc-style view of the five error types. %+v prints a block, LogValue gives slog the same
// facts. Response bodies never go into LogValue, because they can hold customers' personal data.

type (
	plainError           Error
	plainValidationError ValidationError
	plainConfigError     ConfigError
	plainTransportError  TransportError
	plainDecodeError     DecodeError
	plainPagingError     PagingError
)

// formatErr applies the verb rules shared by all five types. plain has no methods, so %#v can't recurse.
func formatErr(s fmt.State, verb rune, err error, plain any, block func() string) {
	switch {
	case verb == 'v' && s.Flag('#'):
		fmt.Fprintf(s, "%#v", plain)
	case verb == 'v' && s.Flag('+'):
		io.WriteString(s, block())
	case verb == 'q':
		io.WriteString(s, strconv.Quote(err.Error()))
	default:
		io.WriteString(s, err.Error())
	}
}

func (e *Error) Format(s fmt.State, verb rune) { formatErr(s, verb, e, (*plainError)(e), e.block) }
func (e *ValidationError) Format(s fmt.State, verb rune) {
	formatErr(s, verb, e, (*plainValidationError)(e), e.block)
}
func (e *ConfigError) Format(s fmt.State, verb rune) {
	formatErr(s, verb, e, (*plainConfigError)(e), e.block)
}
func (e *TransportError) Format(s fmt.State, verb rune) {
	formatErr(s, verb, e, (*plainTransportError)(e), e.block)
}
func (e *DecodeError) Format(s fmt.State, verb rune) {
	formatErr(s, verb, e, (*plainDecodeError)(e), e.block)
}

func (e *PagingError) Format(s fmt.State, verb rune) {
	formatErr(s, verb, e, (*plainPagingError)(e), e.block)
}

// block collects the lines of a %+v view. Empty values are left out.
type block []string

func (b *block) arrow(k, v string) {
	if v != "" {
		*b = append(*b, "  --> "+k+": "+v)
	}
}

func (b *block) eq(k, v string) {
	if v != "" {
		*b = append(*b, "   = "+k+": "+v)
	}
}

func (b block) String() string { return strings.Join(b, "\n") }

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func (e *Error) block() string {
	head := "payonify: " + e.Op + " failed: "
	status := strconv.Itoa(e.HTTPStatus)
	switch {
	case e.Code != "" && e.Type != "":
		head += string(e.Type) + " (" + status + " " + string(e.Code) + ")"
	case e.Code != "":
		head += status + " " + string(e.Code)
	case e.Body != "":
		head += status + " with a non-JSON body"
	default:
		head += status + " with an empty body"
	}
	b := block{head}
	b.arrow("param", e.Param)
	b.eq("message", e.Message)
	b.eq("body", e.Body)
	b.eq("help", e.Hint)
	b.eq("docs", e.DocURL)
	if e.Method != "" {
		b.eq("request", e.Method+" "+e.Path)
	}
	switch {
	case e.RequestID != "" && e.Attempts > 0:
		b.eq("request id", e.RequestID+" ("+plural(e.Attempts, "attempt")+")")
	case e.RequestID != "":
		b.eq("request id", e.RequestID)
	case e.Attempts > 0:
		b.eq("attempts", strconv.Itoa(e.Attempts))
	}
	if e.IdempotencyKey != "" {
		note := "(Payonify may give this same answer again for this key; use a new key for a new attempt)"
		if e.OutcomeUnknown {
			note = "(the outcome is unknown: pass it to WithIdempotencyKey to retry safely)"
		}
		b.eq("idempotency key", e.IdempotencyKey+" "+note)
	}
	return b.String()
}

func (e *PagingError) block() string {
	b := block{"payonify: " + e.Op + ": broken paging cursor on page " + strconv.Itoa(e.Page) +
		" (after " + plural(e.Items, "item") + ")"}
	b.arrow("paging", e.Reason.String())
	b.eq("request id", e.RequestID)
	b.eq("help", "the items so far are valid, but Payonify sent a page that can't be followed; send the request id to Payonify support, and restart the walk later or page by hand with List")
	return b.String()
}

// idemKey adds the retry hint for a call that was sent with an Idempotency-Key.
func (b *block) idemKey(key string) {
	if key != "" {
		b.eq("idempotency key", key+" (pass it to WithIdempotencyKey to retry safely)")
	}
}

func (e *ValidationError) block() string {
	head := "payonify: "
	if e.Op != "" {
		head += e.Op + ": "
	}
	if len(e.Problems) == 0 {
		return head + "invalid request, request not sent"
	}
	b := block{head + plural(len(e.Problems), "invalid param") + ", request not sent"}
	for _, p := range e.Problems {
		b.arrow("param", p.Param)
		b.eq("rule", p.Rule)
		b.eq("got", p.Got)
		b.eq("help", p.Hint)
	}
	return b.String()
}

func (e *ConfigError) block() string {
	b := block{"payonify: New: invalid config"}
	b.arrow("field", e.Field)
	b.eq("rule", e.Rule)
	if e.Got != "" {
		b.eq("got", strconv.Quote(e.Got))
	}
	return b.String()
}

func (e *TransportError) block() string {
	b := block{"payonify: " + e.Op + ": " + e.Kind.String() + " after " + plural(e.Attempts, "attempt")}
	if e.Err != nil {
		b.eq("cause", e.Err.Error())
	}
	b.idemKey(e.IdempotencyKey)
	b.eq("help", e.Kind.hint())
	return b.String()
}

func (e *DecodeError) block() string {
	b := block{"payonify: " + e.Op + ": could not decode the response"}
	b.arrow("field", e.Field)
	b.eq("want", e.Want)
	if e.Want != "" {
		b.eq("got", e.Got)
	}
	if e.Err != nil {
		b.eq("cause", e.Err.Error())
	}
	b.eq("body", e.Snippet)
	b.eq("request id", e.RequestID)
	b.idemKey(e.IdempotencyKey)
	b.eq("help", decodeHint)
	return b.String()
}

// attrs collects the non-empty attributes of a LogValue.
type attrs []slog.Attr

func (a *attrs) str(k, v string) {
	if v != "" {
		*a = append(*a, slog.String(k, v))
	}
}

func (a *attrs) num(k string, n int) {
	if n != 0 {
		*a = append(*a, slog.Int(k, n))
	}
}

func (e *Error) LogValue() slog.Value {
	var a attrs
	a.str("op", e.Op)
	a.num("http_status", e.HTTPStatus)
	a.str("type", string(e.Type))
	a.str("code", string(e.Code))
	a.str("param", e.Param)
	a.str("message", e.Message)
	a.str("method", e.Method)
	a.str("path", e.Path)
	a.str("doc_url", e.DocURL)
	a.str("request_id", e.RequestID)
	a.num("attempts", e.Attempts)
	a.str("idempotency_key", e.IdempotencyKey)
	if e.OutcomeUnknown {
		a = append(a, slog.Bool("outcome_unknown", true))
	}
	return slog.GroupValue(a...)
}

func (e *ValidationError) LogValue() slog.Value {
	var a attrs
	a.str("op", e.Op)
	a.num("count", len(e.Problems))
	// Got is the caller's own input, such as a customer's phone number, so it stays out of logs.
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.Param + ": " + p.Rule
	}
	a.str("problems", strings.Join(parts, "; "))
	return slog.GroupValue(a...)
}

func (e *ConfigError) LogValue() slog.Value {
	var a attrs
	a.str("field", e.Field)
	a.str("rule", e.Rule)
	a.str("got", e.Got)
	return slog.GroupValue(a...)
}

func (e *TransportError) LogValue() slog.Value {
	var a attrs
	a.str("op", e.Op)
	a.str("kind", e.Kind.String())
	a.num("attempts", e.Attempts)
	if e.Err != nil {
		a.str("cause", e.Err.Error())
	}
	a.str("idempotency_key", e.IdempotencyKey)
	return slog.GroupValue(a...)
}

func (e *DecodeError) LogValue() slog.Value {
	var a attrs
	a.str("op", e.Op)
	a.str("field", e.Field)
	a.str("want", e.Want)
	a.str("got", e.Got)
	if e.Err != nil {
		a.str("cause", e.Err.Error())
	}
	a.str("request_id", e.RequestID)
	a.str("idempotency_key", e.IdempotencyKey)
	return slog.GroupValue(a...)
}

func (e *PagingError) LogValue() slog.Value {
	var a attrs
	a.str("op", e.Op)
	a.num("page", e.Page)
	a.num("items", e.Items)
	a.str("reason", e.Reason.String())
	a.str("request_id", e.RequestID)
	return slog.GroupValue(a...)
}
