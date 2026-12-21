package webhook

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/errors")

func goldenCases() map[string]error {
	h := "t=" + testT + ", v1=" + goodSig()
	return map[string]error{
		"config_secret_prefix": Verify(testBody, h, "sk_test_abc", at(testTime())),
		"config_tolerance":     Verify(testBody, h, testSecret, at(testTime()), WithTolerance(0)),
		"malformed_t_missing":  verifyAt("v1=" + goodSig()),
		"signature_mismatch":   Verify([]byte("other"), h, testSecret, at(testTime())),
		"tolerance_past":       Verify(testBody, h, testSecret, at(testTime().Add(6*time.Minute))),
		"tolerance_future": Verify(testBody, h, testSecret,
			at(testTime().Add(-2*time.Minute)), WithTolerance(time.Minute)),
		"wrong_type":          wrongTypeCase(),
		"wrong_type_refund":   wrongTypeRefundCase(),
		"wrong_type_checkout": wrongTypeCheckoutCase(),
		"wrong_type_payout":   wrongTypePayoutCase(),
		"wrong_type_transfer": wrongTypeTransferCase(),
		"wrong_type_reversal": wrongTypeReversalCase(),
		"unknown_kind":        &Error{Op: "Verify", Kind: Kind(9), Rule: "x"},
	}
}

func TestGolden(t *testing.T) {
	for name, err := range goldenCases() {
		t.Run(name, func(t *testing.T) {
			if err == nil {
				t.Fatal("case produced no error")
			}
			got := fmt.Sprintf("%+v", err)
			path := filepath.Join("testdata", "errors", name+".golden")
			if *update {
				if e := os.MkdirAll(filepath.Dir(path), 0o755); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(path, []byte(got), 0o644); e != nil {
					t.Fatal(e)
				}
			}
			want, e := os.ReadFile(path)
			if e != nil {
				t.Fatalf("read golden: %v", e)
			}
			if got != string(want) {
				t.Errorf("%s differs\n got:\n%s\nwant:\n%s", name, got, want)
			}
		})
	}
}

func TestVerbs(t *testing.T) {
	cases := map[string]*Error{
		"config":    {Op: "Verify", Kind: KindInvalidConfig, Rule: "secret is empty"},
		"malformed": {Op: "Verify", Kind: KindMalformedHeader, Rule: "t is missing"},
		"mismatch":  {Op: "Verify", Kind: KindSignatureMismatch, Rule: "no v1 signature matches the body"},
		"tolerance": {Op: "Verify", Kind: KindOutsideTolerance, Rule: "t is 6m0s in the past; tolerance is 5m0s", Skew: 6 * time.Minute, Tolerance: 5 * time.Minute},
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			want := e.Error()
			for _, f := range []string{"%v", "%s", "%d"} {
				if got := fmt.Sprintf(f, e); got != want {
					t.Errorf("%s = %q, want %q", f, got, want)
				}
			}
			if got, w := fmt.Sprintf("%q", e), strconv.Quote(want); got != w {
				t.Errorf("%%q = %q, want %q", got, w)
			}
			got := fmt.Sprintf("%#v", e)
			if !strings.Contains(got, "Kind:") || !strings.Contains(got, e.Rule) {
				t.Errorf("%%#v = %q, want Kind: and the rule", got)
			}
			if blk := fmt.Sprintf("%+v", e); !strings.HasPrefix(blk, "webhook: Verify: "+e.Kind.String()+"\n") {
				t.Errorf("%%+v = %q", blk)
			}
		})
	}
}

func logLine(t *testing.T, v any) string {
	t.Helper()
	var b bytes.Buffer
	h := slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if len(g) == 0 && (a.Key == slog.TimeKey || a.Key == slog.LevelKey || a.Key == slog.MessageKey) {
			return slog.Attr{}
		}
		return a
	}})
	slog.New(h).Info("m", "err", v)
	return strings.TrimSpace(b.String())
}

