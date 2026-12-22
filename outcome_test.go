package payonify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
)

func TestOutcomeUnknown(t *testing.T) {
	lost := errors.New("connection reset")
	cut := func(code int) step { return cutBody(code) }
	for _, tc := range []struct {
		name  string
		steps []step
		post  bool // whether a POST's outcome is unknown; a GET's never is
	}{
		{"400", []step{st(400)}, false},
		{"409", []step{st(409)}, true},
		{"422", []step{st(422)}, false},
		{"429", []step{st(429)}, false},
		{"500", []step{st(500)}, true},
		{"503", []step{st(503)}, true},
		{"connection failure then 422", []step{fail(lost), st(422)}, true},
		{"503 then 422", []step{st(503), st(422)}, true},
		{"429 then 422", []step{st(429), st(422)}, false},
		{"cut-off body then 409", []step{cut(200), st(409)}, true},
		{"cut-off body then 422", []step{cut(422), st(422)}, true},
	} {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			t.Run(method+" "+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					f := newFake(t, tc.steps...)
					c := newTestClient(t, f, &jit{zero: true}, WithMaxRetries(len(tc.steps)-1))
					var params any
					if method == http.MethodPost {
						params = chargeParams{Amount: 1, Currency: "usd"}
					}
					_, err := c.request(context.Background(), "Op", method, "/charges", nil, params, nil, nil)
					e := asAPI(t, err)
					want := tc.post && method == http.MethodPost
					if e.OutcomeUnknown != want || IsOutcomeUnknown(err) != want || IsOutcomeUnknown(fmt.Errorf("x: %w", err)) != want {
						t.Errorf("OutcomeUnknown = %v, IsOutcomeUnknown = %v, want %v", e.OutcomeUnknown, IsOutcomeUnknown(err), want)
					}
					if f.attempts() != len(tc.steps) {
						t.Errorf("attempts = %d, want %d", f.attempts(), len(tc.steps))
					}
				})
			})
		}
	}
}

func TestOutcomeUnknownAfterLaterSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), ok())
		c := newTestClient(t, f, &jit{zero: true})
		var out chargeOut
		_, err := post(t, c, context.Background(), &out)
		if err != nil || IsOutcomeUnknown(err) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestIsOutcomeUnknown(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain", errors.New("x"), false},
		{"validation", &ValidationError{}, false},
		{"api known", &Error{IdempotencyKey: "k"}, false},
		{"api unknown", &Error{OutcomeUnknown: true}, true},
		{"transport POST", &TransportError{IdempotencyKey: "k"}, true},
		{"transport GET", &TransportError{}, false},
		{"decode POST", &DecodeError{IdempotencyKey: "k"}, true},
		{"decode GET", &DecodeError{}, false},
	} {
		if got := IsOutcomeUnknown(tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		if tc.err != nil {
			if got := IsOutcomeUnknown(fmt.Errorf("x: %w", tc.err)); got != tc.want {
				t.Errorf("%s wrapped: %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}
