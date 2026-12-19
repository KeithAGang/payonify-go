package payonify

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	maxRetryAfter = 60 * time.Second // a longer Retry-After is not waited for
	maxBackoff    = 30 * time.Second
)

// request is what resource methods call: newCall, then do. A newCall error never reaches the Doer.
func (c *Client) request(ctx context.Context, op, method, path string, query url.Values, params, out any, opts []RequestOption) (*LastResponse, error) {
	k, err := c.newCall(op, method, path, query, params, opts)
	if err != nil {
		return nil, err
	}
	last, err := c.do(ctx, k, out)
	if k.idemKey != "" {
		// A failed POST may have moved money, so the caller needs the key to retry it safely.
		switch e := err.(type) {
		case *Error:
			e.IdempotencyKey = k.idemKey
		case *TransportError:
			e.IdempotencyKey = k.idemKey
		case *DecodeError:
			e.IdempotencyKey = k.idemKey
		}
	}
	return last, err
}

// outcome is the result of one attempt.
type outcome struct {
	last       *LastResponse
	err        error
	retry      bool
	retryAfter string // the Retry-After header of the response, if any
}

func retryableStatus(code int) bool {
	switch code {
	case 429, 500, 502, 503, 504:
		return true
	}
	return false
}

// do sends k, retrying as the rules allow, and decodes a 2xx into out. Every attempt reuses k, so the
// body and the Idempotency-Key never change.
func (c *Client) do(ctx context.Context, k *call, out any) (*LastResponse, error) {
	for n := 1; ; n++ {
		o := c.attempt(ctx, k, out)
		switch e := o.err.(type) {
		case *Error:
			e.Attempts = n
		case *TransportError:
			e.Attempts = n
		}
		if o.err == nil || !o.retry || n > c.cfg.maxRetries {
			return o.last, o.err
		}
		wait, ok := c.waitFor(n-1, o.retryAfter)
		if !ok {
			return nil, o.err
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, &TransportError{Op: k.op, Kind: TransportCanceled, Attempts: n, Err: err}
		}
	}
}

// attempt makes one try, under its own time limit. Attempts is filled in by do.
func (c *Client) attempt(ctx context.Context, k *call, out any) outcome {
	actx, cancel := context.WithTimeout(ctx, c.cfg.attemptTimeout)
	defer cancel()
	req, err := c.httpRequest(actx, k)
	if err != nil {
		return outcome{err: err}
	}
	resp, err := c.cfg.doer.Do(req)
	if err == nil && resp == nil {
		err = errors.New("payonify: the HTTP client returned no response and no error")
	}
	if err != nil {
		te := &TransportError{Op: k.op, Kind: TransportConnection, Err: err}
		switch {
		case ctx.Err() != nil:
			te.Kind, te.Err = TransportCanceled, ctx.Err()
			return outcome{err: te}
		case actx.Err() == context.DeadlineExceeded:
			te.Kind, te.Err = TransportAttemptTimeout, context.DeadlineExceeded
		}
		return outcome{err: te, retry: true}
	}
	// The body is read under actx, so readResponse runs before cancel.
	last, err := readResponse(k, resp, out)
	if ctx.Err() != nil && err != nil {
		var de *DecodeError
		if errors.As(err, &de) {
			return outcome{err: &TransportError{Op: k.op, Kind: TransportCanceled, Err: ctx.Err()}}
		}
	}
	return outcome{last: last, err: err, retry: retryableStatus(resp.StatusCode), retryAfter: resp.Header.Get("Retry-After")}
}

// waitFor returns how long to wait before retry number r (0 for the first). It reports false when the
// server asked for more than maxRetryAfter, which means: do not retry.
func (c *Client) waitFor(r int, retryAfter string) (time.Duration, bool) {
	if d, ok := parseRetryAfter(retryAfter); ok {
		return d, d <= maxRetryAfter
	}
	return c.cfg.jitter(min(time.Second<<r, maxBackoff)), true
}

// parseRetryAfter reads whole seconds or an HTTP date. A huge number comes back as a huge duration.
func parseRetryAfter(v string) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseUint(v, 10, 63); err == nil {
		return time.Duration(min(secs, uint64(maxRetryAfter/time.Second)+1)) * time.Second, true
	} else if errors.Is(err, strconv.ErrRange) {
		return maxRetryAfter + time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}

// sleep waits for d or until ctx ends, and returns ctx's error in that case.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
