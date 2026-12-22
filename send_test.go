package payonify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// step is one scripted answer of the fake Doer.
type step struct {
	status     int
	retryAfter string
	body       string
	err        error
	block      bool // wait for the request context to end, then return its error, or err if it is set
	reqID      string
	readErr    error  // the body returns this after body
	stall      bool   // after body, the body waits for the request context to end
	onEOF      func() // runs as the last bytes of the body are read
}

func ok() step                      { return step{status: 200, body: `{"id":"ch_1","amount":100}`} }
func st(code int) step              { return step{status: code, body: `{}`} }
func stRA(code int, ra string) step { return step{status: code, body: `{}`, retryAfter: ra} }
func fail(err error) step           { return step{err: err} }
func blocked() step                 { return step{block: true} }

type fakeBody struct {
	io.Reader
	closes int
}

func (b *fakeBody) Close() error { b.closes++; return nil }

// fakeDoer replays steps and records every request, its body, and the fake time it arrived.
type fakeDoer struct {
	mu     sync.Mutex
	t      *testing.T
	steps  []step
	start  time.Time
	reqs   []*http.Request
	bodies []string
	times  []time.Duration
	resps  []*fakeBody
}

func newFake(t *testing.T, steps ...step) *fakeDoer {
	return &fakeDoer{t: t, steps: steps, start: time.Now()}
}

func (f *fakeDoer) Do(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	i := len(f.reqs)
	f.reqs = append(f.reqs, req)
	f.times = append(f.times, time.Since(f.start))
	body := ""
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		body = string(b)
	}
	f.bodies = append(f.bodies, body)
	if i >= len(f.steps) {
		f.mu.Unlock()
		f.t.Errorf("unexpected attempt %d (only %d scripted)", i+1, len(f.steps))
		return nil, errors.New("fake doer: out of steps")
	}
	s := f.steps[i]
	f.mu.Unlock()
	switch {
	case s.block:
		<-req.Context().Done()
		if s.err != nil {
			return nil, s.err
		}
		return nil, req.Context().Err()
	case s.err != nil:
		return nil, s.err
	}
	h := http.Header{}
	if s.retryAfter != "" {
		h.Set("Retry-After", s.retryAfter)
	}
	if s.reqID != "" {
		h.Set("X-Request-Id", s.reqID)
	}
	var r io.Reader = strings.NewReader(s.body)
	switch {
	case s.readErr != nil:
		r = &failingReader{data: s.body, err: s.readErr}
	case s.stall:
		ctx := req.Context()
		r = io.MultiReader(r, readerFunc(func([]byte) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		}))
	case s.onEOF != nil:
		r = readerFunc(func(p []byte) (int, error) {
			s.onEOF()
			return copy(p, s.body), io.EOF
		})
	}
	tb := &fakeBody{Reader: r}
	f.mu.Lock()
	f.resps = append(f.resps, tb)
	f.mu.Unlock()
	return &http.Response{StatusCode: s.status, Header: h, Body: tb}, nil
}

func (f *fakeDoer) attempts() int { return len(f.reqs) }

func (f *fakeDoer) assertClosedOnce(t *testing.T) {
	t.Helper()
	for i, r := range f.resps {
		if r.closes != 1 {
			t.Errorf("response %d body closed %d times, want 1", i+1, r.closes)
		}
	}
}

// jit records what the client asks the jitter for and answers with the maximum or zero.
type jit struct {
	got  []time.Duration
	zero bool
}

func (j *jit) fn(d time.Duration) time.Duration {
	j.got = append(j.got, d)
	if j.zero {
		return 0
	}
	return d - 1
}

type chargeOut struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
}

func newTestClient(t *testing.T, f *fakeDoer, j *jit, opts ...Option) *Client {
	t.Helper()
	c := testClient(t, append([]Option{WithHTTPClient(f)}, opts...)...)
	c.cfg.jitter = j.fn
	return c
}

func post(t *testing.T, c *Client, ctx context.Context, out any) (*LastResponse, error) {
	t.Helper()
	k := mustCall(t, c, http.MethodPost, "/charges", nil, chargeParams{Amount: 100, Currency: "USD"})
	return c.do(ctx, k, out)
}

func asAPI(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *Error, got %T: %v", err, err)
	}
	return e
}

func asTransport(t *testing.T, err error) *TransportError {
	t.Helper()
	var e *TransportError
	if !errors.As(err, &e) {
		t.Fatalf("want *TransportError, got %T: %v", err, err)
	}
	return e
}

func eqDurations(t *testing.T, what string, got, want []time.Duration) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestDoSuccessFirstTry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, ok())
		j := &jit{}
		c := newTestClient(t, f, j)
		var out chargeOut
		last, err := post(t, c, context.Background(), &out)
		if err != nil {
			t.Fatal(err)
		}
		if f.attempts() != 1 {
			t.Errorf("attempts = %d, want 1", f.attempts())
		}
		if out != (chargeOut{ID: "ch_1", Amount: 100}) {
			t.Errorf("out = %+v", out)
		}
		if last == nil || last.StatusCode != 200 {
			t.Errorf("last = %+v", last)
		}
		if len(j.got) != 0 {
			t.Errorf("jitter called: %v", j.got)
		}
		f.assertClosedOnce(t)
	})
}

