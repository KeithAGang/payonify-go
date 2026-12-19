package payonify

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// trackBody records how many bytes were read and how often Close was called.
type trackBody struct {
	r      io.Reader
	reads  int
	closes int
}

func (b *trackBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.reads += n
	return n, err
}

func (b *trackBody) Close() error { b.closes++; return nil }

// repeatReader yields n copies of c without allocating them all.
func repeatReader(c byte, n int) io.Reader {
	return io.LimitReader(readerFunc(func(p []byte) (int, error) {
		for i := range p {
			p[i] = c
		}
		return len(p), nil
	}), int64(n))
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// failingReader returns its data, then err.
type failingReader struct {
	data string
	err  error
	done bool
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.done {
		return 0, f.err
	}
	f.done = true
	return copy(p, f.data), nil
}

func fakeResp(status int, hdr http.Header, body io.Reader) (*http.Response, *trackBody) {
	tb := &trackBody{r: body}
	if hdr == nil {
		hdr = http.Header{}
	}
	return &http.Response{StatusCode: status, Header: hdr, Body: tb}, tb
}

type chargeT struct {
	ID       string `json:"id"`
	Amount   Amount `json:"amount"`
	Livemode Bool   `json:"livemode"`
}

var testCall = &call{op: "Charges.Create", method: http.MethodPost, path: "/charges"}

const okBody = `{"id":"ch_1","amount":{"value":6896,"currency":"usd"},"livemode":"false"}`

func reqIDHeader(id string) http.Header {
	h := http.Header{}
	h.Set("X-Request-Id", id)
	return h
}

const envelope422 = `{"error":{"type":"invalid_request_error","code":"insufficient_funds","message":"Not enough money.","param":"amount","doc_url":"https://docs.example/err"}}`

// responseCase is one readResponse call, shared by tests 1 to 5.
type responseCase struct {
	name   string
	status int
	body   io.Reader
	out    any
}

func allCases() []responseCase {
	return []responseCase{
		{"200", 200, strings.NewReader(okBody), new(chargeT)},
		{"201", 201, strings.NewReader(okBody), new(chargeT)},
		{"299", 299, strings.NewReader(okBody), new(chargeT)},
		{"nil out", 200, strings.NewReader(okBody), nil},
		{"422", 422, strings.NewReader(envelope422), new(chargeT)},
		{"502 html", 502, strings.NewReader("<html>bad gateway</html>"), new(chargeT)},
		{"302", 302, strings.NewReader(""), new(chargeT)},
		{"100", 100, strings.NewReader(""), new(chargeT)},
		{"wrong type", 200, strings.NewReader(`{"amount":{"value":"12"}}`), new(chargeT)},
		{"float", 200, strings.NewReader(`{"amount":{"value":68.96}}`), new(chargeT)},
		{"syntax", 200, strings.NewReader(`{"id":`), new(chargeT)},
		{"bool", 200, strings.NewReader(`{"livemode":"yes"}`), new(chargeT)},
		{"empty", 200, strings.NewReader(""), new(chargeT)},
		{"read error", 200, &failingReader{data: `{"id":`, err: errors.New("boom")}, new(chargeT)},
		{"over cap 2xx", 200, repeatReader(' ', maxBodyBytes+10), new(chargeT)},
		{"over cap 5xx", 500, repeatReader('x', maxBodyBytes+10), new(chargeT)},
	}
}

func TestReadResponse2xx(t *testing.T) {
	for _, status := range []int{200, 201, 299} {
		hdr := reqIDHeader("req_abc")
		resp, tb := fakeResp(status, hdr, strings.NewReader(okBody))
		var out chargeT
		last, err := readResponse(testCall, resp, &out)
		if err != nil {
			t.Fatalf("status %d: unexpected error %v", status, err)
		}
		want := chargeT{ID: "ch_1", Amount: Amount{Value: 6896, Currency: CurrencyUSD}, Livemode: false}
		if out != want {
			t.Errorf("status %d: out = %+v, want %+v", status, out, want)
		}
		if last == nil || last.StatusCode != status || last.RequestID != "req_abc" {
			t.Fatalf("status %d: last = %+v", status, last)
		}
		if last.Header.Get("X-Request-Id") != "req_abc" {
			t.Errorf("status %d: header not kept", status)
		}
		last.Header.Set("X-Probe", "1")
		if hdr.Get("X-Probe") != "1" {
			t.Errorf("status %d: Header is a copy, want the same map", status)
		}
		if tb.closes != 1 {
			t.Errorf("status %d: closes = %d, want 1", status, tb.closes)
		}
	}
}

func TestReadResponseNilOut(t *testing.T) {
	resp, tb := fakeResp(200, reqIDHeader("req_n"), strings.NewReader(okBody))
	last, err := readResponse(testCall, resp, nil)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if last == nil || last.StatusCode != 200 || last.RequestID != "req_n" {
		t.Fatalf("last = %+v", last)
	}
	if tb.closes != 1 {
		t.Errorf("closes = %d, want 1", tb.closes)
	}
	if tb.reads != len(okBody) {
		t.Errorf("reads = %d, want %d", tb.reads, len(okBody))
	}
	// Non-JSON 2xx body with nil out is fine too.
	resp, tb = fakeResp(204, nil, strings.NewReader("not json"))
	if last, err = readResponse(testCall, resp, nil); err != nil || last == nil || last.StatusCode != 204 {
		t.Fatalf("204: last=%+v err=%v", last, err)
	}
	if tb.closes != 1 {
		t.Errorf("204 closes = %d, want 1", tb.closes)
	}
}

func TestReadResponseAPIError(t *testing.T) {
	resp, tb := fakeResp(422, reqIDHeader("req_422"), strings.NewReader(envelope422))
	last, err := readResponse(testCall, resp, new(chargeT))
	if last != nil {
		t.Errorf("last = %+v, want nil", last)
	}
	e, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("err = %T %v, want *Error", err, err)
	}
	want := Error{
		Op: "Charges.Create", Method: "POST", Path: "/v1/charges", HTTPStatus: 422,
		Type: ErrorTypeInvalidRequest, Code: CodeInsufficientFunds, Message: "Not enough money.",
		Param: "amount", DocURL: "https://docs.example/err", RequestID: "req_422",
		Hint: hints[CodeInsufficientFunds],
	}
	if *e != want {
		t.Errorf("error = %+v\nwant    %+v", *e, want)
	}
	if want.Hint == "" {
		t.Error("test setup: hint for insufficient_funds is empty")
	}
	if tb.closes != 1 {
		t.Errorf("closes = %d, want 1", tb.closes)
	}

	resp, _ = fakeResp(502, reqIDHeader("req_502"), strings.NewReader("<html>bad gateway</html>"))
	_, err = readResponse(testCall, resp, new(chargeT))
	e, ok = errors.AsType[*Error](err)
	if !ok || e.HTTPStatus != 502 || e.Body != "<html>bad gateway</html>" || e.Code != "" || e.RequestID != "req_502" {
		t.Errorf("502: err = %#v", err)
	}

	for _, status := range []int{300, 302, 100, 199} {
		resp, tb = fakeResp(status, nil, strings.NewReader(""))
		last, err = readResponse(testCall, resp, new(chargeT))
		e, ok = errors.AsType[*Error](err)
		if !ok || e.HTTPStatus != status || last != nil {
			t.Errorf("status %d: last=%+v err=%#v", status, last, err)
		}
		if tb.closes != 1 {
			t.Errorf("status %d: closes = %d, want 1", status, tb.closes)
		}
	}
}

