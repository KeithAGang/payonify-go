package payonify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func ptr(s string) *string { return &s }

// pageBody builds one list page. A nil endCursor is a JSON null.
func pageBody(ids []string, hasNext bool, endCursor *string) string {
	data := []map[string]string{}
	for _, id := range ids {
		data = append(data, map[string]string{"id": id})
	}
	b, _ := json.Marshal(map[string]any{
		"object": "list", "data": data,
		"paging": map[string]any{"has_next_page": hasNext, "end_cursor": endCursor, "page_size": len(ids)},
	})
	return string(b)
}

// script answers request n with pages[n-1] and X-Request-Id req_<n>. Past the end it answers 500.
func script(t *testing.T, pages ...string) *fakeAPI {
	return newAPI(t, func(n int, w http.ResponseWriter) {
		w.Header().Set("X-Request-Id", fmt.Sprintf("req_%d", n))
		if n > len(pages) {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, `{"error":{"type":"api_error","code":"internal_error","message":"past the script"}}`)
			return
		}
		_, _ = io.WriteString(w, pages[n-1])
	})
}

func enc(kv ...string) string {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v.Encode()
}

func queries(f *fakeAPI) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.reqs {
		out = append(out, r.query)
	}
	return out
}

func wantQueries(t *testing.T, f *fakeAPI, want ...string) {
	t.Helper()
	if got := queries(f); !reflect.DeepEqual(got, want) {
		t.Errorf("queries = %q, want %q", got, want)
	}
}

type item struct {
	id  string
	err error
}

func drain[T any](seq iter.Seq2[*T, error], id func(*T) string) []item {
	var out []item
	for v, err := range seq {
		if err != nil {
			out = append(out, item{err: err})
			continue
		}
		out = append(out, item{id: id(v)})
	}
	return out
}

func chargeID(c *Charge) string { return c.ID }

func ids(its []item) []string {
	var out []string
	for _, i := range its {
		if i.err == nil {
			out = append(out, i.id)
		}
	}
	return out
}

func errsOf(its []item) []error {
	var out []error
	for _, i := range its {
		if i.err != nil {
			out = append(out, i.err)
		}
	}
	return out
}

func threePages(t *testing.T) *fakeAPI {
	return script(t,
		pageBody([]string{"ch_1", "ch_2"}, true, ptr("c1")),
		pageBody([]string{"ch_3", "ch_4"}, true, ptr("c2")),
		pageBody([]string{"ch_5"}, false, ptr("c3")))
}

func TestAllWalksThreePages(t *testing.T) {
	f := threePages(t)
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), nil), chargeID)
	if got := ids(its); !reflect.DeepEqual(got, []string{"ch_1", "ch_2", "ch_3", "ch_4", "ch_5"}) || len(errsOf(its)) != 0 {
		t.Fatalf("items = %+v", its)
	}
	wantQueries(t, f, enc("first", "100"), enc("after", "c1", "first", "100"), enc("after", "c2", "first", "100"))
	for _, r := range f.reqs {
		if r.method != "GET" || r.path != "/v1/charges" {
			t.Errorf("request = %s %s", r.method, r.path)
		}
	}
}

func TestAllFiltersAndFirstOnEveryPage(t *testing.T) {
	f := threePages(t)
	c := svcClient(t, f)
	p := &ChargeListParams{ListParams: ListParams{First: 5}, Status: ChargeStatusSucceeded, Currency: CurrencyUSD}
	drain(c.Charges.All(context.Background(), p), chargeID)
	wantQueries(t, f,
		enc("currency", "usd", "first", "5", "status", "succeeded"),
		enc("after", "c1", "currency", "usd", "first", "5", "status", "succeeded"),
		enc("after", "c2", "currency", "usd", "first", "5", "status", "succeeded"))
}

func TestAllCallerAfter(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, true, ptr("c1")), pageBody([]string{"ch_2"}, false, nil))
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), &ChargeListParams{ListParams: ListParams{After: "cur_x"}}), chargeID)
	if len(errsOf(its)) != 0 || len(ids(its)) != 2 {
		t.Fatalf("items = %+v", its)
	}
	wantQueries(t, f, enc("after", "cur_x", "first", "100"), enc("after", "c1", "first", "100"))
}