func TestDoRetriesRetryableStatuses(t *testing.T) {
	for _, code := range []int{429, 500, 502, 503, 504} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, st(code), ok())
				c := newTestClient(t, f, &jit{zero: true})
				var out chargeOut
				if _, err := post(t, c, context.Background(), &out); err != nil {
					t.Fatal(err)
				}
				if f.attempts() != 2 {
					t.Fatalf("attempts = %d, want 2", f.attempts())
				}
				k0 := f.reqs[0].Header.Get("Idempotency-Key")
				if k0 == "" || k0 != f.reqs[1].Header.Get("Idempotency-Key") {
					t.Errorf("Idempotency-Key differs or empty: %q vs %q", k0, f.reqs[1].Header.Get("Idempotency-Key"))
				}
				if f.bodies[0] == "" || f.bodies[0] != f.bodies[1] {
					t.Errorf("bodies differ or empty: %q vs %q", f.bodies[0], f.bodies[1])
				}
				if out.ID != "ch_1" {
					t.Errorf("out = %+v", out)
				}
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoNoRetryOnOtherStatuses(t *testing.T) {
	for _, code := range []int{400, 401, 403, 404, 409, 422} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, st(code), ok())
				j := &jit{}
				c := newTestClient(t, f, j)
				_, err := post(t, c, context.Background(), nil)
				e := asAPI(t, err)
				if f.attempts() != 1 || e.Attempts != 1 || e.HTTPStatus != code {
					t.Errorf("attempts=%d Attempts=%d status=%d, want 1,1,%d", f.attempts(), e.Attempts, e.HTTPStatus, code)
				}
				if len(j.got) != 0 {
					t.Errorf("jitter called: %v", j.got)
				}
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoExhaustsRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), st(503), st(503), ok())
		c := newTestClient(t, f, &jit{zero: true}, WithMaxRetries(2))
		_, err := post(t, c, context.Background(), nil)
		e := asAPI(t, err)
		if f.attempts() != 3 || e.Attempts != 3 || e.HTTPStatus != 503 {
			t.Errorf("attempts=%d Attempts=%d status=%d, want 3,3,503", f.attempts(), e.Attempts, e.HTTPStatus)
		}
		f.assertClosedOnce(t)
	})
}

func TestDoFinalErrorAfterRetriesCountsAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), st(409))
		c := newTestClient(t, f, &jit{zero: true})
		_, err := post(t, c, context.Background(), nil)
		e := asAPI(t, err)
		if f.attempts() != 2 || e.Attempts != 2 || e.HTTPStatus != 409 {
			t.Errorf("attempts=%d Attempts=%d status=%d, want 2,2,409", f.attempts(), e.Attempts, e.HTTPStatus)
		}
	})
}

func TestDoMaxRetriesZero(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), ok())
		j := &jit{}
		c := newTestClient(t, f, j, WithMaxRetries(0))
		_, err := post(t, c, context.Background(), nil)
		e := asAPI(t, err)
		if f.attempts() != 1 || e.Attempts != 1 || e.HTTPStatus != 503 {
			t.Errorf("attempts=%d Attempts=%d status=%d, want 1,1,503", f.attempts(), e.Attempts, e.HTTPStatus)
		}
		if len(j.got) != 0 {
			t.Errorf("jitter called: %v", j.got)
		}
	})
}

func TestDoBackoffSchedule(t *testing.T) {
	s := time.Second
	cases := []struct {
		name  string
		zero  bool
		times []time.Duration
	}{
		{"max jitter", false, []time.Duration{0, s - 1, 3*s - 2, 7*s - 3}},
		{"zero jitter", true, []time.Duration{0, 0, 0, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, st(503), st(503), st(503), st(503))
				j := &jit{zero: tc.zero}
				c := newTestClient(t, f, j, WithMaxRetries(3))
				_, err := post(t, c, context.Background(), nil)
				e := asAPI(t, err)
				if e.Attempts != 4 {
					t.Errorf("Attempts = %d, want 4", e.Attempts)
				}
				eqDurations(t, "jitter args", j.got, []time.Duration{s, 2 * s, 4 * s})
				eqDurations(t, "attempt times", f.times, tc.times)
			})
		})
	}
}

func TestDoBackoffCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		steps := make([]step, 11)
		for i := range steps {
			steps[i] = st(503)
		}
		f := newFake(t, steps...)
		j := &jit{zero: true}
		c := newTestClient(t, f, j, WithMaxRetries(10))
		_, err := post(t, c, context.Background(), nil)
		if e := asAPI(t, err); e.Attempts != 11 {
			t.Errorf("Attempts = %d, want 11", e.Attempts)
		}
		s := time.Second
		eqDurations(t, "jitter args", j.got, []time.Duration{s, 2 * s, 4 * s, 8 * s, 16 * s, 30 * s, 30 * s, 30 * s, 30 * s, 30 * s})
	})
}

