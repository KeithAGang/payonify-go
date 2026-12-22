package payonify

import (
	"errors"
	"log/slog"
)

// PayoutStatus is where a payout is in its life. It is an open set: unknown values decode as they are.
type PayoutStatus string

const (
	// PayoutStatusPending: created, and being processed.
	PayoutStatusPending PayoutStatus = "pending"
	// PayoutStatusPaid: the funds were delivered.
	PayoutStatusPaid PayoutStatus = "paid"
	// PayoutStatusFailed: the payout failed.
	PayoutStatusFailed PayoutStatus = "failed"
)

// Payout is money sent out of the merchant's B2C wallet to a recipient. Nullable fields decode to "" or nil,
// and unknown fields are ignored.
type Payout struct {
	ID     string `json:"id"`
	Object string `json:"object"`
	Amount Amount `json:"amount"`
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
	Livemode           Bool                      `json:"livemode"`
	Created            Timestamp                 `json:"created"`
	Status             PayoutStatus              `json:"status"`
	Description        string                    `json:"description"`
	Metadata           Metadata                  `json:"metadata"`
	DestinationDetails *PayoutDestinationDetails `json:"destination_details"`
	FailureCode        string                    `json:"failure_code"`
	FailureMessage     string                    `json:"failure_message"`
	LastResponse       *LastResponse             `json:"-"`
}

func (p *Payout) missing() *DecodeError { return missingID(p.ID) }

// LogValue logs only the facts that are safe: never the description, the metadata or the destination details,
// which hold the recipient's name and number.
func (p Payout) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", p.ID),
		slog.String("status", string(p.Status)),
		slog.Int64("amount", p.Amount.Value),
		slog.String("currency", string(p.Amount.Currency)),
		slog.Bool("livemode", bool(p.Livemode)),
		slog.String("failure_code", p.FailureCode),
	)
}

// PayoutDestinationDetails says where the payout went. Only the member that matches Type is set.
type PayoutDestinationDetails struct {
	Type        PaymentMethodType         `json:"type"`
	MobileMoney *PayoutMobileMoneyDetails `json:"mobile_money"`
}

// PayoutMobileMoneyDetails describes an EcoCash payout. These are display values, so they stay strings.
type PayoutMobileMoneyDetails struct {
	Brand           string `json:"brand"`
	Reference       string `json:"reference"`
	RecipientNumber string `json:"recipient_number"`
	RecipientName   string `json:"recipient_name"`
	ChannelNumber   string `json:"channel_number"`
	Network         string `json:"network"`
}

// RecipientCheck is the answer of Payouts.ValidateRecipient. Valid is always true: a recipient that can't
// receive payouts comes back as an error instead.
type RecipientCheck struct {
	Valid        bool          `json:"valid"`
	Recipient    *Recipient    `json:"recipient"`
	LastResponse *LastResponse `json:"-"`
}

// missing refuses anything but valid: true, so an empty answer never reads as a checked recipient.
func (r *RecipientCheck) missing() *DecodeError {
	if !r.Valid {
		return &DecodeError{Field: "valid", Want: "true", Got: "false or nothing", Err: errors.New("valid is missing or false")}
	}
	return nil
}

// LogValue logs only valid and the account status: never the recipient's name or number.
func (r RecipientCheck) LogValue() slog.Value {
	status := ""
	if r.Recipient != nil {
		status = r.Recipient.AccountStatus
	}
	return slog.GroupValue(slog.Bool("valid", r.Valid), slog.String("account_status", status))
}

// Recipient is the account holder as the mobile money provider knows them. Names and number can be "".
type Recipient struct {
	FirstName     string `json:"first_name"`
	LastName      string `json:"last_name"`
	AccountStatus string `json:"account_status"`
	MobileNumber  string `json:"mobile_number"`
}
