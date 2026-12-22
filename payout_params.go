package payonify

import (
	"net/url"
	"slices"
	"strconv"
	"unicode/utf8"
)

// PayoutCreateParams is the request to pay money out. Amount is in minor units.
type PayoutCreateParams struct {
	Amount      int64        `json:"amount"`
	Currency    Currency     `json:"currency"`
	Description string       `json:"description,omitempty"` // at most 150 characters
	Metadata    Metadata     `json:"metadata,omitempty"`    // at most 5 keys
	Destination *Destination `json:"destination"`
}

// PayoutValidateParams is the body of Payouts.ValidateRecipient.
type PayoutValidateParams struct {
	Destination *Destination `json:"destination"`
}

// PayoutListParams filters and pages the list of payouts.
type PayoutListParams struct {
	ListParams
	Status    PayoutStatus
	Currency  Currency
	StartDate Date // created on or after this day (UTC+2)
	EndDate   Date // documented as on or before this day (UTC+2), but Payonify leaves the day out for charges and refunds
}

func (p PayoutCreateParams) validate() []Problem {
	var out []Problem
	if p.Amount < 1 {
		out = append(out, Problem{Param: "amount", Rule: "must be at least 1", Got: strconv.FormatInt(p.Amount, 10),
			Hint: "amounts are in minor units: 100 is 1.00"})
	}
	if p.Currency == "" {
		out = append(out, Problem{Param: "currency", Rule: "is required"})
	}
	if n := utf8.RuneCountInString(p.Description); n > 150 {
		out = append(out, Problem{Param: "description", Rule: "must be at most 150 characters", Got: characters(n)})
	}
	out = append(out, p.Metadata.validate("metadata")...)
	return append(out, p.Destination.validate("destination")...)
}

func (p PayoutValidateParams) validate() []Problem { return p.Destination.validate("destination") }

var payoutStatusFilters = []PayoutStatus{PayoutStatusPending, PayoutStatusPaid, PayoutStatusFailed}

// Like the charge filters, these sets are closed: an unknown value gets an empty list, not an error.
func (p PayoutListParams) validate() []Problem {
	out := p.ListParams.validate()
	if p.Status != "" && !slices.Contains(payoutStatusFilters, p.Status) {
		out = append(out, Problem{Param: "status", Got: strconv.Quote(string(p.Status)),
			Rule: "is not a filter value: use pending, paid or failed"})
	}
	return append(out, dateCurrencyProblems(p.Currency, p.StartDate, p.EndDate)...)
}

// values returns the query parameters for the set fields only.
func (p PayoutListParams) values() url.Values {
	v := p.ListParams.values()
	if p.Status != "" {
		v.Set("status", string(p.Status))
	}
	setDateCurrency(v, p.Currency, p.StartDate, p.EndDate)
	return v
}
