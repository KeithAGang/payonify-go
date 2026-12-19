package payonify

import (
	"reflect"
	"strings"
	"testing"
)

func TestPathIDValid(t *testing.T) {
	tests := []struct{ name, prefix, id, want string }{
		{"plain", prefixCharge, "ch_123", "ch_123"},
		{"slash", prefixCharge, "ch_a/b", "ch_a%2Fb"},
		{"space", prefixCharge, "ch_a b", "ch_a%20b"},
		{"query fragment percent", prefixCharge, "ch_a?x#y%", "ch_a%3Fx%23y%25"},
		{"dot dot", prefixCharge, "ch_../x", "ch_..%2Fx"},
		{"checkout session", prefixCheckoutSession, "cs_1", "cs_1"},
		{"refund", prefixRefund, "re_1", "re_1"},
		{"payout", prefixPayout, "po_1", "po_1"},
		{"transfer", prefixTransfer, "tr_1", "tr_1"},
		{"reversal", prefixReversal, "rev_1", "rev_1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, probs := pathID("id", tt.prefix, tt.id)
			if got != tt.want {
				t.Errorf("pathID = %q, want %q", got, tt.want)
			}
			if probs != nil {
				t.Errorf("problems = %#v, want nil", probs)
			}
		})
	}
}

func TestPathIDProblems(t *testing.T) {
	long := strings.Repeat("x", 100)
	multi := strings.Repeat("é", 50) // 2 bytes each; quoted form is 102 bytes
	tests := []struct {
		name, param, prefix, id string
		want                    []Problem
	}{
		{"empty", "id", prefixCharge, "", []Problem{{Param: "id", Rule: "is required"}}},
		{"empty with named param", "charge", prefixCharge, "", []Problem{{Param: "charge", Rule: "is required"}}},
		{"wrong prefix", "charge", prefixCharge, "cs_1", []Problem{{Param: "charge", Rule: "must start with ch_", Got: `"cs_1"`}}},
		{"balance as transfer", "id", prefixTransfer, "balance", []Problem{{Param: "id", Rule: "must start with tr_", Got: `"balance"`}}},
		{"refund id as reversal", "id", prefixReversal, "re_1", []Problem{{Param: "id", Rule: "must start with rev_", Got: `"re_1"`}}},
		{"reversal id as refund", "id", prefixRefund, "rev_1", []Problem{{Param: "id", Rule: "must start with re_", Got: `"rev_1"`}}},
		{"bare prefix", "id", prefixCharge, "ch_", []Problem{{Param: "id", Rule: "must have characters after ch_", Got: `"ch_"`}}},
		{"bare reversal prefix", "id", prefixReversal, "rev_", []Problem{{Param: "id", Rule: "must have characters after rev_", Got: `"rev_"`}}},
		{"long wrong id", "id", prefixCharge, long, []Problem{{Param: "id", Rule: "must start with ch_", Got: `"` + strings.Repeat("x", 39) + "…"}}},
		// 40 bytes = quote (1) + 19 é (38) + 1 byte of the 20th é, which is cut back to the boundary.
		{"long multibyte id", "id", prefixCharge, multi, []Problem{{Param: "id", Rule: "must start with ch_", Got: `"` + strings.Repeat("é", 19) + "…"}}},
		{"quoted escapes", "id", prefixCharge, "a\nb", []Problem{{Param: "id", Rule: "must start with ch_", Got: `"a\nb"`}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, probs := pathID(tt.param, tt.prefix, tt.id)
			if got != "" {
				t.Errorf("pathID = %q, want empty", got)
			}
			if !reflect.DeepEqual(probs, tt.want) {
				t.Errorf("problems = %#v, want %#v", probs, tt.want)
			}
		})
	}
}

func TestPathIDGotAtLimit(t *testing.T) {
	// A quoted Got of exactly 40 bytes is not cut; 41 bytes is.
	id40 := strings.Repeat("x", 38) // quoted: 40 bytes
	_, probs := pathID("id", prefixCharge, id40)
	if len(probs) != 1 || probs[0].Got != `"`+id40+`"` {
		t.Errorf("40-byte Got = %#v", probs)
	}
	id41 := strings.Repeat("x", 39) // quoted: 41 bytes
	_, probs = pathID("id", prefixCharge, id41)
	if len(probs) != 1 || probs[0].Got != `"`+strings.Repeat("x", 39)+"…" {
		t.Errorf("41-byte Got = %#v", probs)
	}
}
