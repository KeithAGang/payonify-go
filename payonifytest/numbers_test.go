package payonifytest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/KeithAGang/payonify-go"
)

type numberCase struct {
	name, got, want string
	seen            bool
	phone           string // "ecocash", "onemoney", "omari", "payout" or "" when it isn't a number
}

func numberCases() []numberCase {
	return []numberCase{
		{"EcoCashChargeSucceeds", EcoCashChargeSucceeds, "771111111", true, "ecocash"},
		{"EcoCashChargeSucceedsSlowly", EcoCashChargeSucceedsSlowly, "771111112", false, "ecocash"},
		{"EcoCashChargeFails", EcoCashChargeFails, "771111113", true, "ecocash"},
		{"EcoCashChargeTimesOut", EcoCashChargeTimesOut, "771111114", false, "ecocash"},
		{"OneMoneyChargeSucceeds", OneMoneyChargeSucceeds, "713111111", true, "onemoney"},
		{"OneMoneyChargeSucceedsSlowly", OneMoneyChargeSucceedsSlowly, "713111112", false, "onemoney"},
		{"OneMoneyChargeFails", OneMoneyChargeFails, "713111113", false, "onemoney"},
		{"OmariTestOTP", OmariTestOTP, "123456", false, ""},
		{"OmariNoAccount", OmariNoAccount, "771119999", false, "omari"},
		{"InnBucksTotalExpires", strconv.FormatInt(InnBucksTotalExpires, 10), "513", false, ""},
		{"InnBucksTotalUnavailable", strconv.FormatInt(InnBucksTotalUnavailable, 10), "509", false, ""},
		{"EcoCashPayoutSucceeds", EcoCashPayoutSucceeds, "772111111", false, "payout"},
		{"EcoCashPayoutSucceedsJaneSmith", EcoCashPayoutSucceedsJaneSmith, "772111112", false, "payout"},
		{"EcoCashPayoutInsufficientBalance", EcoCashPayoutInsufficientBalance, "772111113", false, "payout"},
		{"EcoCashPayoutTimesOut", EcoCashPayoutTimesOut, "772111114", false, "payout"},
		{"EcoCashPayoutNumberNotFound", EcoCashPayoutNumberNotFound, "772111115", false, "payout"},
		{"EcoCashPayoutUnregistered", EcoCashPayoutUnregistered, "772111116", false, "payout"},
	}
}

func TestNumberValues(t *testing.T) {
	for _, c := range numberCases() {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestNumbersPassThroughHelpers(t *testing.T) {
	for _, c := range numberCases() {
		if c.phone == "" {
			continue // an OTP and an amount are not phone numbers
		}
		if got, ok := payonify.LocalNumber(c.got); !ok || got != c.got {
			t.Errorf("%s: LocalNumber(%q) = %q, %v", c.name, c.got, got, ok)
		}
		switch c.phone {
		case "ecocash":
			if pm := payonify.EcoCash(c.got); pm.MobileMoney == nil || pm.MobileMoney.EcoCash == nil || pm.MobileMoney.EcoCash.MobileNumber != c.got {
				t.Errorf("%s: EcoCash changed the number: %+v", c.name, pm)
			}
		case "onemoney":
			if pm := payonify.OneMoney(c.got); pm.MobileMoney == nil || pm.MobileMoney.OneMoney == nil || pm.MobileMoney.OneMoney.MobileNumber != c.got {
				t.Errorf("%s: OneMoney changed the number: %+v", c.name, pm)
			}
		case "omari":
			if pm := payonify.Omari(c.got); pm.MobileMoney == nil || pm.MobileMoney.Omari == nil || pm.MobileMoney.Omari.MobileNumber != c.got {
				t.Errorf("%s: Omari changed the number: %+v", c.name, pm)
			}
		case "payout":
			if d := payonify.EcoCashDestination(c.got); d == nil || d.MobileMoney == nil || d.MobileMoney.EcoCash == nil || d.MobileMoney.EcoCash.MobileNumber != c.got {
				t.Errorf("%s: EcoCashDestination changed the number: %+v", c.name, d)
			}
		}
	}
}

func TestNumberDocMarkers(t *testing.T) {
	const seen, documented = "Seen live 2026-12-19.", "Documented only."
	want := map[string]bool{}
	for _, c := range numberCases() {
		want[c.name] = c.seen
	}
	f, err := parser.ParseFile(token.NewFileSet(), "numbers.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for _, n := range vs.Names {
				if !n.IsExported() {
					continue
				}
				found++
				isSeen, known := want[n.Name]
				if !known {
					t.Errorf("const %s is not in the table", n.Name)
					continue
				}
				doc := vs.Doc
				if doc == nil && len(gd.Specs) == 1 {
					doc = gd.Doc
				}
				if doc == nil {
					t.Errorf("const %s has no doc comment", n.Name)
					continue
				}
				text := doc.Text()
				nSeen, nDoc := strings.Count(text, seen), strings.Count(text, documented)
				if nSeen+nDoc != 1 || (nSeen == 1) != isSeen {
					t.Errorf("const %s doc has %d %q and %d %q, want exactly one: %s", n.Name, nSeen, seen, nDoc, documented, strconv.FormatBool(isSeen))
				}
			}
		}
	}
	if found != len(want) {
		t.Errorf("found %d exported consts, want %d", found, len(want))
	}
}

// The examples are amounts in cents that end the way the rule says.
func TestInnBucksTotals(t *testing.T) {
	var expires, unavailable int64 = InnBucksTotalExpires, InnBucksTotalUnavailable
	if expires%100 != 13 || unavailable%100 != 9 {
		t.Errorf("totals %d and %d must end in 13 and 09", expires, unavailable)
	}
}