func TestDoRetryAfter(t *testing.T) {
	s := time.Second
	date := func(d time.Duration) string { return time.Now().Add(d).UTC().Format(http.TimeFormat) }
	cases := []struct {
		name      string
		steps     func() []step
		times     []time.Duration // fake time of every attempt
		jitter    []time.Duration // what the jitter must have been asked
		wantErr   bool            // the call ends in a 503 *Error
		wantFinal int             // Attempts of that error
	}{
		{"seconds", func() []step { return []step{stRA(503, "3"), ok()} }, []time.Duration{0, 3 * s}, nil, false, 0},
		{"seconds on 429", func() []step { return []step{stRA(429, "3"), ok()} }, []time.Duration{0, 3 * s}, nil, false, 0},
		{"zero seconds", func() []step { return []step{stRA(503, "0"), ok()} }, []time.Duration{0, 0}, nil, false, 0},
		{"http date", func() []step { return []step{stRA(503, date(5*s)), ok()} }, []time.Duration{0, 5 * s}, nil, false, 0},
		{"date in the past", func() []step { return []step{stRA(503, date(-10*s)), ok()} }, []time.Duration{0, 0}, nil, false, 0},
		{"exactly 60", func() []step { return []step{stRA(503, "60"), ok()} }, []time.Duration{0, 60 * s}, nil, false, 0},
		{"61 is not retried", func() []step { return []step{stRA(503, "61"), ok()} }, []time.Duration{0}, nil, true, 1},
		{"date over 60 is not retried", func() []step { return []step{stRA(503, date(61*s)), ok()} }, []time.Duration{0}, nil, true, 1},
		{"huge number is not retried", func() []step { return []step{stRA(503, "99999999999999999999"), ok()} }, []time.Duration{0}, nil, true, 1},
		{"unparseable uses jitter", func() []step { return []step{stRA(503, "soon"), ok()} }, []time.Duration{0, s - 1}, []time.Duration{s}, false, 0},
		{"negative uses jitter", func() []step { return []step{stRA(503, "-1"), ok()} }, []time.Duration{0, s - 1}, []time.Duration{s}, false, 0},
		{"retry number counts header waits", func() []step { return []step{stRA(503, "3"), st(503), ok()} },
			[]time.Duration{0, 3 * s, 5*s - 1}, []time.Duration{2 * s}, false, 0},
		{"61 after an earlier retry", func() []step { return []step{st(503), stRA(503, "61"), ok()} },
			[]time.Duration{0, s - 1}, []time.Duration{s}, true, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, tc.steps()...)
				j := &jit{}
				c := newTestClient(t, f, j)
				_, err := post(t, c, context.Background(), nil)
				if tc.wantErr {
					e := asAPI(t, err)
					if e.HTTPStatus != 503 || e.Attempts != tc.wantFinal {
						t.Errorf("status=%d Attempts=%d, want 503,%d", e.HTTPStatus, e.Attempts, tc.wantFinal)
					}
				} else if err != nil {
					t.Fatal(err)
				}
				eqDurations(t, "attempt times", f.times, tc.times)
				eqDurations(t, "jitter args", j.got, tc.jitter)
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoConnectionErrors(t *testing.T) {
	boom := errors.New("connection reset")
	t.Run("recovers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newFake(t, fail(boom), fail(boom), ok())
			c := newTestClient(t, f, &jit{zero: true})
			if _, err := post(t, c, context.Background(), nil); err != nil {
				t.Fatal(err)
			}
			if f.attempts() != 3 {
				t.Errorf("attempts = %d, want 3", f.attempts())
			}
		})
	})
	t.Run("gives up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newFake(t, fail(boom), fail(boom), fail(boom), ok())
			c := newTestClient(t, f, &jit{zero: true})
			_, err := post(t, c, context.Background(), nil)
			e := asTransport(t, err)
			if e.Kind != TransportConnection || e.Attempts != 3 || e.Op != "Charges.Create" {
				t.Errorf("kind=%v Attempts=%d op=%q", e.Kind, e.Attempts, e.Op)
			}
			if !errors.Is(err, boom) {
				t.Errorf("errors.Is does not reach the Doer error: %v", err)
			}
			if f.attempts() != 3 {
				t.Errorf("attempts = %d, want 3", f.attempts())
			}
		})
	})
}

func TestDoAttemptTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, blocked(), blocked(), blocked(), ok())
		c := newTestClient(t, f, &jit{zero: true}, WithAttemptTimeout(time.Second))
		_, err := post(t, c, context.Background(), nil)
		e := asTransport(t, err)
		if e.Kind != TransportAttemptTimeout || e.Attempts != 3 {
			t.Errorf("kind=%v Attempts=%d, want attempt timeout, 3", e.Kind, e.Attempts)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("not DeadlineExceeded: %v", err)
		}
		if got := time.Since(f.start); got != 3*time.Second {
			t.Errorf("total time = %v, want 3s", got)
		}
		eqDurations(t, "attempt times", f.times, []time.Duration{0, time.Second, 2 * time.Second})
	})
}

func TestDoAttemptTimeoutThenSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, blocked(), ok())
		c := newTestClient(t, f, &jit{zero: true}, WithAttemptTimeout(time.Second))
		if _, err := post(t, c, context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if f.attempts() != 2 {
			t.Errorf("attempts = %d, want 2", f.attempts())
		}
	})
}

func TestDoCallerCancelDuringAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, blocked(), ok())
		c := newTestClient(t, f, &jit{zero: true})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(500*time.Millisecond, cancel)
		_, err := post(t, c, ctx, nil)
		e := asTransport(t, err)
		if e.Kind != TransportCanceled || e.Attempts != 1 || !errors.Is(err, context.Canceled) {
			t.Errorf("kind=%v Attempts=%d err=%v", e.Kind, e.Attempts, err)
		}
		if f.attempts() != 1 {
			t.Errorf("attempts = %d, want 1", f.attempts())
		}
		if got := time.Since(f.start); got != 500*time.Millisecond {
			t.Errorf("returned at %v, want 500ms", got)
		}
	})
}

func TestDoCallerCancelDuringWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), ok())
		j := &jit{}
		c := newTestClient(t, f, j)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(500*time.Millisecond, cancel)
		_, err := post(t, c, ctx, nil)
		e := asTransport(t, err)
		if e.Kind != TransportCanceled || e.Attempts != 1 || !errors.Is(err, context.Canceled) {
			t.Errorf("kind=%v Attempts=%d err=%v", e.Kind, e.Attempts, err)
		}
		if f.attempts() != 1 {
			t.Errorf("attempts = %d, want 1", f.attempts())
		}
		if got := time.Since(f.start); got != 500*time.Millisecond {
			t.Errorf("returned at %v, want 500ms", got)
		}
		eqDurations(t, "jitter args", j.got, []time.Duration{time.Second})
		f.assertClosedOnce(t)
	})
}

func TestDoCallerCancelDuringRetryAfterWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, stRA(503, "30"), ok())
		c := newTestClient(t, f, &jit{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(10*time.Second, cancel)
		_, err := post(t, c, ctx, nil)
		e := asTransport(t, err)
		if e.Kind != TransportCanceled || e.Attempts != 1 || f.attempts() != 1 {
			t.Errorf("kind=%v Attempts=%d attempts=%d", e.Kind, e.Attempts, f.attempts())
		}
		if got := time.Since(f.start); got != 10*time.Second {
			t.Errorf("returned at %v, want 10s", got)
		}
	})
}

func TestDoCallerAlreadyCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, fail(errors.New("net down")), ok())
		c := newTestClient(t, f, &jit{zero: true})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := post(t, c, ctx, nil)
		e := asTransport(t, err)
		if e.Kind != TransportCanceled || !errors.Is(err, context.Canceled) || f.attempts() > 1 {
			t.Errorf("kind=%v err=%v attempts=%d", e.Kind, err, f.attempts())
		}
	})
}

func TestDoCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, blocked(), ok())
		c := newTestClient(t, f, &jit{zero: true})
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_, err := post(t, c, ctx, nil)
		e := asTransport(t, err)
		if e.Kind != TransportCanceled {
			t.Errorf("kind = %v, want canceled (not attempt timeout)", e.Kind)
		}
		if e.Attempts != 1 || f.attempts() != 1 {
			t.Errorf("Attempts=%d attempts=%d, want 1,1", e.Attempts, f.attempts())
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("not DeadlineExceeded: %v", err)
		}
		if got := time.Since(f.start); got != 500*time.Millisecond {
			t.Errorf("returned at %v, want 500ms", got)
		}
	})
}

func TestDoClosesEveryBody(t *testing.T) {
	scripts := map[string][]step{
		"success":        {ok()},
		"retry then ok":  {st(500), st(502), ok()},
		"exhausted":      {st(503), st(503), st(503)},
		"retry after":    {stRA(429, "2"), ok()},
		"retry after 61": {stRA(503, "61")},
		"final 4xx":      {st(503), st(422)},
		"decode error":   {{status: 200, body: `{"id": 5}`}},
	}
	for name, steps := range scripts {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, steps...)
				c := newTestClient(t, f, &jit{zero: true})
				var out chargeOut
				_, _ = post(t, c, context.Background(), &out)
				if len(f.resps) != len(steps) {
					t.Errorf("responses = %d, want %d", len(f.resps), len(steps))
				}
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoDecodeErrorNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, step{status: 200, body: `{"id": 5}`}, ok())
		c := newTestClient(t, f, &jit{zero: true})
		var out chargeOut
		_, err := post(t, c, context.Background(), &out)
		var de *DecodeError
		if !errors.As(err, &de) {
			t.Fatalf("want *DecodeError, got %T: %v", err, err)
		}
		if f.attempts() != 1 {
			t.Errorf("attempts = %d, want 1", f.attempts())
		}
	})
}

