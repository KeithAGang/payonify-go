package payonify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func sessStep(id string) step {
	return step{status: 200, body: `{"id":"` + id + `","object":"checkout_session","status":"open"}`}
}

func notFound() step {
	return step{status: 404, body: `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"no such session"}}`}
}

func goodCheckoutParams() *CheckoutSessionCreateParams {
	return &CheckoutSessionCreateParams{
		LineItems:  []LineItemParams{{Name: "Tee", UnitAmount: 1500, Quantity: 2}},
		SuccessURL: "https://shop.example/ok", CancelURL: "https://shop.example/cancel", Currency: CurrencyUSD,
	}
}

func durs(ds ...time.Duration) []time.Duration { return ds }

// gaps returns the arrival times of requests from..end, relative to request from.
func gaps(f *fakeDoer, from int) []time.Duration {
	var out []time.Duration
	for _, tm := range f.times[from:] {
		out = append(out, tm-f.times[from])
	}
	return out
}

func TestCheckoutGetRetriesRecentNotFound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, sessStep("cs_1"), notFound(), notFound(), sessStep("cs_1"))
		c := newTestClient(t, f, &jit{})
		ctx := context.Background()
		if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		got, err := c.Checkout.Sessions.Get(ctx, "cs_1")
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || got.ID != "cs_1" {
			t.Fatalf("got %+v", got)
		}
		if f.attempts() != 4 {
			t.Fatalf("requests = %d, want 4", f.attempts())
		}
		eqDurations(t, "GET arrivals", gaps(f, 1), durs(0, 250*time.Millisecond, 750*time.Millisecond))
		for i := 1; i < 4; i++ {
			if f.reqs[i].Method != http.MethodGet || f.bodies[i] != "" || f.reqs[i].Header.Get("Idempotency-Key") != "" {
				t.Errorf("request %d: %s body=%q key=%q", i, f.reqs[i].Method, f.bodies[i], f.reqs[i].Header.Get("Idempotency-Key"))
			}
		}
		f.assertClosedOnce(t)
	})
}

func TestCheckoutGetEveryTryNotFound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, sessStep("cs_1"), notFound(), notFound(), notFound(), notFound())
		c := newTestClient(t, f, &jit{})
		ctx := context.Background()
		if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		got, err := c.Checkout.Sessions.Get(ctx, "cs_1")
		if got != nil || !IsNotFound(err) {
			t.Fatalf("got %v, err %v", got, err)
		}
		e := asAPI(t, err)
		if e.Op != "Checkout.Sessions.Get" || e.Attempts != 4 {
			t.Errorf("Op=%q Attempts=%d", e.Op, e.Attempts)
		}
		if f.attempts() != 5 {
			t.Fatalf("requests = %d, want 5 (1 create + 4 GETs)", f.attempts())
		}
		eqDurations(t, "GET arrivals", gaps(f, 1),
			durs(0, 250*time.Millisecond, 750*time.Millisecond, 1750*time.Millisecond))
		if total := f.times[4] - f.times[1]; total != 1750*time.Millisecond {
			t.Errorf("total wait = %v, want 1.75s", total)
		}
	})
}

func TestCheckoutGetUnknownIDNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, notFound())
		c := newTestClient(t, f, &jit{})
		_, err := c.Checkout.Sessions.Get(context.Background(), "cs_never")
		if !IsNotFound(err) {
			t.Fatalf("err = %v", err)
		}
		if f.attempts() != 1 || time.Since(f.start) != 0 {
			t.Errorf("requests = %d after %v, want 1 after 0", f.attempts(), time.Since(f.start))
		}
		if e := asAPI(t, err); e.Attempts != 1 {
			t.Errorf("Attempts = %d, want 1", e.Attempts)
		}
	})
}

