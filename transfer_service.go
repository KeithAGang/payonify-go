package payonify

import (
	"context"
	"iter"
	"net/http"
	"net/url"
)

// TransferService makes the transfer calls for a Relay (marketplace) project. Get it from Client.Transfers. It is
// safe for concurrent use.
type TransferService struct{ c *Client }

// ValidateRecipient checks the account behind a number before you pay it (POST /v1/transfers/validate). The
// number goes at the top level of the body as mobile_money, with no destination wrapper. A recipient that can't
// receive transfers is an *Error, such as 422 recipient_not_found, not a result with Valid false. A 422
// gateway_error means EcoCash couldn't be reached. Nothing is sent if dest is nil or has a problem.
func (s *TransferService) ValidateRecipient(ctx context.Context, dest *Destination, opts ...RequestOption) (*RecipientCheck, error) {
	const op = "Transfers.ValidateRecipient"
	params := TransferValidateParams{}
	if dest != nil {
		params.MobileMoney = dest.MobileMoney
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	var out RecipientCheck
	last, err := s.c.request(ctx, op, http.MethodPost, "/transfers/validate", url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// Create sends money from your available funds to a recipient (POST /v1/transfers), keeping
// ApplicationFeeAmount as your commission. The transfer is created as pending. Nothing is sent if params is nil
// or has a problem.
//
// Money warning: a second Create with a different Idempotency-Key pays the recipient again. Make the key from
// your own transfer ID with WithIdempotencyKey, and reuse it on every retry of the same transfer. If you didn't
// pass a key, the error's IdempotencyKey holds the one the SDK generated. Retries inside one call reuse one key.
//
// A standard project gets 403 relay_not_enabled: pay out with Payouts instead. insufficient_funds means
// available doesn't cover the amount, the fee and tax, and the application fee: check Balance first.
func (s *TransferService) Create(ctx context.Context, params *TransferCreateParams, opts ...RequestOption) (*Transfer, error) {
	const op = "Transfers.Create"
	if params == nil {
		return nil, refuse(op, []Problem{{Param: "params", Rule: "is required"}})
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	return s.transfer(ctx, op, http.MethodPost, "/transfers", params, opts)
}

// Get fetches one transfer (GET /v1/transfers/{id}).
func (s *TransferService) Get(ctx context.Context, id string, opts ...RequestOption) (*Transfer, error) {
	const op = "Transfers.Get"
	eid, idProblems := pathID("id", prefixTransfer, id)
	if err := refuse(op, idProblems); err != nil {
		return nil, err
	}
	return s.transfer(ctx, op, http.MethodGet, "/transfers/"+eid, nil, opts)
}

// List fetches one page of transfers (GET /v1/transfers). A nil params lists with no filters.
func (s *TransferService) List(ctx context.Context, params *TransferListParams, opts ...RequestOption) (*List[Transfer], error) {
	const op = "Transfers.List"
	if params == nil {
		params = &TransferListParams{}
	}
	if err := refuse(op, params.validate()); err != nil {
		return nil, err
	}
	var out List[Transfer]
	last, err := s.c.request(ctx, op, http.MethodGet, "/transfers", params.values(), nil, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// All walks every transfer forward, newest first, and fetches the next page only when the loop needs it. It
// asks for 100 per page unless params.First is set. The walk stops at the first error, which comes
// through exactly as the request returned it. If Payonify sends a page whose cursor can't be followed,
// the error is a *PagingError that matches ErrBrokenCursor. Cursors last about 24 hours, so a long pause
// in the loop can make the next page fail. Last and Before are refused with a *ValidationError, because
// All only pages forward; use List to page backward. Each range starts again from page 1, with the
// params as they were when All was called. Nothing is sent until the loop starts.
func (s *TransferService) All(ctx context.Context, params *TransferListParams, opts ...RequestOption) iter.Seq2[*Transfer, error] {
	if params == nil {
		params = &TransferListParams{}
	}
	return walkAll[Transfer](s.c, ctx, "Transfers.All", "/transfers", params.ListParams, params.validate(), params.values(), opts)
}

// Balance reads your Relay funds (GET /v1/transfers/balance): what is available to transfer or refund, what is
// pending in the maturation hold, and what is reserved for transfers in flight, for each provider and currency.
// Funds collected on a provider pay out on the same provider.
func (s *TransferService) Balance(ctx context.Context, opts ...RequestOption) (*RelayBalance, error) {
	const op = "Transfers.Balance"
	var out RelayBalance
	last, err := s.c.request(ctx, op, http.MethodGet, "/transfers/balance", url.Values(nil), nil, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// transfer sends one transfer call and decodes the answer. Errors come back as request gave them.
func (s *TransferService) transfer(ctx context.Context, op, method, path string, params any, opts []RequestOption) (*Transfer, error) {
	var out Transfer
	last, err := s.c.request(ctx, op, method, path, url.Values(nil), params, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}
