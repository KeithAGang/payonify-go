//go:build integration

package payonify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// This suite talks to Payonify's real test mode. Run it with scripts/live.sh, and only with Keith's OK.
// liveKeys refuses anything but test keys.

var (
	liveOnce   sync.Once
	liveC      *Client
	liveErr    string
	runIDOnce  sync.Once
	runIDValue string
)

// liveClient builds the client once per process and checks that the project can take calls.
func liveClient(t *testing.T) *Client {
	t.Helper()
	liveOnce.Do(func() {
		pk, sk, err := liveKeys(os.Getenv)
		if err != nil {
			liveErr = err.Error()
			return
		}
		c, err := New(pk, sk)
		if err != nil {
			liveErr = "New: " + err.Error()
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := c.Charges.List(ctx, &ChargeListParams{ListParams: ListParams{First: 1}}); err != nil {
			if IsCode(err, CodeInvalidWebhook) {
				liveErr = "set the webhook URL on the Payonify test project first (PLAN 0.6)"
			} else {
				liveErr = "first call failed: " + err.Error()
			}
			return
		}
		liveC = c
	})
	if liveErr != "" {
		t.Fatal(liveErr)
	}
	return liveC
}

// runID is one UUIDv4 per process.
func runID() string {
	runIDOnce.Do(func() {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			panic(err)
		}
		b[6] = b[6]&0x0f | 0x40
		b[8] = b[8]&0x3f | 0x80
		runIDValue = fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	})
	return runIDValue
}

// runKey returns an idempotency key that is unique to this run and test.
func runKey(t *testing.T, name string) string {
	t.Helper()
	return "it-" + runID() + "-" + name
}

// note records a finding for SPEC. Never pass it a key, a client secret or a whole body.
func note(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("NOTE: "+format, args...)
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	return c
}

// waitStatus polls Get every 2 s until the charge has one of want. When failed or succeeded isn't wanted,
// reaching it fails the test at once.
func waitStatus(t *testing.T, c *Client, id string, want ...ChargeStatus) *Charge {
	t.Helper()
	cx := ctx(t)
	deadline := time.Now().Add(90 * time.Second)
	var last ChargeStatus
	for {
		ch, err := c.Charges.Get(cx, id)
		if err != nil {
			t.Fatalf("Get %s while waiting for %v: %v", id, want, err)
		}
		last = ch.Status
		if slices.Contains(want, ch.Status) {
			return ch
		}
		if ch.Status == ChargeStatusFailed || ch.Status == ChargeStatusSucceeded {
			t.Fatalf("charge %s reached %s (failure_code %q, failure_reason %q) but wanted %v",
				id, ch.Status, ch.FailureCode, ch.FailureReason, want)
		}
		if time.Now().After(deadline) {
			t.Fatalf("charge %s still %s after 90s; wanted %v", id, last, want)
		}
		time.Sleep(2 * time.Second)
	}
}

// createParams makes a 100 USD-minor-unit web charge.
func createParams(pm *PaymentMethod, confirm bool) *ChargeCreateParams {
	return &ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourceWeb, PaymentMethod: pm, Confirm: confirm}
}

func mustCreate(t *testing.T, c *Client, name string, pm *PaymentMethod, confirm bool) *Charge {
	t.Helper()
	ch, err := c.Charges.Create(ctx(t), createParams(pm, confirm), WithIdempotencyKey(runKey(t, name)))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return ch
}

func TestLiveEcoCashSucceeds(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "ecocash-ok", EcoCash("771111111"), true)
	if !strings.HasPrefix(ch.ID, "ch_") {
		t.Errorf("ID %q lacks prefix ch_", ch.ID)
	}
	if ch.Livemode {
		t.Error("Livemode is true on a test key")
	}
	if ch.Amount.Value != 100 || ch.Amount.Currency != CurrencyUSD {
		t.Errorf("amount = %+v, want 100 usd", ch.Amount)
	}
	if ch.ClientSecret == "" {
		t.Error("ClientSecret is empty")
	}
	if ch.LastResponse == nil || ch.LastResponse.RequestID == "" {
		t.Error("LastResponse.RequestID is empty")
	}
	note(t, "EcoCash create+confirm first status: %s", ch.Status)
	got := waitStatus(t, c, ch.ID, ChargeStatusSucceeded)
	if !got.Paid {
		t.Error("Paid is false on a succeeded charge")
	}
	d := got.PaymentMethodDetails
	if d == nil || d.MobileMoney == nil {
		t.Fatalf("mobile_money details not set: %+v", d)
	}
	if d.MobileMoney.Brand != "EcoCash" {
		t.Errorf("brand = %q, want EcoCash", d.MobileMoney.Brand)
	}
}

