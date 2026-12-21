package payonify

import (
	"context"
	"net/http"
	"net/url"
)

// PayoutService makes the payout calls for a standard (non-Relay) project. Get it from Client.Payouts. It is
// safe for concurrent use.
type PayoutService struct{ c *Client }

// ValidateRecipient checks the account behind a number before you pay it (POST /v1/payouts/validate). A
// recipient that can't receive payouts is an *Error, such as 422 recipient_not_found, not a result with Valid
// false. A 502 gateway_error means EcoCash couldn't be reached. Nothing is sent if dest is nil or has a problem.
func (s *PayoutService) ValidateRecipient(ctx context.Context, dest *Destination, opts ...RequestOption) (*RecipientCheck, error) {
	const op = "Payouts.ValidateRecipient"
	params := PayoutValidateParams{Destination: dest}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	var out RecipientCheck
	last, err := s.c.request(ctx, op, http.MethodPost, "/payouts/validate", url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// Create pays money out of your B2C wallet (POST /v1/payouts). The payout is created as pending. Nothing is
// sent if params is nil or has a problem.
//
// Money warning: a second Create with a different Idempotency-Key pays the recipient again. Make the key from
// your own payout ID with WithIdempotencyKey, and reuse it on every retry of the same payout. If you didn't
// pass a key, the error's IdempotencyKey holds the one the SDK generated. Retries inside one call reuse one key.
//
// A Relay project gets 403 relay_payout_not_allowed: pay out with Transfers instead.
func (s *PayoutService) Create(ctx context.Context, params *PayoutCreateParams, opts ...RequestOption) (*Payout, error) {
	const op = "Payouts.Create"
	if params == nil {
		return nil, refuse(op, []Problem{{Param: "params", Rule: "is required"}})
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return s.payout(ctx, op, http.MethodPost, "/payouts", params, opts)
}

// Get fetches one payout (GET /v1/payouts/{id}).
func (s *PayoutService) Get(ctx context.Context, id string, opts ...RequestOption) (*Payout, error) {
	const op = "Payouts.Get"
	eid, idProblems := pathID("id", prefixPayout, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	return s.payout(ctx, op, http.MethodGet, "/payouts/"+eid, nil, opts)
}

// List fetches one page of payouts (GET /v1/payouts). A nil params lists with no filters.
func (s *PayoutService) List(ctx context.Context, params *PayoutListParams, opts ...RequestOption) (*List[Payout], error) {
	const op = "Payouts.List"
	if params == nil {
		params = &PayoutListParams{}
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	var out List[Payout]
	last, err := s.c.request(ctx, op, http.MethodGet, "/payouts", params.values(), nil, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// payout sends one payout call and decodes the answer. Errors come back as request gave them.
func (s *PayoutService) payout(ctx context.Context, op, method, path string, params any, opts []RequestOption) (*Payout, error) {
	var out Payout
	last, err := s.c.request(ctx, op, method, path, url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}
