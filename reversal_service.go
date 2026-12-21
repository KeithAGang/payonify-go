package payonify

import (
	"context"
	"iter"
	"net/http"
	"net/url"
)

// ReversalService reverses payouts and Relay transfers. Get it from Client.Reversals. It is safe for
// concurrent use.
type ReversalService struct{ c *Client }

// Create reverses a succeeded payout or transfer for its full amount (POST /v1/reversals). Set exactly one of
// params.Payout and params.Transfer. The reversal is created as processing, and a webhook reports how it ends.
// Nothing is sent if params is nil or has a problem.
//
// A payout or transfer can be reversed only once, and only after it succeeded, so retrying Create after an
// unknown outcome should be refused by Payonify (code already_reversed, see CodeAlreadyReversed) rather than
// reverse twice; the live suite checks this refusal. Pass WithIdempotencyKey anyway, so a retry returns the
// original answer. If you didn't pass a key, the error's IdempotencyKey holds the one the SDK generated.
//
// A payout or transfer that has not succeeded gets 422 reversal_invalid_state.
func (s *ReversalService) Create(ctx context.Context, params *ReversalCreateParams, opts ...RequestOption) (*Reversal, error) {
	const op = "Reversals.Create"
	if params == nil {
		return nil, refuse(op, []Problem{{Param: "params", Rule: "is required"}})
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return s.reversal(ctx, op, http.MethodPost, "/reversals", params, opts)
}

// Get fetches one reversal (GET /v1/reversals/{id}). Only Get returns FailureCode and FailureMessage.
func (s *ReversalService) Get(ctx context.Context, id string, opts ...RequestOption) (*Reversal, error) {
	const op = "Reversals.Get"
	eid, idProblems := pathID("id", prefixReversal, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	return s.reversal(ctx, op, http.MethodGet, "/reversals/"+eid, nil, opts)
}

// List fetches one page of reversals (GET /v1/reversals). A nil params lists with no filters.
func (s *ReversalService) List(ctx context.Context, params *ReversalListParams, opts ...RequestOption) (*List[Reversal], error) {
	const op = "Reversals.List"
	if params == nil {
		params = &ReversalListParams{}
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	var out List[Reversal]
	last, err := s.c.request(ctx, op, http.MethodGet, "/reversals", params.values(), nil, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// All walks every reversal forward, newest first, and fetches the next page only when the loop needs it. It
// asks for 100 per page unless params.First is set. The walk stops at the first error, which comes
// through exactly as the request returned it. If Payonify sends a page whose cursor can't be followed,
// the error is a *PagingError that matches ErrBrokenCursor. Cursors last about 24 hours, so a long pause
// in the loop can make the next page fail. Last and Before are refused with a *ValidationError, because
// All only pages forward; use List to page backward. Each range starts again from page 1, with the
// params as they were when All was called. Nothing is sent until the loop starts.
func (s *ReversalService) All(ctx context.Context, params *ReversalListParams, opts ...RequestOption) iter.Seq2[*Reversal, error] {
	if params == nil {
		params = &ReversalListParams{}
	}
	return walkAll[Reversal](s.c, ctx, "Reversals.All", "/reversals", params.ListParams, params.validate(), params.values(), opts)
}

// reversal sends one reversal call and decodes the answer. Errors come back as request gave them.
func (s *ReversalService) reversal(ctx context.Context, op, method, path string, params any, opts []RequestOption) (*Reversal, error) {
	var out Reversal
	last, err := s.c.request(ctx, op, method, path, url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}
