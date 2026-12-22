package payonify

import (
	"net/url"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Source is where a charge comes from. It is an open set.
type Source string

const (
	SourcePOS    Source = "pos"
	SourceWeb    Source = "web"
	SourceMobile Source = "mobile"
	SourceUSSD   Source = "ussd"
)

// ChargeCreateParams is the request to create a charge. Amount is in minor units.
type ChargeCreateParams struct {
	Amount              int64          `json:"amount"`
	Currency            Currency       `json:"currency"`
	Source              Source         `json:"source"`
	PaymentMethod       *PaymentMethod `json:"payment_method,omitempty"`
	Confirm             bool           `json:"confirm,omitempty"`
	Description         string         `json:"description,omitempty"`
	StatementDescriptor string         `json:"statement_descriptor,omitempty"`
	ReceiptEmail        string         `json:"receipt_email,omitempty"`
	ReturnURL           string         `json:"return_url,omitempty"`
	Shipping            *Shipping      `json:"shipping,omitempty"`
	Metadata            Metadata       `json:"metadata,omitempty"`
}

// ChargeConfirmParams is the request to confirm a charge. PaymentMethod is required.
type ChargeConfirmParams struct {
	PaymentMethod       *PaymentMethod `json:"payment_method"`
	Description         string         `json:"description,omitempty"`
	StatementDescriptor string         `json:"statement_descriptor,omitempty"`
	ReceiptEmail        string         `json:"receipt_email,omitempty"`
	ReturnURL           string         `json:"return_url,omitempty"`
	Shipping            *Shipping      `json:"shipping,omitempty"`
	Metadata            Metadata       `json:"metadata,omitempty"`
}

// ChargeCancelParams is the request to cancel a charge.
type ChargeCancelParams struct {
	CancellationReason CancellationReason `json:"cancellation_reason,omitempty"`
}

// ChargeListParams filters and pages the list of charges.
type ChargeListParams struct {
	ListParams
	Status    ChargeStatus
	Currency  Currency
	StartDate Date // created on or after this day (UTC+2)
	EndDate   Date // created before this day (UTC+2): Payonify documents it as included, but leaves it out
}

func (p ChargeCreateParams) validate() []Problem {
	var out []Problem
	if p.Amount < 1 {
		out = append(out, Problem{Param: "amount", Rule: "must be at least 1", Got: strconv.FormatInt(p.Amount, 10),
			Hint: "amounts are in minor units: 100 is 1.00"})
	}
	if p.Currency == "" {
		out = append(out, Problem{Param: "currency", Rule: "is required"})
	}
	if p.Source == "" {
		out = append(out, Problem{Param: "source", Rule: "is required"})
	}
	switch {
	case p.PaymentMethod != nil:
		out = append(out, p.PaymentMethod.validate(false)...)
	case p.Confirm:
		out = append(out, Problem{Param: "payment_method", Rule: "is required when confirm is true",
			Hint: `set PaymentMethod, for example payonify.EcoCash("772111111"), or leave Confirm false and call Charges.Confirm later`})
	}
	return append(out, commonProblems(p.Description, p.StatementDescriptor, p.Shipping, p.Metadata)...)
}

func (p ChargeConfirmParams) validate() []Problem {
	var out []Problem
	if p.PaymentMethod == nil {
		out = append(out, Problem{Param: "payment_method", Rule: "is required"})
	} else {
		out = append(out, p.PaymentMethod.validate(true)...)
	}
	return append(out, commonProblems(p.Description, p.StatementDescriptor, p.Shipping, p.Metadata)...)
}

// validate returns nil; it exists so every params type can be treated the same way.
func (ChargeCancelParams) validate() []Problem { return nil }

// statusFilters are the values the list endpoint accepts: every status but processing.
var statusFilters = []ChargeStatus{
	ChargeStatusRequiresPaymentMethod, ChargeStatusRequiresConfirmation, ChargeStatusRequiresAuthorization,
	ChargeStatusPending, ChargeStatusSucceeded, ChargeStatusFailed, ChargeStatusCancelled,
}

// The list endpoint answers an unknown filter value with 200 and an empty list (seen live 2026-12-19),
// which reads as "no charges". So these sets are closed.
func (p ChargeListParams) validate() []Problem {
	out := p.ListParams.validate()
	if p.Status != "" && !slices.Contains(statusFilters, p.Status) {
		pr := Problem{Param: "status", Got: strconv.Quote(string(p.Status)),
			Rule: "is not a filter value: use requires_payment_method, requires_confirmation, requires_authorization, pending, succeeded, failed or cancelled"}
		if p.Status == ChargeStatusProcessing {
			pr.Hint = "processing is short-lived and can't be filtered on; filter on pending instead"
		}
		out = append(out, pr)
	}
	return append(out, dateCurrencyProblems(p.Currency, p.StartDate, p.EndDate)...)
}

// dateCurrencyProblems checks the filters every list endpoint shares: the dates, the currency, and
// that the end is not before the start. A date that is not real skips the order check.
func dateCurrencyProblems(currency Currency, start, end Date) []Problem {
	out := start.validate("start_date")
	out = append(out, end.validate("end_date")...)
	if currency != "" && currency != CurrencyUSD && currency != CurrencyZWG {
		out = append(out, Problem{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: strconv.Quote(string(currency))})
	}
	if !start.IsZero() && !end.IsZero() && start.validate("") == nil && end.validate("") == nil && dayBefore(end, start) {
		out = append(out, Problem{Param: "end_date", Rule: "must be on or after start_date", Got: end.String() + " before " + start.String()})
	}
	return out
}

func dayBefore(a, b Date) bool {
	if a.Year != b.Year {
		return a.Year < b.Year
	}
	if a.Month != b.Month {
		return a.Month < b.Month
	}
	return a.Day < b.Day
}

// values returns the query parameters for the set fields only.
func (p ChargeListParams) values() url.Values {
	v := p.ListParams.values()
	if p.Status != "" {
		v.Set("status", string(p.Status))
	}
	setDateCurrency(v, p.Currency, p.StartDate, p.EndDate)
	return v
}

// setDateCurrency adds the filters every list endpoint shares, for the set fields only.
func setDateCurrency(v url.Values, currency Currency, start, end Date) {
	if currency != "" {
		v.Set("currency", string(currency))
	}
	if !start.IsZero() {
		v.Set("start_date", start.String())
	}
	if !end.IsZero() {
		v.Set("end_date", end.String())
	}
}

// commonProblems are the rules Create and Confirm share, in field order.
func commonProblems(description, statement string, shipping *Shipping, metadata Metadata) []Problem {
	var out []Problem
	out = append(out, rangeProblem("description", description, 4, 150)...)
	out = append(out, rangeProblem("statement_descriptor", statement, 4, 22)...)
	if shipping != nil {
		out = append(out, shipping.validate()...)
	}
	return append(out, metadata.validate("metadata")...)
}

// characters writes a count of characters, singular for one.
func characters(n int) string {
	if n == 1 {
		return "1 character"
	}
	return strconv.Itoa(n) + " characters"
}

func rangeProblem(param, s string, minLen, maxLen int) []Problem {
	n := utf8.RuneCountInString(s)
	if s == "" || (n >= minLen && n <= maxLen) {
		return nil
	}
	return []Problem{{Param: param, Rule: "must be " + strconv.Itoa(minLen) + " to " + strconv.Itoa(maxLen) + " characters",
		Got: characters(n)}}
}

func (s *Shipping) validate() []Problem {
	var out []Problem
	field := func(param, v string, required bool, maxLen int) {
		if v == "" {
			if required {
				out = append(out, Problem{Param: param, Rule: "is required"})
			}
		} else if n := utf8.RuneCountInString(v); n > maxLen {
			out = append(out, Problem{Param: param, Rule: "must be at most " + strconv.Itoa(maxLen) + " characters", Got: characters(n)})
		}
	}
	field("shipping.name", s.Name, true, 100)
	field("shipping.carrier", s.Carrier, false, 100)
	field("shipping.tracking_number", s.TrackingNumber, false, 120)
	field("shipping.phone", s.Phone, false, 50)
	a := s.Address
	field("shipping.address.line1", a.Line1, true, 220)
	field("shipping.address.line2", a.Line2, false, 220)
	field("shipping.address.city", a.City, true, 150)
	field("shipping.address.province", a.Province, false, 150)
	switch a.Country {
	case "ZW":
	case "":
		out = append(out, Problem{Param: "shipping.address.country", Rule: "is required"})
	default:
		out = append(out, Problem{Param: "shipping.address.country", Rule: "must be ZW; only Zimbabwe is supported", Got: strconv.Quote(a.Country)})
	}
	return out
}
