package payonify

import (
	"context"
	"iter"
	"net/http"
	"net/url"
)

// RefundService makes the refund calls. Get it from Client.Refunds. It is safe for concurrent use.
type RefundService struct{ c *Client }

// Create refunds a charge in full (POST /v1/refunds). Nothing is sent if params is nil or has a problem.
//
// Money help: retries inside this one call reuse one Idempotency-Key. Pass WithIdempotencyKey with a key
// made for this one operation, as WithIdempotencyKey explains. After an unknown outcome (a
// *TransportError, a 5xx *Error, or a *DecodeError after a 2xx), retry with the same key, so you get the
// original answer. A charge can be refunded only once: a repeat with a fresh key has been
// answered both with 422 charge_already_refunded and with a 2xx, but never with a second refund (seen live
// 2026-12-21), so don't treat a 2xx on a repeat as a new refund. To find the refund, read
// Charges.Get(id).RefundReference, since Refunds.List has no charge filter.
//
// Only EcoCash and O'mari payments can be refunded through the API. OneMoney, InnBucks and card payments
// get refund_not_supported.
//
// The refund's Amount is what the customer paid, fee included, so it can be more than the charge's.
func (s *RefundService) Create(ctx context.Context, params *RefundCreateParams, opts ...RequestOption) (*Refund, error) {
	const op = "Refunds.Create"
	if params == nil {
		return nil, refuse(op, []Problem{{Param: "params", Rule: "is required"}})
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return s.refund(ctx, op, http.MethodPost, "/refunds", params, opts)
}

// Get fetches one refund (GET /v1/refunds/{id}).
func (s *RefundService) Get(ctx context.Context, id string, opts ...RequestOption) (*Refund, error) {
	const op = "Refunds.Get"
	eid, idProblems := pathID("id", prefixRefund, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	return s.refund(ctx, op, http.MethodGet, "/refunds/"+eid, nil, opts)
}

// List fetches one page of refunds (GET /v1/refunds). A nil params lists with no filters.
func (s *RefundService) List(ctx context.Context, params *RefundListParams, opts ...RequestOption) (*List[Refund], error) {
	const op = "Refunds.List"
	if params == nil {
		params = &RefundListParams{}
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return listPage[Refund](s.c, ctx, op, "/refunds", params.values(), opts)
}

// All walks every refund forward, newest first, and fetches the next page only when the loop needs it. It
// asks for 100 per page unless params.First is set. The walk stops at the first error, which comes
// through exactly as the request returned it. If Payonify sends a page whose cursor can't be followed,
// the error is a *PagingError that matches ErrBrokenCursor. Cursors last about 24 hours, so a long pause
// in the loop can make the next page fail. Last and Before are refused with a *ValidationError, because
// All only pages forward; use List to page backward. Each range starts again from page 1, with the
// params as they were when All was called. Nothing is sent until the loop starts.
func (s *RefundService) All(ctx context.Context, params *RefundListParams, opts ...RequestOption) iter.Seq2[*Refund, error] {
	if params == nil {
		params = &RefundListParams{}
	}
	return walkAll[Refund](s.c, ctx, "Refunds.All", "/refunds", params.ListParams, params.validate(), params.values(), opts)
}

// refund sends one refund call and decodes the answer. Errors come back as request gave them.
func (s *RefundService) refund(ctx context.Context, op, method, path string, params any, opts []RequestOption) (*Refund, error) {
	var out Refund
	last, err := s.c.request(ctx, op, method, path, url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}
