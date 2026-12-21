//go:build integration

package payonify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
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

// ---- Task 4.6: refunds and checkout sessions ----

// rawGet GETs path through c.request into a json.RawMessage, bypassing the services (and their retries).
func rawGet(t *testing.T, c *Client, path string, q url.Values) (json.RawMessage, error) {
	t.Helper()
	var raw json.RawMessage
	_, err := c.request(ctx(t), "rawget", http.MethodGet, path, q, nil, &raw, nil)
	return raw, err
}

// paidCharge makes an EcoCash charge that has succeeded.
func paidCharge(t *testing.T, c *Client, name string) *Charge {
	t.Helper()
	ch := mustCreate(t, c, name, EcoCash("771111111"), true)
	return waitStatus(t, c, ch.ID, ChargeStatusSucceeded)
}

// errSummary describes err without echoing anything secret: status, code and param only.
func errSummary(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return fmt.Sprintf("status %d, code %q, param %q", e.HTTPStatus, e.Code, e.Param)
	}
	return fmt.Sprintf("error of type %T", err)
}

func TestLiveRefundEcoCash(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := paidCharge(t, c, "refund-ecocash-charge")
	start := time.Now()
	r, err := c.Refunds.Create(ctx(t), &RefundCreateParams{Charge: ch.ID, Reason: "live test", Metadata: Metadata{"run": runID()}},
		WithIdempotencyKey(runKey(t, "refund-ecocash")))
	if err != nil {
		t.Fatalf("Refunds.Create: %v", err)
	}
	note(t, "refund %s first status: %s", r.ID, r.Status)
	cx := ctx(t)
	deadline := time.Now().Add(90 * time.Second)
	for r.Status == RefundStatusProcessing {
		if time.Now().After(deadline) {
			t.Fatalf("refund %s still processing after 90s", r.ID)
		}
		time.Sleep(2 * time.Second)
		r, err = c.Refunds.Get(cx, r.ID)
		if err != nil {
			t.Fatalf("Refunds.Get: %v", err)
		}
	}
	settle := time.Since(start)
	if r.Charge != ch.ID {
		t.Errorf("refund.Charge = %q, want %q", r.Charge, ch.ID)
	}
	switch r.Status {
	case RefundStatusSucceeded:
	case RefundStatusFailed:
		note(t, "refund %s failed: failure_code %q", r.ID, r.FailureCode)
		t.Errorf("refund %s ended failed (failure_code %q)", r.ID, r.FailureCode)
	default:
		t.Errorf("refund %s ended with status %q", r.ID, r.Status)
	}
	if r.Amount.Currency != ch.Amount.Currency {
		t.Errorf("refund currency %q, charge currency %q", r.Amount.Currency, ch.Amount.Currency)
	}
	note(t, "refund amount %d, charge amount %d, difference (fee) %d %s", r.Amount.Value, ch.Amount.Value,
		r.Amount.Value-ch.Amount.Value, r.Amount.Currency)
	note(t, "refund %s took %s from Create to a final status (polling every 2 s)", r.ID, settle.Round(100*time.Millisecond))
	got, err := c.Charges.Get(cx, ch.ID)
	if err != nil {
		t.Fatalf("Charges.Get: %v", err)
	}
	note(t, "charge %s RefundReference %q equals refund ID: %t", ch.ID, got.RefundReference, got.RefundReference == r.ID)

	raw, err := rawGet(t, c, "/refunds/"+r.ID, nil)
	if err != nil {
		t.Fatalf("raw Get refund: %v", err)
	}
	strictDecode(t, "refund", raw, new(Refund))
}

func TestLiveRefundTwice(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := paidCharge(t, c, "refund-twice-charge")
	first, err := c.Refunds.Create(ctx(t), &RefundCreateParams{Charge: ch.ID}, WithIdempotencyKey(runKey(t, "refund-twice-1")))
	if err != nil {
		t.Fatalf("first Refunds.Create: %v", err)
	}
	// Seen live 2026-12-21: with the first refund still processing, a second create with a fresh key has
	// been answered both ways, 422 charge_already_refunded and a 2xx. What must never happen is a second refund.
	second, err := c.Refunds.Create(ctx(t), &RefundCreateParams{Charge: ch.ID}, WithIdempotencyKey(runKey(t, "refund-twice-2")))
	switch {
	case err == nil && second.ID == first.ID:
		note(t, "second refund create: %d with the same refund %s (status %s), not a new one", second.LastResponse.StatusCode, second.ID, second.Status)
	case err == nil:
		t.Errorf("a charge was refunded twice: %s and %s", first.ID, second.ID)
	case IsCode(err, CodeChargeAlreadyRefunded):
		note(t, "second refund create: refused with charge_already_refunded")
	default:
		t.Errorf("second refund: want charge_already_refunded or the same refund, got %s", errSummary(err))
	}
}

func TestLiveRefundUnpaidCharge(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	ch := mustCreate(t, c, "refund-unpaid-charge", nil, false)
	_, err := c.Refunds.Create(ctx(t), &RefundCreateParams{Charge: ch.ID}, WithIdempotencyKey(runKey(t, "refund-unpaid")))
	if err == nil {
		t.Fatal("refund of an unpaid charge succeeded")
	}
	if !IsCode(err, CodeChargeInvalidState) {
		note(t, "refund of unpaid charge: %s", errSummary(err))
		t.Errorf("want charge_invalid_state, got %s", errSummary(err))
	}
}

