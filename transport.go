package payonify

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"
)

// call is one SDK call, built once. It is turned into a request once per attempt, so the body and the
// Idempotency-Key stay the same across retries.
type call struct {
	op, method, path string // op like "Charges.Create"; path like "/charges", no /v1
	query            url.Values
	body             []byte // nil when there is no body
	idemKey          string // set for POST only
}

type requestOptions struct{ idemKey *string }

// RequestOption changes one call.
type RequestOption func(*requestOptions)

// WithIdempotencyKey sets the Idempotency-Key of a POST, in place of a generated one. The key must be 1 to
// 255 printable ASCII characters with no spaces.
//
// Payonify answers a repeated key with the response it saved the first time, errors included, whatever the new
// request says. Keys cover the whole project and never expire. So use one key for one attempt at one operation, such as
// "order-1042/charge/1", "order-1042/confirm/1" or "order-1042/refund/1":
//   - the outcome is unknown (see IsOutcomeUnknown): retry with the same key;
//   - Payonify refused the request, the payment failed, or anything in the request changed: use a new key, such as "order-1042/charge/2".
func WithIdempotencyKey(key string) RequestOption {
	return func(o *requestOptions) { o.idemKey = &key }
}

// newIdempotencyKey returns a random UUIDv4. Since Go 1.24, rand.Read never returns an error.
func newIdempotencyKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func validIdempotencyKey(key string) bool {
	if len(key) < 1 || len(key) > 255 {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 0x21 || key[i] > 0x7e {
			return false
		}
	}
	return true
}

// newCall checks the method, encodes params once and settles the Idempotency-Key.
func (c *Client) newCall(op, method, path string, query url.Values, params any, opts []RequestOption) (*call, error) {
	if method != http.MethodGet && method != http.MethodPost {
		return nil, fmt.Errorf("payonify: %s: internal: unsupported method %s", op, method)
	}
	if method == http.MethodGet && params != nil {
		return nil, fmt.Errorf("payonify: %s: internal: GET with a body", op)
	}
	var o requestOptions
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		opt(&o)
	}
	k := &call{op: op, method: method, path: path, query: query}
	if params != nil {
		body, err := encodeJSON(params)
		if err != nil {
			return nil, fmt.Errorf("payonify: %s: encode request: %w", op, err)
		}
		// A typed-nil params pointer encodes as null; send no body instead.
		if string(body) != "null" {
			k.body = body
		}
	}
	if o.idemKey != nil {
		p := Problem{Param: "Idempotency-Key"}
		switch {
		case method != http.MethodPost:
			p.Rule = "only applies to POST requests"
		case !validIdempotencyKey(*o.idemKey):
			p.Rule = "must be 1 to 255 printable ASCII characters with no spaces"
			p.Got = shorten(strconv.Quote(*o.idemKey), 40)
		}
		if p.Rule != "" {
			return nil, &ValidationError{Op: op, Problems: []Problem{p}}
		}
	}
	if method == http.MethodPost {
		k.idemKey = newIdempotencyKey()
		if o.idemKey != nil {
			k.idemKey = *o.idemKey
		}
	}
	return k, nil
}

// shorten cuts s to its first n bytes, backing up to a character boundary, and adds an ellipsis.
func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// httpRequest builds a fresh request for one attempt of k.
func (c *Client) httpRequest(ctx context.Context, k *call) (*http.Request, error) {
	u := c.cfg.baseURL + "/v1" + k.path
	if len(k.query) > 0 {
		u += "?" + k.query.Encode()
	}
	var body io.Reader
	if k.body != nil {
		body = bytes.NewReader(k.body)
	}
	req, err := http.NewRequestWithContext(ctx, k.method, u, body)
	if err != nil {
		return nil, fmt.Errorf("payonify: %s: build request: %w", k.op, err)
	}
	// NewRequestWithContext sets ContentLength and GetBody itself for a *bytes.Reader.
	if k.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth(c.cfg.pk, string(c.cfg.sk))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.cfg.userAgent)
	if k.method == http.MethodPost {
		req.Header.Set("Idempotency-Key", k.idemKey)
	}
	return req, nil
}
