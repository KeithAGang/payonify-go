package payonify

import (
	"net/url"
	"slices"
	"strconv"
)

// LineItemParams is one product or service on a checkout session.
type LineItemParams struct {
	Name        string   `json:"name"`
	UnitAmount  int64    `json:"unit_amount"`
	Description string   `json:"description,omitempty"`
	Quantity    int64    `json:"quantity,omitempty"` // 0 means omitted; Payonify uses 1
	Images      []string `json:"images,omitempty"`
}

// CheckoutSessionCreateParams is the request to create a checkout session.
type CheckoutSessionCreateParams struct {
	LineItems         []LineItemParams `json:"line_items"`
	Mode              CheckoutMode     `json:"mode"`
	SuccessURL        string           `json:"success_url"`
	CancelURL         string           `json:"cancel_url"`
	Currency          Currency         `json:"currency"`
	CustomerEmail     string           `json:"customer_email,omitempty"`
	ClientReferenceID string           `json:"client_reference_id,omitempty"`
	Source            Source           `json:"source,omitempty"`
	Metadata          Metadata         `json:"metadata,omitempty"`
	ExpandLineItems   bool             `json:"-"`
	SubmitType        SubmitType       `json:"submit_type,omitempty"`
	// PaymentMethodTypes limits the methods the page offers; nil offers all that are on. A listed method
	// that is switched off for the project is left out without an error, and the request is refused only
	// when none of the listed methods is on. The session's PaymentMethodTypes says which it got.
	PaymentMethodTypes []CheckoutPaymentMethod `json:"payment_method_types,omitempty"`
	Shipping           *Shipping               `json:"shipping,omitempty"`
}

// CheckoutSessionListParams filters and pages the list of checkout sessions.
type CheckoutSessionListParams struct {
	ListParams
	Status    CheckoutSessionStatus
	Currency  Currency
	StartDate Date // created on or after this day (UTC+2)
	EndDate   Date // created before this day (UTC+2): Payonify documents it as included, but leaves it out
}

// MarshalJSON encodes the params as Payonify reads them. ExpandLineItems becomes expand: ["line_items"],
// and an empty Mode becomes "payment", its only value. The result is built from an alias type so this
// method isn't called again.
func (p CheckoutSessionCreateParams) MarshalJSON() ([]byte, error) {
	type plain CheckoutSessionCreateParams
	if p.Mode == "" {
		p.Mode = CheckoutModePayment
	}
	w := struct {
		plain
		Expand []string `json:"expand,omitempty"`
	}{plain: plain(p)}
	if p.ExpandLineItems {
		w.Expand = []string{"line_items"}
	}
	return encodeJSON(w)
}

const (
	maxLineItems     = 50
	maxItemImages    = 2
	maxCheckoutTypes = 8
)

func (p CheckoutSessionCreateParams) validate() []Problem {
	var out []Problem
	switch n := len(p.LineItems); {
	case n == 0:
		out = append(out, Problem{Param: "line_items", Rule: "is required"})
	case n > maxLineItems:
		out = append(out, Problem{Param: "line_items", Rule: "must have at most 50 items", Got: strconv.Itoa(n) + " items"})
	}
	for i, it := range p.LineItems {
		out = append(out, it.validate("line_items["+strconv.Itoa(i)+"].")...)
	}
	for _, f := range []struct{ param, v string }{{"success_url", p.SuccessURL}, {"cancel_url", p.CancelURL}, {"currency", string(p.Currency)}} {
		if f.v == "" {
			out = append(out, Problem{Param: f.param, Rule: "is required"})
		}
	}
	if n := len(p.PaymentMethodTypes); n > maxCheckoutTypes {
		out = append(out, Problem{Param: "payment_method_types", Rule: "must have at most 8 methods", Got: strconv.Itoa(n) + " methods"})
	}
	out = append(out, p.Metadata.validate("metadata")...)
	if p.Shipping != nil {
		out = append(out, p.Shipping.validate()...)
	}
	return out
}

// validate checks one line item; prefix is its path, such as "line_items[3].".
func (it LineItemParams) validate(prefix string) []Problem {
	var out []Problem
	if it.Name == "" {
		out = append(out, Problem{Param: prefix + "name", Rule: "is required"})
	} else {
		out = append(out, rangeProblem(prefix+"name", it.Name, 2, 70)...)
	}
	if it.UnitAmount < 1 {
		out = append(out, Problem{Param: prefix + "unit_amount", Rule: "must be at least 1 (minor units)", Got: strconv.FormatInt(it.UnitAmount, 10)})
	}
	out = append(out, rangeProblem(prefix+"description", it.Description, 4, 150)...)
	if it.Quantity != 0 && (it.Quantity < 1 || it.Quantity > 99) {
		out = append(out, Problem{Param: prefix + "quantity", Rule: "must be between 1 and 99", Got: strconv.FormatInt(it.Quantity, 10)})
	}
	if n := len(it.Images); n > maxItemImages {
		out = append(out, Problem{Param: prefix + "images", Rule: "must have at most 2 URLs", Got: strconv.Itoa(n) + " URLs"})
	}
	return out
}

var checkoutStatusFilters = []CheckoutSessionStatus{CheckoutSessionStatusOpen, CheckoutSessionStatusComplete, CheckoutSessionStatusExpired}

// Like the charge filters, this set is closed: an unknown value gets an empty list, not an error.
func (p CheckoutSessionListParams) validate() []Problem {
	out := p.ListParams.validate()
	if p.Status != "" && !slices.Contains(checkoutStatusFilters, p.Status) {
		out = append(out, Problem{Param: "status", Got: strconv.Quote(string(p.Status)),
			Rule: "is not a filter value: use open, complete or expired"})
	}
	return append(out, dateCurrencyProblems(p.Currency, p.StartDate, p.EndDate)...)
}

// values returns the query parameters for the set fields only.
func (p CheckoutSessionListParams) values() url.Values {
	v := p.ListParams.values()
	if p.Status != "" {
		v.Set("status", string(p.Status))
	}
	setDateCurrency(v, p.Currency, p.StartDate, p.EndDate)
	return v
}