func TestLiveRefundList(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	l, err := c.Refunds.List(ctx(t), &RefundListParams{ListParams: ListParams{First: 5}})
	if err != nil {
		t.Fatalf("Refunds.List: %v", err)
	}
	note(t, "refund page 1: PageSize %d, HasNextPage %t, HasPreviousPage %t, %d items",
		l.Paging.PageSize, l.Paging.HasNextPage, l.Paging.HasPreviousPage, len(l.Data))
	if l.Paging.PageSize == 0 && len(l.Data) > 0 {
		t.Error("paging is absent: PageSize is 0 on a non-empty page")
	}
	s, err := c.Refunds.List(ctx(t), &RefundListParams{ListParams: ListParams{First: 5}, Status: RefundStatusSucceeded})
	if err != nil {
		t.Fatalf("Refunds.List succeeded: %v", err)
	}
	for _, r := range s.Data {
		if r.Status != RefundStatusSucceeded {
			t.Errorf("refund %s has status %s in a succeeded list", r.ID, r.Status)
		}
	}
	raw, err := rawGet(t, c, "/refunds", url.Values{"first": {"20"}})
	if err != nil {
		t.Fatalf("raw List: %v", err)
	}
	strictDecode(t, "refund list page", raw, new(List[Refund]))
}

// sessionParams makes a 2-line-item session: 1 x 500 and 2 x 750, 2000 in all.
func sessionParams(expand bool) (*CheckoutSessionCreateParams, int64) {
	return &CheckoutSessionCreateParams{
		LineItems: []LineItemParams{
			{Name: "Live test item one", UnitAmount: 500, Quantity: 1},
			{Name: "Live test item two", UnitAmount: 750, Quantity: 2},
		},
		Currency:           CurrencyUSD,
		SuccessURL:         "https://example.com/success?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:          "https://example.com/cancel",
		ExpandLineItems:    expand,
		ClientReferenceID:  runID(),
		PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodEcoCash, CheckoutPaymentMethodOneMoney},
	}, 500*1 + 750*2
}