func TestLiveEcoCashFails(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "ecocash-fail", EcoCash("771111113"), true)
	got := waitStatus(t, c, ch.ID, ChargeStatusFailed)
	note(t, "EcoCash 771111113 failed; on first sight code %q, reason %q", got.FailureCode, got.FailureReason)
	// The first live run (2026-12-19) saw an empty failure_code from Get while the charge.failed webhook
	// carried "payment_failed". Look again later to tell "filled in late" from "never on Get".
	time.Sleep(10 * time.Second)
	again, err := c.Charges.Get(ctx(t), ch.ID)
	if err != nil {
		t.Fatalf("Get again: %v", err)
	}
	note(t, "EcoCash 771111113 10 s later: code %q, reason %q", again.FailureCode, again.FailureReason)
}

func TestLiveOneMoneySucceeds(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "onemoney-ok", OneMoney("713111111"), true)
	waitStatus(t, c, ch.ID, ChargeStatusSucceeded)
}

func TestLiveConfirmLater(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "later-create", nil, false)
	if ch.Status != ChargeStatusRequiresPaymentMethod {
		t.Fatalf("status = %s, want requires_payment_method", ch.Status)
	}
	conf, err := c.Charges.Confirm(ctx(t), ch.ID, &ChargeConfirmParams{PaymentMethod: EcoCash("771111111")},
		WithIdempotencyKey(runKey(t, "later-confirm")))
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	note(t, "Confirm returned status %s (SPEC says processing)", conf.Status)
	waitStatus(t, c, ch.ID, ChargeStatusSucceeded)
}

func TestLiveCancel(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "cancel-create", nil, false)
	got, err := c.Charges.Cancel(ctx(t), ch.ID, &ChargeCancelParams{CancellationReason: CancellationReasonAbandoned})
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if got.Status != ChargeStatusCancelled {
		t.Errorf("status = %s, want cancelled", got.Status)
	}
	if got.CancelledAt == nil {
		t.Error("CancelledAt is nil")
	} else if d := time.Since(got.CancelledAt.Time); d < -time.Minute || d > 5*time.Minute {
		t.Errorf("CancelledAt = %v, not recent", got.CancelledAt.Time)
	}
	if got.CancellationReason != CancellationReasonAbandoned {
		t.Errorf("CancellationReason = %q, want abandoned", got.CancellationReason)
	}
}

func TestLiveIdempotentCreate(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	key := runKey(t, "idem")
	a, err := c.Charges.Create(ctx(t), createParams(nil, false), WithIdempotencyKey(key))
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	b, err := c.Charges.Create(ctx(t), createParams(nil, false), WithIdempotencyKey(key))
	if err != nil {
		t.Fatalf("second Create: %v", err)
	}
	if a.ID != b.ID {
		t.Errorf("IDs differ: %s and %s", a.ID, b.ID)
	}
	ac, bc := *a, *b
	ac.LastResponse, bc.LastResponse = nil, nil
	aj, _ := json.Marshal(ac)
	bj, _ := json.Marshal(bc)
	note(t, "second response body identical to first (ignoring headers): %t", bytes.Equal(aj, bj))
	if a.LastResponse != nil && b.LastResponse != nil {
		note(t, "request IDs: first==second %t; replay header present: %q",
			a.LastResponse.RequestID == b.LastResponse.RequestID, b.LastResponse.Header.Get("Idempotent-Replayed"))
	}
}

