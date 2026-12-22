package payonify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const redirectHint = "Payonify's API never redirects, and the SDK doesn't follow redirects because they could expose your keys; check WithBaseURL and any proxy"

func TestRedirectsAreNotFollowed(t *testing.T) {
	var hits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
	}))
	defer plain.Close()

	for _, code := range []int{301, 302, 303, 307, 308} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL+r.URL.Path, code)
		}))
		defer srv.Close()

		for name, supplied := range map[string]*http.Client{
			"default":  nil,
			"supplied": {Transport: srv.Client().Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return nil }},
		} {
			t.Run(http.StatusText(code)+" "+name, func(t *testing.T) {
				opts := []Option{WithBaseURL(srv.URL)}
				if supplied != nil {
					opts = append(opts, WithHTTPClient(supplied))
				}
				c := testClient(t, opts...)
				if supplied == nil {
					c.cfg.doer.(*http.Client).Transport = srv.Client().Transport
				}
				_, err := c.Charges.Create(context.Background(), &ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourcePOS})
				e := asAPI(t, err)
				if e.HTTPStatus != code || e.Hint != redirectHint || e.Attempts != 1 {
					t.Errorf("status=%d attempts=%d hint=%q", e.HTTPStatus, e.Attempts, e.Hint)
				}
				if n := hits.Load(); n != 0 {
					t.Errorf("the plain server got %d requests", n)
				}
			})
		}
	}
}

func TestWithHTTPClientCopies(t *testing.T) {
	own := errors.New("the caller's own CheckRedirect")
	tr := &http.Transport{}
	mine := &http.Client{Timeout: time.Hour, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return own }}
	c := testClient(t, WithHTTPClient(mine))

	if err := mine.CheckRedirect(nil, nil); err != own || mine.Timeout != time.Hour || mine.Transport != tr {
		t.Errorf("the caller's client changed: %v %v", err, mine.Timeout)
	}
	cp, ok := c.cfg.doer.(*http.Client)
	if !ok || cp == mine {
		t.Fatalf("doer = %T, want a copy", c.cfg.doer)
	}
	if cp.Timeout != time.Hour || cp.Transport != tr {
		t.Errorf("copy: Timeout=%v Transport=%v", cp.Timeout, cp.Transport)
	}
	if err := cp.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
		t.Errorf("copy CheckRedirect = %v", err)
	}
}

func TestRedirectHintGivesWayToCodeHint(t *testing.T) {
	e := newAPIError("Op", "GET", "/v1/x", 302, http.Header{}, []byte(`{"error":{"code":"ip_not_allowed"}}`))
	if e.Hint != hints[CodeIPNotAllowed] {
		t.Errorf("hint = %q", e.Hint)
	}
	e = newAPIError("Op", "GET", "/v1/x", 302, http.Header{}, []byte(`{"error":{"code":"parameter_invalid"}}`))
	if e.Hint != redirectHint {
		t.Errorf("hint = %q", e.Hint)
	}
}