func TestLiveCheckoutCreateGetExpire(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	params, total := sessionParams(true)
	createKey := runKey(t, "checkout-create")
	s, err := c.Checkout.Sessions.Create(ctx(t), params, WithIdempotencyKey(createKey))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(s.ID, "cs_") {
		t.Errorf("ID %q lacks prefix cs_", s.ID)
	}
	if !strings.HasPrefix(s.ChargeReference, "ch_") {
		t.Errorf("ChargeReference %q lacks prefix ch_", s.ChargeReference)
	}
	if s.Status != CheckoutSessionStatusOpen {
		t.Errorf("status = %s, want open", s.Status)
	}
	if s.PaymentStatus != CheckoutPaymentStatusRequiresPaymentMethod {
		t.Errorf("payment_status = %s, want requires_payment_method", s.PaymentStatus)
	}
	if s.AmountTotal != total || s.AmountSubtotal != total {
		t.Errorf("amount_total %d, amount_subtotal %d, want both %d", s.AmountTotal, s.AmountSubtotal, total)
	}
	if len(s.LineItems) != 2 {
		t.Errorf("%d line items, want 2", len(s.LineItems))
	}
	if strings.Contains(s.SuccessURL, "{CHECKOUT_SESSION_ID}") || !strings.Contains(s.SuccessURL, s.ID) {
		t.Errorf("SuccessURL did not get the session id in place of {CHECKOUT_SESSION_ID}: has id %t, has placeholder %t",
			strings.Contains(s.SuccessURL, s.ID), strings.Contains(s.SuccessURL, "{CHECKOUT_SESSION_ID}"))
	}
	if s.URL == "" {
		t.Error("URL is empty")
	}

	g, err := c.Checkout.Sessions.Get(ctx(t), s.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if g.ID != s.ID {
		t.Errorf("Get returned %s, want %s", g.ID, s.ID)
	}

	expireKey := runKey(t, "checkout-expire")
	e, err := c.Checkout.Sessions.Expire(ctx(t), s.ID, WithIdempotencyKey(expireKey))
	if err != nil {
		t.Fatalf("Expire: %v", err)
	}
	if e.Status != CheckoutSessionStatusExpired {
		t.Errorf("status after Expire = %s, want expired", e.Status)
	}
	_, err = c.Checkout.Sessions.Expire(ctx(t), s.ID, WithIdempotencyKey(runKey(t, "checkout-expire-again")))
	if !IsCode(err, CodeCheckoutSessionAlreadyExpired) {
		t.Errorf("second Expire: want checkout_session_already_expired, got %v", errSummary(err))
	}
	if ae, ok := errors.AsType[*Error](err); ok {
		note(t, "second Expire: HTTP status %d (expected 422)", ae.HTTPStatus)
	}

	ch, err := c.Charges.Get(ctx(t), s.ChargeReference)
	if err != nil {
		t.Fatalf("Charges.Get %s: %v", s.ChargeReference, err)
	}
	note(t, "charge %s status after the session expired: %s", ch.ID, ch.Status)

	// Strict decodes. Create and Expire replay with their own keys (same body) to get the raw bodies; if a
	// replay doesn't return the saved body, this still decodes whatever the server sent.
	var raw json.RawMessage
	if _, err := c.request(ctx(t), "raw", http.MethodPost, "/checkout/sessions", nil, params, &raw, []RequestOption{WithIdempotencyKey(createKey)}); err != nil {
		t.Errorf("raw create replay: %v", err)
	} else {
		strictDecode(t, "checkout create", raw, new(CheckoutSession))
	}
	if raw, err := rawGet(t, c, "/checkout/sessions/"+s.ID, nil); err != nil {
		t.Errorf("raw get: %v", err)
	} else {
		strictDecode(t, "checkout get", raw, new(CheckoutSession))
	}
	var rawExp json.RawMessage
	if _, err := c.request(ctx(t), "raw", http.MethodPost, "/checkout/sessions/"+s.ID+"/expire", nil, nil, &rawExp, []RequestOption{WithIdempotencyKey(expireKey)}); err != nil {
		t.Errorf("raw expire replay: %v", err)
	} else {
		strictDecode(t, "checkout expire", rawExp, new(CheckoutSession))
	}
}

func TestLiveCheckoutCreateNoExpand(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	params, _ := sessionParams(false)
	key := runKey(t, "checkout-noexpand")
	s, err := c.Checkout.Sessions.Create(ctx(t), params, WithIdempotencyKey(key))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if s.LineItems != nil {
		t.Errorf("LineItems = %d items, want nil without ExpandLineItems", len(s.LineItems))
	}
	var raw json.RawMessage
	if _, err := c.request(ctx(t), "raw", http.MethodPost, "/checkout/sessions", nil, params, &raw, []RequestOption{WithIdempotencyKey(key)}); err != nil {
		t.Fatalf("raw create replay: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("raw body: %v", err)
	}
	li, present := m["line_items"]
	note(t, "create without expand: line_items key present %t, value %s", present, strings.TrimSpace(string(li)))
}

func TestLiveCheckoutReadAfterCreateProbe(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	var largest time.Duration
	for i := 1; i <= 3; i++ {
		params, _ := sessionParams(false)
		s, err := c.Checkout.Sessions.Create(ctx(t), params, WithIdempotencyKey(runKey(t, fmt.Sprintf("checkout-probe-%d", i))))
		if err != nil {
			t.Fatalf("Create %d: %v", i, err)
		}
		start := time.Now()
		var misses []string
		var okAt time.Duration = -1
		for time.Since(start) < 3*time.Second {
			_, err := rawGet(t, c, "/checkout/sessions/"+s.ID, nil)
			el := time.Since(start)
			if err == nil {
				okAt = el
				break
			}
			if !IsNotFound(err) {
				t.Fatalf("raw Get %s: %s", s.ID, errSummary(err))
			}
			misses = append(misses, fmt.Sprintf("%dms", el.Milliseconds()))
			if el > largest {
				largest = el
			}
			time.Sleep(100 * time.Millisecond)
		}
		if okAt < 0 {
			t.Errorf("session %s: no 200 within 3s (404 at %s)", s.ID, strings.Join(misses, ", "))
			continue
		}
		if len(misses) == 0 {
			note(t, "read-after-create: %s 200 at first try (%dms)", s.ID, okAt.Milliseconds())
		} else {
			note(t, "read-after-create: %s 404 at %s; 200 at %dms", s.ID, strings.Join(misses, ", "), okAt.Milliseconds())
		}
	}
	note(t, "read-after-create: largest 404 window seen %dms", largest.Milliseconds())
}

func TestLiveCheckoutParamIndexProbe(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	body := map[string]any{
		"line_items": []map[string]any{
			{"name": "Valid item name", "unit_amount": 500, "quantity": 1},
			{"name": "x", "unit_amount": 500, "quantity": 1},
		},
		"mode":        "payment",
		"currency":    "usd",
		"success_url": "https://example.com/success",
		"cancel_url":  "https://example.com/cancel",
	}
	var raw json.RawMessage
	_, err := c.request(ctx(t), "probe", http.MethodPost, "/checkout/sessions", nil, body, &raw, []RequestOption{WithIdempotencyKey(runKey(t, "checkout-index-probe"))})
	if err == nil {
		note(t, "index probe: the server accepted a 1-character line item name")
		return
	}
	if e, ok := errors.AsType[*Error](err); ok {
		note(t, "index probe: HTTPStatus %d, Type %q, Code %q, Param %q, Message %q, has unparsed body %t", e.HTTPStatus, e.Type, e.Code, e.Param, e.Message, e.Body != "")
	} else {
		note(t, "index probe: error of another kind: %T", err)
	}
}

func TestLiveCheckoutList(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	params, _ := sessionParams(false)
	s, err := c.Checkout.Sessions.Create(ctx(t), params, WithIdempotencyKey(runKey(t, "checkout-list-create")))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := c.Checkout.Sessions.Expire(ctx(t), s.ID, WithIdempotencyKey(runKey(t, "checkout-list-expire"))); err != nil {
		t.Fatalf("Expire: %v", err)
	}
	l, err := c.Checkout.Sessions.List(ctx(t), &CheckoutSessionListParams{ListParams: ListParams{First: 5}, Status: CheckoutSessionStatusExpired})
	if err != nil {
		t.Fatalf("List expired: %v", err)
	}
	if len(l.Data) == 0 {
		t.Error("expired list is empty right after expiring a session")
	}
	for _, x := range l.Data {
		if x.Status != CheckoutSessionStatusExpired {
			t.Errorf("session %s has status %s in an expired list", x.ID, x.Status)
		}
	}
	raw, err := rawGet(t, c, "/checkout/sessions", url.Values{"first": {"20"}, "status": {"expired"}})
	if err != nil {
		t.Fatalf("raw List: %v", err)
	}
	strictDecode(t, "checkout list page", raw, new(List[CheckoutSession]))
}

// ---- Task 5.5: payouts, transfers and reversals ----

var (
	kindOnce sync.Once
	kindVal  string
	kindErr  string
)

// projectKind says whether the test project is "relay" or "standard", by asking for the Relay balance. It runs
// once per process and every test notes the answer.
func projectKind(t *testing.T, c *Client) string {
	t.Helper()
	kindOnce.Do(func() {
		_, err := c.Transfers.Balance(ctx(t))
		switch {
		case err == nil:
			kindVal = "relay"
		case IsCode(err, CodeRelayNotEnabled):
			kindVal = "standard"
		case IsCode(err, CodePaymentTypeNotAllowed) || IsCode(err, CodeB2CNotAllowed):
			// Seen live 2026-12-21: with B2C off, even the balance is refused, so the kind can't be told.
			kindVal = "b2c_off"
		default:
			kindErr = "project kind probe (Transfers.Balance) failed: " + errSummary(err)
		}
	})
	if kindErr != "" {
		t.Fatal(kindErr)
	}
	note(t, "project kind: %s", kindVal)
	return kindVal
}

// skipIfB2COff skips the test when the project can't make the call at all: B2C or the payment type isn't
// enabled, or a Relay project was refused a payout.
func skipIfB2COff(t *testing.T, kind string, err error) {
	t.Helper()
	if IsCode(err, CodePaymentTypeNotAllowed) || IsCode(err, CodeB2CNotAllowed) || IsCode(err, CodeRelayPayoutNotAllowed) {
		note(t, "B2C not usable on this %s project: %s", kind, errSummary(err))
		t.Skip("B2C not enabled for this project")
	}
}

func requireKind(t *testing.T, c *Client, want string) {
	t.Helper()
	switch k := projectKind(t, c); {
	case k == "b2c_off":
		t.Skip("B2C (paying out) isn't enabled on this project: ask team@payonify.com")
	case k != want:
		t.Skipf("project is %s, test needs %s", k, want)
	}
}

// codeOf returns the error's code and HTTP status, or fails the test if err isn't an *Error.
func codeOf(t *testing.T, err error) (ErrorCode, int) {
	t.Helper()
	e, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("want *Error, got %T", err)
	}
	return e.Code, e.HTTPStatus
}

// waitPayout polls Get every 2 s until the payout isn't pending or limit passes. It returns the last payout
// and the time taken.
func waitPayout(t *testing.T, c *Client, id string, limit time.Duration) (*Payout, time.Duration) {
	t.Helper()
	cx, start := ctx(t), time.Now()
	for {
		p, err := c.Payouts.Get(cx, id)
		if err != nil {
			t.Fatalf("Payouts.Get %s: %s", id, errSummary(err))
		}
		if p.Status != PayoutStatusPending || time.Since(start) > limit {
			return p, time.Since(start)
		}
		time.Sleep(2 * time.Second)
	}
}

func waitTransfer(t *testing.T, c *Client, id string, limit time.Duration) (*Transfer, time.Duration) {
	t.Helper()
	cx, start := ctx(t), time.Now()
	for {
		tr, err := c.Transfers.Get(cx, id)
		if err != nil {
			t.Fatalf("Transfers.Get %s: %s", id, errSummary(err))
		}
		if tr.Status != TransferStatusPending || time.Since(start) > limit {
			return tr, time.Since(start)
		}
		time.Sleep(2 * time.Second)
	}
}

func waitReversal(t *testing.T, c *Client, id string, limit time.Duration) (*Reversal, time.Duration) {
	t.Helper()
	cx, start := ctx(t), time.Now()
	for {
		r, err := c.Reversals.Get(cx, id)
		if err != nil {
			t.Fatalf("Reversals.Get %s: %s", id, errSummary(err))
		}
		if r.Status != ReversalStatusProcessing || time.Since(start) > limit {
			return r, time.Since(start)
		}
		time.Sleep(2 * time.Second)
	}
}

// validateNumbers runs a recipient check through validate for the three test numbers and notes the outcomes.
func validateNumbers(t *testing.T, validate func(*Destination) (*RecipientCheck, error)) {
	t.Helper()
	got, err := validate(EcoCashDestination("772111111"))
	if err != nil {
		skipIfB2COff(t, "", err)
		t.Fatalf("ValidateRecipient 772111111: %s", errSummary(err))
	}
	if !got.Valid {
		t.Error("Valid is false for 772111111")
	}
	status := ""
	if got.Recipient != nil {
		status = got.Recipient.AccountStatus
	}
	note(t, "validate 772111111: valid %t, account_status %q", got.Valid, status)
	for _, n := range []string{"772111115", "772111116"} {
		got, err := validate(EcoCashDestination(n))
		if err == nil {
			note(t, "validate %s: no error, valid %t", n, got.Valid)
			continue
		}
		e, ok := errors.AsType[*Error](err)
		if !ok {
			t.Errorf("validate %s: error of type %T", n, err)
			continue
		}
		note(t, "validate %s: status %d, code %q", n, e.HTTPStatus, e.Code)
	}
}

func TestLivePayoutValidate(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "standard")
	validateNumbers(t, func(d *Destination) (*RecipientCheck, error) {
		return c.Payouts.ValidateRecipient(ctx(t), d)
	})
}