// skipIfProviderOff skips the test when Payonify says the provider isn't available to this project.
func skipIfProviderOff(t *testing.T, err error) {
	t.Helper()
	if IsCode(err, CodeInvalidPaymentMethod) || IsCode(err, CodePaymentMethodNotSupported) {
		note(t, "provider not enabled: %v", err)
		t.Skip("provider not enabled on this project")
	}
}

func TestLiveInnBucks(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch, err := c.Charges.Create(ctx(t), createParams(InnBucks(), true), WithIdempotencyKey(runKey(t, "innbucks")))
	if err != nil {
		skipIfProviderOff(t, err)
		t.Fatalf("Create: %v", err)
	}
	if ch.Status != ChargeStatusRequiresAuthorization {
		t.Errorf("status = %s, want requires_authorization", ch.Status)
	}
	d := ch.PaymentMethodDetails
	if d == nil || d.MobileMoney == nil || d.MobileMoney.PaymentCode == nil || d.MobileMoney.PaymentCode.Value == "" {
		t.Fatal("payment_code or its value is missing")
	}
	pc := d.MobileMoney.PaymentCode
	if !pc.ExpiresAt.After(time.Now()) {
		t.Errorf("ExpiresAt %v is not in the future", pc.ExpiresAt.Time)
	}
	note(t, "InnBucks payment_code: qr_image set %t, app_url set %t", pc.QRImage != "", pc.AppURL != "")
}

