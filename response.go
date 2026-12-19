package payonify

import (
	"errors"
	"io"
	"net/http"
)

// LastResponse is what the SDK keeps from the HTTP response of a successful call.
type LastResponse struct {
	StatusCode int
	Header     http.Header
	RequestID  string // X-Request-Id
}

const maxBodyBytes = 10 << 20 // 10 MB

// readResponse always drains and closes resp.Body, whatever happens.
func readResponse(k *call, resp *http.Response, out any) (*LastResponse, error) {
	defer func() {
		// Read at most 1 MB more, so a huge body is never read to its end, then close.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
	}()
	id := resp.Header.Get("X-Request-Id")
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, &DecodeError{Op: k.op, RequestID: id, Err: err}
	}
	tooBig := len(body) > maxBodyBytes
	if tooBig {
		body = body[:maxBodyBytes]
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, newAPIError(k.op, k.method, "/v1"+k.path, resp.StatusCode, resp.Header, body)
	}
	last := &LastResponse{StatusCode: resp.StatusCode, Header: resp.Header, RequestID: id}
	if tooBig {
		return nil, &DecodeError{Op: k.op, RequestID: id, Err: errors.New("response body is over 10 MB")}
	}
	if out == nil {
		return last, nil
	}
	if len(body) == 0 {
		return nil, &DecodeError{Op: k.op, RequestID: id, Err: errors.New("empty response body")}
	}
	if err := decodeJSON(body, out); err != nil {
		field, want, got := decodeFailure(err)
		return nil, &DecodeError{Op: k.op, Field: field, Want: want, Got: got, Snippet: snippet(body), RequestID: id, Err: err}
	}
	return last, nil
}