// reverseTwice makes the second Create with a fresh key and checks that it fails. params is reused.
func reverseTwice(t *testing.T, c *Client, name string, params *ReversalCreateParams, what string) {
	t.Helper()
	_, err := c.Reversals.Create(ctx(t), params, WithIdempotencyKey(runKey(t, name)))
	if err == nil {
		t.Errorf("a %s was reversed twice", what)
		return
	}
	if e, ok := errors.AsType[*Error](err); ok {
		note(t, "second reversal of the same %s: status %d, code %q (already_reversed expected: %t)",
			what, e.HTTPStatus, e.Code, e.Code == CodeAlreadyReversed)
	} else {
		t.Errorf("second reversal: error of type %T", err)
	}
}

func TestLivePayoutCreateAndReverse(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "standard")
	p, err := c.Payouts.Create(ctx(t), &PayoutCreateParams{
		Amount: 100, Currency: CurrencyUSD, Description: "live test", Destination: EcoCashDestination("772111111"),
	}, WithIdempotencyKey(runKey(t, "payout-create")))
	if err != nil {
		skipIfB2COff(t, "standard", err)
		t.Fatalf("Payouts.Create: %s", errSummary(err))
	}
	if p.LastResponse == nil || p.LastResponse.StatusCode != http.StatusCreated {
		t.Errorf("Create status = %+v, want 201", p.LastResponse)
	}
	if !strings.HasPrefix(p.ID, "po_") {
		t.Errorf("ID %q lacks prefix po_", p.ID)
	}
	if p.Status != PayoutStatusPending {
		t.Errorf("status = %s, want pending", p.Status)
	}
	note(t, "payout %s created: status %s, amount %d %s", p.ID, p.Status, p.Amount.Value, p.Amount.Currency)

	final, took := waitPayout(t, c, p.ID, 90*time.Second)
	note(t, "payout %s ended %s after %s (failure_code %q)", p.ID, final.Status, took.Round(100*time.Millisecond), final.FailureCode)
	switch final.Status {
	case PayoutStatusPaid:
	case PayoutStatusFailed:
		t.Errorf("payout %s failed (failure_code %q)", p.ID, final.FailureCode)
		return
	default:
		t.Errorf("payout %s still %s after 90s", p.ID, final.Status)
		return
	}
	if d := final.DestinationDetails; d == nil || d.MobileMoney == nil || d.MobileMoney.Brand == "" {
		t.Error("destination_details.mobile_money.brand is empty")
	}

	rparams := &ReversalCreateParams{Payout: p.ID, Reason: "live test"}
	r, err := c.Reversals.Create(ctx(t), rparams, WithIdempotencyKey(runKey(t, "payout-reversal")))
	if err != nil {
		t.Fatalf("Reversals.Create: %s", errSummary(err))
	}
	if r.LastResponse == nil || r.LastResponse.StatusCode != http.StatusCreated {
		t.Errorf("reversal Create status = %+v, want 201", r.LastResponse)
	}
	if !strings.HasPrefix(r.ID, "rev_") {
		t.Errorf("reversal ID %q lacks prefix rev_", r.ID)
	}
	if r.Status != ReversalStatusProcessing {
		t.Errorf("reversal status = %s, want processing", r.Status)
	}
	rf, took := waitReversal(t, c, r.ID, 90*time.Second)
	note(t, "reversal %s ended %s after %s (failure_code %q); amount %d, payout amount %d",
		r.ID, rf.Status, took.Round(100*time.Millisecond), rf.FailureCode, rf.Amount.Value, p.Amount.Value)

	reverseTwice(t, c, "payout-reversal-twice", rparams, "payout")

	raw, err := rawGet(t, c, "/payouts/"+p.ID, nil)
	if err != nil {
		t.Fatalf("raw Get payout: %s", errSummary(err))
	}
	strictDecode(t, "payout", raw, new(Payout))
	raw, err = rawGet(t, c, "/reversals/"+r.ID, nil)
	if err != nil {
		t.Fatalf("raw Get reversal: %s", errSummary(err))
	}
	strictDecode(t, "reversal", raw, new(Reversal))
}

