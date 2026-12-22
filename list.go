package payonify

import (
	"context"
	"errors"
	"iter"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

// ListParams is the cursor paging every list endpoint accepts.

type ListParams struct {
	First  int
	Last   int
	After  string
	Before string
}

// validate collects every problem, including combinations the API would silently ignore.
func (p ListParams) validate() []Problem {
	var out []Problem
	for _, f := range []struct {
		name string
		n    int
	}{{"first", p.First}, {"last", p.Last}} {
		if f.n != 0 && (f.n < 1 || f.n > 100) {
			out = append(out, Problem{Param: f.name, Rule: "must be between 1 and 100", Got: strconv.Itoa(f.n)})
		}
	}
	if p.First != 0 && p.Last != 0 {
		out = append(out, Problem{Param: "last", Rule: "cannot be combined with first"})
	}
	if p.After != "" && p.Before != "" {
		out = append(out, Problem{Param: "before", Rule: "cannot be combined with after"})
	}
	if p.After != "" && p.Last != 0 {
		out = append(out, Problem{Param: "after", Rule: "pages forward, so it cannot be combined with last"})
	}
	if p.Before != "" && p.First != 0 {
		out = append(out, Problem{Param: "before", Rule: "pages backward, so it cannot be combined with first"})
	}
	return out
}

// values returns the query parameters for the set fields only.
func (p ListParams) values() url.Values {
	v := url.Values{}
	if p.First != 0 {
		v.Set("first", strconv.Itoa(p.First))
	}
	if p.Last != 0 {
		v.Set("last", strconv.Itoa(p.Last))
	}
	if p.After != "" {
		v.Set("after", p.After)
	}
	if p.Before != "" {
		v.Set("before", p.Before)
	}
	return v
}

// Paging describes where a page sits in the list. A null cursor decodes to "".

type Paging struct {
	HasPreviousPage bool   `json:"has_previous_page"`
	HasNextPage     bool   `json:"has_next_page"`
	StartCursor     string `json:"start_cursor"`
	EndCursor       string `json:"end_cursor"`
	PageSize        int64  `json:"page_size"`
}

// List is one page of results.
type List[T any] struct {
	Object       string        `json:"object"`
	Data         []T           `json:"data"`
	Paging       Paging        `json:"paging"`
	LastResponse *LastResponse `json:"-"`
}

// missing refuses an answer that is not a list at all, which would otherwise read as an empty one.
func (l *List[T]) missing() *DecodeError {
	if l.Object == "" && l.Data == nil {
		return &DecodeError{Field: "data", Want: "a list", Got: "nothing", Err: errors.New("data is missing")}
	}
	return nil
}

const allPageSize = "100"

// listPage fetches one page and decodes it. Errors come back as request gave them.
func listPage[T any](c *Client, ctx context.Context, op, path string, values url.Values, opts []RequestOption) (*List[T], error) {
	var out List[T]
	last, err := c.request(ctx, op, http.MethodGet, path, values, nil, &out, opts)
	if err != nil {
		return nil, err
	}
	out.LastResponse = last
	return &out, nil
}

// walkAll is the shared walker behind every All method. It checks and snapshots at the call, and sends
// nothing until the loop starts. Each range walks again from page 1.
//
// own holds the params' own validate() problems and values their values(). Elements are pointers into each
// page's slice, so each is distinct.
func walkAll[T any](c *Client, ctx context.Context, op, path string, lp ListParams, own []Problem, values url.Values, opts []RequestOption) iter.Seq2[*T, error] {
	const forward = "All pages forward only; use List to page backward"
	problems := slices.Clone(own)
	if lp.Last != 0 {
		problems = append(problems, Problem{Param: "last", Rule: forward})
	}
	if lp.Before != "" {
		problems = append(problems, Problem{Param: "before", Rule: forward})
	}
	base := maps.Clone(values)
	if lp.First == 0 {
		base.Set("first", allPageSize)
	}
	after := lp.After
	opts = slices.Clone(opts)
	return func(yield func(*T, error) bool) {
		if len(problems) > 0 {
			yield(nil, &ValidationError{Op: op, Problems: slices.Clone(problems)})
			return
		}
		q := maps.Clone(base)
		sent := after
		items := 0
		for page := 1; ; page++ {
			var out List[T]
			last, err := c.request(ctx, op, http.MethodGet, path, q, nil, &out, opts)
			if err != nil {
				yield(nil, err)
				return
			}
			for i := range out.Data {
				items++
				if !yield(&out.Data[i], nil) {
					return
				}
			}
			if !out.Paging.HasNextPage {
				return
			}
			end := out.Paging.EndCursor
			var reason PagingReason
			switch {
			case end == "":
				reason = PagingCursorMissing
			case end == sent:
				reason = PagingCursorRepeated
			}
			if reason != 0 {
				yield(nil, &PagingError{Op: op, Page: page, Items: items, Reason: reason, RequestID: last.RequestID})
				return
			}
			q.Set("after", end)
			sent = end
		}
	}
}
