package payonify

import (
	"strings"
	"testing"
	"time"
)

const transferStatusRule = "is not a filter value: use pending, succeeded or failed"

func TestTransferCreateParamsValidate(t *testing.T) {
	dest := EcoCashDestination("772111111")
	amountProblem := Problem{Param: "amount", Rule: "must be at least 1", Got: "0", Hint: "amounts are in minor units: 100 is 1.00"}
	tests := []struct {
		name string
		p    TransferCreateParams
		want []Problem
	}{
		{"valid", TransferCreateParams{Amount: 5000, Currency: CurrencyUSD, Destination: dest}, nil},
		{"valid full", TransferCreateParams{Amount: 1, Currency: CurrencyZWG, ApplicationFeeAmount: 500,
			Description: strings.Repeat("é", 500), Destination: dest}, nil},
		{"fee zero", TransferCreateParams{Amount: 5, Currency: CurrencyUSD, ApplicationFeeAmount: 0, Destination: dest}, nil},
		{"amount zero", TransferCreateParams{Currency: CurrencyUSD, Destination: dest}, []Problem{amountProblem}},
		{"amount negative", TransferCreateParams{Amount: -5, Currency: CurrencyUSD, Destination: dest},
			[]Problem{{Param: "amount", Rule: "must be at least 1", Got: "-5", Hint: "amounts are in minor units: 100 is 1.00"}}},
		{"no currency", TransferCreateParams{Amount: 5, Destination: dest}, []Problem{{Param: "currency", Rule: "is required"}}},
		{"fee negative", TransferCreateParams{Amount: 5, Currency: CurrencyUSD, ApplicationFeeAmount: -1, Destination: dest},
			[]Problem{{Param: "application_fee_amount", Rule: "must be at least 0", Got: "-1"}}},
		{"no destination", TransferCreateParams{Amount: 5, Currency: CurrencyUSD},
			[]Problem{{Param: "destination", Rule: "is required"}}},
		{"no mobile_money", TransferCreateParams{Amount: 5, Currency: CurrencyUSD, Destination: &Destination{}},
			[]Problem{{Param: "destination.mobile_money", Rule: "is required"}}},
		{"bad number", TransferCreateParams{Amount: 5, Currency: CurrencyUSD, Destination: EcoCashDestination("12345")},
			[]Problem{{Param: "destination.mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"12345"`, Hint: numberHint}}},
		{"everything, in field order", TransferCreateParams{ApplicationFeeAmount: -1},
			[]Problem{amountProblem, {Param: "currency", Rule: "is required"},
				{Param: "application_fee_amount", Rule: "must be at least 0", Got: "-1"},
				{Param: "destination", Rule: "is required"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestTransferCreateParamsJSON(t *testing.T) {
	for _, tt := range []struct {
		name string
		p    TransferCreateParams
		want string
	}{
		{"fee zero is left out", TransferCreateParams{Amount: 5000, Currency: CurrencyUSD, Destination: EcoCashDestination("0772111111")},
			`{"amount":5000,"currency":"usd","destination":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}}`},
		{"all", TransferCreateParams{Amount: 5000, Currency: CurrencyZWG, ApplicationFeeAmount: 500, Description: "d",
			Destination: EcoCashDestination("772111112")},
			`{"amount":5000,"currency":"zwg","application_fee_amount":500,"description":"d","destination":{"mobile_money":{"ecocash":{"mobile_number":"772111112"}}}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.p)
			if err != nil || string(b) != tt.want {
				t.Errorf("json = %s, %v; want %s", b, err, tt.want)
			}
		})
	}
}

func TestTransferValidateParams(t *testing.T) {
	d := EcoCashDestination("772111111")
	p := TransferValidateParams{MobileMoney: d.MobileMoney}
	b, err := encodeJSON(p)
	const want = `{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}`
	if err != nil || string(b) != want {
		t.Errorf("json = %s, %v; want %s", b, err, want)
	}
	problemsEqual(t, p.validate(), nil)
	problemsEqual(t, TransferValidateParams{}.validate(), []Problem{{Param: "mobile_money", Rule: "is required"}})
	problemsEqual(t, TransferValidateParams{MobileMoney: &DestinationMobileMoney{}}.validate(),
		[]Problem{{Param: "mobile_money.ecocash", Rule: "is required"}})
	problemsEqual(t, TransferValidateParams{MobileMoney: EcoCashDestination("12345").MobileMoney}.validate(),
		[]Problem{{Param: "mobile_money.ecocash.mobile_number", Rule: numberRule, Got: `"12345"`, Hint: numberHint}})
}

func TestTransferListParams(t *testing.T) {
	d := func(y, m, day int) Date { return Date{y, time.Month(m), day} }
	tests := []struct {
		name string
		p    TransferListParams
		want []Problem
	}{
		{"zero", TransferListParams{}, nil},
		{"every status", TransferListParams{Status: TransferStatusSucceeded, Currency: CurrencyZWG}, nil},
		{"pending", TransferListParams{Status: TransferStatusPending}, nil},
		{"failed", TransferListParams{Status: TransferStatusFailed}, nil},
		{"unknown status", TransferListParams{Status: "bogus"}, []Problem{{Param: "status", Rule: transferStatusRule, Got: `"bogus"`}}},
		{"paid is a payout status", TransferListParams{Status: "paid"}, []Problem{{Param: "status", Rule: transferStatusRule, Got: `"paid"`}}},
		{"paging is checked", TransferListParams{ListParams: ListParams{First: 101}},
			[]Problem{{Param: "first", Rule: "must be between 1 and 100", Got: "101"}}},
		{"unknown currency", TransferListParams{Currency: "eur"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"eur"`}}},
		{"start after end", TransferListParams{StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestTransferListParamsValues(t *testing.T) {
	v := TransferListParams{
		ListParams: ListParams{First: 5, After: "cur"}, Status: TransferStatusFailed, Currency: CurrencyUSD,
		StartDate: Date{Year: 2026, Month: 1, Day: 2}, EndDate: Date{Year: 2026, Month: 3, Day: 4},
	}.values().Encode()
	if want := "after=cur&currency=usd&end_date=2026-03-04&first=5&start_date=2026-01-02&status=failed"; v != want {
		t.Errorf("query = %q, want %q", v, want)
	}
	if v := (TransferListParams{}).values().Encode(); v != "" {
		t.Errorf("empty params query = %q", v)
	}
}
