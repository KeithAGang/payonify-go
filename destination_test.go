package payonify

import (
	"encoding/json"
	"testing"
)

func TestEcoCashDestination(t *testing.T) {
	for in, want := range map[string]string{
		"+263 77 211 1111": "772111111",
		"0772111111":       "772111111",
		"772111111":        "772111111",
		"12345":            "12345", // a bad number is kept as given, so validation reports it
	} {
		d := EcoCashDestination(in)
		if d == nil || d.MobileMoney == nil || d.MobileMoney.EcoCash == nil || d.MobileMoney.EcoCash.MobileNumber != want {
			t.Errorf("EcoCashDestination(%q) = %+v, want number %q", in, d, want)
		}
	}
}

func TestDestinationJSON(t *testing.T) {
	b, err := json.Marshal(EcoCashDestination("0772111111"))
	const want = `{"mobile_money":{"ecocash":{"mobile_number":"772111111"}}}`
	if err != nil || string(b) != want {
		t.Errorf("json = %s, %v; want %s", b, err, want)
	}
}

func TestDestinationValidate(t *testing.T) {
	const num = "mobile_money.ecocash.mobile_number"
	bad := func(param, n string) []Problem {
		return []Problem{{Param: param, Rule: numberRule, Got: `"` + n + `"`, Hint: numberHint}}
	}
	empty := &Destination{MobileMoney: &DestinationMobileMoney{EcoCash: &MobileMoneyAccount{}}}
	withNumber := func(n string) *Destination {
		return &Destination{MobileMoney: &DestinationMobileMoney{EcoCash: &MobileMoneyAccount{MobileNumber: n}}}
	}
	tests := []struct {
		name  string
		d     *Destination
		param string
		want  []Problem
	}{
		{"valid", withNumber("772111111"), "destination", nil},
		{"valid no param", withNumber("772111111"), "", nil},
		{"nil", nil, "destination", []Problem{{Param: "destination", Rule: "is required"}}},
		{"nil no param", nil, "", []Problem{{Param: "destination", Rule: "is required"}}},
		{"no mobile_money", &Destination{}, "destination", []Problem{{Param: "destination.mobile_money", Rule: "is required"}}},
		{"no mobile_money, no param", &Destination{}, "", []Problem{{Param: "mobile_money", Rule: "is required"}}},
		{"no ecocash", &Destination{MobileMoney: &DestinationMobileMoney{}}, "destination",
			[]Problem{{Param: "destination.mobile_money.ecocash", Rule: "is required"}}},
		{"no ecocash, no param", &Destination{MobileMoney: &DestinationMobileMoney{}}, "",
			[]Problem{{Param: "mobile_money.ecocash", Rule: "is required"}}},
		{"no number", empty, "destination", []Problem{{Param: "destination." + num, Rule: "is required"}}},
		{"no number, no param", empty, "", []Problem{{Param: num, Rule: "is required"}}},
		{"country code is not normalised again", withNumber("+263772111111"), "destination", bad("destination."+num, "+263772111111")},
		{"too short", withNumber("77211111"), "destination", bad("destination."+num, "77211111")},
		{"bad number, no param", withNumber("0772111111"), "", bad(num, "0772111111")},
		{"letters", withNumber("77211111a"), "destination", bad("destination."+num, "77211111a")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.d.validate(tt.param), tt.want) })
	}
}
