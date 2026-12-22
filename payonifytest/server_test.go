package payonifytest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/internal/wire"
)

var ctx = context.Background()

func newFake(t *testing.T) (*fakeTB, *Server) {
	t.Helper()
	f := &fakeTB{}
	return f, NewServer(f)
}

func createParams() *payonify.ChargeCreateParams {
	return &payonify.ChargeCreateParams{
		Amount: 100, Currency: payonify.CurrencyUSD, Source: payonify.SourceWeb,
		PaymentMethod: payonify.EcoCash(EcoCashChargeSucceeds), Confirm: true,
	}
}

func TestKeys(t *testing.T) {
	if TestPublishableKey != "pk_test_payonifytest" || TestSecretKey != "sk_test_payonifytest" {
		t.Errorf("keys = %q %q", TestPublishableKey, TestSecretKey)
	}
}

func TestScriptedCreateRoundTrip(t *testing.T) {
	srv := NewServer(t)
	srv.On("POST", "/v1/charges").Reply(201, &payonify.Charge{ID: "ch_1", Status: payonify.ChargeStatusRequiresAuthorization})
	ch, err := srv.Client().Charges.Create(ctx, createParams())
	if err != nil {
		t.Fatal(err)
	}
	if ch.ID != "ch_1" || ch.Status != payonify.ChargeStatusRequiresAuthorization {
		t.Errorf("charge = %+v", ch)
	}
	if !strings.HasPrefix(srv.URL(), "http://127.0.0.1:") {
		t.Errorf("URL = %q", srv.URL())
	}
}

func TestRoundTripAllResponseTypes(t *testing.T) {
	created := time.Unix(1_800_000_000, 0).UTC()
	cancelled := payonify.Timestamp{Time: time.Unix(1_800_000_100, 0).UTC()}
	ts := payonify.Timestamp{Time: created}
	srv := NewServer(t)
	c := srv.Client()

	srv.On("GET", "/v1/charges/ch_1").Reply(200, &payonify.Charge{ID: "ch_1", Created: ts, Livemode: true, CancelledAt: &cancelled})
	ch, err := c.Charges.Get(ctx, "ch_1")
	if err != nil || ch.ID != "ch_1" || !ch.Created.Equal(created) || !bool(ch.Livemode) || ch.CancelledAt == nil || !ch.CancelledAt.Equal(cancelled.Time) {
		t.Errorf("charge = %+v, %v", ch, err)
	}

	srv.On("GET", "/v1/refunds/re_1").Reply(200, &payonify.Refund{ID: "re_1", Created: ts})
	re, err := c.Refunds.Get(ctx, "re_1")
	if err != nil || re.ID != "re_1" || !re.Created.Equal(created) {
		t.Errorf("refund = %+v, %v", re, err)
	}

	srv.On("GET", "/v1/checkout/sessions/cs_1").Reply(200, &payonify.CheckoutSession{ID: "cs_1", Created: ts, Livemode: true})
	cs, err := c.Checkout.Sessions.Get(ctx, "cs_1")
	if err != nil || cs.ID != "cs_1" || !cs.Created.Equal(created) || !bool(cs.Livemode) {
		t.Errorf("session = %+v, %v", cs, err)
	}

	srv.On("GET", "/v1/payouts/po_1").Reply(200, &payonify.Payout{ID: "po_1", Created: ts, Livemode: true})
	po, err := c.Payouts.Get(ctx, "po_1")
	if err != nil || po.ID != "po_1" || !po.Created.Equal(created) || !bool(po.Livemode) {
		t.Errorf("payout = %+v, %v", po, err)
	}

	srv.On("GET", "/v1/transfers/tr_1").Reply(200, &payonify.Transfer{ID: "tr_1", Created: ts, Livemode: true})
	tr, err := c.Transfers.Get(ctx, "tr_1")
	if err != nil || tr.ID != "tr_1" || !tr.Created.Equal(created) || !bool(tr.Livemode) {
		t.Errorf("transfer = %+v, %v", tr, err)
	}

	srv.On("GET", "/v1/reversals/rev_1").Reply(200, &payonify.Reversal{ID: "rev_1", Created: ts, Livemode: true})
	rv, err := c.Reversals.Get(ctx, "rev_1")
	if err != nil || rv.ID != "rev_1" || !rv.Created.Equal(created) || !bool(rv.Livemode) {
		t.Errorf("reversal = %+v, %v", rv, err)
	}
}

