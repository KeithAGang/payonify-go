package payonify

import (
	"context"
	"net/http"
	"net/url"
)

// RefundService makes the refund calls. Get it from Client.Refunds. It is safe for concurrent use.
type RefundService struct{ c *Client }

// Create refunds a charge in full (POST /v1/refunds). Nothing is sent if params is nil or has a problem.
//
// Money help: retries inside this one call reuse one Idempotency-Key. After an unknown outcome (a
// *TransportError, a 5xx *Error, or a *DecodeError after a 2xx), retry with WithIdempotencyKey and the same
// key, so you get the original answer. A charge can be refunded only once: a repeat with a fresh key has been
// answered both with 422 charge_already_refunded and with a 2xx, but never with a second refund (seen live
// 2026-12-21), so don't treat a 2xx on a repeat as a new refund. To find the refund, read
// Charges.Get(id).RefundReference, since Refunds.List has no charge filter. InnBucks charges can't be
// refunded through the API (refund_not_supported).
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
	var out List[Refund]
	last, err := s.c.request(ctx, op, http.MethodGet, "/refunds", params.values(), nil, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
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