func TestRequestValidationShortCircuits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, ok())
		c := newTestClient(t, f, &jit{zero: true})
		_, err := c.request(context.Background(), "Charges.Create", http.MethodPost, "/charges", nil,
			chargeParams{Amount: 1, Currency: "USD"}, nil, []RequestOption{WithIdempotencyKey("bad key")})
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("want *ValidationError, got %T: %v", err, err)
		}
		if f.attempts() != 0 {
			t.Errorf("Doer was called %d times", f.attempts())
		}
	})
}

func TestRequestSends(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), ok())
		c := newTestClient(t, f, &jit{zero: true})
		var out chargeOut
		_, err := c.request(context.Background(), "Charges.Create", http.MethodPost, "/charges", nil,
			chargeParams{Amount: 100, Currency: "USD"}, &out, []RequestOption{WithIdempotencyKey("key-1")})
		if err != nil {
			t.Fatal(err)
		}
		if f.attempts() != 2 || f.reqs[1].Header.Get("Idempotency-Key") != "key-1" || out.ID != "ch_1" {
			t.Errorf("attempts=%d key=%q out=%+v", f.attempts(), f.reqs[1].Header.Get("Idempotency-Key"), out)
		}
	})
}

func TestDoOverTheWire(t *testing.T) {
	var mu sync.Mutex
	var keys, bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		bodies = append(bodies, string(b))
		n := len(keys)
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"ch_1","amount":100}`)
	}))
	defer srv.Close()
	c := testClient(t, WithBaseURL(srv.URL), WithMaxRetries(1))
	c.cfg.jitter = func(time.Duration) time.Duration { return 0 }
	var out chargeOut
	if _, err := post(t, c, context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] || bodies[0] == "" || bodies[0] != bodies[1] {
		t.Errorf("keys=%q bodies=%q", keys, bodies)
	}
	if out.ID != "ch_1" || out.Amount != 100 {
		t.Errorf("out = %+v", out)
	}
}

func cutBody(code int) step {
	return step{status: code, body: `{"id":`, reqID: "req_r", readErr: io.ErrUnexpectedEOF}
}

func stalled() step { return step{status: 200, body: `{"id":`, stall: true} }

func TestDoBodyReadFailureIsRetried(t *testing.T) {
	for _, code := range []int{200, 422} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, cutBody(code), ok())
				c := newTestClient(t, f, &jit{zero: true})
				var out chargeOut
				if _, err := post(t, c, context.Background(), &out); err != nil {
					t.Fatal(err)
				}
				if f.attempts() != 2 || out.ID != "ch_1" {
					t.Fatalf("attempts = %d, out = %+v", f.attempts(), out)
				}
				k0 := f.reqs[0].Header.Get("Idempotency-Key")
				if k0 == "" || k0 != f.reqs[1].Header.Get("Idempotency-Key") {
					t.Errorf("Idempotency-Key differs or empty: %q", k0)
				}
				if f.bodies[0] == "" || f.bodies[0] != f.bodies[1] {
					t.Errorf("bodies differ or empty: %q", f.bodies)
				}
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoBodyReadFailureEveryTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, cutBody(200), cutBody(200), cutBody(200))
		c := newTestClient(t, f, &jit{zero: true})
		_, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourcePOS})
		e := asTransport(t, err)
		if e.Kind != TransportConnection || e.Attempts != 3 || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("kind=%v Attempts=%d err=%v", e.Kind, e.Attempts, err)
		}
		want := "payonify: Charges.Create: connection failed after 3 attempts: reading the HTTP 200 response (request id req_r): unexpected EOF"
		if err.Error() != want {
			t.Errorf("got  %s\nwant %s", err, want)
		}
		if e.IdempotencyKey == "" || e.IdempotencyKey != f.reqs[0].Header.Get("Idempotency-Key") {
			t.Errorf("IdempotencyKey = %q, sent %q", e.IdempotencyKey, f.reqs[0].Header.Get("Idempotency-Key"))
		}
		var de *DecodeError
		var ae *Error
		var re *bodyReadError
		if errors.As(err, &de) || errors.As(err, &ae) || errors.As(err, &re) {
			t.Errorf("err chain holds %v %v %v", de, ae, re)
		}
		f.assertClosedOnce(t)
	})
}

func TestDoBodyReadFailureWithoutRequestID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, step{status: 503, readErr: io.ErrUnexpectedEOF})
		c := newTestClient(t, f, &jit{}, WithMaxRetries(0))
		_, err := post(t, c, context.Background(), nil)
		want := "reading the HTTP 503 response: unexpected EOF"
		if got := asTransport(t, err).Err.Error(); got != want {
			t.Errorf("Err = %q, want %q", got, want)
		}
		f.assertClosedOnce(t)
	})
}

func TestDoBodyStall(t *testing.T) {
	cases := []struct {
		name     string
		ctx      func() (context.Context, context.CancelFunc)
		kind     TransportKind
		is       error
		attempts int
		total    time.Duration
	}{
		{"attempt timeout", func() (context.Context, context.CancelFunc) {
			return context.WithCancel(context.Background())
		}, TransportAttemptTimeout, context.DeadlineExceeded, 3, 3 * time.Second},
		{"caller cancels", func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(500*time.Millisecond, cancel)
			return ctx, cancel
		}, TransportCanceled, context.Canceled, 1, 500 * time.Millisecond},
		{"caller deadline", func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 500*time.Millisecond)
		}, TransportCanceled, context.DeadlineExceeded, 1, 500 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, stalled(), stalled(), stalled())
				c := newTestClient(t, f, &jit{zero: true}, WithAttemptTimeout(time.Second))
				ctx, cancel := tc.ctx()
				defer cancel()
				_, err := post(t, c, ctx, nil)
				e := asTransport(t, err)
				if e.Kind != tc.kind || e.Attempts != tc.attempts || f.attempts() != tc.attempts || !errors.Is(err, tc.is) {
					t.Errorf("kind=%v Attempts=%d sent=%d err=%v", e.Kind, e.Attempts, f.attempts(), err)
				}
				if !strings.HasPrefix(e.Err.Error(), "reading the HTTP 200 response: ") {
					t.Errorf("Err = %q", e.Err)
				}
				if got := time.Since(f.start); got != tc.total {
					t.Errorf("total time = %v, want %v", got, tc.total)
				}
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoBodyReadFailureHonoursRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := cutBody(429)
		s.retryAfter = "7"
		f := newFake(t, s, ok())
		c := newTestClient(t, f, &jit{})
		if _, err := post(t, c, context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		eqDurations(t, "attempt times", f.times, []time.Duration{0, 7 * time.Second})
		f.assertClosedOnce(t)
	})
}

func TestDoCompleteBodyThenCancelStaysDecodeError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f := newFake(t, step{status: 200, body: `{"id": 5}`, onEOF: cancel})
		c := newTestClient(t, f, &jit{zero: true})
		var out chargeOut
		_, err := post(t, c, ctx, &out)
		var de *DecodeError
		if !errors.As(err, &de) {
			t.Fatalf("want *DecodeError, got %T: %v", err, err)
		}
		if ctx.Err() == nil || f.attempts() != 1 {
			t.Errorf("ctx.Err = %v, attempts = %d", ctx.Err(), f.attempts())
		}
		f.assertClosedOnce(t)
	})
}

type netErr struct{ timeout bool }

func (e *netErr) Error() string   { return "net broke" }
func (e *netErr) Timeout() bool   { return e.timeout }
func (e *netErr) Temporary() bool { return false }

func TestDoNetErrorKind(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout bool
		kind    TransportKind
	}{{"timeout", true, TransportAttemptTimeout}, {"no timeout", false, TransportConnection}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ne := &netErr{tc.timeout}
				wrapped := fmt.Errorf("Post: %w", ne)
				f := newFake(t, fail(wrapped), fail(wrapped), fail(wrapped))
				c := newTestClient(t, f, &jit{zero: true})
				_, err := post(t, c, context.Background(), nil)
				e := asTransport(t, err)
				var got *netErr
				if e.Kind != tc.kind || e.Attempts != 3 || e.Err != wrapped || !errors.As(err, &got) || got != ne {
					t.Errorf("kind=%v Attempts=%d err=%v", e.Kind, e.Attempts, err)
				}
			})
		})
	}
}

// Some transports hide the deadline behind an error of their own. The attempt's context still says why.
func TestDoAttemptTimeoutHiddenByTransport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, step{block: true, err: errors.New("stream closed")})
		c := newTestClient(t, f, &jit{}, WithAttemptTimeout(time.Second), WithMaxRetries(0))
		_, err := post(t, c, context.Background(), nil)
		if e := asTransport(t, err); e.Kind != TransportAttemptTimeout || e.Err != context.DeadlineExceeded {
			t.Errorf("kind=%v err=%v", e.Kind, err)
		}
	})
}

func TestDoBodyCutOverTheWire(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"id":`)
	}))
	defer srv.Close()
	c := testClient(t, WithBaseURL(srv.URL), WithMaxRetries(0))
	_, err := post(t, c, context.Background(), new(chargeOut))
	e := asTransport(t, err)
	if e.Kind != TransportConnection || e.Attempts != 1 || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("kind=%v Attempts=%d err=%v", e.Kind, e.Attempts, err)
	}
}

