package payonify

import (
	"errors"
	"log/slog"
	"strconv"
)

// TransferStatus is where a transfer is in its life. It is an open set: unknown values decode as they are.
type TransferStatus string

const (
	// TransferStatusPending: accepted, and being processed.
	TransferStatusPending TransferStatus = "pending"
	// TransferStatusSucceeded: the money reached the recipient.
	TransferStatusSucceeded TransferStatus = "succeeded"
	// TransferStatusFailed: the transfer did not go through. The money set aside for it went back to your
	// available funds.
	TransferStatusFailed TransferStatus = "failed"
)

// Transfer is money sent from a Relay (marketplace) merchant's available funds to a recipient, such as a seller.
// Nullable fields decode to "" or nil, and unknown fields are ignored.
//
// Amount is what you asked to send, and it must cover the transfer fee plus tax. NetAmount is what the recipient
// gets: it depends on who covers the fee in your project settings, so it equals Amount when your platform covers
// it, and is lower when the recipient covers some or all of it. ApplicationFeeAmount is your commission, kept in
// full when the transfer succeeds. Funds collected on a provider pay out on the same provider.
type Transfer struct {
	ID                   string                      `json:"id"`
	Object               string                      `json:"object"`
	Amount               Amount                      `json:"amount"`
	NetAmount            Amount                      `json:"net_amount"`
	ApplicationFeeAmount int64                       `json:"application_fee_amount"`
	Description          string                      `json:"description"`
	Metadata             Metadata                    `json:"metadata"` // always null today: transfers don't take metadata
	Status               TransferStatus              `json:"status"`
	DestinationDetails   *TransferDestinationDetails `json:"destination_details"`
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
	Livemode       Bool          `json:"livemode"`
	Created        Timestamp     `json:"created"`
	FailureCode    string        `json:"failure_code"`
	FailureMessage string        `json:"failure_message"`
	LastResponse   *LastResponse `json:"-"`
}

func (t *Transfer) missing() *DecodeError { return missingID(t.ID) }

// LogValue logs only the facts that are safe: never the description, the metadata or the destination details,
// which hold the recipient's name and number.
func (t Transfer) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", t.ID),
		slog.String("status", string(t.Status)),
		slog.Int64("amount", t.Amount.Value),
		slog.Int64("net_amount", t.NetAmount.Value),
		slog.Int64("application_fee_amount", t.ApplicationFeeAmount),
		slog.String("currency", string(t.Amount.Currency)),
		slog.Bool("livemode", bool(t.Livemode)),
		slog.String("failure_code", t.FailureCode),
	)
}

// TransferDestinationDetails says where the transfer went. Type is a plain string here. Only the member that
// matches Type is set.
type TransferDestinationDetails struct {
	Type        string                      `json:"type"`
	MobileMoney *TransferMobileMoneyDetails `json:"mobile_money"`
}

// TransferMobileMoneyDetails describes an EcoCash transfer. These are display values, so they stay strings.
// Reference and RecipientName fill in once the transfer completes.
type TransferMobileMoneyDetails struct {
	Brand           string `json:"brand"`
	Reference       string `json:"reference"`
	RecipientNumber string `json:"recipient_number"`
	RecipientName   string `json:"recipient_name"`
	Network         string `json:"network"`
}

// RelayBalance is the funds a Relay merchant holds, one pool per provider and currency.
type RelayBalance struct {
	Object string `json:"object"`
	// Livemode is the environment the API runs in. Don't use it to tell a test payment from a real one.
	Livemode     Bool               `json:"livemode"`
	Balances     []RelayBalancePool `json:"balances"`
	LastResponse *LastResponse      `json:"-"`
}

// missing refuses an answer that is not a balance at all, which would otherwise read as no funds.
func (b *RelayBalance) missing() *DecodeError {
	if b.Object == "" && b.Balances == nil {
		return &DecodeError{Field: "balances", Want: "a list", Got: "nothing", Err: errors.New("balances is missing")}
	}
	return nil
}

// LogValue logs each pool's provider, currency and amounts, which are not personal data.
func (b RelayBalance) LogValue() slog.Value {
	pools := make([]slog.Attr, 0, len(b.Balances))
	for i, p := range b.Balances {
		pools = append(pools, slog.Attr{Key: strconv.Itoa(i), Value: slog.GroupValue(
			slog.String("provider", p.Provider),
			slog.String("currency", string(p.Currency)),
			slog.Int64("available", p.Available),
			slog.Int64("pending", p.Pending),
			slog.Int64("reserved", p.Reserved),
		)})
	}
	return slog.GroupValue(slog.Attr{Key: "pools", Value: slog.GroupValue(pools...)})
}

// RelayBalancePool is the funds held for one provider and one currency, in minor units. Money collected on a
// provider pays out on that same provider. Provider is lowercase, for example "ecocash".
type RelayBalancePool struct {
	Provider  string   `json:"provider"`
	Currency  Currency `json:"currency"`
	Available int64    `json:"available"` // you can transfer or refund this now
	Pending   int64    `json:"pending"`   // collected, still in the maturation hold
	Reserved  int64    `json:"reserved"`  // set aside for transfers in flight
}
