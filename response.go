package payonify

import (
	"errors"
	"fmt"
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

// readResponse always drains and closes resp.Body, whatever happens. A nil Body, which only a custom Doer
// can return, is read as an empty one.
func readResponse(k *call, resp *http.Response, out any) (*LastResponse, error) {
	if resp.Body == nil {
		resp.Body = http.NoBody
	}
	defer func() {
		// Read at most 1 MB more, so a huge body is never read to its end, then close.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
	}()
	id := resp.Header.Get("X-Request-Id")
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, &bodyReadError{status: resp.StatusCode, requestID: id, err: err}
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
	if a, ok := out.(answer); ok {
		if e := a.missing(); e != nil {
			e.Op, e.Snippet, e.RequestID = k.op, snippet(body), id
			return nil, e
		}
	}
	return last, nil
}

// answer is a decoded response that can tell it isn't the object asked for, such as {} or null.
type answer interface {
	// missing describes the part that is absent (Field, Want, Got and Err), or returns nil.
	missing() *DecodeError
}

func missingID(id string) *DecodeError {
	if id == "" {
		return &DecodeError{Field: "id", Want: "a non-empty string", Got: "nothing", Err: errors.New("id is missing or empty")}
	}
	return nil
}

// bodyReadError is a response whose body didn't arrive in full. attempt turns it into a
// *TransportError, so callers never see it.
type bodyReadError struct {
	status    int
	requestID string
	err       error
}

// reading says which response was being read.
func (e *bodyReadError) reading() string {
	s := fmt.Sprintf("reading the HTTP %d response", e.status)
	if e.requestID != "" {
		s += " (request id " + e.requestID + ")"
	}
	return s
}

func (e *bodyReadError) Error() string { return e.reading() + ": " + e.err.Error() }