func TestCheckoutGetAgeLimit(t *testing.T) {
	tests := []struct {
		name  string
		age   time.Duration
		retry bool
	}{
		{"exactly 10s retries", 10 * time.Second, true},
		{"10s and 1ns does not", 10*time.Second + 1, false},
		{"just under retries", 10*time.Second - 1, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				steps := []step{sessStep("cs_1"), notFound()}
				want := 2
				if tc.retry {
					steps = append(steps, sessStep("cs_1"))
					want = 3
				}
				f := newFake(t, steps...)
				c := newTestClient(t, f, &jit{})
				ctx := context.Background()
				if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err != nil {
					t.Fatal(err)
				}
				time.Sleep(tc.age)
				got, err := c.Checkout.Sessions.Get(ctx, "cs_1")
				if tc.retry && (err != nil || got == nil) {
					t.Fatalf("got %v err %v", got, err)
				}
				if !tc.retry && !IsNotFound(err) {
					t.Fatalf("err = %v", err)
				}
				if f.attempts() != want {
					t.Errorf("requests = %d, want %d", f.attempts(), want)
				}
			})
		})
	}
}

func TestCheckoutGetOtherClientNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fa := newFake(t, sessStep("cs_1"))
		a := newTestClient(t, fa, &jit{})
		if _, err := a.Checkout.Sessions.Create(context.Background(), goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		fb := newFake(t, notFound())
		b := newTestClient(t, fb, &jit{})
		if _, err := b.Checkout.Sessions.Get(context.Background(), "cs_1"); !IsNotFound(err) {
			t.Fatalf("err = %v", err)
		}
		if fb.attempts() != 1 {
			t.Errorf("client B requests = %d, want 1", fb.attempts())
		}
	})
}

func TestCheckoutGetCanceledDuringWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, sessStep("cs_1"), notFound())
		c := newTestClient(t, f, &jit{})
		if _, err := c.Checkout.Sessions.Create(context.Background(), goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(100*time.Millisecond, cancel)
		got, err := c.Checkout.Sessions.Get(ctx, "cs_1")
		if got != nil {
			t.Errorf("got %+v", got)
		}
		e := asTransport(t, err)
		if e.Kind != TransportCanceled || e.Attempts != 1 || e.Op != "Checkout.Sessions.Get" || !errors.Is(err, context.Canceled) {
			t.Errorf("Kind=%v Attempts=%d Op=%q err=%v", e.Kind, e.Attempts, e.Op, err)
		}
		if f.attempts() != 2 {
			t.Errorf("requests = %d, want 2", f.attempts())
		}
		if got := f.times[1] + 100*time.Millisecond; time.Since(f.start) != got {
			t.Errorf("returned at %v, want %v", time.Since(f.start), got)
		}
	})
}

func TestCheckoutGetServerErrorUsesNormalRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, sessStep("cs_1"), st(500), st(500), sessStep("cs_1"))
		j := &jit{}
		c := newTestClient(t, f, j)
		ctx := context.Background()
		if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		got, err := c.Checkout.Sessions.Get(ctx, "cs_1")
		if err != nil || got == nil {
			t.Fatalf("got %v err %v", got, err)
		}
		if f.attempts() != 4 {
			t.Errorf("requests = %d, want 4", f.attempts())
		}
		eqDurations(t, "jitter args", j.got, durs(time.Second, 2*time.Second))
		eqDurations(t, "GET arrivals", gaps(f, 1), durs(0, time.Second-1, 3*time.Second-2))
	})
}

func TestCheckoutExpireNotFoundNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, sessStep("cs_1"), notFound())
		c := newTestClient(t, f, &jit{})
		ctx := context.Background()
		if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		got, err := c.Checkout.Sessions.Expire(ctx, "cs_1")
		if got != nil || !IsNotFound(err) {
			t.Fatalf("got %v err %v", got, err)
		}
		if f.attempts() != 2 || time.Since(f.start) != 0 {
			t.Errorf("requests = %d after %v", f.attempts(), time.Since(f.start))
		}
	})
}

func TestCheckoutFailedCreateRemembersNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, step{status: 422, body: `{"error":{"type":"invalid_request_error","code":"parameter_invalid","message":"bad"}}`}, notFound())
		c := newTestClient(t, f, &jit{})
		ctx := context.Background()
		if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err == nil {
			t.Fatal("want an error")
		}
		if _, err := c.Checkout.Sessions.Get(ctx, "cs_1"); !IsNotFound(err) {
			t.Fatalf("err = %v", err)
		}
		if f.attempts() != 2 {
			t.Errorf("requests = %d, want 2", f.attempts())
		}
	})
}

// recentSessions

