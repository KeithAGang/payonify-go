package payonify

import (
	"net/url"
	"slices"
	"strconv"
)

// TransferCreateParams is the request to send a transfer. Amounts are in minor units.
//
// Amount must be at least the transfer fee plus tax. Your available funds must cover what the recipient gets,
// the fee and tax, and ApplicationFeeAmount. A fee of 0 is left out of the request. The API takes no metadata
// on a transfer.
type TransferCreateParams struct {
	Amount               int64        `json:"amount"`
	Currency             Currency     `json:"currency"`
	ApplicationFeeAmount int64        `json:"application_fee_amount,omitempty"` // your commission; at least 0
	Description          string       `json:"description,omitempty"`
	Destination          *Destination `json:"destination"`
}

// TransferValidateParams is the body of Transfers.ValidateRecipient: unlike a payout's, mobile_money sits at
// the top level, with no destination key.
type TransferValidateParams struct {
	MobileMoney *DestinationMobileMoney `json:"mobile_money"`
}

// TransferListParams filters and pages the list of transfers.
type TransferListParams struct {
	ListParams
	Status    TransferStatus
	Currency  Currency
	StartDate Date // created on or after this day (UTC+2)
	EndDate   Date // documented as on or before this day (UTC+2), but Payonify leaves the day out for charges and refunds
}

func (p TransferCreateParams) validate() []Problem {
	var out []Problem
	if p.Amount < 1 {
		out = append(out, Problem{Param: "amount", Rule: "must be at least 1", Got: strconv.FormatInt(p.Amount, 10),
			Hint: "amounts are in minor units: 100 is 1.00"})
	}
	if p.Currency == "" {
		out = append(out, Problem{Param: "currency", Rule: "is required"})
	}
	if p.ApplicationFeeAmount < 0 {
		out = append(out, Problem{Param: "application_fee_amount", Rule: "must be at least 0",
			Got: strconv.FormatInt(p.ApplicationFeeAmount, 10)})
	}
	return append(out, p.Destination.validate("destination")...)
}

func (p TransferValidateParams) validate() []Problem {
	return (&Destination{MobileMoney: p.MobileMoney}).validate("")
}

var transferStatusFilters = []TransferStatus{TransferStatusPending, TransferStatusSucceeded, TransferStatusFailed}

// Like the charge filters, these sets are closed: an unknown value gets an empty list, not an error.
func (p TransferListParams) validate() []Problem {
	out := p.ListParams.validate()
	if p.Status != "" && !slices.Contains(transferStatusFilters, p.Status) {
		out = append(out, Problem{Param: "status", Got: strconv.Quote(string(p.Status)),
			Rule: "is not a filter value: use pending, succeeded or failed"})
	}
	return append(out, dateCurrencyProblems(p.Currency, p.StartDate, p.EndDate)...)
}

// values returns the query parameters for the set fields only.
func (p TransferListParams) values() url.Values {
	v := p.ListParams.values()
	if p.Status != "" {
		v.Set("status", string(p.Status))
	}
	setDateCurrency(v, p.Currency, p.StartDate, p.EndDate)
	return v
}
