package payonify

import (
	"net/url"
	"slices"
	"strconv"
)

// RefundCreateParams is the request to refund a charge in full.
type RefundCreateParams struct {
	Charge   string   `json:"charge"`
	Reason   string   `json:"reason,omitempty"`
	Metadata Metadata `json:"metadata,omitempty"`
}

// RefundListParams filters and pages the list of refunds. There is no filter for the charge.
type RefundListParams struct {
	ListParams
	Status    RefundStatus
	Currency  Currency
	StartDate Date // created on or after this day (UTC+2)
	EndDate   Date // created before this day (UTC+2): Payonify documents it as included, but leaves it out
}

func (p RefundCreateParams) validate() []Problem {
	_, out := pathID("charge", prefixCharge, p.Charge)
	return out
}

var refundStatusFilters = []RefundStatus{RefundStatusProcessing, RefundStatusSucceeded, RefundStatusFailed}

// Like the charge filters, these sets are closed: an unknown value gets an empty list, not an error.
func (p RefundListParams) validate() []Problem {
	out := p.ListParams.validate()
	if p.Status != "" && !slices.Contains(refundStatusFilters, p.Status) {
		out = append(out, Problem{Param: "status", Got: strconv.Quote(string(p.Status)),
			Rule: "is not a filter value: use processing, succeeded or failed"})
	}
	return append(out, dateCurrencyProblems(p.Currency, p.StartDate, p.EndDate)...)
}

// values returns the query parameters for the set fields only.
func (p RefundListParams) values() url.Values {
	v := p.ListParams.values()
	if p.Status != "" {
		v.Set("status", string(p.Status))
	}
	setDateCurrency(v, p.Currency, p.StartDate, p.EndDate)
	return v
}
