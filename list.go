package payonify

import (
	"net/url"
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
	PageSize        int    `json:"page_size"`
}

// List is one page of results.
type List[T any] struct {
	Object       string        `json:"object"`
	Data         []T           `json:"data"`
	Paging       Paging        `json:"paging"`
	LastResponse *LastResponse `json:"-"`
}
