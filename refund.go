package payonify

import "log/slog"

// RefundStatus is where a refund is in its life. It is an open set: unknown values decode as they are.
type RefundStatus string

const (
	// RefundStatusProcessing: created, and being completed.
	RefundStatusProcessing RefundStatus = "processing"
	// RefundStatusSucceeded: completed.
	RefundStatusSucceeded RefundStatus = "succeeded"
	// RefundStatusFailed: attempted, but failed.
	RefundStatusFailed RefundStatus = "failed"
)

// Refund returns a charge's money to the customer. Only EcoCash and O'mari payments can be refunded
// through the API. Nullable fields decode to "" or nil, and unknown fields are ignored.
type Refund struct {
	ID     string `json:"id"`
	Object string `json:"object"`
	// Amount is what the customer paid, fee included, so it can be more than the charge's amount.
	Amount        Amount         `json:"amount"`
	Created       Timestamp      `json:"created"`
	Charge        string         `json:"charge"`
	Reason        string         `json:"reason"`
	Status        RefundStatus   `json:"status"`
	Metadata      Metadata       `json:"metadata"`
	FailureCode   string         `json:"failure_code"`
	FailureReason string         `json:"failure_reason"`
	RefundDetails *RefundDetails `json:"refund_details"` // nil for O'mari
	LastResponse  *LastResponse  `json:"-"`
}

func (r *Refund) missing() *DecodeError { return missingID(r.ID) }

// LogValue logs only the facts that are safe: never the reason, the metadata or the refund details,
// which hold free text and a customer's number.
func (r Refund) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", r.ID),
		slog.String("status", string(r.Status)),
		slog.Int64("amount", r.Amount.Value),
		slog.String("currency", string(r.Amount.Currency)),
		slog.String("charge", r.Charge),
		slog.String("failure_code", r.FailureCode),
	)
}

// RefundDetails says how the refund was paid out. Only the member that matches Type is set.
type RefundDetails struct {
	Type        PaymentMethodType         `json:"type"`
	MobileMoney *RefundMobileMoneyDetails `json:"mobile_money"`
	Card        *RefundCardDetails        `json:"card"`
}

// RefundMobileMoneyDetails describes a mobile money refund. Type is always "refund".
type RefundMobileMoneyDetails struct {
	Type              string `json:"type"`
	RefundReference   string `json:"refund_reference"`
	OriginalReference string `json:"original_reference"`
	Brand             string `json:"brand"`
	CustomerNumber    string `json:"customer_number"`
	// MerchantCode and MerchantNumber are "" when the refund went through Payonify's line.
	MerchantCode   string `json:"merchant_code"`
	MerchantNumber string `json:"merchant_number"`
	MerchantName   string `json:"merchant_name"`
	HeadName       string `json:"head_name"`
	Network        string `json:"network"`
}

// RefundCardDetails describes a card refund. Payonify's spec has it, but card payments can't be refunded
// through the API.
type RefundCardDetails struct {
	Brand             string `json:"brand"`
	Last4             string `json:"last4"`
	ExpMonth          string `json:"exp_month"`
	ExpYear           string `json:"exp_year"`
	Holder            string `json:"holder"`
	Country           string `json:"country"`
	Network           string `json:"network"`
	Funding           string `json:"funding"`
	Issuer            string `json:"issuer"`
	OriginalReference string `json:"original_reference"`
	RefundReference   string `json:"refund_reference"`
	ThreeDSecure      string `json:"three_d_secure"`
}
