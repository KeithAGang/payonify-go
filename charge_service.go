package payonify

import (
	"context"
	"iter"
	"net/http"
	"net/url"
)

// ChargeService makes the charge calls. Get it from Client.Charges. It is safe for concurrent use.
type ChargeService struct{ c *Client }

// refuse returns a *ValidationError for op when there are problems, and nil otherwise.
func refuse(op string, problems ...[]Problem) error {
	var all []Problem
	for _, p := range problems {
		all = append(all, p...)
	}
	if len(all) == 0 {
		return nil
	}
	return &ValidationError{Op: op, Problems: all}
}

// Create makes a charge (POST /v1/charges). Nothing is sent if params is nil or has a problem.
//
// Money warning: retries inside this one call reuse one Idempotency-Key, so they are safe. Separate calls
// are not. If Create returns a *TransportError, a 5xx *Error or a *DecodeError after a 2xx, the charge may
// already exist, and calling Create again without a key gets a fresh key and can charge twice. Pass your
// own WithIdempotencyKey, made for this one operation, as WithIdempotencyKey explains, and reuse it on
// every retry of the same payment. If you didn't pass a key, the error's IdempotencyKey field holds the one
// the SDK generated.
func (s *ChargeService) Create(ctx context.Context, params *ChargeCreateParams, opts ...RequestOption) (*Charge, error) {
	const op = "Charges.Create"
	if params == nil {
		return nil, refuse(op, []Problem{{Param: "params", Rule: "is required"}})
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return s.charge(ctx, op, http.MethodPost, "/charges", params, opts)
}

// Confirm adds a payment method to a charge and confirms it (POST /v1/charges/{id}/confirm). A nil params
// counts as empty, so it fails because the payment method is required.
//
// Money warning: retries inside this one call reuse one Idempotency-Key, so they are safe. Separate calls
// are not. If Confirm returns a *TransportError, a 5xx *Error or a *DecodeError after a 2xx, the payment
// may already have started, and calling Confirm again without a key gets a fresh key. Pass your own
// WithIdempotencyKey, made for this one operation, as WithIdempotencyKey explains, and reuse it on every
// retry of the same payment. If you didn't pass a key, the error's IdempotencyKey field holds the one the
// SDK generated.
//
// Never reuse the key that created the charge: Payonify would send back Create's answer, and the customer
// would never be asked to pay. A new O'mari OTP needs a new key too.
func (s *ChargeService) Confirm(ctx context.Context, id string, params *ChargeConfirmParams, opts ...RequestOption) (*Charge, error) {
	const op = "Charges.Confirm"
	if params == nil {
		params = &ChargeConfirmParams{}
	}
	eid, idProblems := pathID("id", prefixCharge, id)
	if err := refuse(op, idProblems, params.validate()); err != nil {
		return nil, err
	}
	return s.charge(ctx, op, http.MethodPost, "/charges/"+eid+"/confirm", params, opts)
}

// Cancel cancels a charge (POST /v1/charges/{id}/cancel). A nil params sends an empty object.
func (s *ChargeService) Cancel(ctx context.Context, id string, params *ChargeCancelParams, opts ...RequestOption) (*Charge, error) {
	const op = "Charges.Cancel"
	if params == nil {
		params = &ChargeCancelParams{}
	}
	eid, idProblems := pathID("id", prefixCharge, id)
	if err := refuse(op, idProblems, params.validate()); err != nil {
		return nil, err
	}
	return s.charge(ctx, op, http.MethodPost, "/charges/"+eid+"/cancel", params, opts)
}

// Get fetches one charge (GET /v1/charges/{id}).
func (s *ChargeService) Get(ctx context.Context, id string, opts ...RequestOption) (*Charge, error) {
	const op = "Charges.Get"
	eid, idProblems := pathID("id", prefixCharge, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	return s.charge(ctx, op, http.MethodGet, "/charges/"+eid, nil, opts)
}

// List fetches one page of charges (GET /v1/charges). A nil params lists with no filters.
func (s *ChargeService) List(ctx context.Context, params *ChargeListParams, opts ...RequestOption) (*List[Charge], error) {
	const op = "Charges.List"
	if params == nil {
		params = &ChargeListParams{}
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return listPage[Charge](s.c, ctx, op, "/charges", params.values(), opts)
}

// All walks every charge forward, newest first, and fetches the next page only when the loop needs it. It
// asks for 100 per page unless params.First is set. The walk stops at the first error, which comes
// through exactly as the request returned it. If Payonify sends a page whose cursor can't be followed,
// the error is a *PagingError that matches ErrBrokenCursor. Cursors last about 24 hours, so a long pause
// in the loop can make the next page fail. Last and Before are refused with a *ValidationError, because
// All only pages forward; use List to page backward. Each range starts again from page 1, with the
// params as they were when All was called. Nothing is sent until the loop starts.
func (s *ChargeService) All(ctx context.Context, params *ChargeListParams, opts ...RequestOption) iter.Seq2[*Charge, error] {
	if params == nil {
		params = &ChargeListParams{}
	}
	return walkAll[Charge](s.c, ctx, "Charges.All", "/charges", params.ListParams, params.validate(), params.values(), opts)
}

// charge sends one charge call and decodes the answer. Errors come back as request gave them.
func (s *ChargeService) charge(ctx context.Context, op, method, path string, params any, opts []RequestOption) (*Charge, error) {
	var out Charge
	last, err := s.c.request(ctx, op, method, path, url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}