func TestDoHTTPClientTimeoutOverTheWire(t *testing.T) {
	for name, headersFirst := range map[string]bool{"before the headers": false, "in the body": true} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if headersFirst {
					_ = http.NewResponseController(w).Flush()
				}
				select {
				case <-r.Context().Done():
				case <-release:
				}
			}))
			defer srv.Close()
			defer close(release)
			c := testClient(t, WithBaseURL(srv.URL), WithMaxRetries(0),
				WithHTTPClient(&http.Client{Timeout: 100 * time.Millisecond}))
			_, err := post(t, c, context.Background(), nil)
			e := asTransport(t, err)
			var ne net.Error
			if e.Kind != TransportAttemptTimeout || e.Attempts != 1 || !errors.As(err, &ne) || !ne.Timeout() {
				t.Errorf("kind=%v Attempts=%d err=%v", e.Kind, e.Attempts, err)
			}
		})
	}
}

func okCharge() step { return step{status: 200, body: `{"id":"ch_1","object":"charge"}`} }

func createCharge(c *Client, ctx context.Context) error {
	_, err := c.Charges.Create(ctx, &ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourcePOS})
	return err
}

// A wait that the caller's deadline would cut short is not started, so the last answer comes back.
func TestDoDeadlineBeforeTheWaitEnds(t *testing.T) {
	boom := errors.New("connection reset")
	cases := []struct {
		name     string
		step     step
		deadline time.Duration
		want     string
		unknown  bool
	}{
		{"429", stRA(429, "30"), 5 * time.Second, "*payonify.Error", false},
		{"503", stRA(503, "30"), 5 * time.Second, "*payonify.Error", true},
		{"connection error", fail(boom), 500 * time.Millisecond, "*payonify.TransportError", true},
		{"deadline exactly at the end of the wait", stRA(429, "3"), 3 * time.Second, "*payonify.Error", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, tc.step, okCharge())
				c := newTestClient(t, f, &jit{})
				ctx, cancel := context.WithTimeout(context.Background(), tc.deadline)
				defer cancel()
				err := createCharge(c, ctx)
				if got := errTypeName(err); got != tc.want {
					t.Fatalf("error type = %s, want %s: %v", got, tc.want, err)
				}
				switch e := err.(type) {
				case *Error:
					if e.Attempts != 1 {
						t.Errorf("Attempts = %d, want 1", e.Attempts)
					}
				case *TransportError:
					if e.Kind != TransportConnection || e.Attempts != 1 || e.Err != boom {
						t.Errorf("kind=%v Attempts=%d Err=%v", e.Kind, e.Attempts, e.Err)
					}
				}
				if got := IsOutcomeUnknown(err); got != tc.unknown {
					t.Errorf("IsOutcomeUnknown = %v, want %v", got, tc.unknown)
				}
				if f.attempts() != 1 {
					t.Fatalf("attempts = %d, want 1", f.attempts())
				}
				if got := errKey(t, err); got == "" || got != f.reqs[0].Header.Get("Idempotency-Key") {
					t.Errorf("IdempotencyKey = %q", got)
				}
				if got := time.Since(f.start); got != 0 {
					t.Errorf("returned at %v, want 0s", got)
				}
				f.assertClosedOnce(t)
			})
		})
	}
}

func TestDoDeadlineJustAfterTheWaitEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, stRA(429, "3"), okCharge())
		c := newTestClient(t, f, &jit{})
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second+time.Nanosecond)
		defer cancel()
		if err := createCharge(c, ctx); err != nil {
			t.Fatal(err)
		}
		eqDurations(t, "attempt times", f.times, []time.Duration{0, 3 * time.Second})
	})
}

func TestDoCancelDuringWaitKeepsTheLastAnswer(t *testing.T) {
	const canary = "CANARY-0772111111"
	boom := errors.New("connection reset")
	jsonBody := `{"error":{"code":"rate_limited","message":"` + canary + `"}}`
	answered := func(code int, body string) step {
		return step{status: code, body: body, retryAfter: "30", reqID: "req_1"}
	}
	dropped := step{err: boom}
	const prefix = "payonify: Charges.Create: canceled after "
	const waiting = "context canceled while waiting to retry (last attempt: "
	cases := []struct {
		name    string
		steps   []step
		status  int // of the inner *Error, 0 when the last attempt got no answer
		unknown bool
		want    string
	}{
		{"429", []step{answered(429, jsonBody)}, 429, false,
			prefix + "1 attempt: " + waiting + "HTTP 429 rate_limited, request id req_1)"},
		{"429 with a non-JSON body", []step{answered(429, canary)}, 429, false,
			prefix + "1 attempt: " + waiting + "HTTP 429, request id req_1)"},
		{"503", []step{answered(503, jsonBody)}, 503, true,
			prefix + "1 attempt: " + waiting + "HTTP 503 rate_limited, request id req_1)"},
		{"503 with no code and no request id", []step{{status: 503, body: canary, retryAfter: "30"}}, 503, true,
			prefix + "1 attempt: " + waiting + "HTTP 503)"},
		{"connection error", []step{dropped}, 0, true,
			prefix + "1 attempt: " + waiting + "connection failed)"},
		{"connection error then 429", []step{dropped, answered(429, jsonBody)}, 429, true,
			prefix + "2 attempts: " + waiting + "HTTP 429 rate_limited, request id req_1)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, tc.steps...)
				c := newTestClient(t, f, &jit{})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				// Inside the last wait: a connection error backs off for under 1 s, the others 30 s.
				cancelAt := 10 * time.Second
				if tc.status == 0 {
					cancelAt = 500 * time.Millisecond
				}
				time.AfterFunc(cancelAt, cancel)
				err := createCharge(c, ctx)
				n := len(tc.steps)
				te, isTransport := err.(*TransportError)
				if !isTransport {
					t.Fatalf("want *TransportError, got %T: %v", err, err)
				}
				if te.Kind != TransportCanceled || te.Attempts != n || f.attempts() != n {
					t.Errorf("kind=%v Attempts=%d sent=%d, want canceled, %d, %d", te.Kind, te.Attempts, f.attempts(), n, n)
				}
				if !errors.Is(err, context.Canceled) {
					t.Errorf("errors.Is does not reach context.Canceled: %v", err)
				}
				sent := f.reqs[0].Header.Get("Idempotency-Key")
				if sent == "" || te.IdempotencyKey != sent {
					t.Errorf("IdempotencyKey = %q, sent %q", te.IdempotencyKey, sent)
				}
				var ae *Error
				switch {
				case tc.status == 0:
					if errors.As(err, &ae) {
						t.Errorf("unexpected inner *Error: %v", ae)
					}
					if !errors.Is(err, boom) {
						t.Errorf("errors.Is does not reach the Doer error: %v", err)
					}
				case !errors.As(err, &ae):
					t.Errorf("errors.As does not reach the *Error: %v", err)
				case ae.HTTPStatus != tc.status || ae.Attempts != n || ae.IdempotencyKey != sent:
					t.Errorf("inner status=%d Attempts=%d key=%q", ae.HTTPStatus, ae.Attempts, ae.IdempotencyKey)
				}
				if got := IsOutcomeUnknown(err); got != tc.unknown {
					t.Errorf("IsOutcomeUnknown = %v, want %v", got, tc.unknown)
				}
				if err.Error() != tc.want {
					t.Errorf("got  %s\nwant %s", err, tc.want)
				}
				var text, js bytes.Buffer
				slog.New(slog.NewTextHandler(&text, nil)).Info("m", "err", err, "cause", te.Err)
				slog.New(slog.NewJSONHandler(&js, nil)).Info("m", "err", err, "cause", te.Err)
				for _, out := range []string{fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err),
					fmt.Sprintf("%+v", te.Err), text.String(), js.String()} {
					if strings.Contains(out, canary) {
						t.Errorf("the body leaked: %s", out)
					}
				}
			})
		})
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// A custom Doer may leave Body nil, which http.Client never does.
func TestDoNilBody(t *testing.T) {
	for _, tc := range []struct {
		status, sent int
		want         string
	}{
		{200, 1, "payonify: Charges.Create: decode response: empty response body"},
		{422, 1, "payonify: Charges.Create: 422 with an empty body"},
		{503, 3, "payonify: Charges.Create: 503 with an empty body"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				sent := 0
				c := testClient(t, WithHTTPClient(doerFunc(func(*http.Request) (*http.Response, error) {
					sent++
					return &http.Response{StatusCode: tc.status}, nil
				})))
				err := createCharge(c, context.Background())
				if err == nil || err.Error() != tc.want || sent != tc.sent {
					t.Errorf("sent=%d err=%v, want %d, %s", sent, err, tc.sent, tc.want)
				}
			})
		})
	}
}

