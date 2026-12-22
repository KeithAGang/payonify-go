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