func TestLiveOmari(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch, err := c.Charges.Create(ctx(t), createParams(Omari("771111111"), true), WithIdempotencyKey(runKey(t, "omari")))
	if err != nil {
		skipIfProviderOff(t, err)
		t.Fatalf("Create: %v", err)
	}
	if ch.Status != ChargeStatusRequiresAuthorization {
		t.Errorf("status = %s, want requires_authorization", ch.Status)
	}
	d := ch.PaymentMethodDetails
	if d == nil || d.MobileMoney == nil || d.MobileMoney.OTP == nil || d.MobileMoney.OTP.Reference == "" {
		t.Fatal("otp or its reference is missing")
	}
	ref := d.MobileMoney.OTP.Reference
	conf, err := c.Charges.Confirm(ctx(t), ch.ID, &ChargeConfirmParams{PaymentMethod: OmariOTP("123456", ref)},
		WithIdempotencyKey(runKey(t, "omari-confirm")))
	if err != nil {
		t.Fatalf("SPEC open question: confirming O'mari with OmariOTP and no mobile_number was refused: %v", err)
	}
	note(t, "O'mari Confirm with OTP and no number returned status %s", conf.Status)
	var final *Charge
	cx := ctx(t)
	deadline := time.Now().Add(90 * time.Second)
	for {
		g, err := c.Charges.Get(cx, ch.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if g.Status == ChargeStatusSucceeded || g.Status == ChargeStatusFailed {
			final = g
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("O'mari charge still %s after 90s", g.Status)
		}
		time.Sleep(2 * time.Second)
	}
	note(t, "O'mari ended %s (failure_code %q)", final.Status, final.FailureCode)
}

func TestLiveList(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	l, err := c.Charges.List(ctx(t), &ChargeListParams{ListParams: ListParams{First: 5}, Status: ChargeStatusSucceeded})
	if err != nil {
		t.Fatalf("List succeeded: %v", err)
	}
	for _, ch := range l.Data {
		if ch.Status != ChargeStatusSucceeded {
			t.Errorf("charge %s has status %s in a succeeded list", ch.ID, ch.Status)
		}
	}
	p1, err := c.Charges.List(ctx(t), &ChargeListParams{ListParams: ListParams{First: 1}})
	if err != nil {
		t.Fatalf("List page 1: %v", err)
	}
	note(t, "page 1: PageSize %d, HasNextPage %t, HasPreviousPage %t, %d items",
		p1.Paging.PageSize, p1.Paging.HasNextPage, p1.Paging.HasPreviousPage, len(p1.Data))
	if len(p1.Data) != 1 || p1.Paging.EndCursor == "" {
		t.Skip("fewer than one charge or no end cursor; can't test paging")
	}
	if !p1.Paging.HasNextPage {
		t.Skip("only one charge exists; can't test the second page")
	}
	p2, err := c.Charges.List(ctx(t), &ChargeListParams{ListParams: ListParams{First: 1, After: p1.Paging.EndCursor}})
	if err != nil {
		t.Fatalf("List page 2: %v", err)
	}
	note(t, "page 2: PageSize %d, HasNextPage %t, HasPreviousPage %t, %d items",
		p2.Paging.PageSize, p2.Paging.HasNextPage, p2.Paging.HasPreviousPage, len(p2.Data))
	if len(p2.Data) != 1 {
		t.Fatalf("page 2 has %d items, want 1", len(p2.Data))
	}
	if p1.Data[0].ID == p2.Data[0].ID {
		t.Errorf("page 1 and page 2 both start with %s", p1.Data[0].ID)
	}
	// Relay-style cursor APIs often report has_previous_page false while paging forward, so this is a
	// finding for SPEC, not an assertion.
	note(t, "page 2 reached with after: HasPreviousPage %t", p2.Paging.HasPreviousPage)
}

func TestLiveUnknownFilterProbe(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	// A baseline with no filter tells "applied, matched nothing" from "ignored, returned everything".
	var all List[Charge]
	if _, err := c.request(ctx(t), "probe", http.MethodGet, "/charges", url.Values{"first": {"5"}}, nil, &all, nil); err != nil {
		t.Fatalf("baseline list: %v", err)
	}
	for _, q := range []url.Values{
		{"status": {"bogus_status"}, "first": {"5"}},
		{"currency": {"eur"}, "first": {"5"}},
	} {
		var out List[Charge]
		_, err := c.request(ctx(t), "probe", http.MethodGet, "/charges", q, nil, &out, nil)
		name := q.Encode()
		if err != nil {
			if e, ok := errors.AsType[*Error](err); ok {
				note(t, "filter %s: %d %s %s", name, e.HTTPStatus, e.Code, e.Param)
			} else {
				note(t, "filter %s: error of another kind: %v", name, err)
			}
			continue
		}
		var statuses []ChargeStatus
		for _, ch := range out.Data {
			statuses = append(statuses, ch.Status)
		}
		verdict := "ignored"
		if len(out.Data) == 0 && len(all.Data) > 0 {
			verdict = "applied silently, matched nothing"
		} else if len(all.Data) == 0 {
			verdict = "inconclusive: the project has no charges"
		}
		note(t, "filter %s: 200, %s: returned %d charges (baseline %d) with statuses %v", name, verdict, len(out.Data), len(all.Data), statuses)
	}
}

// strictDecode decodes raw into v and reports every unknown field it meets, one at a time.
func strictDecode(t *testing.T, what string, raw json.RawMessage, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			t.Errorf("%s: unknown field %s: the live body has a field our types lack", what, field)
		} else {
			t.Errorf("%s: strict decode: %v", what, err)
		}
	}
}

func TestLiveStrictDecode(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "strict", EcoCash("771111111"), true)
	waitStatus(t, c, ch.ID, ChargeStatusSucceeded)

	var one json.RawMessage
	if _, err := c.request(ctx(t), "strict", http.MethodGet, "/charges/"+ch.ID, nil, nil, &one, nil); err != nil {
		t.Fatalf("raw Get: %v", err)
	}
	strictDecode(t, "charge", one, new(Charge))

	var page json.RawMessage
	if _, err := c.request(ctx(t), "strict", http.MethodGet, "/charges", url.Values{"first": {"20"}}, nil, &page, nil); err != nil {
		t.Fatalf("raw List: %v", err)
	}
	strictDecode(t, "list page", page, new(List[Charge]))
}

func TestLiveNotFound(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	_, err := c.Charges.Get(ctx(t), "ch_doesnotexist0000000000")
	if !IsNotFound(err) {
		t.Fatalf("want a not-found error, got %v", err)
	}
	e, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("want *Error, got %T", err)
	}
	if e.RequestID == "" {
		t.Error("RequestID is empty")
	}
	note(t, "not found: status %d, code %s, type %s", e.HTTPStatus, e.Code, e.Type)
}
