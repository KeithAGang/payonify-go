package payonify

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	localRule = "must be a Local number: 9 digits starting with 7"
	localHint = "write it without the country code, such as 772111111"
)

func validCreate() ChargeCreateParams {
	return ChargeCreateParams{Amount: 100, Currency: CurrencyUSD, Source: SourcePOS}
}

func fullShipping() *Shipping {
	return &Shipping{
		Name: "Lelah", Carrier: "Fedex", TrackingNumber: "rzn1ip1xhlssc65zum9m", Phone: "759.728.6676 x259",
		Address: Address{Line1: "2245 Rosanna Creek", Line2: "Apt. 408", City: "Harare", Province: "Harare", Country: "ZW"},
	}
}

func problemsEqual(t *testing.T, got, want []Problem) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("validate =\n%#v\nwant\n%#v", got, want)
	}
}

func rep(s string, n int) string { return strings.Repeat(s, n) }

func TestSourceConsts(t *testing.T) {
	for c, want := range map[Source]string{SourcePOS: "pos", SourceWeb: "web", SourceMobile: "mobile", SourceUSSD: "ussd"} {
		if string(c) != want {
			t.Errorf("Source %q, want %q", c, want)
		}
	}
}

func TestChargeCreateParamsValidate(t *testing.T) {
	ecoPM := func(n string) *PaymentMethod {
		return &PaymentMethod{MobileMoney: &MobileMoney{EcoCash: &MobileMoneyAccount{MobileNumber: n}}}
	}
	with := func(f func(*ChargeCreateParams)) ChargeCreateParams {
		p := validCreate()
		f(&p)
		return p
	}
	tests := []struct {
		name string
		p    ChargeCreateParams
		want []Problem
	}{
		{"minimal", validCreate(), nil},
		{"ecocash confirm", with(func(p *ChargeCreateParams) { p.PaymentMethod = EcoCash("772111111"); p.Confirm = true }), nil},
		{"innbucks", with(func(p *ChargeCreateParams) { p.PaymentMethod = InnBucks(); p.Confirm = true }), nil},
		{"innbucks number", with(func(p *ChargeCreateParams) { p.PaymentMethod = InnBucksWithNumber("771234567") }), nil},
		{"omari", with(func(p *ChargeCreateParams) { p.PaymentMethod = Omari("771234567"); p.Confirm = true }), nil},
		{"onemoney", with(func(p *ChargeCreateParams) { p.PaymentMethod = OneMoney("713111111") }), nil},
		{"full shipping", with(func(p *ChargeCreateParams) { p.Shipping = fullShipping() }), nil},
		{"metadata five keys", with(func(p *ChargeCreateParams) { p.Metadata = Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5"} }), nil},
		{"open sets", with(func(p *ChargeCreateParams) { p.Currency = "eur"; p.Source = "kiosk" }), nil},
		{"description 4", with(func(p *ChargeCreateParams) { p.Description = "abcd" }), nil},
		{"description 150", with(func(p *ChargeCreateParams) { p.Description = rep("a", 150) }), nil},
		{"description 4 multibyte", with(func(p *ChargeCreateParams) { p.Description = rep("é", 4) }), nil},
		{"description 150 multibyte", with(func(p *ChargeCreateParams) { p.Description = rep("é", 150) }), nil},
		{"statement 4", with(func(p *ChargeCreateParams) { p.StatementDescriptor = "abcd" }), nil},
		{"statement 22", with(func(p *ChargeCreateParams) { p.StatementDescriptor = rep("a", 22) }), nil},
		{"statement 22 multibyte", with(func(p *ChargeCreateParams) { p.StatementDescriptor = rep("日", 22) }), nil},

		{"amount 0", with(func(p *ChargeCreateParams) { p.Amount = 0 }),
			[]Problem{{Param: "amount", Rule: "must be at least 1", Got: "0", Hint: "amounts are in minor units: 100 is 1.00"}}},
		{"amount negative", with(func(p *ChargeCreateParams) { p.Amount = -5 }),
			[]Problem{{Param: "amount", Rule: "must be at least 1", Got: "-5", Hint: "amounts are in minor units: 100 is 1.00"}}},
		{"amount 1", with(func(p *ChargeCreateParams) { p.Amount = 1 }), nil},
		{"no currency", with(func(p *ChargeCreateParams) { p.Currency = "" }), []Problem{{Param: "currency", Rule: "is required"}}},
		{"no source", with(func(p *ChargeCreateParams) { p.Source = "" }), []Problem{{Param: "source", Rule: "is required"}}},
		{"confirm without payment method", with(func(p *ChargeCreateParams) { p.Confirm = true }), []Problem{{
			Param: "payment_method", Rule: "is required when confirm is true",
			Hint: `set PaymentMethod, for example payonify.EcoCash("772111111"), or leave Confirm false and call Charges.Confirm later`,
		}}},
		{"description 3", with(func(p *ChargeCreateParams) { p.Description = "abc" }),
			[]Problem{{Param: "description", Rule: "must be 4 to 150 characters", Got: "3 characters"}}},
		{"description 1", with(func(p *ChargeCreateParams) { p.Description = "a" }),
			[]Problem{{Param: "description", Rule: "must be 4 to 150 characters", Got: "1 character"}}},
		{"description 151", with(func(p *ChargeCreateParams) { p.Description = rep("a", 151) }),
			[]Problem{{Param: "description", Rule: "must be 4 to 150 characters", Got: "151 characters"}}},
		{"description 3 multibyte", with(func(p *ChargeCreateParams) { p.Description = rep("é", 3) }),
			[]Problem{{Param: "description", Rule: "must be 4 to 150 characters", Got: "3 characters"}}},
		{"description 151 multibyte", with(func(p *ChargeCreateParams) { p.Description = rep("é", 151) }),
			[]Problem{{Param: "description", Rule: "must be 4 to 150 characters", Got: "151 characters"}}},
		{"statement 3", with(func(p *ChargeCreateParams) { p.StatementDescriptor = "abc" }),
			[]Problem{{Param: "statement_descriptor", Rule: "must be 4 to 22 characters", Got: "3 characters"}}},
		{"statement 23", with(func(p *ChargeCreateParams) { p.StatementDescriptor = rep("a", 23) }),
			[]Problem{{Param: "statement_descriptor", Rule: "must be 4 to 22 characters", Got: "23 characters"}}},
		{"metadata six keys", with(func(p *ChargeCreateParams) {
			p.Metadata = Metadata{"a": "", "b": "", "c": "", "d": "", "e": "", "f": ""}
		}),
			[]Problem{{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}},
		{"payment method without mobile money", with(func(p *ChargeCreateParams) { p.PaymentMethod = &PaymentMethod{} }),
			[]Problem{{Param: "payment_method.mobile_money", Rule: "is required"}}},
		{"no provider", with(func(p *ChargeCreateParams) { p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{}} }),
			[]Problem{{Param: "payment_method.mobile_money", Rule: "must name one provider: ecocash, onemoney, innbucks or omari",
				Hint: `use a helper such as payonify.EcoCash("772111111")`}}},
		{"two providers", with(func(p *ChargeCreateParams) {
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{EcoCash: &MobileMoneyAccount{}, Omari: &OmariAccount{}}}
		}), []Problem{{Param: "payment_method.mobile_money", Rule: "must name only one provider", Got: "ecocash, omari"}}},
		{"four providers", with(func(p *ChargeCreateParams) {
			a := &MobileMoneyAccount{}
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{EcoCash: a, OneMoney: a, InnBucks: a, Omari: &OmariAccount{}}}
		}), []Problem{{Param: "payment_method.mobile_money", Rule: "must name only one provider", Got: "ecocash, onemoney, innbucks, omari"}}},
		{"ecocash no number", with(func(p *ChargeCreateParams) { p.PaymentMethod = ecoPM("") }),
			[]Problem{{Param: "payment_method.mobile_money.ecocash.mobile_number", Rule: "is required"}}},
		{"ecocash +27", with(func(p *ChargeCreateParams) { p.PaymentMethod = EcoCash("+27 82 123 4567") }),
			[]Problem{{Param: "payment_method.mobile_money.ecocash.mobile_number", Rule: localRule, Got: `"+27 82 123 4567"`, Hint: localHint}}},
		{"ecocash hand built international", with(func(p *ChargeCreateParams) { p.PaymentMethod = ecoPM("+263772111111") }),
			[]Problem{{Param: "payment_method.mobile_money.ecocash.mobile_number", Rule: localRule, Got: `"+263772111111"`, Hint: localHint}}},
		{"onemoney no number", with(func(p *ChargeCreateParams) {
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{OneMoney: &MobileMoneyAccount{}}}
		}), []Problem{{Param: "payment_method.mobile_money.onemoney.mobile_number", Rule: "is required"}}},
		{"onemoney bad number", with(func(p *ChargeCreateParams) { p.PaymentMethod = OneMoney("12\"3") }),
			[]Problem{{Param: "payment_method.mobile_money.onemoney.mobile_number", Rule: localRule, Got: `"12\"3"`, Hint: localHint}}},
		{"innbucks bad number", with(func(p *ChargeCreateParams) { p.PaymentMethod = InnBucksWithNumber("123") }),
			[]Problem{{Param: "payment_method.mobile_money.innbucks.mobile_number", Rule: localRule, Got: `"123"`, Hint: localHint}}},
		{"omari create no number", with(func(p *ChargeCreateParams) {
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{}}}
		}), []Problem{{Param: "payment_method.mobile_money.omari.mobile_number", Rule: "is required"}}},
		{"omari create bad number", with(func(p *ChargeCreateParams) { p.PaymentMethod = Omari("999") }),
			[]Problem{{Param: "payment_method.mobile_money.omari.mobile_number", Rule: localRule, Got: `"999"`, Hint: localHint}}},
		{"omari create with otp", with(func(p *ChargeCreateParams) {
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{MobileNumber: "771234567", OTP: "123456"}}}
		}), []Problem{{Param: "payment_method.mobile_money.omari.otp", Rule: "is only for Confirm"}}},
		{"omari create with otp reference", with(func(p *ChargeCreateParams) {
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{MobileNumber: "771234567", OTPReference: "R1"}}}
		}), []Problem{{Param: "payment_method.mobile_money.omari.otp_reference", Rule: "is only for Confirm"}}},
		{"omari create everything wrong", with(func(p *ChargeCreateParams) {
			p.PaymentMethod = &PaymentMethod{MobileMoney: &MobileMoney{Omari: &OmariAccount{OTP: "123456", OTPReference: "R1"}}}
		}), []Problem{
			{Param: "payment_method.mobile_money.omari.mobile_number", Rule: "is required"},
			{Param: "payment_method.mobile_money.omari.otp", Rule: "is only for Confirm"},
			{Param: "payment_method.mobile_money.omari.otp_reference", Rule: "is only for Confirm"},
		}},
		{"bad shipping is checked", with(func(p *ChargeCreateParams) { p.Shipping = &Shipping{} }), []Problem{
			{Param: "shipping.name", Rule: "is required"},
			{Param: "shipping.address.line1", Rule: "is required"},
			{Param: "shipping.address.city", Rule: "is required"},
			{Param: "shipping.address.country", Rule: "is required"},
		}},
		{"many problems in field order", ChargeCreateParams{
			Confirm: true, Description: "abc", StatementDescriptor: rep("a", 23), Shipping: &Shipping{},
			Metadata: Metadata{"a": "", "b": "", "c": "", "d": "", "e": "", "f": ""},
		}, []Problem{
			{Param: "amount", Rule: "must be at least 1", Got: "0", Hint: "amounts are in minor units: 100 is 1.00"},
			{Param: "currency", Rule: "is required"},
			{Param: "source", Rule: "is required"},
			{Param: "payment_method", Rule: "is required when confirm is true",
				Hint: `set PaymentMethod, for example payonify.EcoCash("772111111"), or leave Confirm false and call Charges.Confirm later`},
			{Param: "description", Rule: "must be 4 to 150 characters", Got: "3 characters"},
			{Param: "statement_descriptor", Rule: "must be 4 to 22 characters", Got: "23 characters"},
			{Param: "shipping.name", Rule: "is required"},
			{Param: "shipping.address.line1", Rule: "is required"},
			{Param: "shipping.address.city", Rule: "is required"},
			{Param: "shipping.address.country", Rule: "is required"},
			{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"},
		}},
		{"payment method problems come before description", ChargeCreateParams{
			Amount: 1, Currency: "usd", Source: "pos", PaymentMethod: EcoCash("1"), Description: "abc",
		}, []Problem{
			{Param: "payment_method.mobile_money.ecocash.mobile_number", Rule: localRule, Got: `"1"`, Hint: localHint},
			{Param: "description", Rule: "must be 4 to 150 characters", Got: "3 characters"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestChargeConfirmParamsValidate(t *testing.T) {
	omari := func(a OmariAccount) *PaymentMethod { return &PaymentMethod{MobileMoney: &MobileMoney{Omari: &a}} }
	omariNum := "payment_method.mobile_money.omari.mobile_number"
	tests := []struct {
		name string
		p    ChargeConfirmParams
		want []Problem
	}{
		{"ecocash", ChargeConfirmParams{PaymentMethod: EcoCash("772111111")}, nil},
		{"innbucks", ChargeConfirmParams{PaymentMethod: InnBucks()}, nil},
		{"omari otp", ChargeConfirmParams{PaymentMethod: OmariOTP("123456", "")}, nil},
		{"omari otp with reference", ChargeConfirmParams{PaymentMethod: OmariOTP("123456", "OTP1")}, nil},
		{"omari new code", ChargeConfirmParams{PaymentMethod: Omari("771234567")}, nil},
		{"omari otp with number", ChargeConfirmParams{PaymentMethod: omari(OmariAccount{MobileNumber: "771234567", OTP: "1"})}, nil},
		{"full", ChargeConfirmParams{
			PaymentMethod: EcoCash("772111111"), Description: "abcd", StatementDescriptor: "abcd", ReceiptEmail: "not checked",
			ReturnURL: "not checked", Shipping: fullShipping(), Metadata: Metadata{"a": "b"},
		}, nil},
		{"no payment method", ChargeConfirmParams{}, []Problem{{Param: "payment_method", Rule: "is required"}}},
		{"no mobile money", ChargeConfirmParams{PaymentMethod: &PaymentMethod{}},
			[]Problem{{Param: "payment_method.mobile_money", Rule: "is required"}}},
		{"two providers", ChargeConfirmParams{PaymentMethod: &PaymentMethod{MobileMoney: &MobileMoney{InnBucks: &MobileMoneyAccount{}, OneMoney: &MobileMoneyAccount{}}}},
			[]Problem{{Param: "payment_method.mobile_money", Rule: "must name only one provider", Got: "onemoney, innbucks"}}},
		{"ecocash bad number", ChargeConfirmParams{PaymentMethod: EcoCash("x")},
			[]Problem{{Param: "payment_method.mobile_money.ecocash.mobile_number", Rule: localRule, Got: `"x"`, Hint: localHint}}},
		{"omari nothing", ChargeConfirmParams{PaymentMethod: omari(OmariAccount{})},
			[]Problem{{Param: omariNum, Rule: "is required"}}},
		{"omari reference only", ChargeConfirmParams{PaymentMethod: omari(OmariAccount{OTPReference: "R1"})}, []Problem{
			{Param: omariNum, Rule: "is required"},
			{Param: "payment_method.mobile_money.omari.otp_reference", Rule: "needs otp"},
		}},
		{"omari otp with bad number", ChargeConfirmParams{PaymentMethod: omari(OmariAccount{OTP: "1", MobileNumber: "5"})},
			[]Problem{{Param: omariNum, Rule: localRule, Got: `"5"`, Hint: localHint}}},
		{"omari bad number, no otp", ChargeConfirmParams{PaymentMethod: Omari("5")},
			[]Problem{{Param: omariNum, Rule: localRule, Got: `"5"`, Hint: localHint}}},
		{"description 3", ChargeConfirmParams{PaymentMethod: InnBucks(), Description: "abc"},
			[]Problem{{Param: "description", Rule: "must be 4 to 150 characters", Got: "3 characters"}}},
		{"statement 23", ChargeConfirmParams{PaymentMethod: InnBucks(), StatementDescriptor: rep("a", 23)},
			[]Problem{{Param: "statement_descriptor", Rule: "must be 4 to 22 characters", Got: "23 characters"}}},
		{"metadata", ChargeConfirmParams{PaymentMethod: InnBucks(), Metadata: Metadata{"a": "", "b": "", "c": "", "d": "", "e": "", "f": ""}},
			[]Problem{{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}},
		{"shipping", ChargeConfirmParams{PaymentMethod: InnBucks(), Shipping: &Shipping{Name: "n", Address: Address{Line1: "l", City: "c", Country: "ZA"}}},
			[]Problem{{Param: "shipping.address.country", Rule: "must be ZW; only Zimbabwe is supported", Got: `"ZA"`}}},
		{"everything", ChargeConfirmParams{Description: "abc", StatementDescriptor: "abc", Shipping: &Shipping{}, Metadata: Metadata{"a": "", "b": "", "c": "", "d": "", "e": "", "f": ""}}, []Problem{
			{Param: "payment_method", Rule: "is required"},
			{Param: "description", Rule: "must be 4 to 150 characters", Got: "3 characters"},
			{Param: "statement_descriptor", Rule: "must be 4 to 22 characters", Got: "3 characters"},
			{Param: "shipping.name", Rule: "is required"},
			{Param: "shipping.address.line1", Rule: "is required"},
			{Param: "shipping.address.city", Rule: "is required"},
			{Param: "shipping.address.country", Rule: "is required"},
			{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestShippingLimits(t *testing.T) {
	fields := []struct {
		param string
		max   int
		set   func(*Shipping, string)
	}{
		{"shipping.name", 100, func(s *Shipping, v string) { s.Name = v }},
		{"shipping.carrier", 100, func(s *Shipping, v string) { s.Carrier = v }},
		{"shipping.tracking_number", 120, func(s *Shipping, v string) { s.TrackingNumber = v }},
		{"shipping.phone", 50, func(s *Shipping, v string) { s.Phone = v }},
		{"shipping.address.line1", 220, func(s *Shipping, v string) { s.Address.Line1 = v }},
		{"shipping.address.line2", 220, func(s *Shipping, v string) { s.Address.Line2 = v }},
		{"shipping.address.city", 150, func(s *Shipping, v string) { s.Address.City = v }},
		{"shipping.address.province", 150, func(s *Shipping, v string) { s.Address.Province = v }},
	}
	for _, f := range fields {
		for _, ch := range []string{"a", "é"} {
			t.Run(f.param+" "+ch, func(t *testing.T) {
				s := fullShipping()
				f.set(s, rep(ch, f.max))
				p := validCreate()
				p.Shipping = s
				problemsEqual(t, p.validate(), nil)

				s = fullShipping()
				f.set(s, rep(ch, f.max+1))
				p.Shipping = s
				want := []Problem{{Param: f.param, Rule: "must be at most " + strconv.Itoa(f.max) + " characters", Got: strconv.Itoa(f.max+1) + " characters"}}
				problemsEqual(t, p.validate(), want)
			})
		}
	}
}

func TestShippingRules(t *testing.T) {
	mod := func(f func(*Shipping)) *Shipping {
		s := fullShipping()
		f(s)
		return s
	}
	tests := []struct {
		name string
		s    *Shipping
		want []Problem
	}{
		{"full", fullShipping(), nil},
		{"optionals empty", mod(func(s *Shipping) {
			s.Carrier, s.TrackingNumber, s.Phone, s.Address.Line2, s.Address.Province = "", "", "", "", ""
		}), nil},
		{"phone is free text", mod(func(s *Shipping) { s.Phone = "not a number at all" }), nil},
		{"no name", mod(func(s *Shipping) { s.Name = "" }), []Problem{{Param: "shipping.name", Rule: "is required"}}},
		{"no line1", mod(func(s *Shipping) { s.Address.Line1 = "" }), []Problem{{Param: "shipping.address.line1", Rule: "is required"}}},
		{"no city", mod(func(s *Shipping) { s.Address.City = "" }), []Problem{{Param: "shipping.address.city", Rule: "is required"}}},
		{"no country", mod(func(s *Shipping) { s.Address.Country = "" }), []Problem{{Param: "shipping.address.country", Rule: "is required"}}},
		{"country ZA", mod(func(s *Shipping) { s.Address.Country = "ZA" }),
			[]Problem{{Param: "shipping.address.country", Rule: "must be ZW; only Zimbabwe is supported", Got: `"ZA"`}}},
		{"country lowercase", mod(func(s *Shipping) { s.Address.Country = "zw" }),
			[]Problem{{Param: "shipping.address.country", Rule: "must be ZW; only Zimbabwe is supported", Got: `"zw"`}}},
		{"country long", mod(func(s *Shipping) { s.Address.Country = "Zimbabwe" }),
			[]Problem{{Param: "shipping.address.country", Rule: "must be ZW; only Zimbabwe is supported", Got: `"Zimbabwe"`}}},
		{"all fields too long", &Shipping{
			Name: rep("a", 101), Carrier: rep("a", 101), TrackingNumber: rep("a", 121), Phone: rep("a", 51),
			Address: Address{Line1: rep("a", 221), Line2: rep("a", 221), City: rep("a", 151), Province: rep("a", 151), Country: "ZW"},
		}, []Problem{
			{Param: "shipping.name", Rule: "must be at most 100 characters", Got: "101 characters"},
			{Param: "shipping.carrier", Rule: "must be at most 100 characters", Got: "101 characters"},
			{Param: "shipping.tracking_number", Rule: "must be at most 120 characters", Got: "121 characters"},
			{Param: "shipping.phone", Rule: "must be at most 50 characters", Got: "51 characters"},
			{Param: "shipping.address.line1", Rule: "must be at most 220 characters", Got: "221 characters"},
			{Param: "shipping.address.line2", Rule: "must be at most 220 characters", Got: "221 characters"},
			{Param: "shipping.address.city", Rule: "must be at most 150 characters", Got: "151 characters"},
			{Param: "shipping.address.province", Rule: "must be at most 150 characters", Got: "151 characters"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validCreate()
			p.Shipping = tt.s
			problemsEqual(t, p.validate(), tt.want)
		})
	}
}

func TestChargeCancelParamsValidate(t *testing.T) {
	for _, p := range []ChargeCancelParams{{}, {CancellationReason: CancellationReasonFraudulent}, {CancellationReason: "anything"}} {
		if got := p.validate(); got != nil {
			t.Errorf("validate(%+v) = %#v, want nil", p, got)
		}
	}
}

var (
	allFilterStatuses = []ChargeStatus{
		ChargeStatusRequiresPaymentMethod, ChargeStatusRequiresConfirmation, ChargeStatusRequiresAuthorization,
		ChargeStatusPending, ChargeStatusSucceeded, ChargeStatusFailed, ChargeStatusCancelled,
	}
	statusRule = "is not a filter value: use requires_payment_method, requires_confirmation, requires_authorization, pending, succeeded, failed or cancelled"
)

func TestChargeListParamsValidate(t *testing.T) {
	d := func(y int, m int, day int) Date { return Date{y, time.Month(m), day} }
	tests := []struct {
		name string
		p    ChargeListParams
		want []Problem
	}{
		{"zero", ChargeListParams{}, nil},
		{"same day", ChargeListParams{StartDate: d(2024, 3, 5), EndDate: d(2024, 3, 5)}, nil},
		{"start before end", ChargeListParams{StartDate: d(2024, 3, 5), EndDate: d(2024, 3, 6)}, nil},
		{"start only", ChargeListParams{StartDate: d(2024, 3, 5)}, nil},
		{"end only", ChargeListParams{EndDate: d(2024, 3, 5)}, nil},
		{"usd", ChargeListParams{Currency: CurrencyUSD}, nil},
		{"zwg", ChargeListParams{Currency: CurrencyZWG}, nil},
		{"paging is checked", ChargeListParams{ListParams: ListParams{First: 101}},
			[]Problem{{Param: "first", Rule: "must be between 1 and 100", Got: "101"}}},
		{"start after end", ChargeListParams{StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"}}},
		{"bad start date", ChargeListParams{StartDate: d(2024, 2, 30)},
			[]Problem{{Param: "start_date", Rule: "must be a real calendar date", Got: "2024-02-30"}}},
		{"bad end date", ChargeListParams{EndDate: d(2024, 13, 1)},
			[]Problem{{Param: "end_date", Rule: "must be a real calendar date", Got: "2024-13-01"}}},
		{"bad date skips the order check", ChargeListParams{StartDate: d(2024, 2, 30), EndDate: d(2024, 1, 1)},
			[]Problem{{Param: "start_date", Rule: "must be a real calendar date", Got: "2024-02-30"}}},
		{"processing", ChargeListParams{Status: ChargeStatusProcessing}, []Problem{{
			Param: "status", Rule: statusRule, Got: `"processing"`,
			Hint: "processing is short-lived and can't be filtered on; filter on pending instead",
		}}},
		{"unknown status", ChargeListParams{Status: "Succeeded"}, []Problem{{Param: "status", Rule: statusRule, Got: `"Succeeded"`}}},
		{"unknown currency", ChargeListParams{Currency: "eur"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"eur"`}}},
		{"uppercase currency", ChargeListParams{Currency: "USD"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"USD"`}}},
		{"everything", ChargeListParams{
			ListParams: ListParams{Last: 200}, Status: "x", Currency: "y", StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5),
		}, []Problem{
			{Param: "last", Rule: "must be between 1 and 100", Got: "200"},
			{Param: "status", Rule: statusRule, Got: `"x"`},
			{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"y"`},
			{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

// The contract module lists the spec's filter values; this test pins what validate accepts.
func TestChargeListFilterSet(t *testing.T) {
	for _, s := range allFilterStatuses {
		if got := (ChargeListParams{Status: s}).validate(); got != nil {
			t.Errorf("status %q refused: %#v", s, got)
		}
	}
	if got := (ChargeListParams{Status: ChargeStatusProcessing}).validate(); len(got) != 1 || got[0].Param != "status" {
		t.Errorf("processing accepted: %#v", got)
	}
	for _, c := range []Currency{CurrencyUSD, CurrencyZWG} {
		if got := (ChargeListParams{Currency: c}).validate(); got != nil {
			t.Errorf("currency %q refused: %#v", c, got)
		}
	}
}

func TestChargeListParamsValues(t *testing.T) {
	tests := []struct {
		name string
		p    ChargeListParams
		want string
	}{
		{"zero", ChargeListParams{}, ""},
		{"paging only", ChargeListParams{ListParams: ListParams{First: 5, After: "c1"}}, "after=c1&first=5"},
		{"status", ChargeListParams{Status: ChargeStatusSucceeded}, "status=succeeded"},
		{"currency", ChargeListParams{Currency: CurrencyZWG}, "currency=zwg"},
		{"start date", ChargeListParams{StartDate: Date{2024, 1, 5}}, "start_date=2024-01-05"},
		{"end date", ChargeListParams{EndDate: Date{2024, 12, 31}}, "end_date=2024-12-31"},
		{"all", ChargeListParams{
			ListParams: ListParams{Last: 3, Before: "b"}, Status: ChargeStatusFailed, Currency: CurrencyUSD,
			StartDate: Date{2024, 1, 5}, EndDate: Date{2024, 12, 31},
		}, "before=b&currency=usd&end_date=2024-12-31&last=3&start_date=2024-01-05&status=failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.values().Encode(); got != tt.want {
				t.Errorf("values = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestChargeParamsJSON(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"zero create", ChargeCreateParams{}, `{"amount":0,"currency":"","source":""}`},
		{"minimal create", validCreate(), `{"amount":100,"currency":"usd","source":"pos"}`},
		{"full create", ChargeCreateParams{
			Amount: 5, Currency: "zwg", Source: "web", PaymentMethod: InnBucks(), Confirm: true, Description: "desc",
			StatementDescriptor: "stmt", ReceiptEmail: "a@b.c", ReturnURL: "https://x", Metadata: Metadata{"k": "v"},
		}, `{"amount":5,"currency":"zwg","source":"web","payment_method":{"mobile_money":{"innbucks":{}}},"confirm":true,` +
			`"description":"desc","statement_descriptor":"stmt","receipt_email":"a@b.c","return_url":"https://x","metadata":{"k":"v"}}`},
		{"zero confirm", ChargeConfirmParams{}, `{"payment_method":null}`},
		{"confirm omari otp", ChargeConfirmParams{PaymentMethod: OmariOTP("1", "")}, `{"payment_method":{"mobile_money":{"omari":{"otp":"1"}}}}`},
		{"confirm with extras", ChargeConfirmParams{PaymentMethod: EcoCash("772111111"), Description: "desc", Metadata: Metadata{"k": "v"}},
			`{"payment_method":{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}},"description":"desc","metadata":{"k":"v"}}`},
		{"zero cancel", ChargeCancelParams{}, `{}`},
		{"cancel", ChargeCancelParams{CancellationReason: CancellationReasonDuplicate}, `{"cancellation_reason":"duplicate"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.v)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.want {
				t.Errorf("got  %s\nwant %s", b, tt.want)
			}
		})
	}
}
