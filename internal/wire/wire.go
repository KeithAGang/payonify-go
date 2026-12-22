// Package wire is the only non-test file in the module that imports encoding/json.
// Keeping every encode, decode and snippet here makes the move to encoding/json/v2
// (around May 2027) a one-file change.
package wire

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Decode is the only place the SDK decodes JSON.
func Decode(data []byte, v any) error { return json.Unmarshal(data, v) }

// Encode is the only place the SDK encodes JSON.
func Encode(v any) ([]byte, error) { return json.Marshal(v) }

// Failure says which field a decode error is about, what Go type was wanted and what JSON was found.
// It returns empty strings for errors that are not type mismatches.
func Failure(err error) (field, want, got string) {
	var e *json.UnmarshalTypeError
	if errors.As(err, &e) {
		return e.Field, e.Type.String(), "JSON " + e.Value
	}
	return "", "", ""
}

// clientSecretValue matches a "client_secret" string value, including one the input cuts off.
var clientSecretValue = regexp.MustCompile(`(?s)("client_secret"\s*:\s*")(?:[^"\\]|\\.?)*("?)`)

// collectedInfo matches a "collected_information" value that isn't null, and everything after it: it
// is what a customer typed on a payment link, and it nests, so its end can't be matched.
var collectedInfo = regexp.MustCompile(`(?s)("collected_information"\s*:\s*)[^n\s].*`)

// Snippet returns at most 256 bytes of b as valid UTF-8, cut on a rune boundary, with "…" if cut.
// Before the cut, every client_secret value is replaced with [redacted], and so is everything from the
// value of collected_information on.
func Snippet(b []byte) string {
	s := strings.ToValidUTF8(string(b), "�")
	s = clientSecretValue.ReplaceAllString(s, "${1}[redacted]${2}")
	s = collectedInfo.ReplaceAllString(s, "${1}[redacted]")
	if len(s) <= 256 {
		return s
	}
	cut := 256
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
