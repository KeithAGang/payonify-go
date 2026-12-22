package payonify

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// wrongShapes are 2xx bodies that are not the object asked for.
var wrongShapes = []string{`{}`, `null`, `{"error":{"code":"x"}}`, `{"id":""}`}

func TestAnswerWithoutIDIsADecodeError(t *testing.T) {
	ctx := context.Background()
	calls := map[string]struct {
		post bool
		call func(*Client) error
	}{
		"Charges.Create": {true, func(c *Client) error {
			_, err := c.Charges.Create(ctx, &ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourcePOS})
			return err
		}},
		"Charges.Get":           {false, func(c *Client) error { _, err := c.Charges.Get(ctx, "ch_1"); return err }},
		"Refunds.Get":           {false, func(c *Client) error { _, err := c.Refunds.Get(ctx, "re_1"); return err }},
		"Checkout.Sessions.Get": {false, func(c *Client) error { _, err := c.Checkout.Sessions.Get(ctx, "cs_test_1"); return err }},
		"Payouts.Create":        {true, func(c *Client) error { _, err := c.Payouts.Create(ctx, payoutParams()); return err }},
		"Transfers.Create":      {true, func(c *Client) error { _, err := c.Transfers.Create(ctx, transferParams()); return err }},
		"Reversals.Create": {true, func(c *Client) error {
			_, err := c.Reversals.Create(ctx, &ReversalCreateParams{Transfer: "tr_1"})
			return err
		}},
	}
	for op, tc := range calls {
		for _, body := range wrongShapes {
			t.Run(op+" "+body, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f := newFake(t, step{status: 200, body: body, reqID: "req_s"})
					err := tc.call(newTestClient(t, f, &jit{}))
					e, ok := errors.AsType[*DecodeError](err)
					if !ok {
						t.Fatalf("err = %T %v, want *DecodeError", err, err)
					}
					if e.Op != op || e.Field != "id" || e.Want != "a non-empty string" || e.Got != "nothing" ||
						e.Snippet != body || e.RequestID != "req_s" || e.Err == nil || e.Err.Error() != "id is missing or empty" {
						t.Errorf("got %#v", e)
					}
					if (e.IdempotencyKey != "") != tc.post {
						t.Errorf("IdempotencyKey = %q", e.IdempotencyKey)
					}
					if f.attempts() != 1 {
						t.Errorf("attempts = %d, want 1", f.attempts())
					}
				})
			})
		}
	}
}

func TestListShape(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{}`, false},
		{`null`, false},
		{`{"error":{"code":"x"}}`, false},
		{`{"paging":{"has_next_page":false}}`, false},
		{`{"object":"list","data":[]}`, true},
		{`{"data":[]}`, true},
		{`{"object":"list","data":null}`, true},
		{`{"object":"list"}`, true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, step{status: 200, body: tc.body}, step{status: 200, body: tc.body})
				c := newTestClient(t, f, &jit{})
				_, listErr := c.Charges.List(context.Background(), nil)
				var allErr error
				for _, err := range c.Refunds.All(context.Background(), nil) {
					allErr = err
				}
				for _, err := range []error{listErr, allErr} {
					if tc.ok {
						if err != nil {
							t.Errorf("err = %v", err)
						}
						continue
					}
					e, ok := errors.AsType[*DecodeError](err)
					if !ok || e.Field != "data" || e.Want != "a list" || e.Got != "nothing" || e.Err.Error() != "data is missing" || e.IdempotencyKey != "" {
						t.Errorf("err = %#v", err)
					}
				}
				if f.attempts() != 2 {
					t.Errorf("attempts = %d, want 2", f.attempts())
				}
			})
		})
	}
}

func TestValidateRecipientRefusesAnythingButValid(t *testing.T) {
	ctx := context.Background()
	dest := EcoCashDestination("0772 111 111")
	calls := map[string]func(*Client) (*RecipientCheck, error){
		"Payouts.ValidateRecipient":   func(c *Client) (*RecipientCheck, error) { return c.Payouts.ValidateRecipient(ctx, dest) },
		"Transfers.ValidateRecipient": func(c *Client) (*RecipientCheck, error) { return c.Transfers.ValidateRecipient(ctx, dest) },
	}
	for op, call := range calls {
		for _, body := range []string{`{}`, `null`, `{"error":{"code":"x"}}`, `{"valid":false}`, `{"valid":null}`} {
			t.Run(op+" "+body, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f := newFake(t, step{status: 200, body: body, reqID: "req_s"})
					got, err := call(newTestClient(t, f, &jit{}))
					e, ok := errors.AsType[*DecodeError](err)
					if !ok || got != nil {
						t.Fatalf("got %v, %T %v, want nil and a *DecodeError", got, err, err)
					}
					if e.Op != op || e.Field != "valid" || e.Want != "true" || e.Got != "false or nothing" ||
						e.RequestID != "req_s" || e.Err == nil || e.Err.Error() != "valid is missing or false" {
						t.Errorf("got %#v", e)
					}
					if f.attempts() != 1 {
						t.Errorf("attempts = %d, want 1", f.attempts())
					}
				})
			})
		}
	}
}

func TestBalanceShape(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{}`, false},
		{`null`, false},
		{`{"error":{"code":"x"}}`, false},
		{`{"object":"balance","balances":[]}`, true},
		{`{"object":"balance","balances":null}`, true},
		{`{"balances":[]}`, true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, step{status: 200, body: tc.body})
				got, err := newTestClient(t, f, &jit{}).Transfers.Balance(context.Background())
				if tc.ok {
					if err != nil || got == nil {
						t.Errorf("got %v, %v", got, err)
					}
					return
				}
				e, ok := errors.AsType[*DecodeError](err)
				if !ok || got != nil || e.Op != "Transfers.Balance" || e.Field != "balances" || e.Want != "a list" || e.Got != "nothing" ||
					e.Err == nil || e.Err.Error() != "balances is missing" || IsOutcomeUnknown(err) {
					t.Errorf("got %v, err = %#v", got, err)
				}
			})
		})
	}
}
