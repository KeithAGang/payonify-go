package payonify

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// CheckoutService groups the checkout calls. Get it from Client.Checkout.
type CheckoutService struct {
	Sessions *CheckoutSessionService
}

// CheckoutSessionService makes the checkout session calls. It is safe for concurrent use.
type CheckoutSessionService struct {
	c      *Client
	recent *recentSessions
}

// getRetryWaits are the waits before the 3 extra GETs after a 404 on a session this Client just created.
var getRetryWaits = [...]time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second}

// Create makes a hosted checkout session (POST /v1/checkout/sessions). Nothing is sent if params is nil or
// has a problem.
//
// Each session creates a charge (ChargeReference). A second Create for the same order makes a second page
// the customer could also pay, so pass WithIdempotencyKey made for this one operation, as
// WithIdempotencyKey explains, and reuse it on every retry. If you didn't pass a key, the error's
// IdempotencyKey field holds the one the SDK generated.
func (s *CheckoutSessionService) Create(ctx context.Context, params *CheckoutSessionCreateParams, opts ...RequestOption) (*CheckoutSession, error) {
	const op = "Checkout.Sessions.Create"
	if params == nil {
		return nil, refuse(op, []Problem{{Param: "params", Rule: "is required"}})
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	out, err := s.send(ctx, op, http.MethodPost, "/checkout/sessions", nil, params, opts)
	if err != nil {
		return nil, err
	}
	s.recent.add(out.ID)
	return out, nil
}

// Get fetches one session (GET /v1/checkout/sessions/{id}). Payonify saves a new session in the background,
// so a 404 for a session this Client created in the last 10 seconds is retried after 250 ms, 500 ms and 1 s;
// every other 404 comes back at once. Only the *Client that created the session does this. When one server
// creates the session and another serves the success page, the second gets the 404 at once and should
// retry it itself.
func (s *CheckoutSessionService) Get(ctx context.Context, id string, opts ...RequestOption) (*CheckoutSession, error) {
	const op = "Checkout.Sessions.Get"
	eid, idProblems := pathID("id", prefixCheckoutSession, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	path := "/checkout/sessions/" + eid
	sent := 0 // GET requests sent, over all rounds
	for round := 0; ; round++ {
		out, err := s.send(ctx, op, http.MethodGet, path, nil, nil, opts)
		switch e := err.(type) {
		case *Error:
			sent += e.Attempts
			e.Attempts = sent
		case *TransportError:
			sent += e.Attempts
			e.Attempts = sent
		}
		if err == nil || !IsNotFound(err) || round >= len(getRetryWaits) || !s.recent.has(id) {
			return out, err
		}
		if serr := sleep(ctx, getRetryWaits[round]); serr != nil {
			return nil, &TransportError{Op: op, Kind: TransportCanceled, Attempts: sent, Err: serr}
		}
	}
}

// List fetches one page of sessions (GET /v1/checkout/sessions). A nil params lists with no filters.
func (s *CheckoutSessionService) List(ctx context.Context, params *CheckoutSessionListParams, opts ...RequestOption) (*List[CheckoutSession], error) {
	const op = "Checkout.Sessions.List"
	if params == nil {
		params = &CheckoutSessionListParams{}
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return listPage[CheckoutSession](s.c, ctx, op, "/checkout/sessions", params.values(), opts)
}

// All walks every checkout session forward, newest first, and fetches the next page only when the loop needs it. It
// asks for 100 per page unless params.First is set. The walk stops at the first error, which comes
// through exactly as the request returned it. If Payonify sends a page whose cursor can't be followed,
// the error is a *PagingError that matches ErrBrokenCursor. Cursors last about 24 hours, so a long pause
// in the loop can make the next page fail. Last and Before are refused with a *ValidationError, because
// All only pages forward; use List to page backward. Each range starts again from page 1, with the
// params as they were when All was called. Nothing is sent until the loop starts.
func (s *CheckoutSessionService) All(ctx context.Context, params *CheckoutSessionListParams, opts ...RequestOption) iter.Seq2[*CheckoutSession, error] {
	if params == nil {
		params = &CheckoutSessionListParams{}
	}
	return walkAll[CheckoutSession](s.c, ctx, "Checkout.Sessions.All", "/checkout/sessions", params.ListParams, params.validate(), params.values(), opts)
}

// Expire ends an open session (POST /v1/checkout/sessions/{id}/expire). It sends no body. Expiring an
// expired session is a 422 checkout_session_already_expired. A 404 is not retried: a replay with the same
// Idempotency-Key would return the saved 404 anyway.
func (s *CheckoutSessionService) Expire(ctx context.Context, id string, opts ...RequestOption) (*CheckoutSession, error) {
	const op = "Checkout.Sessions.Expire"
	eid, idProblems := pathID("id", prefixCheckoutSession, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	return s.send(ctx, op, http.MethodPost, "/checkout/sessions/"+eid+"/expire", nil, nil, opts)
}

// send makes one session call and decodes the answer. Errors come back as request gave them.
func (s *CheckoutSessionService) send(ctx context.Context, op, method, path string, query url.Values, params any, opts []RequestOption) (*CheckoutSession, error) {
	var out CheckoutSession
	last, err := s.c.request(ctx, op, method, path, query, params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// recentSessions remembers the IDs of sessions this Client created lately. Pruning happens on add only, so
// there is no goroutine and no timer, and it never holds more than limit entries.
type recentSessions struct {
	mu    sync.Mutex
	m     map[string]time.Time
	ttl   time.Duration
	limit int
}

func newRecentSessions() *recentSessions {
	return &recentSessions{m: map[string]time.Time{}, ttl: 10 * time.Second, limit: 1000}
}

func (r *recentSessions) add(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for k, t := range r.m {
		if now.Sub(t) > r.ttl {
			delete(r.m, k)
		}
	}
	if len(r.m) >= r.limit {
		var oldest string
		var oldestAt time.Time
		for k, t := range r.m {
			if oldest == "" || t.Before(oldestAt) {
				oldest, oldestAt = k, t
			}
		}
		delete(r.m, oldest)
	}
	r.m[id] = now
}

// has reports whether id was added at most ttl ago.
func (r *recentSessions) has(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.m[id]
	return ok && time.Since(t) <= r.ttl
}
