package payonify

import (
	"regexp"
	"testing"
)

func TestLocalNumber(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"+263 77 211 1111", "772111111", true},
		{"263772111111", "772111111", true},
		{"00263772111111", "772111111", true},
		{"0772-111-111", "772111111", true},
		{"(077) 211 1111", "772111111", true},
		{"772 111 111", "772111111", true},
		{"772\t111111", "772111111", true},
		{"772111111", "772111111", true},
		{"0772.111.111", "772111111", true},
		{"  772111111\n", "772111111", true},
		{"+263772111111", "772111111", true},
		{"713111111", "713111111", true},
		{"+27 82 123 4567", "+27 82 123 4567", false},
		{"0123456789", "0123456789", false},
		{"77211111", "77211111", false},
		{"7721111111", "7721111111", false},
		{"77211111a", "77211111a", false},
		{"٧٧٢١١١١١١", "٧٧٢١١١١١١", false},
		{"", "", false},
		{"   ", "   ", false},
		{"+2630772111111", "+2630772111111", false},
		{"+263", "+263", false},
		{"0", "0", false},
		{"872111111", "872111111", false},
		{"0872111111", "0872111111", false},
		{"+263+263772111111", "+263+263772111111", false},
		{"263263772111111", "263263772111111", false},
		{"00772111111", "00772111111", false},
		{"+772111111", "+772111111", false},
		{"７７２１１１１１１", "７７２１１１１１１", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := LocalNumber(tt.in)
			if got != tt.want || ok != tt.ok {
				t.Errorf("LocalNumber(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

var localForm = regexp.MustCompile(`^7[0-9]{8}$`)

func FuzzLocalNumber(f *testing.F) {
	for _, s := range []string{
		"+263 77 211 1111", "263772111111", "00263772111111", "0772-111-111", "(077) 211 1111",
		"772 111 111", "772\t111111", "772111111", "+27 82 123 4567", "٧٧٢١١١١١١", "", "+2630772111111",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := LocalNumber(s)
		if !ok {
			if got != s {
				t.Fatalf("LocalNumber(%q) failed but changed the input to %q", s, got)
			}
			return
		}
		if !localForm.MatchString(got) {
			t.Fatalf("LocalNumber(%q) = %q, true; not a Local number", s, got)
		}
		again, ok2 := LocalNumber(got)
		if !ok2 || again != got {
			t.Fatalf("LocalNumber(%q) = %q, %v; want %q, true", got, again, ok2, got)
		}
	})
}

func TestPaymentMethodHelpersJSON(t *testing.T) {
	tests := []struct {
		name string
		pm   *PaymentMethod
		want string
	}{
		{"EcoCash", EcoCash("+263 77 211 1111"), `{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}`},
		{"EcoCash spaced", EcoCash("0772 111 111"), `{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}`},
		{"OneMoney", OneMoney("0713 111 111"), `{"mobile_money":{"onemoney":{"mobile_number":"713111111"}}}`},
		{"InnBucks", InnBucks(), `{"mobile_money":{"innbucks":{}}}`},
		{"InnBucksWithNumber", InnBucksWithNumber("(077) 123 4567"), `{"mobile_money":{"innbucks":{"mobile_number":"771234567"}}}`},
		{"Omari", Omari("263771234567"), `{"mobile_money":{"omari":{"mobile_number":"771234567"}}}`},
		{"OmariOTP", OmariOTP("123456", "OTP123456"), `{"mobile_money":{"omari":{"otp":"123456","otp_reference":"OTP123456"}}}`},
		{"OmariOTP no reference", OmariOTP("123456", ""), `{"mobile_money":{"omari":{"otp":"123456"}}}`},
		{"EcoCash bad number kept", EcoCash("+27 82 123 4567"), `{"mobile_money":{"ecocash":{"mobile_number":"+27 82 123 4567"}}}`},
		{"OneMoney bad number kept", OneMoney("abc"), `{"mobile_money":{"onemoney":{"mobile_number":"abc"}}}`},
		{"InnBucksWithNumber bad number kept", InnBucksWithNumber("12"), `{"mobile_money":{"innbucks":{"mobile_number":"12"}}}`},
		{"Omari bad number kept", Omari("0123456789"), `{"mobile_money":{"omari":{"mobile_number":"0123456789"}}}`},
		{"empty", &PaymentMethod{}, `{}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.pm)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.want {
				t.Errorf("got  %s\nwant %s", b, tt.want)
			}
		})
	}
}

func TestPaymentMethodHelpersAreFresh(t *testing.T) {
	a, b := EcoCash("772111111"), EcoCash("772111111")
	if a == b || a.MobileMoney == b.MobileMoney || a.MobileMoney.EcoCash == b.MobileMoney.EcoCash {
		t.Error("helpers must return a new value each call")
	}
}
