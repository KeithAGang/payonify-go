package payonify

import (
	"strings"
	"testing"
	"time"
)

const payoutStatusRule = "is not a filter value: use pending, paid or failed"

func TestPayoutCreateParamsValidate(t *testing.T) {
	dest := EcoCashDestination("772111111")
	six := Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"}
	amountProblem := Problem{Param: "amount", Rule: "must be at least 1", Got: "0", Hint: "amounts are in minor units: 100 is 1.00"}
	tests := []struct {
		name string
		p    PayoutCreateParams
		want []Problem
	}{
		{"valid", PayoutCreateParams{Amount: 5000, Currency: CurrencyUSD, Destination: dest}, nil},
		{"valid full", PayoutCreateParams{Amount: 1, Currency: CurrencyZWG, Description: strings.Repeat("é", 150),
			Metadata: Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5"}, Destination: dest}, nil},
		{"amount zero", PayoutCreateParams{Currency: CurrencyUSD, Destination: dest}, []Problem{amountProblem}},
		{"amount negative", PayoutCreateParams{Amount: -5, Currency: CurrencyUSD, Destination: dest},
			[]Problem{{Param: "amount", Rule: "must be at least 1", Got: "-5", Hint: "amounts are in minor units: 100 is 1.00"}}},
		{"no currency", PayoutCreateParams{Amount: 5, Destination: dest}, []Problem{{Param: "currency", Rule: "is required"}}},
		{"description 151", PayoutCreateParams{Amount: 5, Currency: CurrencyUSD, Description: strings.Repeat("é", 151), Destination: dest},
			[]Problem{{Param: "description", Rule: "must be at most 150 characters", Got: "151 characters"}}},
		{"six metadata keys", PayoutCreateParams{Amount: 5, Currency: CurrencyUSD, Metadata: six, Destination: dest},
			[]Problem{{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}},
		{"no destination", PayoutCreateParams{Amount: 5, Currency: CurrencyUSD},
			[]Problem{{Param: "destination", Rule: "is required"}}},
		{"bad number", PayoutCreateParams{Amount: 5, Currency: CurrencyUSD, Destination: EcoCashDestination("12345")},
			[]Problem{{Param: "destination.mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"12345"`, Hint: numberHint}}},
		{"everything, in field order", PayoutCreateParams{Description: strings.Repeat("x", 151), Metadata: six},
			[]Problem{amountProblem, {Param: "currency", Rule: "is required"},
				{Param: "description", Rule: "must be at most 150 characters", Got: "151 characters"},
				{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"},
				{Param: "destination", Rule: "is required"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestPayoutCreateParamsJSON(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    PayoutCreateParams
		want string
	}{
		{"minimal", PayoutCreateParams{Amount: 5000, Currency: CurrencyUSD, Destination: EcoCashDestination("0772111111")},
			`{"amount":5000,"currency":"usd","destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}`},
		{"all", PayoutCreateParams{Amount: 1, Currency: CurrencyZWG, Description: "d", Metadata: Metadata{"k": "v"}, Destination: EcoCashDestination("772111112")},
			`{"amount":1,"currency":"zwg","description":"d","metadata":{"k":"v"},"destination":{"mobile_money":{"ecocash":{"mobile_number":"772111112"}}}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.p)
			if err != nil || string(b) != tt.want {
				t.Errorf("json = %s, %v; want %s", b, err, tt.want)
			}
		})
	}
}

func TestPayoutValidateParams(t *testing.T) {
	b, err := encodeJSON(PayoutValidateParams{Destination: EcoCashDestination("772111111")})
	const want = `{"destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}`
	if err != nil || string(b) != want {
		t.Errorf("json = %s, %v; want %s", b, err, want)
	}
	problemsEqual(t, PayoutValidateParams{}.validate(), []Problem{{Param: "destination", Rule: "is required"}})
	problemsEqual(t, PayoutValidateParams{Destination: EcoCashDestination("1")}.validate(),
		[]Problem{{Param: "destination.mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"1"`, Hint: numberHint}})
	problemsEqual(t, PayoutValidateParams{Destination: EcoCashDestination("772111111")}.validate(), nil)
}

func TestPayoutListParamsValidate(t *testing.T) {
	d := func(y, m, day int) Date { return Date{y, time.Month(m), day} }
	tests := []struct {
		name string
		p    PayoutListParams
		want []Problem
	}{
		{"zero", PayoutListParams{}, nil},
		{"every status", PayoutListParams{Status: PayoutStatusPaid, Currency: CurrencyZWG}, nil},
		{"pending", PayoutListParams{Status: PayoutStatusPending}, nil},
		{"failed", PayoutListParams{Status: PayoutStatusFailed}, nil},
		{"unknown status", PayoutListParams{Status: "bogus"}, []Problem{{Param: "status", Rule: payoutStatusRule, Got: `"bogus"`}}},
		{"cased status", PayoutListParams{Status: "Paid"}, []Problem{{Param: "status", Rule: payoutStatusRule, Got: `"Paid"`}}},
		{"paging is checked", PayoutListParams{ListParams: ListParams{First: 101}},
			[]Problem{{Param: "first", Rule: "must be between 1 and 100", Got: "101"}}},
		{"unknown currency", PayoutListParams{Currency: "eur"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"eur"`}}},
		{"start after end", PayoutListParams{StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"}}},
		{"bad start date", PayoutListParams{StartDate: d(2024, 2, 30)},
			[]Problem{{Param: "start_date", Rule: "must be a real calendar date", Got: "2024-02-30"}}},
		{"everything", PayoutListParams{ListParams: ListParams{Last: 200}, Status: "x", Currency: "y", StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{
				{Param: "last", Rule: "must be between 1 and 100", Got: "200"},
				{Param: "status", Rule: payoutStatusRule, Got: `"x"`},
				{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"y"`},
				{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestPayoutListParamsValues(t *testing.T) {
	if got := (PayoutListParams{}).values().Encode(); got != "" {
		t.Errorf("zero params = %q", got)
	}
	got := PayoutListParams{ListParams: ListParams{First: 5, After: "cur"}, Status: PayoutStatusPaid, Currency: CurrencyUSD,
		StartDate: Date{2026, 1, 2}, EndDate: Date{2026, 3, 4}}.values().Encode()
	const want = "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=paid"
	if got != want {
		t.Errorf("values = %q, want %q", got, want)
	}
}