func TestRecentAddHas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecentSessions()
		r.add("cs_a")
		if !r.has("cs_a") {
			t.Error("has(cs_a) = false")
		}
		if r.has("cs_b") {
			t.Error("has(cs_b) = true")
		}
	})
}

func TestRecentExpiryAndPrune(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecentSessions()
		r.add("cs_a")
		time.Sleep(10 * time.Second)
		if !r.has("cs_a") {
			t.Error("at exactly 10s has = false")
		}
		time.Sleep(time.Nanosecond)
		if r.has("cs_a") {
			t.Error("after 10s+1ns has = true")
		}
		if len(r.m) != 1 {
			t.Errorf("len before prune = %d, want 1 (no pruning on has)", len(r.m))
		}
		r.add("cs_b")
		if len(r.m) != 1 || !r.has("cs_b") {
			t.Errorf("after add: map = %v", r.m)
		}
	})
}

func TestRecentLimitEvictsOldest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecentSessions()
		for i := 0; i < 1001; i++ {
			r.add("cs_" + strconv.Itoa(i))
			time.Sleep(time.Millisecond)
		}
		if len(r.m) != 1000 {
			t.Errorf("len = %d, want 1000", len(r.m))
		}
		if r.has("cs_0") {
			t.Error("the first entry was not evicted")
		}
		if !r.has("cs_1") || !r.has("cs_1000") {
			t.Error("a newer entry is missing")
		}
	})
}

func TestRecentConcurrent(t *testing.T) {
	r := newRecentSessions()
	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				id := fmt.Sprintf("cs_%d_%d", g, i)
				r.add(id)
				_ = r.has(id)
			}
		}()
	}
	wg.Wait()
	if len(r.m) > 1000 {
		t.Errorf("len = %d", len(r.m))
	}
}

// Wire tests

func TestCheckoutWiring(t *testing.T) {
	c := testClient(t)
	if c.Checkout.Sessions == nil || c.Checkout.Sessions.recent == nil || c.Checkout.Sessions.c != c {
		t.Errorf("wiring = %+v", c.Checkout.Sessions)
	}
}

func fixtureSession(t *testing.T, name string) (string, CheckoutSession) {
	t.Helper()
	raw := readCheckoutFixture(t, name)
	var s CheckoutSession
	if err := decodeJSON(raw, &s); err != nil {
		t.Fatal(err)
	}
	return string(raw), s
}

func checkSessionResult(t *testing.T, got *CheckoutSession, want *CheckoutSession) {
	t.Helper()
	if got == nil {
		t.Fatal("result is nil")
	}
	if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" || got.LastResponse.StatusCode != 200 {
		t.Errorf("LastResponse = %+v", got.LastResponse)
	}
	g := *got
	g.LastResponse = nil
	if !reflect.DeepEqual(g, *want) {
		t.Errorf("result = %+v\nwant   %+v", g, *want)
	}
}

func TestCheckoutCreateWire(t *testing.T) {
	raw, want := fixtureSession(t, "open.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Checkout.Sessions.Create(context.Background(), goodCheckoutParams())
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkPost(t, s, "/checkout/sessions")
	jsonEq(t, s.body, `{"line_items":[{"name":"Tee","unit_amount":1500,"quantity":2}],"mode":"payment","success_url":"https://shop.example/ok","cancel_url":"https://shop.example/cancel","currency":"usd"}`)
	checkSessionResult(t, got, &want)
}

func TestCheckoutCreateIdempotencyKey(t *testing.T) {
	raw, _ := fixtureSession(t, "open.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Checkout.Sessions.Create(context.Background(), goodCheckoutParams(), WithIdempotencyKey("order-1042")); err != nil {
		t.Fatal(err)
	}
	if k := f.only(t).key; k != "order-1042" {
		t.Errorf("key = %q", k)
	}
}

func TestCheckoutRefuseBeforeSending(t *testing.T) {
	ctx := context.Background()
	bad := &CheckoutSessionCreateParams{}
	tests := []struct {
		name string
		call func(c *Client) (any, error)
		op   string
		want []Problem
	}{
		{"create nil", func(c *Client) (any, error) { return c.Checkout.Sessions.Create(ctx, nil) }, "Checkout.Sessions.Create",
			[]Problem{{Param: "params", Rule: "is required"}}},
		{"create problems", func(c *Client) (any, error) { return c.Checkout.Sessions.Create(ctx, bad) }, "Checkout.Sessions.Create", bad.validate()},
		{"get ch_", func(c *Client) (any, error) { return c.Checkout.Sessions.Get(ctx, "ch_1") }, "Checkout.Sessions.Get",
			[]Problem{{Param: "id", Rule: "must start with cs_", Got: `"ch_1"`}}},
		{"expire ch_", func(c *Client) (any, error) { return c.Checkout.Sessions.Expire(ctx, "ch_1") }, "Checkout.Sessions.Expire",
			[]Problem{{Param: "id", Rule: "must start with cs_", Got: `"ch_1"`}}},
		{"list bogus", func(c *Client) (any, error) {
			return c.Checkout.Sessions.List(ctx, &CheckoutSessionListParams{Status: "bogus"})
		}, "Checkout.Sessions.List", (&CheckoutSessionListParams{Status: "bogus"}).validate()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, 200, `{}`)
			c := svcClient(t, f)
			_, err := tc.call(c)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %T %v", err, err)
			}
			if ve.Op != tc.op || !reflect.DeepEqual(ve.Problems, tc.want) || len(tc.want) == 0 {
				t.Errorf("Op=%q Problems=%+v, want %q %+v", ve.Op, ve.Problems, tc.op, tc.want)
			}
			if n := f.count(); n != 0 {
				t.Errorf("sent %d requests", n)
			}
		})
	}
}

