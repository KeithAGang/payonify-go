package payonify

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestListParamsValidate(t *testing.T) {
	rng := "must be between 1 and 100"
	tests := []struct {
		name string
		p    ListParams
		want []Problem
	}{
		{"zero", ListParams{}, nil},
		{"first 1", ListParams{First: 1}, nil},
		{"first 100", ListParams{First: 100}, nil},
		{"first 0 is unset", ListParams{First: 0, After: "c"}, nil},
		{"first 101", ListParams{First: 101}, []Problem{{Param: "first", Rule: rng, Got: "101"}}},
		{"first -1", ListParams{First: -1}, []Problem{{Param: "first", Rule: rng, Got: "-1"}}},
		{"last 1", ListParams{Last: 1}, nil},
		{"last 100", ListParams{Last: 100}, nil},
		{"last 101", ListParams{Last: 101}, []Problem{{Param: "last", Rule: rng, Got: "101"}}},
		{"last -1", ListParams{Last: -1}, []Problem{{Param: "last", Rule: rng, Got: "-1"}}},
		{"first with last", ListParams{First: 5, Last: 5}, []Problem{{Param: "last", Rule: "cannot be combined with first"}}},
		{"after with before", ListParams{After: "a", Before: "b"}, []Problem{{Param: "before", Rule: "cannot be combined with after"}}},
		{"after with last", ListParams{After: "a", Last: 5}, []Problem{{Param: "after", Rule: "pages forward, so it cannot be combined with last"}}},
		{"before with first", ListParams{Before: "b", First: 5}, []Problem{{Param: "before", Rule: "pages backward, so it cannot be combined with first"}}},
		{"after alone", ListParams{After: "a"}, nil},
		{"before alone", ListParams{Before: "b"}, nil},
		{"after with first", ListParams{After: "a", First: 10}, nil},
		{"before with last", ListParams{Before: "b", Last: 10}, nil},
		{"every rule", ListParams{First: 101, Last: 101, After: "a", Before: "b"}, []Problem{
			{Param: "first", Rule: rng, Got: "101"},
			{Param: "last", Rule: rng, Got: "101"},
			{Param: "last", Rule: "cannot be combined with first"},
			{Param: "before", Rule: "cannot be combined with after"},
			{Param: "after", Rule: "pages forward, so it cannot be combined with last"},
			{Param: "before", Rule: "pages backward, so it cannot be combined with first"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.p.validate()
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("validate = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestListParamsValues(t *testing.T) {
	tests := []struct {
		name string
		p    ListParams
		want string
	}{
		{"zero", ListParams{}, ""},
		{"first", ListParams{First: 25}, "first=25"},
		{"last", ListParams{Last: 7}, "last=7"},
		{"first after", ListParams{First: 10, After: "cur_2"}, "after=cur_2&first=10"},
		{"last before", ListParams{Last: 10, Before: "cur_1"}, "before=cur_1&last=10"},
		{"after only", ListParams{After: "cur_2"}, "after=cur_2"},
		{"before only", ListParams{Before: "cur_1"}, "before=cur_1"},
		{"cursor is escaped", ListParams{After: "a b&c=d"}, "after=a+b%26c%3Dd"},
		{"all four", ListParams{First: 1, Last: 2, After: "a", Before: "b"}, "after=a&before=b&first=1&last=2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := tt.p.values()
			if got := v.Encode(); got != tt.want {
				t.Errorf("Encode = %q, want %q", got, tt.want)
			}
			if tt.want == "" && len(v) != 0 {
				t.Errorf("len(values) = %d, want 0", len(v))
			}
		})
	}
}

type testItem struct {
	ID string `json:"id"`
}

func TestListDecode(t *testing.T) {
	body := `{"object":"list","data":[{"id":"ch_1"},{"id":"ch_2"}],"paging":{"has_previous_page":false,"has_next_page":true,"start_cursor":null,"end_cursor":"cur_2","page_size":2}}`
	var l List[testItem]
	if err := decodeJSON([]byte(body), &l); err != nil {
		t.Fatal(err)
	}
	if l.Object != "list" {
		t.Errorf("Object = %q", l.Object)
	}
	if !reflect.DeepEqual(l.Data, []testItem{{ID: "ch_1"}, {ID: "ch_2"}}) {
		t.Errorf("Data = %#v", l.Data)
	}
	want := Paging{HasPreviousPage: false, HasNextPage: true, StartCursor: "", EndCursor: "cur_2", PageSize: 2}
	if l.Paging != want {
		t.Errorf("Paging = %#v, want %#v", l.Paging, want)
	}
	if l.LastResponse != nil {
		t.Errorf("LastResponse = %#v, want nil", l.LastResponse)
	}
}

func TestListDecodeIgnoresLastResponseKey(t *testing.T) {
	var l List[testItem]
	if err := decodeJSON([]byte(`{"object":"list","data":[],"paging":{},"LastResponse":{"StatusCode":200}}`), &l); err != nil {
		t.Fatal(err)
	}
	if l.LastResponse != nil {
		t.Errorf("LastResponse = %#v, want nil", l.LastResponse)
	}
	if l.Data == nil || len(l.Data) != 0 {
		t.Errorf("Data = %#v, want empty non-nil", l.Data)
	}
}

// A list is a GET, so an Idempotency-Key is refused. That also proves each List passes its options on.
func TestListPassesOptions(t *testing.T) {
	ctx := context.Background()
	key := WithIdempotencyKey("key-1")
	c := testClient(t, WithHTTPClient(newFake(t)))
	calls := map[string]func() error{
		"charges":   func() error { _, err := c.Charges.List(ctx, nil, key); return err },
		"refunds":   func() error { _, err := c.Refunds.List(ctx, nil, key); return err },
		"sessions":  func() error { _, err := c.Checkout.Sessions.List(ctx, nil, key); return err },
		"payouts":   func() error { _, err := c.Payouts.List(ctx, nil, key); return err },
		"transfers": func() error { _, err := c.Transfers.List(ctx, nil, key); return err },
		"reversals": func() error { _, err := c.Reversals.List(ctx, nil, key); return err },
	}
	for name, call := range calls {
		if _, ok := errors.AsType[*ValidationError](call()); !ok {
			t.Errorf("%s: want a *ValidationError", name)
		}
	}
}