func TestAllPointersDistinct(t *testing.T) {
	f := threePages(t)
	c := svcClient(t, f)
	var kept []*Charge
	for ch, err := range c.Charges.All(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		kept = append(kept, ch)
	}
	want := []string{"ch_1", "ch_2", "ch_3", "ch_4", "ch_5"}
	for i, ch := range kept {
		if ch.ID != want[i] {
			t.Errorf("kept[%d].ID = %q, want %q", i, ch.ID, want[i])
		}
		if ch.LastResponse != nil {
			t.Errorf("kept[%d].LastResponse = %+v, want nil", i, ch.LastResponse)
		}
		for j := range kept[:i] {
			if kept[j] == ch {
				t.Errorf("pointers %d and %d are the same", j, i)
			}
		}
	}
}

func TestAllStopsWhenNoNextPage(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, false, ptr("c1")))
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), nil), chargeID)
	if len(its) != 1 || its[0].err != nil {
		t.Fatalf("items = %+v", its)
	}
	wantQueries(t, f, enc("first", "100"))
}

func TestAllEmptyLastPage(t *testing.T) {
	f := script(t, pageBody(nil, false, nil))
	c := svcClient(t, f)
	if its := drain(c.Charges.All(context.Background(), nil), chargeID); len(its) != 0 {
		t.Fatalf("items = %+v", its)
	}
	wantQueries(t, f, enc("first", "100"))
}

func TestAllFollowsEmptyMiddlePage(t *testing.T) {
	f := script(t,
		pageBody([]string{"ch_1"}, true, ptr("c1")),
		pageBody(nil, true, ptr("c2")),
		pageBody([]string{"ch_2"}, false, ptr("c3")))
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), nil), chargeID)
	if got := ids(its); !reflect.DeepEqual(got, []string{"ch_1", "ch_2"}) || len(errsOf(its)) != 0 {
		t.Fatalf("items = %+v", its)
	}
	wantQueries(t, f, enc("first", "100"), enc("after", "c1", "first", "100"), enc("after", "c2", "first", "100"))
}

func TestAllBrokenCursor(t *testing.T) {
	tests := []struct {
		name   string
		params *ChargeListParams
		pages  []string
		want   PagingError
		items  []string
		reqs   []string
	}{
		{"missing null", nil,
			[]string{pageBody([]string{"ch_1", "ch_2"}, true, ptr("c1")), pageBody([]string{"ch_3"}, true, nil)},
			PagingError{Op: "Charges.All", Page: 2, Items: 3, Reason: PagingCursorMissing, RequestID: "req_2"},
			[]string{"ch_1", "ch_2", "ch_3"}, []string{enc("first", "100"), enc("after", "c1", "first", "100")}},
		{"missing empty", nil,
			[]string{pageBody([]string{"ch_1", "ch_2"}, true, ptr("c1")), pageBody([]string{"ch_3"}, true, ptr(""))},
			PagingError{Op: "Charges.All", Page: 2, Items: 3, Reason: PagingCursorMissing, RequestID: "req_2"},
			[]string{"ch_1", "ch_2", "ch_3"}, []string{enc("first", "100"), enc("after", "c1", "first", "100")}},
		{"repeated on page 2", nil,
			[]string{pageBody([]string{"ch_1"}, true, ptr("c1")), pageBody([]string{"ch_2"}, true, ptr("c1"))},
			PagingError{Op: "Charges.All", Page: 2, Items: 2, Reason: PagingCursorRepeated, RequestID: "req_2"},
			[]string{"ch_1", "ch_2"}, []string{enc("first", "100"), enc("after", "c1", "first", "100")}},
		{"repeated on page 1", &ChargeListParams{ListParams: ListParams{After: "cur_x"}},
			[]string{pageBody([]string{"ch_1"}, true, ptr("cur_x"))},
			PagingError{Op: "Charges.All", Page: 1, Items: 1, Reason: PagingCursorRepeated, RequestID: "req_1"},
			[]string{"ch_1"}, []string{enc("after", "cur_x", "first", "100")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := script(t, tc.pages...)
			c := svcClient(t, f)
			its := drain(c.Charges.All(context.Background(), tc.params), chargeID)
			if got := ids(its); !reflect.DeepEqual(got, tc.items) {
				t.Errorf("items = %v, want %v", got, tc.items)
			}
			errs := errsOf(its)
			if len(errs) != 1 || its[len(its)-1].err == nil {
				t.Fatalf("want exactly one error, last; got %+v", its)
			}
			pe, ok := errors.AsType[*PagingError](errs[0])
			if !ok || *pe != tc.want {
				t.Fatalf("err = %#v, want %+v", errs[0], tc.want)
			}
			if !errors.Is(errs[0], ErrBrokenCursor) {
				t.Error("errors.Is(err, ErrBrokenCursor) is false")
			}
			wantQueries(t, f, tc.reqs...)
		})
	}
}

