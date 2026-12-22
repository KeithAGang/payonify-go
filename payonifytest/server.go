package payonifytest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/KeithAGang/payonify-go"
	"github.com/KeithAGang/payonify-go/internal/wire"
)

// The fake keys Server.Client signs requests with. They pass the SDK's key checks and are not real.
const (
	TestPublishableKey = "pk_test_payonifytest"
	TestSecretKey      = "sk_test_payonifytest"
)

// Request is one request the Server received.
type Request struct {
	Method, Path   string
	Query          url.Values
	Header         http.Header
	Body           []byte
	IdempotencyKey string
}

// Server is a scripted fake of the Payonify API. Create it with NewServer. It is safe for concurrent use.
type Server struct {
	t    testing.TB
	http *httptest.Server

	mu       sync.Mutex
	routes   map[string]*Route
	order    []string // route keys, in the order they were created
	requests []Request
}

// Route is the queue of replies for one method and path.
type Route struct {
	s       *Server
	method  string
	path    string
	replies []http.HandlerFunc // guarded by s.mu
}

// NewServer starts a fake Payonify API. At cleanup it closes the server and fails the test if any
// scripted reply was never used.
func NewServer(t testing.TB) *Server {
	t.Helper()
	s := &Server{t: t, routes: map[string]*Route{}}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(func() {
		s.http.Close()
		s.mu.Lock()
		var unused []string
		for _, k := range s.order {
			if n := len(s.routes[k].replies); n > 0 {
				unused = append(unused, fmt.Sprintf("%s ×%d", k, n))
			}
		}
		s.mu.Unlock()
		if len(unused) > 0 {
			t.Errorf("payonifytest: scripted replies never used: %s", strings.Join(unused, ", "))
		}
	})
	return s
}

// URL is the base URL to pass to payonify.WithBaseURL.
func (s *Server) URL() string { return s.http.URL }

// Client returns an SDK client pointed at the server, with fake test keys and no retries. opts come
// last, so they override those settings.
func (s *Server) Client(opts ...payonify.Option) *payonify.Client {
	s.t.Helper()
	all := append([]payonify.Option{payonify.WithBaseURL(s.URL()), payonify.WithMaxRetries(0)}, opts...)
	c, err := payonify.New(TestPublishableKey, TestSecretKey, all...)
	if err != nil {
		s.t.Fatalf("payonifytest: Server.Client: %v", err)
	}
	return c
}

// On returns the Route for the exact method and path, such as "POST" and "/v1/charges". The query
// isn't part of the match. Calling On again with the same method and path returns the same Route.
func (s *Server) On(method, path string) *Route {
	k := method + " " + path
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.routes[k]; ok {
		return r
	}
	r := &Route{s: s, method: method, path: path}
	s.routes[k] = r
	s.order = append(s.order, k)
	return r
}

// Requests returns a copy of every request received, in order, unscripted ones included.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Request, len(s.requests))
	for i, r := range s.requests {
		r.Query = url.Values(http.Header(r.Query).Clone())
		r.Header = r.Header.Clone()
		r.Body = append([]byte(nil), r.Body...)
		out[i] = r
	}
	return out
}

func (r *Route) add(h http.HandlerFunc) *Route {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	r.replies = append(r.replies, h)
	return r
}

// Reply adds a reply with the given status and body. A nil body writes nothing, a string or []byte is
// written as is, and anything else is encoded as JSON. If it can't be encoded, the test fails and the
// answer is a 500.
func (r *Route) Reply(status int, body any) *Route {
	return r.add(func(w http.ResponseWriter, _ *http.Request) {
		b, err := encodeBody(body)
		if err != nil {
			r.s.t.Errorf("payonifytest: Reply for %s %s: can't encode the body: %v", r.method, r.path, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write(b)
	})
}

// ReplyError adds a Payonify error reply. The type is api_error for a 5xx status and
// invalid_request_error otherwise. param is null when empty.
func (r *Route) ReplyError(status int, code payonify.ErrorCode, param, message string) *Route {
	typ := payonify.ErrorTypeInvalidRequest
	if status >= 500 {
		typ = payonify.ErrorTypeAPI
	}
	return r.Reply(status, errorEnvelope(typ, code, param, message))
}

// ReplyFunc adds a reply written by h, for headers such as Retry-After, slow answers and so on.
// Content-Type and X-Request-Id are already set; h may override them.
func (r *Route) ReplyFunc(h http.HandlerFunc) *Route { return r.add(h) }

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Type    payonify.ErrorType `json:"type"`
	Code    payonify.ErrorCode `json:"code"`
	Message string             `json:"message"`
	Param   *string            `json:"param"`
}

func errorEnvelope(typ payonify.ErrorType, code payonify.ErrorCode, param, message string) errorBody {
	d := errorDetail{Type: typ, Code: code, Message: message}
	if param != "" {
		d.Param = &param
	}
	return errorBody{Error: d}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	s.mu.Lock()
	s.requests = append(s.requests, Request{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Header: r.Header.Clone(),
		Body: body, IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	n := len(s.requests)
	var h http.HandlerFunc
	if route := s.routes[key]; route != nil && len(route.replies) > 0 {
		h = route.replies[0]
		route.replies = route.replies[1:]
	}
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", fmt.Sprintf("req_test_%d", n))
	if h == nil {
		msg := fmt.Sprintf("payonifytest: no reply scripted for %s (request %d)", key, n)
		s.t.Errorf("%s", msg)
		b, _ := wire.Encode(errorEnvelope(payonify.ErrorTypeInvalidRequest, "payonifytest_unscripted", "", msg))
		w.WriteHeader(http.StatusNotImplemented)
		_, _ = w.Write(b)
		return
	}
	h(w, r)
}
