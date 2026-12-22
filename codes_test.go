package payonify

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The two lists of codes. specCodes holds the codes in the examples of api/openapi.yaml, and a contract
// test keeps it equal to them. docsCodes holds the others on Payonify's errors page
// (https://docs.payonify.com/errors, read 2026-12-22), without the codes that only a payment link's own
// page can produce.
const (
	specCodes = "testdata/error_codes.txt"
	docsCodes = "testdata/error_codes_docs.txt"
)

func fileCodes(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

// constCodes parses codes.go and returns every const of type ErrorCode: value -> const name.
func constCodes(t *testing.T) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "codes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != "ErrorCode" {
				continue
			}
			for i, n := range vs.Names {
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("const %s is not a string literal", n.Name)
				}
				v, _ := strconv.Unquote(lit.Value)
				if prev, dup := out[v]; dup {
					t.Errorf("code %q is declared twice: %s and %s", v, prev, n.Name)
				}
				out[v] = n.Name
			}
		}
	}
	return out
}

func TestCodesFileConstsAndHintsAgree(t *testing.T) {
	file := map[string]bool{}
	for path, want := range map[string]int{specCodes: 38, docsCodes: 27} {
		codes := fileCodes(t, path)
		if len(codes) != want {
			t.Errorf("%s has %d codes, want %d", path, len(codes), want)
		}
		for _, c := range codes {
			if file[c] {
				t.Errorf("code %q is listed twice across %s and %s", c, specCodes, docsCodes)
			}
			file[c] = true
		}
	}
	consts := constCodes(t)
	hintKeys := map[string]bool{}
	for k := range hints {
		hintKeys[string(k)] = true
	}
	sets := []struct {
		name string
		has  func(string) bool
	}{
		{"the two code files", func(c string) bool { return file[c] }},
		{"the ErrorCode consts in codes.go", func(c string) bool { _, ok := consts[c]; return ok }},
		{"the hints map", func(c string) bool { return hintKeys[c] }},
	}
	all := map[string]bool{}
	maps.Copy(all, file)
	maps.Copy(all, hintKeys)
	for c := range consts {
		all[c] = true
	}
	for _, c := range slices.Sorted(maps.Keys(all)) {
		for _, s := range sets {
			if !s.has(c) {
				t.Errorf("code %q is missing from %s", c, s.name)
			}
		}
	}
	// Const names: Code + CamelCase of the value, with the initialisms the brief names.
	for v, name := range consts {
		want := "Code"
		for _, p := range strings.Split(v, "_") {
			switch p {
			case "api", "ip", "b2c", "otp", "pin":
				want += strings.ToUpper(p)
			default:
				want += strings.ToUpper(p[:1]) + p[1:]
			}
		}
		if name != want {
			t.Errorf("const for %q is %s, want %s", v, name, want)
		}
	}
}

func TestErrorCodesFileSorted(t *testing.T) {
	for _, path := range []string{specCodes, docsCodes} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(raw), "\n") {
			t.Errorf("%s does not end with a newline", path)
		}
		if strings.HasSuffix(string(raw), "\n\n") {
			t.Errorf("%s ends with a blank line", path)
		}
		lines := fileCodes(t, path)
		for i, l := range lines {
			if l == "" || strings.TrimSpace(l) != l {
				t.Errorf("%s line %d is blank or has stray whitespace: %q", path, i+1, l)
			}
			if i > 0 && lines[i-1] >= l {
				t.Errorf("%s line %d %q is not after line %d %q (not sorted, or duplicate)", path, i+1, l, i, lines[i-1])
			}
		}
	}
}

// A code whose outcome is unknown may have moved money, so its hint must not send anyone to pay again.
func TestUnknownOutcomeHintsDontStartAgain(t *testing.T) {
	for _, c := range []ErrorCode{CodeProviderGatewayTimeout, CodeUnexpectedError, CodeProviderUnavailable} {
		h := hints[c]
		if h == "" || strings.Contains(h, "new payment") || strings.Contains(h, "new key") || strings.Contains(h, "retry") {
			t.Errorf("%s: hint = %q", c, h)
		}
	}
}

func TestRefundNotSupportedHint(t *testing.T) {
	want := "only EcoCash and O'mari payments can be refunded through the API; contact Payonify support for the others"
	if got := hints[CodeRefundNotSupported]; got != want {
		t.Errorf("hint = %q, want %q", got, want)
	}
}

func checkHintStyle(t *testing.T, name, h string) {
	t.Helper()
	if h == "" {
		t.Errorf("%s: empty hint", name)
		return
	}
	first := h[0]
	switch {
	case first >= 'a' && first <= 'z':
	case strings.HasPrefix(h, "Payonify"), strings.HasPrefix(h, "Relay"):
	default:
		t.Errorf("%s: hint must start lowercase (or with Payonify or Relay): %q", name, h)
	}
	if strings.HasSuffix(h, ".") {
		t.Errorf("%s: hint ends with a period: %q", name, h)
	}
	if strings.ContainsAny(h, "\r\n") {
		t.Errorf("%s: hint contains a newline: %q", name, h)
	}
	if len(h) > 120 {
		t.Errorf("%s: hint is %d bytes, max 120: %q", name, len(h), h)
	}
	if strings.TrimSpace(h) != h {
		t.Errorf("%s: hint has leading or trailing space: %q", name, h)
	}
}

func TestHintStyle(t *testing.T) {
	for code, h := range hints {
		if h == "" {
			continue
		}
		checkHintStyle(t, string(code), h)
	}
	for _, k := range []TransportKind{TransportAttemptTimeout, TransportCanceled, TransportConnection} {
		checkHintStyle(t, "TransportKind "+k.String(), k.hint())
	}
	checkHintStyle(t, "DecodeError", decodeHint)
}

func TestNoHintIsDeliberate(t *testing.T) {
	want := []string{"invalid_param", "parameter_invalid", "parameter_missing"}
	var got []string
	for c, h := range hints {
		if h == "" {
			got = append(got, string(c))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("codes with no hint = %v, want %v", got, want)
	}
}

func TestNewAPIErrorSetsHint(t *testing.T) {
	h := http.Header{}
	body := func(code string) []byte {
		return []byte(`{"error":{"type":"x","code":"` + code + `","message":"m"}}`)
	}
	tests := []struct {
		name string
		body []byte
		want string
	}{
		{"ip_not_allowed", body("ip_not_allowed"), "this server's IP isn't on the project's allowlist"},
		{"unknown code", body("brand_new_code"), ""},
		{"parameter_invalid", body("parameter_invalid"), ""},
		{"non-JSON body", []byte("<html>nope</html>"), ""},
		{"empty body", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newAPIError("Op", "GET", "/v1/x", 401, h, tt.body).Hint; got != tt.want {
				t.Errorf("Hint = %q, want %q", got, tt.want)
			}
		})
	}
}
