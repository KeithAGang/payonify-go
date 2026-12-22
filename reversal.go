package payonify

import "log/slog"

// ReversalStatus is where a reversal is in its life. It is an open set: unknown values decode as they are.
type ReversalStatus string

const (
	// ReversalStatusProcessing: accepted, and being processed.
	ReversalStatusProcessing ReversalStatus = "processing"
	// ReversalStatusSucceeded: the money was returned to you.
	ReversalStatusSucceeded ReversalStatus = "succeeded"
	// ReversalStatusFailed: the reversal did not go through; nothing changed.
	ReversalStatusFailed ReversalStatus = "failed"
)

// Reversal pulls a succeeded payout or Relay transfer back from its recipient. Nullable fields decode to "" or
// nil, and unknown fields are ignored.
//
// Exactly one of Payout and Transfer is set. Amount is the full payout amount, or the transfer's net amount
// (what the recipient received). A Relay commission is reversed too, and the original payout fee isn't
// refunded. FailureCode and FailureMessage are only returned by Get, not by Create.
type Reversal struct {
	ID              string           `json:"id"`
	Object          string           `json:"object"`
	Amount          Amount           `json:"amount"`
	Payout          string           `json:"payout"`
	Transfer        string           `json:"transfer"`
	Status          ReversalStatus   `json:"status"`
	Reason          string           `json:"reason"`
	ReversalDetails *ReversalDetails `json:"reversal_details"`
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
	Livemode       Bool          `json:"livemode"`
	Created        Timestamp     `json:"created"`
	FailureCode    string        `json:"failure_code"`
	FailureMessage string        `json:"failure_message"`
	LastResponse   *LastResponse `json:"-"`
}

func (r *Reversal) missing() (field, want, why string) { return missingID(r.ID) }

// LogValue logs only the facts that are safe: never the reason or the reversal details, which hold the
// customer's name and number.
func (r Reversal) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", r.ID),
		slog.String("status", string(r.Status)),
		slog.Int64("amount", r.Amount.Value),
		slog.String("currency", string(r.Amount.Currency)),
		slog.String("payout", r.Payout),
		slog.String("transfer", r.Transfer),
		slog.Bool("livemode", bool(r.Livemode)),
		slog.String("failure_code", r.FailureCode),
	)
}

// ReversalDetails describes what was reversed. Only the member that matches Type is set.
type ReversalDetails struct {
	Type        string                      `json:"type"`
	MobileMoney *ReversalMobileMoneyDetails `json:"mobile_money"`
}

// ReversalMobileMoneyDetails describes an EcoCash reversal. These are display values, so they stay strings.
// Reference is the reversal's own gateway reference and is "" until the reversal completes.
type ReversalMobileMoneyDetails struct {
	Brand             string `json:"brand"`
	OriginalReference string `json:"original_reference"`
	Reference         string `json:"reference"`
	CustomerNumber    string `json:"customer_number"`
	CustomerName      string `json:"customer_name"`
	Network           string `json:"network"`
}
