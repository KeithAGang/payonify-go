package payonify

import (
	"testing"
	"time"
)

const reversalStatusRule = "is not a filter value: use processing, succeeded or failed"

func TestReversalCreateParamsValidate(t *testing.T) {
	tests := []struct {
		name string
		p    ReversalCreateParams
		want []Problem
	}{
		{"payout", ReversalCreateParams{Payout: "po_1"}, nil},
		{"transfer", ReversalCreateParams{Transfer: "tr_1"}, nil},
		{"payout with reason", ReversalCreateParams{Payout: "po_1", Reason: "x"}, nil},
		{"neither", ReversalCreateParams{}, []Problem{{Param: "payout", Rule: "exactly one of payout or transfer is required"}}},
		{"neither, only a reason", ReversalCreateParams{Reason: "x"},
			[]Problem{{Param: "payout", Rule: "exactly one of payout or transfer is required"}}},
		{"both", ReversalCreateParams{Payout: "po_1", Transfer: "tr_1"},
			[]Problem{{Param: "transfer", Rule: "exactly one of payout or transfer is allowed, not both"}}},
		{"both, bad ids still give one problem", ReversalCreateParams{Payout: "x", Transfer: "y"},
			[]Problem{{Param: "transfer", Rule: "exactly one of payout or transfer is allowed, not both"}}},
		{"payout with a transfer ID", ReversalCreateParams{Payout: "tr_1"},
			[]Problem{{Param: "payout", Rule: "must start with po_", Got: `"tr_1"`}}},
		{"transfer with a payout ID", ReversalCreateParams{Transfer: "po_1"},
			[]Problem{{Param: "transfer", Rule: "must start with tr_", Got: `"po_1"`}}},
		{"payout prefix only", ReversalCreateParams{Payout: "po_"},
			[]Problem{{Param: "payout", Rule: "must have characters after po_", Got: `"po_"`}}},
		{"transfer prefix only", ReversalCreateParams{Transfer: "tr_"},
			[]Problem{{Param: "transfer", Rule: "must have characters after tr_", Got: `"tr_"`}}},
		{"empty transfer, no payout", ReversalCreateParams{Transfer: ""},
			[]Problem{{Param: "payout", Rule: "exactly one of payout or transfer is required"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestReversalCreateParamsJSON(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    ReversalCreateParams
		want string
	}{
		{"payout and reason", ReversalCreateParams{Payout: "po_1", Reason: "x"}, `{"payout":"po_1","reason":"x"}`},
		{"transfer", ReversalCreateParams{Transfer: "tr_1"}, `{"transfer":"tr_1"}`},
		{"both, in field order", ReversalCreateParams{Payout: "po_1", Transfer: "tr_1", Reason: "r"},
			`{"payout":"po_1","transfer":"tr_1","reason":"r"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.p)
			if err != nil || string(b) != tt.want {
				t.Errorf("json = %s, %v; want %s", b, err, tt.want)
			}
		})
	}
}

func TestReversalListParams(t *testing.T) {
	d := func(y, m, day int) Date { return Date{y, time.Month(m), day} }
	tests := []struct {
		name string
		p    ReversalListParams
		want []Problem
	}{
		{"zero", ReversalListParams{}, nil},
		{"processing", ReversalListParams{Status: ReversalStatusProcessing, Currency: CurrencyZWG}, nil},
		{"succeeded", ReversalListParams{Status: ReversalStatusSucceeded}, nil},
		{"failed", ReversalListParams{Status: ReversalStatusFailed}, nil},
		{"unknown status", ReversalListParams{Status: "bogus"}, []Problem{{Param: "status", Rule: reversalStatusRule, Got: `"bogus"`}}},
		{"paid is a payout status", ReversalListParams{Status: "paid"}, []Problem{{Param: "status", Rule: reversalStatusRule, Got: `"paid"`}}},
		{"paging is checked", ReversalListParams{ListParams: ListParams{First: 101}},
			[]Problem{{Param: "first", Rule: "must be between 1 and 100", Got: "101"}}},
		{"unknown currency", ReversalListParams{Currency: "eur"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"eur"`}}},
		{"start after end", ReversalListParams{StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestReversalListParamsValues(t *testing.T) {
	v := ReversalListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: ReversalStatusFailed, Currency: CurrencyUSD,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	}.values().Encode()
	if want := "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=failed"; v != want {
		t.Errorf("query = %q, want %q", v, want)
	}
	if v := (ReversalListParams{}).values().Encode(); v != "" {
		t.Errorf("empty params query = %q", v)
	}
}
