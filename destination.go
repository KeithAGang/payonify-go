package payonify

// Destination is where a payout or transfer sends money. Only EcoCash is supported.
type Destination struct {
	MobileMoney *DestinationMobileMoney `json:"mobile_money"`
}

// DestinationMobileMoney names the mobile money provider of a Destination.
type DestinationMobileMoney struct {
	EcoCash *MobileMoneyAccount `json:"ecocash"`
}

// EcoCashDestination returns an EcoCash destination, with the number normalised like EcoCash() does.
// A bad number is kept as given, so validation reports it.
func EcoCashDestination(number string) *Destination {
	return &Destination{MobileMoney: &DestinationMobileMoney{EcoCash: &MobileMoneyAccount{localOrAsGiven(number)}}}
}

// validate checks the destination. param is the path of d in the request: "destination" for a payout, or ""
// when the destination fields sit at the top level, as for a transfer.
func (d *Destination) validate(param string) []Problem {
	join := func(rest string) string {
		if param == "" {
			return rest
		}
		return param + "." + rest
	}
	switch {
	case d == nil:
		if param == "" {
			param = "destination"
		}
		return []Problem{{Param: param, Rule: "is required"}}
	case d.MobileMoney == nil:
		return []Problem{{Param: join("mobile_money"), Rule: "is required"}}
	case d.MobileMoney.EcoCash == nil:
		return []Problem{{Param: join("mobile_money.ecocash"), Rule: "is required"}}
	}
	return numberProblems(join("mobile_money.ecocash.mobile_number"), d.MobileMoney.EcoCash.MobileNumber, true)
}
