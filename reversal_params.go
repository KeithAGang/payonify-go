package payonify

import (
	"net/url"
	"slices"
	"strconv"
)

// ReversalCreateParams is the request to reverse a payout or a Relay transfer. Set exactly one of Payout and
// Transfer. Reversals are always for the full amount.
type ReversalCreateParams struct {
	Payout   string `json:"payout,omitempty"`   // po_...
	Transfer string `json:"transfer,omitempty"` // tr_...
	Reason   string `json:"reason,omitempty"`   // a note for your own records
}

// ReversalListParams filters and pages the list of reversals.
type ReversalListParams struct {
	ListParams
	Status    ReversalStatus
	Currency  Currency
	StartDate Date // created on or after this day (UTC+2)
	EndDate   Date // documented as on or before this day (UTC+2), but Payonify leaves the day out for charges and refunds
}

func (p ReversalCreateParams) validate() []Problem {
	switch {
	case p.Payout == "" && p.Transfer == "":
		return []Problem{{Param: "payout", Rule: "exactly one of payout or transfer is required"}}
	case p.Payout != "" && p.Transfer != "":
		return []Problem{{Param: "transfer", Rule: "exactly one of payout or transfer is allowed, not both"}}
	case p.Payout != "":
		_, problems := pathID("payout", prefixPayout, p.Payout)
		return problems
	default:
		_, problems := pathID("transfer", prefixTransfer, p.Transfer)
		return problems
	}
}

var reversalStatusFilters = []ReversalStatus{ReversalStatusProcessing, ReversalStatusSucceeded, ReversalStatusFailed}

// Like the charge filters, these sets are closed: an unknown value gets an empty list, not an error.
func (p ReversalListParams) validate() []Problem {
	out := p.ListParams.validate()
	if p.Status != "" && !slices.Contains(reversalStatusFilters, p.Status) {
		out = append(out, Problem{Param: "status", Got: strconv.Quote(string(p.Status)),
			Rule: "is not a filter value: use processing, succeeded or failed"})
	}
	return append(out, dateCurrencyProblems(p.Currency, p.StartDate, p.EndDate)...)
}

// values returns the query parameters for the set fields only.
func (p ReversalListParams) values() url.Values {
	v := p.ListParams.values()
	if p.Status != "" {
		v.Set("status", string(p.Status))
	}
	setDateCurrency(v, p.Currency, p.StartDate, p.EndDate)
	return v
}