func TestLivePayoutFailureNumbers(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "standard")
	for _, n := range []string{"772111113", "772111114", "772111115"} {
		p, err := c.Payouts.Create(ctx(t), &PayoutCreateParams{
			Amount: 100, Currency: CurrencyUSD, Destination: EcoCashDestination(n),
		}, WithIdempotencyKey(runKey(t, "payout-fail-"+n)))
		if err != nil {
			skipIfB2COff(t, "standard", err)
			if e, ok := errors.AsType[*Error](err); ok {
				note(t, "payout to %s: create refused, status %d, code %q", n, e.HTTPStatus, e.Code)
			} else {
				note(t, "payout to %s: create failed with error of type %T", n, err)
			}
			continue
		}
		final, took := waitPayout(t, c, p.ID, 60*time.Second)
		note(t, "payout to %s: %s ended %s after %s, failure_code %q", n, p.ID, final.Status,
			took.Round(100*time.Millisecond), final.FailureCode)
	}
}

func TestLivePayoutList(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "standard")
	l, err := c.Payouts.List(ctx(t), &PayoutListParams{ListParams: ListParams{First: 5}})
	if err != nil {
		t.Fatalf("Payouts.List: %s", errSummary(err))
	}
	note(t, "payout page 1: PageSize %d, HasNextPage %t, %d items", l.Paging.PageSize, l.Paging.HasNextPage, len(l.Data))
	s, err := c.Payouts.List(ctx(t), &PayoutListParams{ListParams: ListParams{First: 5}, Status: PayoutStatusPaid})
	if err != nil {
		t.Fatalf("Payouts.List paid: %s", errSummary(err))
	}
	for _, p := range s.Data {
		if p.Status != PayoutStatusPaid {
			t.Errorf("payout %s has status %s in a paid list", p.ID, p.Status)
		}
	}
	raw, err := rawGet(t, c, "/payouts", url.Values{"first": {"20"}})
	if err != nil {
		t.Fatalf("raw List: %s", errSummary(err))
	}
	strictDecode(t, "payout list page", raw, new(List[Payout]))
}