// With no time to wait, the timer and the canceled context are ready together and select picks either one,
// so this runs many times.
func TestDoCancelBeforeAZeroWait(t *testing.T) {
	for range 64 {
		ctx, cancel := context.WithCancel(context.Background())
		sent := 0
		c := testClient(t, WithHTTPClient(doerFunc(func(*http.Request) (*http.Response, error) {
			sent++
			cancel()
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"0"}}}, nil
		})))
		err := createCharge(c, ctx)
		var ae *Error
		if sent != 1 || !errors.Is(err, context.Canceled) || !errors.As(err, &ae) || IsOutcomeUnknown(err) {
			t.Fatalf("sent=%d unknown=%v err=%v, want one request and the 429 kept", sent, IsOutcomeUnknown(err), err)
		}
	}
}

// A context that was already canceled is reported as canceled, even if its deadline would also end the wait.
func TestDoCanceledContextWithADeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := testClient(t, WithHTTPClient(doerFunc(func(*http.Request) (*http.Response, error) {
			cancel()
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"30"}}}, nil
		})))
		err := createCharge(c, ctx)
		te, isTransport := err.(*TransportError)
		if !isTransport || te.Kind != TransportCanceled || !errors.Is(err, context.Canceled) {
			t.Fatalf("got %T: %v, want a canceled *TransportError", err, err)
		}
	})
}