func TestRepliesAnswerInOrderThenUnscripted(t *testing.T) {
	f, srv := newFake(t)
	srv.On("GET", "/v1/charges/ch_1").Reply(200, &payonify.Charge{ID: "ch_1", Status: "a"}).Reply(200, &payonify.Charge{ID: "ch_1", Status: "b"})
	c := srv.Client()
	for _, want := range []payonify.ChargeStatus{"a", "b"} {
		ch, err := c.Charges.Get(ctx, "ch_1")
		if err != nil || ch.Status != want {
			t.Fatalf("got %+v, %v; want status %s", ch, err, want)
		}
	}
	_, err := c.Charges.Get(ctx, "ch_1")
	var apiErr *payonify.Error
	if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 501 || apiErr.Code != "payonifytest_unscripted" {
		t.Fatalf("err = %v", err)
	}
	errs := f.errs()
	if len(errs) != 1 || !strings.Contains(errs[0], "no reply scripted for GET /v1/charges/ch_1 (request 3)") {
		t.Errorf("Errorf = %q", errs)
	}
	f.runCleanups()
}

func TestNoRouteIsUnscripted(t *testing.T) {
	f, srv := newFake(t)
	_, err := srv.Client().Charges.Get(ctx, "ch_9")
	var apiErr *payonify.Error
	if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 501 || apiErr.Code != "payonifytest_unscripted" || apiErr.Type != payonify.ErrorTypeInvalidRequest {
		t.Fatalf("err = %v", err)
	}
	if apiErr.Message != "payonifytest: no reply scripted for GET /v1/charges/ch_9 (request 1)" {
		t.Errorf("message = %q", apiErr.Message)
	}
	if got := f.errs(); len(got) != 1 || got[0] != apiErr.Message {
		t.Errorf("Errorf = %q", got)
	}
	if reqs := srv.Requests(); len(reqs) != 1 || reqs[0].Path != "/v1/charges/ch_9" {
		t.Errorf("unscripted request not recorded: %+v", reqs)
	}
}

func TestUnscriptedBodyIsEnvelope(t *testing.T) {
	_, srv := newFake(t)
	resp, err := http.Get(srv.URL() + "/v1/x")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	want := `{"error":{"type":"invalid_request_error","code":"payonifytest_unscripted","message":"payonifytest: no reply scripted for GET /v1/x (request 1)","param":null}}`
	if resp.StatusCode != 501 || string(b) != want {
		t.Errorf("status %d body %s", resp.StatusCode, b)
	}
}

func TestUnusedRepliesReportedAtCleanup(t *testing.T) {
	f, srv := newFake(t)
	srv.On("POST", "/v1/charges").Reply(201, nil).Reply(201, nil)
	srv.On("GET", "/v1/charges/ch_1").Reply(200, nil)
	_, _ = http.Post(srv.URL()+"/v1/charges", "application/json", nil)
	f.runCleanups()
	errs := f.errs()
	if len(errs) != 1 || !strings.Contains(errs[0], "POST /v1/charges ×1") || !strings.Contains(errs[0], "GET /v1/charges/ch_1 ×1") {
		t.Errorf("cleanup Errorf = %q", errs)
	}
}

func TestAllRepliesUsedCleanupIsQuiet(t *testing.T) {
	f, srv := newFake(t)
	srv.On("GET", "/v1/charges/ch_1").Reply(200, &payonify.Charge{ID: "ch_1"})
	if _, err := srv.Client().Charges.Get(ctx, "ch_1"); err != nil {
		t.Fatal(err)
	}
	f.runCleanups()
	if errs := f.errs(); len(errs) != 0 {
		t.Errorf("Errorf = %q", errs)
	}
}

func TestOnSamePathSameRoute(t *testing.T) {
	_, srv := newFake(t)
	a := srv.On("GET", "/v1/a")
	if again := srv.On("GET", "/v1/a"); a != again {
		t.Error("On returned different routes")
	}
	if srv.On("GET", "/v1/a") == srv.On("POST", "/v1/a") {
		t.Error("different methods share a route")
	}
}

