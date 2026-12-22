//go:build integration

package webhook

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	payonify "github.com/KeithAGang/payonify-go"
)

// TestCaptures checks the real deliveries saved in ../webhooks against PAYONIFY_WEBHOOK_SECRET.
// It makes no Payonify calls. Failure messages name only the capture index and the error, never
// a body, a header value, an event id, a charge field or the secret.
func TestCaptures(t *testing.T) {
	secret := os.Getenv("PAYONIFY_WEBHOOK_SECRET")
	if secret == "" {
		t.Skip("PAYONIFY_WEBHOOK_SECRET not set")
	}
	files, err := filepath.Glob("../webhooks/*.body")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Skip("no captures in ../webhooks")
	}
	sort.Strings(files)
	counts := map[EventType]int{}
	for i, f := range files {
		n := i + 1
		t.Run("capture-"+strconv.Itoa(n), func(t *testing.T) {
			body, err := os.ReadFile(f)
			if err != nil {
				t.Fatalf("capture-%d: reading body failed", n)
			}
			headers, err := os.ReadFile(strings.TrimSuffix(f, ".body") + ".headers")
			if err != nil {
				t.Fatalf("capture-%d: reading headers failed", n)
			}
			if typ, ok := checkCapture(t, n, body, headers, secret); ok {
				counts[typ]++
			}
		})
	}
	types := make([]string, 0, len(counts))
	total := 0
	for typ, c := range counts {
		types = append(types, string(typ))
		total += c
	}
	sort.Strings(types)
	parts := make([]string, 0, len(types))
	for _, typ := range types {
		parts = append(parts, fmt.Sprintf("%d %s", counts[EventType(typ)], typ))
	}
	t.Logf("verified %d deliveries: %s", total, strings.Join(parts, ", "))
}

// checkCapture checks one delivery and its negative variants. i is the 1-based capture number.
// It returns the event type and true when the delivery verified and decoded.
func checkCapture(t *testing.T, i int, body, headers []byte, secret string) (EventType, bool) {
	t.Helper()
	const prefix = "Payonify-Signature: "
	var value string
	found := 0
	for _, line := range strings.Split(string(headers), "\n") {
		line = strings.TrimRight(line, "\r")
		if v, ok := strings.CutPrefix(line, prefix); ok {
			value = v
			found++
		}
	}
	if found != 1 {
		t.Errorf("capture-%d: want exactly one signature line, got %d", i, found)
		return "", false
	}
	_, ts, _, rule := parseHeader(value)
	if rule != "" {
		t.Errorf("capture-%d: signature header unreadable: %s", i, rule)
		return "", false
	}
	then := withNow(func() time.Time { return time.Unix(0, ts) })

	ev, err := ConstructEvent(body, value, secret, then)
	if err != nil {
		t.Errorf("capture-%d: %v", i, err)
		return "", false
	}
	ok := true
	fail := func(format string, args ...any) {
		ok = false
		t.Errorf("capture-%d: "+format, append([]any{i}, args...)...)
	}
	if !strings.HasPrefix(ev.ID, "evt_") {
		fail("event id does not start with evt_")
	}
	if ev.Object != "event" {
		fail("event object is not %q", "event")
	}
	if strings.HasPrefix(string(ev.Type), "refund.") {
		if _, err := ev.Refund(); err != nil {
			fail("Refund: %v", err)
		}
	}
	if strings.HasPrefix(string(ev.Type), "checkout.") {
		if _, err := ev.CheckoutSession(); err != nil {
			fail("CheckoutSession: %v", err)
		}
	}
	if rest, isPayout := strings.CutPrefix(string(ev.Type), "payout."); isPayout {
		p, err := ev.Payout()
		if err != nil {
			fail("Payout: %v", err)
		} else if rest == "succeeded" && p.Status != payonify.PayoutStatusPaid {
			fail("payout status is not paid for a payout.succeeded")
		}
	}
	if rest, isTransfer := strings.CutPrefix(string(ev.Type), "transfer."); isTransfer {
		tr, err := ev.Transfer()
		if err != nil {
			fail("Transfer: %v", err)
		} else if string(tr.Status) != rest {
			fail("transfer status does not match the event type")
		}
	}
	if rest, isReversal := strings.CutPrefix(string(ev.Type), "reversal."); isReversal {
		r, err := ev.Reversal()
		if err != nil {
			fail("Reversal: %v", err)
		} else if string(r.Status) != rest {
			fail("reversal status does not match the event type")
		}
	}
	if rest, isCharge := strings.CutPrefix(string(ev.Type), "charge."); isCharge {
		ch, err := ev.Charge()
		if err != nil {
			fail("Charge: %v", err)
		} else if (rest == "succeeded" || rest == "failed") && string(ch.Status) != rest {
			fail("charge status does not match the event type")
		}
	}

	wantKind := func(name string, err error, want error) {
		if !errors.Is(err, want) {
			var we *Error
			if errors.As(err, &we) {
				fail("%s: got kind %q, want %v", name, we.Kind, want)
			} else {
				fail("%s: got a non-webhook error or nil, want %v", name, want)
			}
		}
	}
	tampered := bytes.Clone(body)
	if len(tampered) == 0 {
		fail("body is empty")
	} else {
		tampered[len(tampered)-1] ^= 0x01
		_, err = ConstructEvent(tampered, value, secret, then)
		wantKind("tampered body", err, ErrSignatureMismatch)
	}
	if rest, has := strings.CutPrefix(secret, secretPrefix); has {
		_, err = ConstructEvent(body, value, rest, then)
		wantKind("secret without prefix", err, ErrInvalidConfig)
		_, err = ConstructEvent(body, value, "whsec_wrong"+rest+"x", then)
		wantKind("wrong secret", err, ErrSignatureMismatch)
	}
	// Just outside the default tolerance, both ways. A fixed clock, so a fresh capture can't pass.
	late := withNow(func() time.Time { return time.Unix(0, ts).Add(DefaultTolerance + time.Second) })
	_, err = ConstructEvent(body, value, secret, late)
	wantKind("clock past tolerance", err, ErrOutsideTolerance)
	early := withNow(func() time.Time { return time.Unix(0, ts).Add(-DefaultTolerance - time.Second) })
	_, err = ConstructEvent(body, value, secret, early)
	wantKind("clock before tolerance", err, ErrOutsideTolerance)
	return ev.Type, ok
}
