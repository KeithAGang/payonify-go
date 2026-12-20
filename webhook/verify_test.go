package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	testSecret = "whsec_dGVzdHNlY3JldA"
	testT      = "1766180000000000000"
	bodyCanary = "BODY-CANARY-7731"
)

var testBody = []byte(`{"id":"evt_1","type":"charge.succeeded","note":"` + bodyCanary + `"}`)

func testTime() time.Time { return time.Unix(0, 1766180000000000000) }

func sign(secret, t string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(t + "." + string(body)))
	return hex.EncodeToString(m.Sum(nil))
}

func goodSig() string { return sign(testSecret, testT, testBody) }

func at(tm time.Time) Option { return withNow(func() time.Time { return tm }) }

func verifyAt(header string, opts ...Option) error {
	return Verify(testBody, header, testSecret, append([]Option{at(testTime())}, opts...)...)
}

func wantErr(t *testing.T, err error, kind Kind, rule string) *Error {
	t.Helper()
	we, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("want *Error, got %T %v", err, err)
	}
	if we.Kind != kind || we.Rule != rule {
		t.Fatalf("got kind=%v rule=%q, want kind=%v rule=%q", we.Kind, we.Rule, kind, rule)
	}
	return we
}

func TestVerifyPasses(t *testing.T) {
	s := goodSig()
	other := sign(testSecret, testT, []byte("other"))
	cases := map[string]string{
		"canonical":         "t=" + testT + ", v1=" + s,
		"no space":          "t=" + testT + ",v1=" + s,
		"spaces and tabs":   " \t t=" + testT + " \t,\t v1=" + s + "  ",
		"v1 first":          "v1=" + s + ", t=" + testT,
		"trailing comma":    "t=" + testT + ", v1=" + s + ",",
		"empty part":        "t=" + testT + ",, v1=" + s,
		"v0 and unknown":    "t=" + testT + ", v0=abc, foo=bar, v1=" + s,
		"uppercase hex":     "t=" + testT + ", v1=" + strings.ToUpper(s),
		"second v1 matches": "t=" + testT + ", v1=" + other + ", v1=" + s,
		"first v1 matches":  "t=" + testT + ", v1=" + s + ", v1=" + other,
		"empty key ignored": "=abc, t=" + testT + ", v1=" + s,
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			if err := verifyAt(h); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSignedBytes(t *testing.T) {
	hdr := func(t, sig string) string { return "t=" + t + ", v1=" + sig }
	const rule = "no v1 signature matches the body"
	mutated := append([]byte(nil), testBody...)
	mutated[5] ^= 1
	cases := map[string]struct {
		body []byte
		sig  string
	}{
		"changed byte":     {mutated, goodSig()},
		"trailing newline": {append(append([]byte(nil), testBody...), '\n'), goodSig()},
		"re-encoded":       {[]byte(`{ "id": "evt_1", "type": "charge.succeeded", "note": "` + bodyCanary + `" }`), goodSig()},
		"no whsec_ prefix": {testBody, sign(strings.TrimPrefix(testSecret, "whsec_"), testT, testBody)},
		"t in seconds":     {testBody, sign(testSecret, testT[:10], testBody)},
		"no dot": {testBody, func() string {
			m := hmac.New(sha256.New, []byte(testSecret))
			m.Write([]byte(testT + string(testBody)))
			return hex.EncodeToString(m.Sum(nil))
		}()},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := Verify(c.body, hdr(testT, c.sig), testSecret, at(testTime()))
			wantErr(t, err, KindSignatureMismatch, rule)
		})
	}
	// "0"+t would be 20 digits, so the leading-zero value is 19 digits: "0" + t[1:].
	z := "0" + testT[1:]
	zn, _ := strconv.ParseInt(z, 10, 64)
	zNow := at(time.Unix(0, zn))
	t.Run("leading zero signed as sent", func(t *testing.T) {
		if err := Verify(testBody, hdr(z, sign(testSecret, z, testBody)), testSecret, zNow); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("leading zero signed without it", func(t *testing.T) {
		err := Verify(testBody, hdr(z, sign(testSecret, strconv.FormatInt(zn, 10), testBody)), testSecret, zNow)
		wantErr(t, err, KindSignatureMismatch, rule)
	})
}

func TestTolerance(t *testing.T) {
	h := "t=" + testT + ", v1=" + goodSig()
	base := testTime()
	const tol = 5 * time.Minute
	for name, now := range map[string]time.Time{"equal": base, "+5m": base.Add(tol), "-5m": base.Add(-tol)} {
		t.Run(name, func(t *testing.T) {
			if err := Verify(testBody, h, testSecret, at(now)); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("past", func(t *testing.T) {
		err := Verify(testBody, h, testSecret, at(base.Add(tol+1)))
		e := wantErr(t, err, KindOutsideTolerance, "t is 5m0s in the past; tolerance is 5m0s")
		if e.Skew != tol+1 || e.Tolerance != tol {
			t.Fatalf("skew=%v tol=%v", e.Skew, e.Tolerance)
		}
	})
	t.Run("future", func(t *testing.T) {
		err := Verify(testBody, h, testSecret, at(base.Add(-tol-1)))
		e := wantErr(t, err, KindOutsideTolerance, "t is 5m0s in the future; tolerance is 5m0s")
		if e.Skew != -tol-1 || e.Tolerance != tol {
			t.Fatalf("skew=%v tol=%v", e.Skew, e.Tolerance)
		}
	})
	t.Run("custom 1s", func(t *testing.T) {
		if err := Verify(testBody, h, testSecret, at(base.Add(time.Second)), WithTolerance(time.Second)); err != nil {
			t.Fatal(err)
		}
		err := Verify(testBody, h, testSecret, at(base.Add(time.Second+1)), WithTolerance(time.Second))
		e := wantErr(t, err, KindOutsideTolerance, "t is 1s in the past; tolerance is 1s")
		if e.Tolerance != time.Second {
			t.Fatalf("tol=%v", e.Tolerance)
		}
	})
	t.Run("rounding", func(t *testing.T) {
		d := 6*time.Minute + 400*time.Microsecond
		err := Verify(testBody, h, testSecret, at(base.Add(d)))
		e := wantErr(t, err, KindOutsideTolerance, "t is 6m0s in the past; tolerance is 5m0s")
		if e.Skew != d {
			t.Fatalf("skew=%v", e.Skew)
		}
	})
	t.Run("default is five minutes", func(t *testing.T) {
		if DefaultTolerance != 5*time.Minute {
			t.Fatal(DefaultTolerance)
		}
	})
}

func TestRealClock(t *testing.T) {
	now := time.Now().UnixNano()
	ts := strconv.FormatInt(now, 10)
	if err := Verify(testBody, "t="+ts+", v1="+sign(testSecret, ts, testBody), testSecret); err != nil {
		t.Fatal(err)
	}
	old := strconv.FormatInt(now-int64(time.Hour), 10)
	err := Verify(testBody, "t="+old+", v1="+sign(testSecret, old, testBody), testSecret)
	if !errors.Is(err, ErrOutsideTolerance) {
		t.Fatal(err)
	}
}

func TestOrder(t *testing.T) {
	stale := "t=" + testT + ", v1=" + strings.Repeat("0", 64)
	err := Verify(testBody, stale, testSecret, at(testTime().Add(time.Hour)))
	wantErr(t, err, KindSignatureMismatch, "no v1 signature matches the body")

	err = Verify(testBody, "garbage", "bad", at(testTime()))
	wantErr(t, err, KindInvalidConfig, "secret must start with \"whsec_\"")

	err = Verify(testBody, "garbage", "", WithTolerance(0))
	wantErr(t, err, KindInvalidConfig, "tolerance must be between 1s and 1h0m0s, got 0s")
}

func TestSecretRules(t *testing.T) {
	cases := []struct{ secret, rule string }{
		{"", "secret is empty"},
		{" ", "secret contains whitespace"},
		{"whsec_", `secret has nothing after "whsec_"`},
		{"sk_test_abc", `secret must start with "whsec_"`},
		{" whsec_abc", "secret contains whitespace"},
		{"whsec_abc\n", "secret contains whitespace"},
		{"whsec_a b", "secret contains whitespace"},
		{"WHSEC_abc", `secret must start with "whsec_"`},
	}
	h := "t=" + testT + ", v1=" + goodSig()
	for _, c := range cases {
		t.Run(fmt.Sprintf("%q", c.secret), func(t *testing.T) {
			err := Verify(testBody, h, c.secret, at(testTime()))
			wantErr(t, err, KindInvalidConfig, c.rule)
		})
	}
}

func TestToleranceOptions(t *testing.T) {
	h := "t=" + testT + ", v1=" + goodSig()
	bad := map[time.Duration]string{
		0:                      "0s",
		-time.Second:           "-1s",
		999 * time.Millisecond: "999ms",
		time.Hour + 1:          "1h0m0.000000001s",
	}
	for d, got := range bad {
		err := Verify(testBody, h, testSecret, at(testTime()), WithTolerance(d))
		wantErr(t, err, KindInvalidConfig, "tolerance must be between 1s and 1h0m0s, got "+got)
	}
	for _, d := range []time.Duration{time.Second, time.Hour} {
		if err := Verify(testBody, h, testSecret, at(testTime()), WithTolerance(d)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Verify(testBody, h, testSecret, nil, at(testTime())); err != nil {
		t.Fatal(err)
	}
}

func malformedCases() []struct{ name, header, rule string } {
	v := strings.Repeat("a", 64)
	return []struct{ name, header, rule string }{
		{"empty", "", "header is empty"},
		{"spaces", "   ", "header is empty"},
		{"t empty", "t=", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t alpha", "t=abc", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t negative", "t=-1", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t plus", "t=+1", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t inner space", "t= 1", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t 20 digits", "t=12345678901234567890", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t overflow", "t=9999999999999999999", "t must be a Unix time in nanoseconds (1 to 19 digits)"},
		{"t twice", "t=1, t=2, v1=" + v, "t appears more than once"},
		{"t missing", "v1=" + v, "t is missing"},
		{"v1 missing", "t=" + testT, "no v1 signature"},
		{"v1 empty", "t=" + testT + ", v1=", "v1 must be 64 hex characters"},
		{"v1 63", "t=" + testT + ", v1=" + v[:63], "v1 must be 64 hex characters"},
		{"v1 65", "t=" + testT + ", v1=" + v + "a", "v1 must be 64 hex characters"},
		{"v1 not hex", "t=" + testT + ", v1=" + strings.Repeat("z", 64), "v1 must be 64 hex characters"},
		{"no equals", "t=" + testT + ", garbage, v1=" + v, `part 2 has no "="`},
		{"no equals counts non-empty", "t=" + testT + ",, garbage", `part 2 has no "="`},
	}
}

func TestMalformed(t *testing.T) {
	for _, c := range malformedCases() {
		t.Run(c.name, func(t *testing.T) {
			wantErr(t, verifyAt(c.header), KindMalformedHeader, c.rule)
		})
	}
}

func TestErrorStrings(t *testing.T) {
	cases := []struct {
		e    *Error
		want string
	}{
		{&Error{Op: "Verify", Kind: KindInvalidConfig, Rule: "secret is empty"}, "webhook: Verify: invalid config: secret is empty"},
		{&Error{Op: "Verify", Kind: KindMalformedHeader, Rule: "t is missing"}, "webhook: Verify: malformed header: t is missing"},
		{&Error{Op: "Verify", Kind: KindSignatureMismatch, Rule: "no v1 signature matches the body"}, "webhook: Verify: signature mismatch: no v1 signature matches the body"},
		{&Error{Op: "Verify", Kind: KindOutsideTolerance, Rule: "t is 6m0s in the past; tolerance is 5m0s"}, "webhook: Verify: outside tolerance: t is 6m0s in the past; tolerance is 5m0s"},
	}
	for _, c := range cases {
		if got := c.e.Error(); got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}

func TestIsAndAs(t *testing.T) {
	sentinels := []error{ErrInvalidConfig, ErrMalformedHeader, ErrSignatureMismatch, ErrOutsideTolerance}
	for i, k := range []Kind{KindInvalidConfig, KindMalformedHeader, KindSignatureMismatch, KindOutsideTolerance} {
		var err error = &Error{Op: "Verify", Kind: k, Rule: "r"}
		wrapped := fmt.Errorf("wrap: %w", err)
		for j, s := range sentinels {
			if errors.Is(err, s) != (i == j) || errors.Is(wrapped, s) != (i == j) {
				t.Errorf("kind %v vs sentinel %d: wrong", k, j)
			}
		}
		e, ok := errors.AsType[*Error](wrapped)
		if !ok || e.Kind != k {
			t.Errorf("AsType through wrap failed for %v", k)
		}
	}
	if errors.Is(&Error{Kind: Kind(99)}, ErrInvalidConfig) {
		t.Error("unknown kind matched a sentinel")
	}
}

func TestKindString(t *testing.T) {
	cases := map[Kind]string{
		KindInvalidConfig: "invalid config", KindMalformedHeader: "malformed header",
		KindSignatureMismatch: "signature mismatch", KindOutsideTolerance: "outside tolerance",
		Kind(0): "Kind(0)", Kind(99): "Kind(99)",
	}
	for k, w := range cases {
		if k.String() != w {
			t.Errorf("%d: got %q want %q", int(k), k.String(), w)
		}
	}
}

func TestNoLeak(t *testing.T) {
	secretTail := strings.TrimPrefix(testSecret, "whsec_")
	sig := goodSig()
	var errs []error
	for _, c := range malformedCases() {
		errs = append(errs, verifyAt(c.header))
	}
	for _, s := range []string{"", " ", "whsec_", "sk_test_" + secretTail, " " + testSecret, testSecret + "\n", "WHSEC_" + secretTail} {
		errs = append(errs, Verify(testBody, "t="+testT+", v1="+sig, s, at(testTime())))
	}
	errs = append(errs,
		Verify(testBody, "t="+testT+", v1="+sig, testSecret, at(testTime().Add(time.Hour))),
		Verify([]byte(bodyCanary), "t="+testT+", v1="+sig, testSecret, at(testTime())),
		Verify(testBody, "t="+testT+", v1="+sig, testSecret, WithTolerance(0)),
		// a bad header carrying a real signature must not echo it
		Verify(testBody, "t=abc, v1="+sig, testSecret),
		Verify(testBody, "t="+testT+", v1="+sig+"00", testSecret),
		Verify(testBody, "t="+testT+", v1="+sig+", "+sig, " "+testSecret),
	)
	for i, err := range errs {
		if err == nil {
			t.Fatalf("case %d: expected an error", i)
		}
		s := err.Error()
		for _, bad := range []string{testSecret, secretTail, sig, strings.ToUpper(sig), bodyCanary} {
			if strings.Contains(s, bad) {
				t.Errorf("case %d: %q leaks %q", i, s, bad)
			}
		}
	}
}

func FuzzParseHeader(f *testing.F) {
	for _, c := range malformedCases() {
		f.Add(c.header)
	}
	s := goodSig()
	for _, h := range []string{
		"t=" + testT + ", v1=" + s,
		"t=" + testT + ",v1=" + s,
		" \t t=" + testT + " \t,\t v1=" + s,
		"v1=" + s + ", t=" + testT,
		"t=" + testT + ", v1=" + s + ",",
		"t=" + testT + ", v0=abc, foo=bar, v1=" + s,
		"t=" + testT + ", v1=" + strings.ToUpper(s),
		"t=" + testT + ", v1=" + s + ", v1=" + s,
		"=abc, t=" + testT + ", v1=" + s,
		"t=0" + testT + ", v1=" + s,
	} {
		f.Add(h)
	}
	f.Fuzz(func(t *testing.T, header string) {
		tt, ts, sigs, rule := parseHeader(header)
		if rule != "" {
			return
		}
		if len(tt) < 1 || len(tt) > 19 || strings.Trim(tt, "0123456789") != "" {
			t.Fatalf("bad t %q", tt)
		}
		if n, err := strconv.ParseInt(tt, 10, 64); err != nil || n != ts {
			t.Fatalf("t %q ts %d", tt, ts)
		}
		if len(sigs) < 1 {
			t.Fatal("no sigs")
		}
		for _, g := range sigs {
			if len(g) != 32 {
				t.Fatalf("sig len %d", len(g))
			}
		}
	})
}