func TestErrBrokenCursorIs(t *testing.T) {
	if errors.Is(&Error{Op: "x", HTTPStatus: 500}, ErrBrokenCursor) {
		t.Error("an *Error matches ErrBrokenCursor")
	}
	pe := &PagingError{Op: "Charges.All", Page: 1}
	if !errors.Is(fmt.Errorf("w: %w", pe), ErrBrokenCursor) {
		t.Error("wrapped PagingError does not match ErrBrokenCursor")
	}
	if errors.Is(pe, errors.New("payonify: broken paging cursor")) {
		t.Error("matches an unrelated error with the same text")
	}
	if errors.Unwrap(pe) != nil {
		t.Error("PagingError has an Unwrap")
	}
}

func TestAllServerError(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, true, ptr("c1")))
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), nil), chargeID)
	if len(its) != 2 || its[0].id != "ch_1" || its[1].err == nil {
		t.Fatalf("items = %+v", its)
	}
	e, ok := its[1].err.(*Error)
	if !ok || e.Op != "Charges.All" || e.HTTPStatus != 500 {
		t.Fatalf("err = %#v", its[1].err)
	}
	if f.count() != 2 {
		t.Errorf("requests = %d, want 2", f.count())
	}
}

func TestAllFirstPageValidationFromServer(t *testing.T) {
	f := serve(t, 422, `{"error":{"type":"invalid_request_error","code":"parameter_invalid","message":"bad","param":"first"}}`)
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), nil), chargeID)
	if len(its) != 1 || !IsCode(its[0].err, CodeParameterInvalid) {
		t.Fatalf("items = %+v", its)
	}
	if e, _ := its[0].err.(*Error); e == nil || e.Op != "Charges.All" {
		t.Errorf("err = %#v", its[0].err)
	}
	if f.count() != 1 {
		t.Errorf("requests = %d, want 1", f.count())
	}
}

func TestAllDecodeError(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, true, ptr("c1")), "not json")
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), nil), chargeID)
	if len(its) != 2 {
		t.Fatalf("items = %+v", its)
	}
	de, ok := its[1].err.(*DecodeError)
	if !ok || de.Op != "Charges.All" {
		t.Fatalf("err = %#v", its[1].err)
	}
	if f.count() != 2 {
		t.Errorf("requests = %d, want 2", f.count())
	}
}

func TestAllCancelInLoop(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, true, ptr("c1")), pageBody([]string{"ch_2"}, false, nil))
	c := svcClient(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []item
	for ch, err := range c.Charges.All(ctx, nil) {
		if err != nil {
			got = append(got, item{err: err})
			continue
		}
		got = append(got, item{id: ch.ID})
		cancel()
	}
	if len(got) != 2 || got[0].id != "ch_1" || got[1].err == nil {
		t.Fatalf("items = %+v", got)
	}
	te, ok := got[1].err.(*TransportError)
	if !ok || te.Op != "Charges.All" || te.Kind != TransportCanceled || !errors.Is(got[1].err, context.Canceled) {
		t.Fatalf("err = %#v", got[1].err)
	}
	if f.count() != 1 {
		t.Errorf("requests = %d, want exactly 1", f.count())
	}
}