func TestReplyError(t *testing.T) {
	srv := NewServer(t)
	srv.On("GET", "/v1/charges/ch_1").
		ReplyError(422, payonify.CodeInvalidParam, "amount", "too small").
		ReplyError(500, payonify.CodeInternalError, "", "boom")
	c := srv.Client()
	_, err := c.Charges.Get(ctx, "ch_1")
	var e *payonify.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v", err)
	}
	if e.Code != payonify.CodeInvalidParam || e.Param != "amount" || e.Message != "too small" || e.Type != payonify.ErrorTypeInvalidRequest || e.HTTPStatus != 422 {
		t.Errorf("error = %+v", e)
	}
	if !payonify.IsInvalidParam(err) {
		t.Error("IsInvalidParam is false")
	}
	_, err = c.Charges.Get(ctx, "ch_1")
	if !errors.As(err, &e) || e.Type != payonify.ErrorTypeAPI || e.Param != "" || e.HTTPStatus != 500 {
		t.Fatalf("500 error = %v (%+v)", err, e)
	}
}

func TestReplyErrorRawJSON(t *testing.T) {
	srv := NewServer(t)
	srv.On("GET", "/x").ReplyError(404, payonify.CodeResourceMissing, "", "gone")
	resp, err := http.Get(srv.URL() + "/x")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	want := `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"gone","param":null}}`
	if string(b) != want {
		t.Errorf("body = %s", b)
	}
	if strings.Contains(string(b), "doc_url") {
		t.Error("doc_url present")
	}
}

func TestReplyBodies(t *testing.T) {
	srv := NewServer(t)
	type thing struct {
		A int    `json:"a"`
		B string `json:"b"`
	}
	srv.On("GET", "/string").Reply(200, "not json at all")
	srv.On("GET", "/bytes").Reply(200, []byte("raw\x00bytes"))
	srv.On("GET", "/empty").Reply(204, nil)
	srv.On("GET", "/struct").Reply(200, thing{A: 1, B: "x"})
	get := func(path string) (int, string, http.Header) {
		resp, err := http.Get(srv.URL() + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header
	}
	if _, b, _ := get("/string"); b != "not json at all" {
		t.Errorf("string body = %q", b)
	}
	if _, b, _ := get("/bytes"); b != "raw\x00bytes" {
		t.Errorf("bytes body = %q", b)
	}
	if s, b, _ := get("/empty"); s != 204 || b != "" {
		t.Errorf("empty = %d %q", s, b)
	}
	want, _ := wire.Encode(thing{A: 1, B: "x"})
	if _, b, h := get("/struct"); b != string(want) || h.Get("Content-Type") != "application/json" {
		t.Errorf("struct body = %q, content type %q", b, h.Get("Content-Type"))
	}
}

func TestReplyUnencodable(t *testing.T) {
	f, srv := newFake(t)
	srv.On("GET", "/x").Reply(200, make(chan int))
	resp, err := http.Get(srv.URL() + "/x")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 500 {
		t.Errorf("status = %d", resp.StatusCode)
	}
	if errs := f.errs(); len(errs) != 1 || !strings.Contains(errs[0], "payonifytest") {
		t.Errorf("Errorf = %q", errs)
	}
}

func TestReplyFuncRetryAfterAndOptionsOverride(t *testing.T) {
	srv := NewServer(t)
	srv.On("GET", "/v1/charges/ch_1").
		ReplyFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(503)
		}).
		Reply(200, &payonify.Charge{ID: "ch_1"})
	ch, err := srv.Client(payonify.WithMaxRetries(1)).Charges.Get(ctx, "ch_1")
	if err != nil || ch.ID != "ch_1" {
		t.Fatalf("got %+v, %v", ch, err)
	}
	if n := len(srv.Requests()); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
}

func TestReplyFuncGetsRequestHeaders(t *testing.T) {
	srv := NewServer(t)
	srv.On("GET", "/x").ReplyFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "hi")
	})
	resp, err := http.Get(srv.URL() + "/x")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain" {
		t.Errorf("content type = %q", ct)
	}
	if id := resp.Header.Get("X-Request-Id"); id != "req_test_1" {
		t.Errorf("request id = %q", id)
	}
}

