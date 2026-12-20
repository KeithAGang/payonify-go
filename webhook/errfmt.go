package webhook

import (
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// The rustc-style view of *Error: %+v prints a block with a help line, LogValue gives slog the same
// facts. Error fields never hold the secret, a signature or the body, so neither view can leak them.

type plainError Error

// Format applies the verb rules. plainError has no methods, so %#v can't recurse.
func (e *Error) Format(s fmt.State, verb rune) {
	switch {
	case verb == 'v' && s.Flag('#'):
		fmt.Fprintf(s, "%#v", (*plainError)(e))
	case verb == 'v' && s.Flag('+'):
		io.WriteString(s, e.block())
	case verb == 'q':
		io.WriteString(s, strconv.Quote(e.Error()))
	default:
		io.WriteString(s, e.Error())
	}
}

// hint says what to do about a Kind. An unknown Kind has none.
func (k Kind) hint() string {
	switch k {
	case KindInvalidConfig:
		return "use the project's webhook signing secret exactly as the dashboard shows it, whsec_ prefix included; WithTolerance takes 1s to 1h"
	case KindMalformedHeader:
		return "pass the header value exactly as received: r.Header.Get(webhook.SignatureHeader)"
	case KindSignatureMismatch:
		return "pass the raw request body, read before any JSON decoding, and the secret of the project (and mode) that sent it; answer 400, which Payonify never retries"
	case KindOutsideTolerance:
		return "check this server's clock (NTP); Payonify signs each retry with a fresh t, so a stale t means a replay or a clock that is off"
	case KindWrongType:
		return "use the accessor that matches ev.Type, or RawObject for types this SDK doesn't model yet"
	}
	return ""
}

func (e *Error) block() string {
	b := []string{"webhook: " + e.Op + ": " + e.Kind.String()}
	add := func(k, v string) {
		if v != "" {
			b = append(b, "   = "+k+": "+v)
		}
	}
	add("rule", e.Rule)
	if e.Kind == KindOutsideTolerance {
		d, dir := e.Skew, "past"
		if d < 0 {
			d, dir = -d, "future"
		}
		add("skew", d.Round(time.Millisecond).String()+" (t in the "+dir+")")
		add("tolerance", e.Tolerance.String())
	}
	add("help", e.Kind.hint())
	return strings.Join(b, "\n")
}

func (e *Error) LogValue() slog.Value {
	var a []slog.Attr
	add := func(k, v string) {
		if v != "" {
			a = append(a, slog.String(k, v))
		}
	}
	add("op", e.Op)
	add("kind", e.Kind.String())
	add("rule", e.Rule)
	if e.Kind == KindOutsideTolerance {
		a = append(a, slog.Duration("skew", e.Skew), slog.Duration("tolerance", e.Tolerance))
	}
	return slog.GroupValue(a...)
}