func TestReadResponseDecodeErrors(t *testing.T) {
	type want struct{ field, want, got, snippet, errHas, msg string }
	tests := []struct {
		name string
		body string
		w    want
	}{
		{"wrong type", `{"amount":{"value":"12"}}`,
			want{field: "amount.value", want: "int64", got: "JSON string", snippet: `{"amount":{"value":"12"}}`,
				msg: "payonify: Charges.Create: decode response at amount.value: want int64, got JSON string"}},
		{"float", `{"amount":{"value":68.96}}`,
			want{field: "amount.value", want: "int64", got: "JSON number 68.96", snippet: `{"amount":{"value":68.96}}`}},
		{"syntax", `{"id":`,
			want{snippet: `{"id":`, errHas: "unexpected end of JSON input"}},
		{"bool", `{"livemode":"yes"}`,
			want{snippet: `{"livemode":"yes"}`, errHas: `want "true", "false", true or false`}},
		{"empty", ``,
			want{snippet: "", errHas: "empty response body",
				msg: "payonify: Charges.Create: decode response: empty response body"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, tb := fakeResp(200, reqIDHeader("req_d"), strings.NewReader(tt.body))
			last, err := readResponse(testCall, resp, new(chargeT))
			if last != nil {
				t.Errorf("last = %+v, want nil", last)
			}
			e, ok := errors.AsType[*DecodeError](err)
			if !ok {
				t.Fatalf("err = %T %v, want *DecodeError", err, err)
			}
			if e.Op != "Charges.Create" || e.RequestID != "req_d" {
				t.Errorf("Op=%q RequestID=%q", e.Op, e.RequestID)
			}
			if e.Field != tt.w.field || e.Want != tt.w.want || e.Got != tt.w.got || e.Snippet != tt.w.snippet {
				t.Errorf("got Field=%q Want=%q Got=%q Snippet=%q\nwant Field=%q Want=%q Got=%q Snippet=%q",
					e.Field, e.Want, e.Got, e.Snippet, tt.w.field, tt.w.want, tt.w.got, tt.w.snippet)
			}
			if e.Err == nil {
				t.Fatal("Err is nil")
			}
			if tt.w.errHas != "" && !strings.Contains(e.Err.Error(), tt.w.errHas) {
				t.Errorf("Err = %q, want it to contain %q", e.Err, tt.w.errHas)
			}
			if tt.w.msg != "" && e.Error() != tt.w.msg {
				t.Errorf("Error() = %q, want %q", e.Error(), tt.w.msg)
			}
			if tb.closes != 1 {
				t.Errorf("closes = %d, want 1", tb.closes)
			}
		})
	}
}

