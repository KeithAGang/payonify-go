package payonify

import (
	"strconv"
	"strings"
	"unicode"
)

// PaymentMethod says how a customer pays a charge. Build one with a helper such as EcoCash.
type PaymentMethod struct {
	MobileMoney *MobileMoney `json:"mobile_money,omitempty"`
}

// MobileMoney holds the provider. Set exactly one.
type MobileMoney struct {
	EcoCash  *MobileMoneyAccount `json:"ecocash,omitempty"`
	OneMoney *MobileMoneyAccount `json:"onemoney,omitempty"`
	InnBucks *MobileMoneyAccount `json:"innbucks,omitempty"`
	Omari    *OmariAccount       `json:"omari,omitempty"`
}

// MobileMoneyAccount is the customer's account with EcoCash, OneMoney or InnBucks.
type MobileMoneyAccount struct {
	MobileNumber string `json:"mobile_number,omitempty"` // Local number
}

// OmariAccount is the customer's O'mari account.
type OmariAccount struct {
	MobileNumber string `json:"mobile_number,omitempty"` // Local number
	OTP          string `json:"otp,omitempty"`           // Confirm only
	OTPReference string `json:"otp_reference,omitempty"` // Confirm only
}

// EcoCash pays with EcoCash. The number goes through LocalNumber; a bad one is kept as given, so validation reports it.
func EcoCash(number string) *PaymentMethod {
	return &PaymentMethod{MobileMoney: &MobileMoney{EcoCash: &MobileMoneyAccount{localOrAsGiven(number)}}}
}

// OneMoney pays with OneMoney. The number goes through LocalNumber.
func OneMoney(number string) *PaymentMethod {
	return &PaymentMethod{MobileMoney: &MobileMoney{OneMoney: &MobileMoneyAccount{localOrAsGiven(number)}}}
}

// InnBucks pays with InnBucks and no number: the customer gets a payment code.
func InnBucks() *PaymentMethod {
	return &PaymentMethod{MobileMoney: &MobileMoney{InnBucks: &MobileMoneyAccount{}}}
}

// InnBucksWithNumber pays with InnBucks and gives the customer's number. The number goes through LocalNumber.
func InnBucksWithNumber(number string) *PaymentMethod {
	return &PaymentMethod{MobileMoney: &MobileMoney{InnBucks: &MobileMoneyAccount{localOrAsGiven(number)}}}
}

// Omari pays with O'mari: for Create, or on Confirm to ask O'mari for a new OTP. The number goes through LocalNumber.
func Omari(number string) *PaymentMethod {
	return &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{MobileNumber: localOrAsGiven(number)}}}
}

// OmariOTP confirms an O'mari charge with the code the customer received. otpReference may be "".
func OmariOTP(otp, otpReference string) *PaymentMethod {
	return &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{OTP: otp, OTPReference: otpReference}}}
}

func localOrAsGiven(number string) string {
	n, _ := LocalNumber(number)
	return n
}

// LocalNumber returns the Local number form of a Zimbabwean mobile number (9 digits starting with 7) and true,
// or number unchanged and false. It drops whitespace, "-", ".", "(" and ")", then one prefix: +263, 00263, 263 or 0.
func LocalNumber(number string) (string, bool) {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("-.()", r) {
			return -1
		}
		return r
	}, number)
	for _, p := range []string{"+263", "00263", "263", "0"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			s = rest
			break
		}
	}
	if len(s) != 9 || s[0] != '7' {
		return number, false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return number, false
		}
	}
	return s, true
}

const (
	numberRule = "must be a Local number: 9 digits starting with 7"
	numberHint = "write it without the country code, such as 772111111"
)

// validate checks the payment method for Create (confirm false) or Confirm (confirm true).
func (pm *PaymentMethod) validate(confirm bool) []Problem {
	const base = "payment_method.mobile_money"
	if pm.MobileMoney == nil {
		return []Problem{{Param: base, Rule: "is required"}}
	}
	m := pm.MobileMoney
	var names []string
	for _, p := range []struct {
		name string
		set  bool
	}{{"ecocash", m.EcoCash != nil}, {"onemoney", m.OneMoney != nil}, {"innbucks", m.InnBucks != nil}, {"omari", m.Omari != nil}} {
		if p.set {
			names = append(names, p.name)
		}
	}
	switch {
	case len(names) == 0:
		return []Problem{{Param: base, Rule: "must name one provider: ecocash, onemoney, innbucks or omari",
			Hint: `use a helper such as payonify.EcoCash("772111111")`}}
	case len(names) > 1:
		return []Problem{{Param: base, Rule: "must name only one provider", Got: strings.Join(names, ", ")}}
	}
	switch names[0] {
	case "ecocash":
		return numberProblems(base+".ecocash.mobile_number", m.EcoCash.MobileNumber, true)
	case "onemoney":
		return numberProblems(base+".onemoney.mobile_number", m.OneMoney.MobileNumber, true)
	case "innbucks":
		return numberProblems(base+".innbucks.mobile_number", m.InnBucks.MobileNumber, false)
	}
	o, p := m.Omari, base+".omari"
	if !confirm {
		out := numberProblems(p+".mobile_number", o.MobileNumber, true)
		if o.OTP != "" {
			out = append(out, Problem{Param: p + ".otp", Rule: "is only for Confirm"})
		}
		if o.OTPReference != "" {
			out = append(out, Problem{Param: p + ".otp_reference", Rule: "is only for Confirm"})
		}
		return out
	}
	out := numberProblems(p+".mobile_number", o.MobileNumber, o.OTP == "")
	if o.OTPReference != "" && o.OTP == "" {
		out = append(out, Problem{Param: p + ".otp_reference", Rule: "needs otp"})
	}
	return out
}

// numberProblems checks a number as it stands: no second normalisation.
func numberProblems(param, number string, required bool) []Problem {
	if number == "" {
		if required {
			return []Problem{{Param: param, Rule: "is required"}}
		}
		return nil
	}
	if n, ok := LocalNumber(number); !ok || n != number {
		return []Problem{{Param: param, Rule: numberRule, Got: strconv.Quote(number), Hint: numberHint}}
	}
	return nil
}
