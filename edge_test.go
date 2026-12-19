package payonify

// Tests for the paths the Section 1 coverage review found untested.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
)

// The production jitter (every retry test replaces it) stays in [0, max) and is random.
func TestDefaultJitter(t *testing.T) {
	j := testClient(t).cfg.jitter
	for _, d := range []time.Duration{0, -time.Second} {
		if got := j(d); got != 0 {
			t.Errorf("jitter(%v) = %v, want 0", d, got)
		}
	}
	seen := map[time.Duration]bool{}
	for range 1000 {
		got := j(time.Second)
		if got < 0 || got >= time.Second {
			t.Fatalf("jitter(1s) = %v, want within [0, 1s)", got)
		}
		seen[got] = true
	}
	if len(seen) < 2 {
		t.Fatalf("jitter(1s) returned the same value 1000 times; it is not random")
	}
}

type nilDoer struct{}

func (nilDoer) Do(*http.Request) (*http.Response, error) { return nil, nil }

// A Doer that returns neither a response nor an error is a connection failure, not a panic.
func TestDoNilResponseNilError(t *testing.T) {
	c := testClient(t, WithHTTPClient(nilDoer{}), WithMaxRetries(0))
	_, err := post(t, c, context.Background(), nil)
	te, ok := errors.AsType[*TransportError](err)
	if !ok {
		t.Fatalf("err = %#v, want *TransportError", err)
	}
	if te.Kind != TransportConnection || te.Attempts != 1 || !strings.Contains(te.Err.Error(), "no response and no error") {
		t.Fatalf("err = %+v", te)
	}
}

// blockingBody blocks every Read until ctx ends, like a body still streaming when the caller gives up.
type blockingBody struct {
	ctx    context.Context
	closes int
}

func (b *blockingBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b *blockingBody) Close() error             { b.closes++; return nil }

type bodyDoer struct{ body *blockingBody }

func (d *bodyDoer) Do(req *http.Request) (*http.Response, error) {
	d.body.ctx = req.Context()
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: d.body}, nil
}

// The caller cancelling while a 2xx body is being read is a cancellation, not a decode error, and is not retried.
func TestDoCancelDuringBodyRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &bodyDoer{body: &blockingBody{}}
		c := testClient(t, WithHTTPClient(d))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(500*time.Millisecond, cancel)
		start := time.Now()
		_, err := post(t, c, ctx, &chargeOut{})
		te, ok := errors.AsType[*TransportError](err)
		if !ok {
			t.Fatalf("err = %#v, want *TransportError", err)
		}
		if te.Kind != TransportCanceled || te.Attempts != 1 || !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %+v", te)
		}
		if el := time.Since(start); el != 500*time.Millisecond {
			t.Fatalf("returned after %v, want 500ms", el)
		}
		if d.body.closes != 1 {
			t.Fatalf("body closed %d times, want 1", d.body.closes)
		}
	})
}

// A long bad idempotency key's Got is cut on a UTF-8 boundary, never inside a character.
func TestIdempotencyKeyGotCutOnRuneBoundary(t *testing.T) {
	c := testClient(t)
	// strconv.Quote adds `"`, so bytes 0..38 are `"` and 38 a's, and the é spans bytes 39 and 40.
	key := strings.Repeat("a", 38) + "é" + strings.Repeat("a", 300)
	_, err := c.newCall("Charges.Create", http.MethodPost, "/charges", nil, nil, []RequestOption{WithIdempotencyKey(key)})
	ve, ok := errors.AsType[*ValidationError](err)
	if !ok || len(ve.Problems) != 1 {
		t.Fatalf("err = %#v, want one problem", err)
	}
	got := ve.Problems[0].Got
	if want := `"` + strings.Repeat("a", 38) + "…"; got != want {
		t.Fatalf("Got = %q, want %q", got, want)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("Got %q is not valid UTF-8", got)
	}
}

var _ io.ReadCloser = (*blockingBody)(nil)
