package payonify

import (
	"context"
	"errors"
	"fmt"
	"net"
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
	lost := false // an earlier attempt may have taken effect
	for n := 1; ; n++ {
		o := c.attempt(ctx, k, out)
		switch e := o.err.(type) {
		case *Error:
			e.Attempts = n
			e.OutcomeUnknown = k.method == http.MethodPost && (lost || e.HTTPStatus == http.StatusConflict || e.HTTPStatus >= 500)
			lost = lost || e.HTTPStatus >= 500
		case *TransportError:
			e.Attempts = n
			lost = true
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
		kind, cause := classifyFailure(ctx, actx, err)
		return outcome{err: &TransportError{Op: k.op, Kind: kind, Err: cause}, retry: kind != TransportCanceled}
	}
	// The body is read under actx, so readResponse runs before cancel.
	last, err := readResponse(k, resp, out)
	o := outcome{last: last, err: err, retry: retryableStatus(resp.StatusCode), retryAfter: resp.Header.Get("Retry-After")}
	if re, ok := errors.AsType[*bodyReadError](err); ok {
		// Whatever the status, an answer that didn't arrive is retried: the same Idempotency-Key makes
		// Payonify send its saved response.
		kind, cause := classifyFailure(ctx, actx, re.err)
		o.err = &TransportError{Op: k.op, Kind: kind, Err: fmt.Errorf("%s: %w", re.reading(), cause)}
		o.retry = kind != TransportCanceled
	}
	return o
}

// classifyFailure says why a request or the reading of its answer failed, and gives the cause to report.
// ctx is the caller's context and actx the attempt's.
func classifyFailure(ctx, actx context.Context, err error) (TransportKind, error) {
	switch {
	case ctx.Err() != nil:
		return TransportCanceled, ctx.Err()
	case actx.Err() == context.DeadlineExceeded:
		return TransportAttemptTimeout, context.DeadlineExceeded
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return TransportAttemptTimeout, err
	}
	return TransportConnection, err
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