func TestClientAloneDoesNotRetry(t *testing.T) {
	srv := NewServer(t)
	srv.On("GET", "/v1/charges/ch_1").ReplyError(500, payonify.CodeInternalError, "", "boom").Reply(200, &payonify.Charge{ID: "ch_1"})
	_, err := srv.Client().Charges.Get(ctx, "ch_1")
	if err == nil {
		t.Fatal("want an error")
	}
	if n := len(srv.Requests()); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
	// Drain the unused reply so the cleanup stays quiet.
	if _, err := srv.Client().Charges.Get(ctx, "ch_1"); err != nil {
		t.Fatal(err)
	}
}

func TestClientBadOptionIsFatal(t *testing.T) {
	f, srv := newFake(t)
	var c *payonify.Client
	goexits(func() { c = srv.Client(payonify.WithMaxRetries(-1)) })
	if c != nil || len(f.fatals) != 1 {
		t.Fatalf("client = %v, fatals = %q", c, f.fatals)
	}
}

func TestRequestsRecorded(t *testing.T) {
	srv := NewServer(t)
	srv.On("POST", "/v1/charges").Reply(201, &payonify.Charge{ID: "ch_1"})
	srv.On("GET", "/v1/charges").Reply(200, `{"object":"list","data":[],"has_more":false}`)
	c := srv.Client()
	if _, err := c.Charges.Create(ctx, createParams(), payonify.WithIdempotencyKey("order-1")); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Charges.List(ctx, &payonify.ChargeListParams{Status: payonify.ChargeStatusSucceeded})
	reqs := srv.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	r := reqs[0]
	if r.Method != "POST" || r.Path != "/v1/charges" || r.IdempotencyKey != "order-1" {
		t.Errorf("create request = %+v", r)
	}
	if !bytes.Contains(r.Body, []byte(`"amount":100`)) {
		t.Errorf("body = %s", r.Body)
	}
	if r.Header.Get("Authorization") == "" {
		t.Error("no Authorization header")
	}
	if q := reqs[1].Query.Get("status"); reqs[1].Method != "GET" || q != "succeeded" {
		t.Errorf("list request = %+v", reqs[1])
	}
}

func TestRequestsAreCopies(t *testing.T) {
	srv := NewServer(t)
	srv.On("POST", "/p").Reply(200, nil)
	req, _ := http.NewRequest("POST", srv.URL()+"/p?a=1", strings.NewReader("body"))
	req.Header.Set("X-A", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	first := srv.Requests()
	first[0].Body[0] = 'X'
	first[0].Header.Set("X-A", "changed")
	first[0].Query.Set("a", "changed")
	first[0].Path = "/changed"
	first = append(first, Request{})
	_ = first
	second := srv.Requests()
	if len(second) != 1 || string(second[0].Body) != "body" || second[0].Header.Get("X-A") != "1" || second[0].Query.Get("a") != "1" || second[0].Path != "/p" {
		t.Errorf("second = %+v", second[0])
	}
}

func TestRequestIDs(t *testing.T) {
	srv := NewServer(t)
	srv.On("GET", "/v1/charges/ch_1").Reply(200, &payonify.Charge{ID: "ch_1"}).Reply(200, &payonify.Charge{ID: "ch_1"})
	c := srv.Client()
	for i, want := range []string{"req_test_1", "req_test_2"} {
		ch, err := c.Charges.Get(ctx, "ch_1")
		if err != nil {
			t.Fatal(err)
		}
		if ch.LastResponse == nil || ch.LastResponse.RequestID != want {
			t.Errorf("call %d: LastResponse = %+v, want %s", i, ch.LastResponse, want)
		}
	}
}

func TestConcurrent(t *testing.T) {
	srv := NewServer(t)
	route := srv.On("GET", "/v1/charges/ch_1")
	for range 20 {
		route.Reply(200, &payonify.Charge{ID: "ch_1"})
	}
	c := srv.Client()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := c.Charges.Get(ctx, "ch_1"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	reqs := srv.Requests()
	if len(reqs) != 20 {
		t.Errorf("requests = %d", len(reqs))
	}
	for _, r := range reqs {
		if r.Path != "/v1/charges/ch_1" {
			t.Errorf("path = %s", r.Path)
		}
	}
}

func TestCleanupClosesServer(t *testing.T) {
	f, srv := newFake(t)
	u := srv.URL()
	f.runCleanups()
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(u + "/v1/charges")
	if err == nil {
		resp.Body.Close()
		t.Fatal("request succeeded after cleanup")
	}
}