func TestReadResponseAlwaysCloses(t *testing.T) {
	for _, c := range allCases() {
		t.Run(c.name, func(t *testing.T) {
			resp, tb := fakeResp(c.status, nil, c.body)
			_, _ = readResponse(testCall, resp, c.out)
			if tb.closes != 1 {
				t.Errorf("closes = %d, want exactly 1", tb.closes)
			}
		})
	}
}

func TestReadResponseBodyCap(t *testing.T) {
	const drain = 1 << 20
	extra := drain + 5<<20

	// 2xx over the cap.
	resp, tb := fakeResp(200, reqIDHeader("req_big"), repeatReader(' ', maxBodyBytes+extra))
	_, err := readResponse(testCall, resp, new(chargeT))
	e, ok := errors.AsType[*DecodeError](err)
	if !ok || e.Err == nil || e.Err.Error() != "response body is over 10 MB" || e.RequestID != "req_big" || e.Op != "Charges.Create" {
		t.Fatalf("2xx over cap: err = %#v", err)
	}
	if tb.reads != maxBodyBytes+1+drain {
		t.Errorf("reads = %d, want %d (cap+1 plus the 1 MB drain)", tb.reads, maxBodyBytes+1+drain)
	}
	if tb.closes != 1 {
		t.Errorf("closes = %d, want 1", tb.closes)
	}

	// Non-2xx over the cap.
	resp, tb = fakeResp(500, nil, repeatReader('x', maxBodyBytes+extra))
	_, err = readResponse(testCall, resp, new(chargeT))
	ae, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("5xx over cap: err = %#v", err)
	}
	if want := strings.Repeat("x", 256) + "…"; ae.Body != want {
		t.Errorf("Body = %q, want 256 x plus an ellipsis", ae.Body)
	}
	if tb.reads != maxBodyBytes+1+drain {
		t.Errorf("5xx reads = %d, want %d", tb.reads, maxBodyBytes+1+drain)
	}
	if tb.closes != 1 {
		t.Errorf("5xx closes = %d, want 1", tb.closes)
	}

	// Exactly the cap is fine.
	pad := maxBodyBytes - len(okBody)
	body := okBody + strings.Repeat(" ", pad)
	if len(body) != maxBodyBytes {
		t.Fatalf("test setup: body is %d bytes", len(body))
	}
	resp, tb = fakeResp(200, nil, bytes.NewReader([]byte(body)))
	var out chargeT
	if _, err = readResponse(testCall, resp, &out); err != nil {
		t.Fatalf("exactly the cap: %v", err)
	}
	if out.ID != "ch_1" || out.Amount.Value != 6896 {
		t.Errorf("out = %+v", out)
	}
	if tb.closes != 1 {
		t.Errorf("closes = %d, want 1", tb.closes)
	}
}

func TestReadResponseReadError(t *testing.T) {
	boom := errors.New("connection reset")
	resp, tb := fakeResp(200, reqIDHeader("req_r"), &failingReader{data: `{"id":`, err: boom})
	last, err := readResponse(testCall, resp, new(chargeT))
	if last != nil {
		t.Errorf("last = %+v, want nil", last)
	}
	e, ok := errors.AsType[*DecodeError](err)
	if !ok {
		t.Fatalf("err = %T %v, want *DecodeError", err, err)
	}
	if !errors.Is(err, boom) || e.Err != boom {
		t.Errorf("err does not wrap the read error: %#v", e)
	}
	if e.Op != "Charges.Create" || e.RequestID != "req_r" {
		t.Errorf("Op=%q RequestID=%q", e.Op, e.RequestID)
	}
	if tb.closes != 1 {
		t.Errorf("closes = %d, want 1", tb.closes)
	}
}

func TestReadResponseUnknownFieldsIgnored(t *testing.T) {
	body := `{"id":"ch_1","new_field":1,"amount":{"value":6896,"currency":"usd","extra":{"a":[1]}},"livemode":"true"}`
	resp, _ := fakeResp(200, nil, strings.NewReader(body))
	var out chargeT
	if _, err := readResponse(testCall, resp, &out); err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	want := chargeT{ID: "ch_1", Amount: Amount{Value: 6896, Currency: CurrencyUSD}, Livemode: true}
	if out != want {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestReadResponseOverTheWire(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "req_wire")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, okBody)
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var out chargeT
	last, err := readResponse(testCall, resp, &out)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if last == nil || last.RequestID != "req_wire" || last.StatusCode != 200 {
		t.Fatalf("last = %+v", last)
	}
	if out.ID != "ch_1" || out.Amount.Value != 6896 || out.Amount.Currency != CurrencyUSD {
		t.Errorf("out = %+v", out)
	}
	// The body is closed: a further read must fail.
	if _, err := resp.Body.Read(make([]byte, 1)); err == nil {
		t.Error("body still readable after readResponse")
	}
}