func TestLiveTransferBalance(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "relay")
	b, err := c.Transfers.Balance(ctx(t))
	if err != nil {
		t.Fatalf("Balance: %s", errSummary(err))
	}
	for _, p := range b.Balances {
		note(t, "pool %s %s: available %d, pending %d, reserved %d", p.Provider, p.Currency, p.Available, p.Pending, p.Reserved)
	}
	if len(b.Balances) == 0 {
		note(t, "balance has no pools")
	}
	raw, err := rawGet(t, c, "/transfers/balance", nil)
	if err != nil {
		t.Fatalf("raw Get: %s", errSummary(err))
	}
	strictDecode(t, "relay balance", raw, new(RelayBalance))
}

func TestLiveTransferValidate(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "relay")
	validateNumbers(t, func(d *Destination) (*RecipientCheck, error) {
		return c.Transfers.ValidateRecipient(ctx(t), d)
	})
}

func TestLiveTransferCreateAndReverse(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "relay")
	b, err := c.Transfers.Balance(ctx(t))
	if err != nil {
		t.Fatalf("Balance: %s", errSummary(err))
	}
	var available int64
	for _, p := range b.Balances {
		if p.Provider == "ecocash" && p.Currency == CurrencyUSD {
			available = p.Available
		}
	}
	if available < 200 {
		note(t, "ecocash usd available is %d, under 200: a charge has to settle first", available)
		t.Skip("not enough Relay funds to transfer")
	}
	tr, err := c.Transfers.Create(ctx(t), &TransferCreateParams{
		Amount: 100, Currency: CurrencyUSD, ApplicationFeeAmount: 10, Description: "live test",
		Destination: EcoCashDestination("772111111"),
	}, WithIdempotencyKey(runKey(t, "transfer-create")))
	if err != nil {
		t.Fatalf("Transfers.Create: %s", errSummary(err))
	}
	if tr.LastResponse == nil || tr.LastResponse.StatusCode != http.StatusCreated {
		t.Errorf("Create status = %+v, want 201", tr.LastResponse)
	}
	if !strings.HasPrefix(tr.ID, "tr_") {
		t.Errorf("ID %q lacks prefix tr_", tr.ID)
	}
	if tr.Status != TransferStatusPending {
		t.Errorf("status = %s, want pending", tr.Status)
	}
	final, took := waitTransfer(t, c, tr.ID, 90*time.Second)
	note(t, "transfer %s ended %s after %s (failure_code %q); amount %d, net_amount %d, application_fee_amount %d",
		tr.ID, final.Status, took.Round(100*time.Millisecond), final.FailureCode,
		final.Amount.Value, final.NetAmount.Value, final.ApplicationFeeAmount)
	switch final.Status {
	case TransferStatusSucceeded:
	case TransferStatusFailed:
		t.Errorf("transfer %s failed (failure_code %q)", tr.ID, final.FailureCode)
		return
	default:
		t.Errorf("transfer %s still %s after 90s", tr.ID, final.Status)
		return
	}

	rparams := &ReversalCreateParams{Transfer: tr.ID, Reason: "live test"}
	r, err := c.Reversals.Create(ctx(t), rparams, WithIdempotencyKey(runKey(t, "transfer-reversal")))
	if err != nil {
		t.Fatalf("Reversals.Create: %s", errSummary(err))
	}
	if r.LastResponse == nil || r.LastResponse.StatusCode != http.StatusCreated {
		t.Errorf("reversal Create status = %+v, want 201", r.LastResponse)
	}
	if r.Status != ReversalStatusProcessing {
		t.Errorf("reversal status = %s, want processing", r.Status)
	}
	rf, took := waitReversal(t, c, r.ID, 90*time.Second)
	note(t, "reversal %s ended %s after %s (failure_code %q); amount %d, transfer net_amount %d",
		r.ID, rf.Status, took.Round(100*time.Millisecond), rf.FailureCode, rf.Amount.Value, final.NetAmount.Value)

	reverseTwice(t, c, "transfer-reversal-twice", rparams, "transfer")

	raw, err := rawGet(t, c, "/transfers/"+tr.ID, nil)
	if err != nil {
		t.Fatalf("raw Get transfer: %s", errSummary(err))
	}
	strictDecode(t, "transfer", raw, new(Transfer))
	raw, err = rawGet(t, c, "/reversals/"+r.ID, nil)
	if err != nil {
		t.Fatalf("raw Get reversal: %s", errSummary(err))
	}
	strictDecode(t, "reversal", raw, new(Reversal))
}

func TestLiveTransferList(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	requireKind(t, c, "relay")
	l, err := c.Transfers.List(ctx(t), &TransferListParams{ListParams: ListParams{First: 5}})
	if err != nil {
		t.Fatalf("Transfers.List: %s", errSummary(err))
	}
	note(t, "transfer page 1: PageSize %d, HasNextPage %t, %d items", l.Paging.PageSize, l.Paging.HasNextPage, len(l.Data))
	s, err := c.Transfers.List(ctx(t), &TransferListParams{ListParams: ListParams{First: 5}, Status: TransferStatusSucceeded})
	if err != nil {
		t.Fatalf("Transfers.List succeeded: %s", errSummary(err))
	}
	for _, tr := range s.Data {
		if tr.Status != TransferStatusSucceeded {
			t.Errorf("transfer %s has status %s in a succeeded list", tr.ID, tr.Status)
		}
	}
	raw, err := rawGet(t, c, "/transfers", url.Values{"first": {"20"}})
	if err != nil {
		t.Fatalf("raw List: %s", errSummary(err))
	}
	strictDecode(t, "transfer list page", raw, new(List[Transfer]))
}