func TestAllValidation(t *testing.T) {
	tests := []struct {
		name string
		p    *ChargeListParams
		want []Problem
	}{
		{"last", &ChargeListParams{ListParams: ListParams{Last: 5}},
			[]Problem{{Param: "last", Rule: "All pages forward only; use List to page backward"}}},
		{"before", &ChargeListParams{ListParams: ListParams{Before: "c"}},
			[]Problem{{Param: "before", Rule: "All pages forward only; use List to page backward"}}},
		{"first and last", &ChargeListParams{ListParams: ListParams{First: 5, Last: 5}},
			[]Problem{{Param: "last", Rule: "cannot be combined with first"},
				{Param: "last", Rule: "All pages forward only; use List to page backward"}}},
		{"filter first", &ChargeListParams{ListParams: ListParams{Last: 5, Before: "c"}, Status: "bogus"},
			append((&ChargeListParams{Status: "bogus"}).validate(),
				Problem{Param: "last", Rule: "All pages forward only; use List to page backward"},
				Problem{Param: "before", Rule: "All pages forward only; use List to page backward"})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, 200, `{}`)
			c := svcClient(t, f)
			its := drain(c.Charges.All(context.Background(), tc.p), chargeID)
			if len(its) != 1 {
				t.Fatalf("items = %+v", its)
			}
			ve, ok := its[0].err.(*ValidationError)
			if !ok || ve.Op != "Charges.All" || !reflect.DeepEqual(ve.Problems, tc.want) {
				t.Fatalf("err = %#v, want problems %+v", its[0].err, tc.want)
			}
			if f.count() != 0 {
				t.Errorf("requests = %d, want 0", f.count())
			}
		})
	}
}

func TestAllValidationEveryRange(t *testing.T) {
	f := serve(t, 200, `{}`)
	c := svcClient(t, f)
	seq := c.Charges.All(context.Background(), &ChargeListParams{ListParams: ListParams{Last: 5}})
	for range 2 {
		its := drain(seq, chargeID)
		if len(its) != 1 || its[0].err == nil {
			t.Fatalf("items = %+v", its)
		}
	}
	if f.count() != 0 {
		t.Errorf("requests = %d", f.count())
	}
}

func TestAllLazy(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, false, nil))
	c := svcClient(t, f)
	_ = c.Charges.All(context.Background(), nil)
	if f.count() != 0 {
		t.Errorf("All without ranging sent %d requests", f.count())
	}
}

func TestAllSnapshotsParams(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, false, nil))
	c := svcClient(t, f)
	p := &ChargeListParams{Status: ChargeStatusSucceeded}
	seq := c.Charges.All(context.Background(), p)
	p.Status = ChargeStatusFailed
	p.First = 7
	p.Last = 3 // would be refused if it were read at range time
	drain(seq, chargeID)
	wantQueries(t, f, enc("first", "100", "status", "succeeded"))
}

func TestAllRangeTwice(t *testing.T) {
	two := []string{pageBody([]string{"ch_1"}, true, ptr("c1")), pageBody([]string{"ch_2"}, false, nil)}
	f := script(t, append(two, two...)...)
	c := svcClient(t, f)
	seq := c.Charges.All(context.Background(), nil)
	for range 2 {
		if got := ids(drain(seq, chargeID)); !reflect.DeepEqual(got, []string{"ch_1", "ch_2"}) {
			t.Fatalf("items = %v", got)
		}
	}
	wantQueries(t, f, enc("first", "100"), enc("after", "c1", "first", "100"), enc("first", "100"), enc("after", "c1", "first", "100"))
}

func TestAllLeavesParamsAlone(t *testing.T) {
	f := threePages(t)
	c := svcClient(t, f)
	p := &ChargeListParams{Status: ChargeStatusSucceeded}
	drain(c.Charges.All(context.Background(), p), chargeID)
	if !reflect.DeepEqual(*p, ChargeListParams{Status: ChargeStatusSucceeded}) {
		t.Errorf("params changed: %+v", *p)
	}
}