func TestCheckoutGetWire(t *testing.T) {
	raw, want := fixtureSession(t, "open.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Checkout.Sessions.Get(context.Background(), "cs_1")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	checkGet(t, s, "/checkout/sessions/cs_1", "")
	if s.body != "" {
		t.Errorf("GET body = %q", s.body)
	}
	checkSessionResult(t, got, &want)
}

func TestCheckoutGetEscapesID(t *testing.T) {
	raw, _ := fixtureSession(t, "open.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	if _, err := c.Checkout.Sessions.Get(context.Background(), "cs_a/b"); err != nil {
		t.Fatal(err)
	}
	if s := f.only(t); s.escaped != "/v1/checkout/sessions/cs_a%2Fb" {
		t.Errorf("escaped path = %q", s.escaped)
	}
}

func sessionListBody(t *testing.T) (string, []CheckoutSession) {
	a, sa := fixtureSession(t, "open.json")
	b, sb := fixtureSession(t, "complete.json")
	body := `{"object":"list","data":[` + a + `,` + b + `],"paging":{"has_previous_page":false,"has_next_page":true,` +
		`"start_cursor":"s1","end_cursor":"e1","page_size":2}}`
	return body, []CheckoutSession{sa, sb}
}

func TestCheckoutListWire(t *testing.T) {
	body, want := sessionListBody(t)
	for _, tc := range []struct {
		name  string
		p     *CheckoutSessionListParams
		query string
	}{
		{"nil", nil, ""},
		{"filters", &CheckoutSessionListParams{
			ListParams: ListParams{First: 5, After: "cur"}, Status: CheckoutSessionStatusOpen, Currency: CurrencyUSD,
			StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
		}, "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, 200, body)
			c := svcClient(t, f)
			got, err := c.Checkout.Sessions.List(context.Background(), tc.p)
			if err != nil {
				t.Fatal(err)
			}
			checkGet(t, f.only(t), "/checkout/sessions", tc.query)
			if got.LastResponse == nil || got.LastResponse.RequestID != "req_svc" {
				t.Errorf("LastResponse = %+v", got.LastResponse)
			}
			if got.Paging != (Paging{HasNextPage: true, StartCursor: "s1", EndCursor: "e1", PageSize: 2}) {
				t.Errorf("paging = %+v", got.Paging)
			}
			if len(got.Data) != len(want) {
				t.Fatalf("data len = %d", len(got.Data))
			}
			for i := range want {
				g := got.Data[i]
				if !reflect.DeepEqual(g, want[i]) {
					t.Errorf("data[%d] = %+v\nwant %+v", i, g, want[i])
				}
			}
		})
	}
}