func TestLiveWrongKindRefused(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	kind := projectKind(t, c)
	if kind == "b2c_off" {
		t.Skip("B2C (paying out) isn't enabled on this project: ask team@payonify.com")
	}
	dest := EcoCashDestination("772111111")
	if kind == "standard" {
		tr, err := c.Transfers.Create(ctx(t), &TransferCreateParams{Amount: 100, Currency: CurrencyUSD, Destination: dest},
			WithIdempotencyKey(runKey(t, "wrongkind-transfer")))
		if err == nil {
			t.Fatalf("Transfers.Create succeeded on a standard project: %s", tr.ID)
		}
		code, status := codeOf(t, err)
		note(t, "Transfers.Create on a standard project: status %d, code %q (relay_not_enabled expected: %t)",
			status, code, code == CodeRelayNotEnabled)
		return
	}
	p, err := c.Payouts.Create(ctx(t), &PayoutCreateParams{Amount: 100, Currency: CurrencyUSD, Destination: dest},
		WithIdempotencyKey(runKey(t, "wrongkind-payout")))
	if err == nil {
		t.Fatalf("Payouts.Create succeeded on a Relay project: %s", p.ID)
	}
	code, status := codeOf(t, err)
	note(t, "Payouts.Create on a Relay project: status %d, code %q (relay_payout_not_allowed expected: %t)",
		status, code, code == CodeRelayPayoutNotAllowed)
}

func TestLiveReversalNotFound(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	_, err := c.Reversals.Get(ctx(t), "rev_doesnotexist0000000000")
	if IsCode(err, CodePaymentTypeNotAllowed) {
		note(t, "Reversals.Get is gated by B2C too: %s", errSummary(err))
		t.Skip("B2C (paying out) isn't enabled on this project")
	}
	if !IsNotFound(err) {
		t.Fatalf("want a not-found error, got %v", err)
	}
	code, status := codeOf(t, err)
	note(t, "reversal not found: status %d, code %q (not_found or resource_missing)", status, code)
}

// yesterdayHarare is yesterday's date in UTC+2. Filtering on it as EndDate keeps charges the parallel tests
// create today out of the lists, so pages don't move between two reads.
func yesterdayHarare() Date {
	return DateOf(time.Now().AddDate(0, 0, -1))
}

// takeIDs ranges over seq, collecting ids until n items (n <= 0: no limit) or the first error.
func takeIDs[T any](seq iter.Seq2[*T, error], n int, id func(*T) string) ([]string, error) {
	var ids []string
	for v, err := range seq {
		if err != nil {
			return ids, err
		}
		ids = append(ids, id(v))
		if n > 0 && len(ids) >= n {
			break
		}
	}
	return ids, nil
}

// TestLiveChargesAllMatchesList checks that All with First 2 gives the same IDs, in the same order, as one
// List page of 6. It counts no requests: liveClient builds one shared client, and wrapping its Doer would
// mean building a second client.
func TestLiveChargesAllMatchesList(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	end := yesterdayHarare()
	ref, err := c.Charges.List(ctx(t), &ChargeListParams{ListParams: ListParams{First: 6}, EndDate: end})
	if err != nil {
		t.Fatalf("Charges.List: %s", errSummary(err))
	}
	if len(ref.Data) < 3 {
		note(t, "only %d charges up to %s", len(ref.Data), end)
		t.Skip("fewer than 3 charges up to yesterday")
	}
	want := make([]string, len(ref.Data))
	for i, ch := range ref.Data {
		want[i] = ch.ID
	}
	got, err := takeIDs(c.Charges.All(ctx(t), &ChargeListParams{ListParams: ListParams{First: 2}, EndDate: end}), len(want),
		func(ch *Charge) string { return ch.ID })
	if err != nil {
		t.Fatalf("Charges.All: %s", errSummary(err))
	}
	if !slices.Equal(got, want) {
		t.Errorf("All gave %v, List gave %v", got, want)
	}
	note(t, "All matched List on %d charges (%d pages of 2); request count not measured", len(want), (len(want)+1)/2)
}

