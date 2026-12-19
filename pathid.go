package payonify

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ID prefixes, one per resource.
const (
	prefixCharge          = "ch_"
	prefixCheckoutSession = "cs_"
	prefixRefund          = "re_"
	prefixPayout          = "po_"
	prefixTransfer        = "tr_"
	prefixReversal        = "rev_"
)

// pathID checks id before it goes into a URL path and returns it escaped.
// param names the argument in messages.
func pathID(param, prefix, id string) (string, []Problem) {
	if id == "" {
		return "", []Problem{{Param: param, Rule: "is required"}}
	}
	if !strings.HasPrefix(id, prefix) {
		return "", []Problem{{Param: param, Rule: "must start with " + prefix, Got: shortQuote(id)}}
	}
	if id == prefix {
		return "", []Problem{{Param: param, Rule: "must have characters after " + prefix, Got: shortQuote(id)}}
	}
	return url.PathEscape(id), nil
}

// shortQuote quotes s and cuts the result to 40 bytes on a UTF-8 boundary, adding "…".
func shortQuote(s string) string {
	q := strconv.Quote(s)
	if len(q) <= 40 {
		return q
	}
	n := 40
	for n > 0 && !utf8.RuneStart(q[n]) {
		n--
	}
	return q[:n] + "…"
}
