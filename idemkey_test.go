package payonify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// errKey returns the IdempotencyKey of whichever of the three sent-request error types err is.
func errKey(t *testing.T, err error) string {
	t.Helper()
	switch e := err.(type) {
	case *Error:
		return e.IdempotencyKey
	case *TransportError:
		return e.IdempotencyKey
	case *DecodeError:
		return e.IdempotencyKey
	}
	t.Fatalf("want a sent-request error, got %T: %v", err, err)
	return ""
}

func send(c *Client, ctx context.Context, method string, out any, opts ...RequestOption) error {
	var params any
	if method == http.MethodPost {
		params = chargeParams{Amount: 100, Currency: "USD"}
	}
	_, err := c.request(ctx, "Charges.Create", method, "/charges", nil, params, out, opts)
	return err
}

func TestRequestErrorsCarryTheKeyOnPOST(t *testing.T) {
	boom := errors.New("connection reset")
	tests := []struct {
		name  string
		steps []step
		opts  []Option
		want  string // the dynamic type
		out   any
	}{
		{"500 after retries", []step{st(500), st(500), st(500)}, nil, "*payonify.Error", nil},
		{"422", []step{st(422)}, nil, "*payonify.Error", nil},
		{"connection error", []step{fail(boom), fail(boom), fail(boom)}, nil, "*payonify.TransportError", nil},
		{"attempt timeout", []step{blocked(), blocked(), blocked()}, []Option{WithAttemptTimeout(time.Second)}, "*payonify.TransportError", nil},
		{"decode error", []step{{status: 200, body: "not json"}}, nil, "*payonify.DecodeError", &chargeOut{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, tt.steps...)
				c := newTestClient(t, f, &jit{zero: true}, tt.opts...)
				err := send(c, context.Background(), http.MethodPost, tt.out)
				if got := errTypeName(err); got != tt.want {
					t.Fatalf("error type = %s, want %s: %v", got, tt.want, err)
				}
				sent := f.reqs[0].Header.Get("Idempotency-Key")
				if sent == "" {
					t.Fatal("the POST carried no Idempotency-Key")
				}
				if got := errKey(t, err); got != sent {
					t.Errorf("IdempotencyKey = %q, want the header %q", got, sent)
				}
			})
		})
	}
}

func errTypeName(err error) string {
	switch err.(type) {
	case *Error:
		return "*payonify.Error"
	case *TransportError:
		return "*payonify.TransportError"
	case *DecodeError:
		return "*payonify.DecodeError"
	}
	return "other"
}

func TestRequestCanceledDuringBackoffCarriesTheKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(503), ok())
		c := newTestClient(t, f, &jit{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(500*time.Millisecond, cancel)
		err := send(c, ctx, http.MethodPost, nil)
		te := asTransport(t, err)
		if te.Kind != TransportCanceled {
			t.Fatalf("kind = %v, want canceled", te.Kind)
		}
		if sent := f.reqs[0].Header.Get("Idempotency-Key"); sent == "" || te.IdempotencyKey != sent {
			t.Errorf("IdempotencyKey = %q, want the header %q", te.IdempotencyKey, sent)
		}
	})
}

func TestRequestCallerKeyComesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, st(422))
		c := newTestClient(t, f, &jit{zero: true})
		err := send(c, context.Background(), http.MethodPost, nil, WithIdempotencyKey("order-42"))
		if got := errKey(t, err); got != "order-42" {
			t.Errorf("IdempotencyKey = %q, want order-42", got)
		}
	})
}

func TestRequestGETErrorsHaveNoKey(t *testing.T) {
	boom := errors.New("connection reset")
	tests := []struct {
		name  string
		steps []step
		out   any
	}{
		{"api error", []step{st(500), st(500), st(500)}, nil},
		{"transport error", []step{fail(boom), fail(boom), fail(boom)}, nil},
		{"decode error", []step{{status: 200, body: "not json"}}, &chargeOut{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, tt.steps...)
				c := newTestClient(t, f, &jit{zero: true})
				err := send(c, context.Background(), http.MethodGet, tt.out)
				if got := errKey(t, err); got != "" {
					t.Errorf("GET error has IdempotencyKey %q, want empty", got)
				}
			})
		})
	}
}

func TestChargesCreateErrorKeyRetriesSafely(t *testing.T) {
	f := newAPI(t, func(n int, w http.ResponseWriter) {
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"ch_1","object":"charge"}`))
	})
	c := svcClient(t, f, WithMaxRetries(0))
	p := &ChargeCreateParams{Amount: 1000, Currency: CurrencyUSD, Source: SourceWeb,
		PaymentMethod: EcoCash("0772 111 111"), Confirm: true}
	_, err := c.Charges.Create(context.Background(), p)
	e := asAPI(t, err)
	if e.HTTPStatus != 503 || e.IdempotencyKey == "" {
		t.Fatalf("status=%d key=%q", e.HTTPStatus, e.IdempotencyKey)
	}
	if _, err := c.Charges.Create(context.Background(), p, WithIdempotencyKey(e.IdempotencyKey)); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 || f.reqs[0].key != e.IdempotencyKey || f.reqs[1].key != e.IdempotencyKey {
		t.Errorf("keys = %q, %q; want both %q", f.reqs[0].key, f.reqs[1].key, e.IdempotencyKey)
	}
}

func TestLogValueJSONIdempotencyKey(t *testing.T) {
	line := func(err error) string {
		var b bytes.Buffer
		slog.New(slog.NewJSONHandler(&b, nil)).Info("m", "err", err)
		return b.String()
	}
	for _, err := range []error{
		&Error{Op: "Op", HTTPStatus: 503, IdempotencyKey: testKey},
		&TransportError{Op: "Op", Err: errors.New("x"), IdempotencyKey: testKey},
		&DecodeError{Op: "Op", Err: errors.New("x"), IdempotencyKey: testKey},
	} {
		if got := line(err); !strings.Contains(got, `"idempotency_key":"`+testKey+`"`) {
			t.Errorf("%T: JSON line lacks the key: %s", err, got)
		}
	}
	for _, err := range []error{
		&Error{Op: "Op", HTTPStatus: 503},
		&TransportError{Op: "Op", Err: errors.New("x")},
		&DecodeError{Op: "Op", Err: errors.New("x")},
	} {
		if got := line(err); strings.Contains(got, "idempotency_key") {
			t.Errorf("%T: JSON line has an empty key attribute: %s", err, got)
		}
	}
}
