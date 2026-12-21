package payonify

import (
	"testing"
	"time"
)

const refundStatusRule = "is not a filter value: use processing, succeeded or failed"

func TestRefundCreateParamsValidate(t *testing.T) {
	tests := []struct {
		name string
		p    RefundCreateParams
		want []Problem
	}{
		{"valid", RefundCreateParams{Charge: "ch_abc"}, nil},
		{"valid with reason and metadata", RefundCreateParams{Charge: "ch_abc", Reason: "x", Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5"}}, nil},
		{"missing charge", RefundCreateParams{}, []Problem{{Param: "charge", Rule: "is required"}}},
		{"wrong prefix", RefundCreateParams{Charge: "re_123"}, []Problem{{Param: "charge", Rule: "must start with ch_", Got: `"re_123"`}}},
		{"bare prefix", RefundCreateParams{Charge: "ch_"}, []Problem{{Param: "charge", Rule: "must have characters after ch_", Got: `"ch_"`}}},
		{"six metadata keys", RefundCreateParams{Charge: "ch_abc", Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"}},
			[]Problem{{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}},
		{"both together", RefundCreateParams{Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"}},
			[]Problem{{Param: "charge", Rule: "is required"}, {Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestRefundCreateParamsJSON(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    RefundCreateParams
		want string
	}{
		{"charge only", RefundCreateParams{Charge: "ch_1"}, `{"charge":"ch_1"}`},
		{"all", RefundCreateParams{Charge: "ch_1", Reason: "r", Metadata: Metadata{"k": "v"}}, `{"charge":"ch_1","reason":"r","metadata":{"k":"v"}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.p)
			if err != nil || string(b) != tt.want {
				t.Errorf("json = %s, %v; want %s", b, err, tt.want)
			}
		})
	}
}

func TestRefundListParamsValidate(t *testing.T) {
	d := func(y int, m int, day int) Date { return Date{y, time.Month(m), day} }
	tests := []struct {
		name string
		p    RefundListParams
		want []Problem
	}{
		{"zero", RefundListParams{}, nil},
		{"same day", RefundListParams{StartDate: d(2024, 3, 5), EndDate: d(2024, 3, 5)}, nil},
		{"usd", RefundListParams{Currency: CurrencyUSD}, nil},
		{"zwg", RefundListParams{Currency: CurrencyZWG}, nil},
		{"paging is checked", RefundListParams{ListParams: ListParams{First: 101}},
			[]Problem{{Param: "first", Rule: "must be between 1 and 100", Got: "101"}}},
		{"start after end", RefundListParams{StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"}}},
		{"bad start date", RefundListParams{StartDate: d(2024, 2, 30)},
			[]Problem{{Param: "start_date", Rule: "must be a real calendar date", Got: "2024-02-30"}}},
		{"bad end date", RefundListParams{EndDate: d(2024, 13, 1)},
			[]Problem{{Param: "end_date", Rule: "must be a real calendar date", Got: "2024-13-01"}}},
		{"bad date skips the order check", RefundListParams{StartDate: d(2024, 2, 30), EndDate: d(2024, 1, 1)},
			[]Problem{{Param: "start_date", Rule: "must be a real calendar date", Got: "2024-02-30"}}},
		{"unknown status", RefundListParams{Status: "bogus"}, []Problem{{Param: "status", Rule: refundStatusRule, Got: `"bogus"`}}},
		{"cased status", RefundListParams{Status: "Succeeded"}, []Problem{{Param: "status", Rule: refundStatusRule, Got: `"Succeeded"`}}},
		{"unknown currency", RefundListParams{Currency: "eur"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"eur"`}}},
		{"uppercase currency", RefundListParams{Currency: "USD"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"USD"`}}},
		{"everything", RefundListParams{
			ListParams: ListParams{Last: 200}, Status: "x", Currency: "y", StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5),
		}, []Problem{
			{Param: "last", Rule: "must be between 1 and 100", Got: "200"},
			{Param: "status", Rule: refundStatusRule, Got: `"x"`},
			{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"y"`},
			{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

// The contract module lists the spec's filter values; this test pins what validate accepts.
func TestRefundListFilterSet(t *testing.T) {
	for _, s := range []RefundStatus{RefundStatusProcessing, RefundStatusSucceeded, RefundStatusFailed} {
		if got := (RefundListParams{Status: s}).validate(); got != nil {
			t.Errorf("status %q refused: %#v", s, got)
		}
	}
}

func TestRefundListParamsValues(t *testing.T) {
	tests := []struct {
		name string
		p    RefundListParams
		want string
	}{
		{"zero", RefundListParams{}, ""},
		{"paging only", RefundListParams{ListParams: ListParams{First: 5, After: "c1"}}, "after=c1&first=5"},
		{"status", RefundListParams{Status: RefundStatusSucceeded}, "status=succeeded"},
		{"currency", RefundListParams{Currency: CurrencyZWG}, "currency=zwg"},
		{"start date", RefundListParams{StartDate: Date{2024, 1, 5}}, "start_date=2024-01-05"},
		{"end date", RefundListParams{EndDate: Date{2024, 12, 31}}, "end_date=2024-12-31"},
		{"all", RefundListParams{
			ListParams: ListParams{Last: 3, Before: "b"}, Status: RefundStatusFailed, Currency: CurrencyUSD,
			StartDate: Date{2024, 1, 5}, EndDate: Date{2024, 12, 31},
		}, "before=b&currency=usd&end_date=2024-12-31&last=3&start_date=2024-01-05&status=failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.values().Encode(); got != tt.want {
				t.Errorf("values = %q, want %q", got, tt.want)
			}
		})
	}
}

// The order check compares year, then month, then day; each branch decides on its own.
func TestListDateOrderAcrossYears(t *testing.T) {
	tests := []struct {
		start, end Date
		refused    bool
	}{
		{Date{2026, 1, 1}, Date{2025, 12, 31}, true},
		{Date{2025, 12, 31}, Date{2026, 1, 1}, false},
		{Date{2026, 3, 1}, Date{2026, 2, 28}, true},
		{Date{2026, 2, 2}, Date{2026, 2, 1}, true},
		{Date{2026, 2, 1}, Date{2026, 2, 1}, false},
	}
	for _, tt := range tests {
		got := RefundListParams{StartDate: tt.start, EndDate: tt.end}.validate()
		if refused := len(got) == 1 && got[0].Param == "end_date" && got[0].Rule == "must be on or after start_date"; refused != tt.refused || (!tt.refused && len(got) != 0) {
			t.Errorf("start %v end %v: problems %v, want refused=%v", tt.start, tt.end, got, tt.refused)
		}
	}
}