func TestLogValue(t *testing.T) {
	g := goldenCases()
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"mismatch", g["signature_mismatch"],
			`err.op=Verify err.kind="signature mismatch" err.rule="no v1 signature matches the body"`},
		{"tolerance", g["tolerance_past"],
			`err.op=Verify err.kind="outside tolerance" err.rule="t is 6m0s in the past; tolerance is 5m0s" err.skew=6m0s err.tolerance=5m0s`},
		{"sparse", &Error{Kind: KindMalformedHeader}, `err.kind="malformed header"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := logLine(t, tt.err); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestWrapLosesBlock(t *testing.T) {
	err := fmt.Errorf("x: %w", goldenCases()["signature_mismatch"])
	if got := fmt.Sprintf("%+v", err); strings.Contains(got, "= help:") {
		t.Fatalf("wrapped %%+v printed the block: %s", got)
	}
	we, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatal("AsType failed")
	}
	if got := fmt.Sprintf("%+v", we); !strings.Contains(got, "   = help: ") {
		t.Fatalf("unwrapped %%+v has no block: %s", got)
	}
}

func TestNoLeakEverywhere(t *testing.T) {
	const secret = "whsec_SECRETCANARY42"
	const tail = "SECRETCANARY42"
	sig := sign(secret, testT, testBody)
	hdr := "t=" + testT + ", v1=" + sig
	now := at(testTime())
	var errs []error
	var headers []string
	add := func(err error, header string) {
		errs = append(errs, err)
		headers = append(headers, header)
	}
	for _, c := range malformedCases() {
		add(Verify(testBody, c.header, secret, now), c.header)
	}
	for _, s := range []string{"", " ", "whsec_", "sk_test_" + tail, " " + secret, secret + "\n", "WHSEC_" + tail, "whsec_" + tail + " x"} {
		add(Verify(testBody, hdr, s, now), hdr)
	}
	add(Verify(testBody, hdr, secret, at(testTime().Add(time.Hour))), hdr)
	add(Verify(testBody, hdr, secret, at(testTime().Add(-time.Hour))), hdr)
	add(Verify([]byte(bodyCanary), hdr, secret, now), hdr)
	add(Verify(testBody, hdr, "whsec_x"+tail, now), hdr)
	add(Verify(testBody, hdr, secret, now, WithTolerance(0)), hdr)
	add(wrongTypeCase(), "")
	add(wrongTypeRefundCase(), "")
	add(wrongTypeCheckoutCase(), "")
	add(wrongTypePayoutCase(), "")
	add(wrongTypeTransferCase(), "")
	add(wrongTypeReversalCase(), "")
	bad := "t=abc, v1=" + sig
	add(Verify(testBody, bad, secret), bad)
	bad = "t=" + testT + ", v1=" + sig + "00"
	add(Verify(testBody, bad, secret), bad)
	bad = "t=" + testT + ", v1=" + strings.ToUpper(sig) + ", v1=" + sig
	add(Verify(testBody, bad, " "+secret), bad)
	hexRe := regexp.MustCompile(`v1=([0-9a-fA-F]+)`)
	for i, err := range errs {
		if err == nil {
			t.Fatalf("case %d: expected an error", i)
		}
		bads := []string{secret, tail, bodyCanary}
		for _, m := range hexRe.FindAllStringSubmatch(headers[i], -1) {
			bads = append(bads, m[1])
		}
		if len(headers[i]) >= 20 {
			bads = append(bads, headers[i])
		}
		for name, e := range map[string]error{"plain": err, "wrapped": fmt.Errorf("x: %w", err)} {
			var outs []string
			for _, f := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
				outs = append(outs, fmt.Sprintf(f, e))
			}
			var tb, jb bytes.Buffer
			slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", e)
			slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", e)
			outs = append(outs, tb.String(), jb.String())
			for j, o := range outs {
				for _, b := range bads {
					if strings.Contains(o, b) {
						t.Errorf("case %d %s output %d leaks %q: %s", i, name, j, b, o)
					}
				}
			}
		}
	}
}

func wrongTypeCase() error {
	b, err := os.ReadFile(filepath.Join("testdata", "events", "refund_succeeded.json"))
	if err != nil {
		return err
	}
	ev, err := ConstructEvent(b, "t="+testT+", v1="+sign(testSecret, testT, b), testSecret, at(testTime()))
	if err != nil {
		return err
	}
	_, err = ev.Charge()
	return err
}

func wrongTypeFrom(file string, call func(*Event) error) error {
	b, err := os.ReadFile(filepath.Join("testdata", "events", file))
	if err != nil {
		return err
	}
	ev, err := ConstructEvent(b, "t="+testT+", v1="+sign(testSecret, testT, b), testSecret, at(testTime()))
	if err != nil {
		return err
	}
	return call(ev)
}

func wrongTypeRefundCase() error {
	return wrongTypeFrom("charge_failed.json", func(e *Event) error { _, err := e.Refund(); return err })
}

func wrongTypeCheckoutCase() error {
	return wrongTypeFrom("refund_succeeded.json", func(e *Event) error { _, err := e.CheckoutSession(); return err })
}

func wrongTypePayoutCase() error {
	return wrongTypeFrom("transfer_succeeded.json", func(e *Event) error { _, err := e.Payout(); return err })
}

func wrongTypeTransferCase() error {
	return wrongTypeFrom("payout_succeeded.json", func(e *Event) error { _, err := e.Transfer(); return err })
}

func wrongTypeReversalCase() error {
	return wrongTypeFrom("charge_failed.json", func(e *Event) error { _, err := e.Reversal(); return err })
}