func TestAllBreak(t *testing.T) {
	t.Run("mid page", func(t *testing.T) {
		f := script(t, pageBody([]string{"ch_1", "ch_2"}, true, ptr("c1")), pageBody([]string{"ch_3"}, false, nil))
		c := svcClient(t, f)
		for ch, err := range c.Charges.All(context.Background(), nil) {
			if err != nil || ch.ID != "ch_1" {
				t.Fatalf("got %v, %v", ch, err)
			}
			break
		}
		if f.count() != 1 {
			t.Errorf("requests = %d, want 1", f.count())
		}
	})
	t.Run("last item of page 1", func(t *testing.T) {
		f := script(t, pageBody([]string{"ch_1", "ch_2"}, true, ptr("c1")), pageBody([]string{"ch_3"}, false, nil))
		c := svcClient(t, f)
		n := 0
		for _, err := range c.Charges.All(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			if n++; n == 2 {
				break
			}
		}
		if f.count() != 1 {
			t.Errorf("requests = %d, want 1", f.count())
		}
	})
	t.Run("in the error branch", func(t *testing.T) {
		f := script(t, pageBody([]string{"ch_1"}, true, ptr("c1")))
		c := svcClient(t, f)
		errsSeen := 0
		for _, err := range c.Charges.All(context.Background(), nil) {
			if err != nil {
				errsSeen++
				break
			}
		}
		if errsSeen != 1 || f.count() != 2 {
			t.Errorf("errors = %d, requests = %d", errsSeen, f.count())
		}
	})
	t.Run("on a paging error", func(t *testing.T) {
		f := script(t, pageBody([]string{"ch_1"}, true, nil))
		c := svcClient(t, f)
		for _, err := range c.Charges.All(context.Background(), nil) {
			if err != nil {
				break
			}
		}
		if f.count() != 1 {
			t.Errorf("requests = %d", f.count())
		}
	})
}

func TestAllNilParams(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, false, nil))
	c := svcClient(t, f)
	if got := ids(drain(c.Charges.All(context.Background(), nil), chargeID)); len(got) != 1 {
		t.Fatalf("items = %v", got)
	}
	wantQueries(t, f, enc("first", "100"))
}

func TestAllEveryService(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		op, path string
		run      func(c *Client) []item
	}{
		{"Charges.All", "/charges", func(c *Client) []item { return drain(c.Charges.All(ctx, nil), func(v *Charge) string { return v.ID }) }},
		{"Refunds.All", "/refunds", func(c *Client) []item { return drain(c.Refunds.All(ctx, nil), func(v *Refund) string { return v.ID }) }},
		{"Checkout.Sessions.All", "/checkout/sessions", func(c *Client) []item {
			return drain(c.Checkout.Sessions.All(ctx, nil), func(v *CheckoutSession) string { return v.ID })
		}},
		{"Payouts.All", "/payouts", func(c *Client) []item { return drain(c.Payouts.All(ctx, nil), func(v *Payout) string { return v.ID }) }},
		{"Transfers.All", "/transfers", func(c *Client) []item {
			return drain(c.Transfers.All(ctx, nil), func(v *Transfer) string { return v.ID })
		}},
		{"Reversals.All", "/reversals", func(c *Client) []item {
			return drain(c.Reversals.All(ctx, nil), func(v *Reversal) string { return v.ID })
		}},
	}
	for _, tc := range tests {
		t.Run(tc.op, func(t *testing.T) {
			f := script(t, pageBody([]string{"a_1", "a_2"}, true, ptr("c1")), pageBody([]string{"a_3"}, false, nil))
			c := svcClient(t, f)
			its := tc.run(c)
			if got := ids(its); !reflect.DeepEqual(got, []string{"a_1", "a_2", "a_3"}) || len(errsOf(its)) != 0 {
				t.Fatalf("items = %+v", its)
			}
			wantQueries(t, f, enc("first", "100"), enc("after", "c1", "first", "100"))
			for _, r := range f.reqs {
				if r.path != "/v1"+tc.path {
					t.Errorf("path = %s, want /v1%s", r.path, tc.path)
				}
			}
			// A 500 on page 2.
			g := script(t, pageBody([]string{"a_1"}, true, ptr("c1")))
			its = tc.run(svcClient(t, g))
			errs := errsOf(its)
			if len(errs) != 1 {
				t.Fatalf("items = %+v", its)
			}
			if e, ok := errs[0].(*Error); !ok || e.Op != tc.op {
				t.Errorf("err = %#v, want Op %s", errs[0], tc.op)
			}
			// A refused Last.
			ve := func() error {
				h := serve(t, 200, `{}`)
				c := svcClient(t, h)
				var seq []item
				switch tc.op {
				case "Charges.All":
					seq = drain(c.Charges.All(ctx, &ChargeListParams{ListParams: ListParams{Last: 1}}), chargeID)
				case "Refunds.All":
					seq = drain(c.Refunds.All(ctx, &RefundListParams{ListParams: ListParams{Last: 1}}), func(v *Refund) string { return v.ID })
				case "Checkout.Sessions.All":
					seq = drain(c.Checkout.Sessions.All(ctx, &CheckoutSessionListParams{ListParams: ListParams{Last: 1}}), func(v *CheckoutSession) string { return v.ID })
				case "Payouts.All":
					seq = drain(c.Payouts.All(ctx, &PayoutListParams{ListParams: ListParams{Last: 1}}), func(v *Payout) string { return v.ID })
				case "Transfers.All":
					seq = drain(c.Transfers.All(ctx, &TransferListParams{ListParams: ListParams{Last: 1}}), func(v *Transfer) string { return v.ID })
				case "Reversals.All":
					seq = drain(c.Reversals.All(ctx, &ReversalListParams{ListParams: ListParams{Last: 1}}), func(v *Reversal) string { return v.ID })
				}
				if h.count() != 0 || len(seq) != 1 {
					t.Errorf("requests = %d, items = %+v", h.count(), seq)
					return nil
				}
				return seq[0].err
			}()
			if v, ok := ve.(*ValidationError); !ok || v.Op != tc.op {
				t.Errorf("refusal = %#v, want a ValidationError with Op %s", ve, tc.op)
			}
		})
	}
}