func TestCheckoutExpireWire(t *testing.T) {
	raw, want := fixtureSession(t, "open.json")
	f := serve(t, 200, raw)
	c := svcClient(t, f)
	got, err := c.Checkout.Sessions.Expire(context.Background(), "cs_1")
	if err != nil {
		t.Fatal(err)
	}
	s := f.only(t)
	if s.method != http.MethodPost || s.path != "/v1/checkout/sessions/cs_1/expire" {
		t.Errorf("request = %s %s", s.method, s.path)
	}
	if s.body != "" || s.ctype != "" {
		t.Errorf("body = %q, Content-Type = %q, want both empty", s.body, s.ctype)
	}
	if !uuidV4.MatchString(s.key) {
		t.Errorf("Idempotency-Key = %q, want a UUIDv4", s.key)
	}
	checkSessionResult(t, got, &want)
}

func TestCheckoutExpireAlreadyExpired(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"checkout_session_already_expired","message":"expired"}}`)
	c := svcClient(t, f)
	got, err := c.Checkout.Sessions.Expire(context.Background(), "cs_1")
	if got != nil || !IsCode(err, CodeCheckoutSessionAlreadyExpired) {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestCheckoutErrorsUnwrapped(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"parameter_invalid","message":"bad"}}`)
	c := svcClient(t, f)
	ctx := context.Background()
	calls := map[string]func() error{
		"Checkout.Sessions.Create": func() error { _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); return err },
		"Checkout.Sessions.Get":    func() error { _, err := c.Checkout.Sessions.Get(ctx, "cs_1"); return err },
		"Checkout.Sessions.List":   func() error { _, err := c.Checkout.Sessions.List(ctx, nil); return err },
		"Checkout.Sessions.Expire": func() error { _, err := c.Checkout.Sessions.Expire(ctx, "cs_1"); return err },
	}
	for op, call := range calls {
		err := call()
		e, ok := errors.AsType[*Error](err)
		if !ok || e != err || e.Op != op || e.HTTPStatus != 422 {
			t.Errorf("%s: err = %#v", op, err)
		}
	}
}

// Only a 404 is retried. Any other final error for a remembered session comes back after one request.
func TestCheckoutGetOtherErrorsNotLooped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, sessStep("cs_1"), st(401))
		c := newTestClient(t, f, &jit{})
		ctx := context.Background()
		if _, err := c.Checkout.Sessions.Create(ctx, goodCheckoutParams()); err != nil {
			t.Fatal(err)
		}
		_, err := c.Checkout.Sessions.Get(ctx, "cs_1")
		if e, ok := errors.AsType[*Error](err); !ok || e.HTTPStatus != 401 {
			t.Fatalf("err = %v, want the 401 *Error", err)
		}
		if f.attempts() != 2 {
			t.Errorf("requests = %d, want 2 (create, one GET)", f.attempts())
		}
	})
}

// Attempts counts every GET sent, over all the rounds that a 404 starts.
func TestCheckoutGetCountsEveryGet(t *testing.T) {
	down := errors.New("connection reset")
	tests := []struct {
		name     string
		gets     []step
		cancelAt time.Duration // 0 for never
		attempts int
	}{
		{"404 then 500s", []step{notFound(), st(500), st(500), st(500)}, 0, 4},
		{"404 then no connection", []step{notFound(), fail(down), fail(down), fail(down)}, 0, 4},
		{"canceled in the second wait", []step{notFound(), notFound()}, 400 * time.Millisecond, 2},
		{"500, 404, canceled in the wait", []step{st(500), notFound()}, 100 * time.Millisecond, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, append([]step{sessStep("cs_1")}, tc.gets...)...)
				c := newTestClient(t, f, &jit{zero: true})
				if _, err := c.Checkout.Sessions.Create(context.Background(), goodCheckoutParams()); err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if tc.cancelAt != 0 {
					time.AfterFunc(tc.cancelAt, cancel)
				}
				got, err := c.Checkout.Sessions.Get(ctx, "cs_1")
				if got != nil || err == nil {
					t.Fatalf("got %v err %v", got, err)
				}
				var attempts int
				switch e := err.(type) {
				case *Error:
					attempts = e.Attempts
				case *TransportError:
					attempts = e.Attempts
				}
				if attempts != tc.attempts || f.attempts() != tc.attempts+1 {
					t.Errorf("Attempts = %d, GETs = %d, want %d: %v", attempts, f.attempts()-1, tc.attempts, err)
				}
			})
		})
	}
}