// TestLiveAllToEnd walks the filtered charges by hand to the end, notes how the last page's paging looks,
// then checks that All ends cleanly on the same data. A last page with has_next_page true and no end_cursor
// is the broken state SPEC asks about: it is noted, not failed.
func TestLiveAllToEnd(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	end := yesterdayHarare()
	// A small page, so the last page is reached by following cursors, which is the state SPEC asks about.
	const walkPage = 3
	var manual []string
	var last *List[Charge]
	pages := 0
	cursor := ""
	for page := 1; ; page++ {
		if page > 100 {
			t.Skip("more than 100 pages of charges up to yesterday")
		}
		l, err := c.Charges.List(ctx(t), &ChargeListParams{ListParams: ListParams{First: walkPage, After: cursor}, EndDate: end})
		if err != nil {
			t.Fatalf("Charges.List page %d: %s", page, errSummary(err))
		}
		for _, ch := range l.Data {
			manual = append(manual, ch.ID)
		}
		last = l
		pages = page
		if !l.Paging.HasNextPage || l.Paging.EndCursor == "" {
			break
		}
		cursor = l.Paging.EndCursor
	}
	p := last.Paging
	note(t, "last page paging: HasNextPage %t, HasPreviousPage %t, end_cursor empty: %t, PageSize %d, %d items (%d in all, page %d of %d per page)",
		p.HasNextPage, p.HasPreviousPage, p.EndCursor == "", p.PageSize, len(last.Data), len(manual), pages, walkPage)
	if len(manual) < 3 {
		t.Skip("fewer than 3 charges up to yesterday")
	}
	broken := p.HasNextPage && p.EndCursor == ""
	got, err := takeIDs(c.Charges.All(ctx(t), &ChargeListParams{ListParams: ListParams{First: walkPage}, EndDate: end}), 0,
		func(ch *Charge) string { return ch.ID })
	if broken {
		note(t, "LAST PAGE IS THE BROKEN STATE")
		var pe *PagingError
		if !errors.Is(err, ErrBrokenCursor) || !errors.As(err, &pe) {
			t.Fatalf("All on a broken last page: want ErrBrokenCursor, got %v", err)
		}
		if pe.Reason != PagingCursorMissing {
			t.Errorf("PagingError.Reason = %v, want PagingCursorMissing", pe.Reason)
		}
	} else if err != nil {
		t.Fatalf("All: %s", errSummary(err))
	}
	if len(got) != len(manual) {
		t.Fatalf("All gave %d charges, the manual walk %d", len(got), len(manual))
	}
	if got[0] != manual[0] || got[len(got)-1] != manual[len(manual)-1] {
		t.Errorf("All first/last %s/%s, manual walk %s/%s", got[0], got[len(got)-1], manual[0], manual[len(manual)-1])
	}
}

// TestLiveAllOtherServices runs All with First 2 on the other five services, stopping after 4 items.
func TestLiveAllOtherServices(t *testing.T) {
	t.Parallel()
	c := liveClient(t)
	end := yesterdayHarare()
	lp := func(n int) ListParams { return ListParams{First: n} }
	rows := []struct {
		name   string
		prefix string
		b2c    bool
		all    func() ([]string, error)
		list   func() ([]string, error)
	}{
		{"Refunds", prefixRefund, false,
			func() ([]string, error) {
				return takeIDs(c.Refunds.All(ctx(t), &RefundListParams{ListParams: lp(2), EndDate: end}), 4, func(v *Refund) string { return v.ID })
			},
			func() ([]string, error) {
				l, err := c.Refunds.List(ctx(t), &RefundListParams{ListParams: lp(4), EndDate: end})
				if err != nil {
					return nil, err
				}
				var ids []string
				for _, v := range l.Data {
					ids = append(ids, v.ID)
				}
				return ids, nil
			}},
		{"Checkout.Sessions", prefixCheckoutSession, false,
			func() ([]string, error) {
				return takeIDs(c.Checkout.Sessions.All(ctx(t), &CheckoutSessionListParams{ListParams: lp(2), EndDate: end}), 4, func(v *CheckoutSession) string { return v.ID })
			},
			func() ([]string, error) {
				l, err := c.Checkout.Sessions.List(ctx(t), &CheckoutSessionListParams{ListParams: lp(4), EndDate: end})
				if err != nil {
					return nil, err
				}
				var ids []string
				for _, v := range l.Data {
					ids = append(ids, v.ID)
				}
				return ids, nil
			}},
		{"Payouts", prefixPayout, true,
			func() ([]string, error) {
				return takeIDs(c.Payouts.All(ctx(t), &PayoutListParams{ListParams: lp(2), EndDate: end}), 4, func(v *Payout) string { return v.ID })
			},
			func() ([]string, error) {
				l, err := c.Payouts.List(ctx(t), &PayoutListParams{ListParams: lp(4), EndDate: end})
				if err != nil {
					return nil, err
				}
				var ids []string
				for _, v := range l.Data {
					ids = append(ids, v.ID)
				}
				return ids, nil
			}},
		{"Transfers", prefixTransfer, true,
			func() ([]string, error) {
				return takeIDs(c.Transfers.All(ctx(t), &TransferListParams{ListParams: lp(2), EndDate: end}), 4, func(v *Transfer) string { return v.ID })
			},
			func() ([]string, error) {
				l, err := c.Transfers.List(ctx(t), &TransferListParams{ListParams: lp(4), EndDate: end})
				if err != nil {
					return nil, err
				}
				var ids []string
				for _, v := range l.Data {
					ids = append(ids, v.ID)
				}
				return ids, nil
			}},
		{"Reversals", prefixReversal, true,
			func() ([]string, error) {
				return takeIDs(c.Reversals.All(ctx(t), &ReversalListParams{ListParams: lp(2), EndDate: end}), 4, func(v *Reversal) string { return v.ID })
			},
			func() ([]string, error) {
				l, err := c.Reversals.List(ctx(t), &ReversalListParams{ListParams: lp(4), EndDate: end})
				if err != nil {
					return nil, err
				}
				var ids []string
				for _, v := range l.Data {
					ids = append(ids, v.ID)
				}
				return ids, nil
			}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			got, err := row.all()
			if row.b2c {
				skipIfB2COff(t, "unknown", err)
			}
			if err != nil {
				t.Fatalf("%s.All: %s", row.name, errSummary(err))
			}
			note(t, "%s.All gave %d items", row.name, len(got))
			for _, id := range got {
				if !strings.HasPrefix(id, row.prefix) {
					t.Errorf("ID %q lacks the prefix %q", id, row.prefix)
				}
			}
			if len(got) <= 2 {
				return
			}
			want, err := row.list()
			if err != nil {
				t.Fatalf("%s.List: %s", row.name, errSummary(err))
			}
			if !slices.Equal(got, want) {
				t.Errorf("All gave %v, List gave %v", got, want)
			}
		})
	}
}