func TestPagingReasonString(t *testing.T) {
	for r, want := range map[PagingReason]string{
		PagingCursorMissing:  "has_next_page is true but end_cursor is null",
		PagingCursorRepeated: "end_cursor is the cursor that was just sent",
		PagingReason(99):     "unknown",
	} {
		if got := r.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", int(r), got, want)
		}
	}
}

func TestPagingErrorMessage(t *testing.T) {
	e := &PagingError{Op: "Charges.All", Page: 3, Items: 250, Reason: PagingCursorMissing, RequestID: "req_abc"}
	want := "payonify: Charges.All: broken cursor on page 3: has_next_page is true but end_cursor is null"
	if e.Error() != want {
		t.Errorf("Error() = %q, want %q", e.Error(), want)
	}
}

func TestNoLeakCursorInPagingError(t *testing.T) {
	const canary = "cur_SECRETCANARY"
	f := script(t, pageBody([]string{"ch_1"}, true, ptr(canary)))
	c := svcClient(t, f)
	its := drain(c.Charges.All(context.Background(), &ChargeListParams{ListParams: ListParams{After: canary}}), chargeID)
	errs := errsOf(its)
	if len(errs) != 1 {
		t.Fatalf("items = %+v", its)
	}
	if pe, ok := errors.AsType[*PagingError](errs[0]); !ok || pe.Reason != PagingCursorRepeated {
		t.Fatalf("err = %#v", errs[0])
	}
	for name, err := range map[string]error{"direct": errs[0], "wrapped": fmt.Errorf("x: %w", errs[0])} {
		var outs []string
		for _, fm := range []string{"%v", "%+v", "%#v", "%q", "%s"} {
			outs = append(outs, fmt.Sprintf(fm, err))
		}
		var tb, jb bytes.Buffer
		slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
		slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", err)
		outs = append(outs, tb.String(), jb.String())
		for i, o := range outs {
			if strings.Contains(o, canary) {
				t.Errorf("%s output %d leaks the cursor: %s", name, i, o)
			}
		}
	}
}

func TestAllCancelledBeforeStart(t *testing.T) {
	f := script(t, pageBody([]string{"ch_1"}, false, nil))
	c := svcClient(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	its := drain(c.Charges.All(ctx, nil), chargeID)
	if len(its) != 1 {
		t.Fatalf("items = %+v", its)
	}
	te, ok := its[0].err.(*TransportError)
	if !ok || te.Kind != TransportCanceled || !errors.Is(its[0].err, context.Canceled) || f.count() != 0 {
		t.Errorf("err = %#v, requests = %d", its[0].err, f.count())
	}
}
