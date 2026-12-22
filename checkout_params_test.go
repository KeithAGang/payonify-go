package payonify

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeithAGang/payonify-go/internal/wire"
)

func validItem() LineItemParams { return LineItemParams{Name: "Pizza", UnitAmount: 111} }

func validCheckout() CheckoutSessionCreateParams {
	return CheckoutSessionCreateParams{
		LineItems:  []LineItemParams{validItem()},
		SuccessURL: "https://example.com/success?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:  "https://example.com/cancel",
		Currency:   CurrencyUSD,
	}
}

func items(n int) []LineItemParams {
	out := make([]LineItemParams, n)
	for i := range out {
		out[i] = validItem()
	}
	return out
}

func checkoutWith(f func(*CheckoutSessionCreateParams)) CheckoutSessionCreateParams {
	p := validCheckout()
	f(&p)
	return p
}

// itemWith returns a valid checkout whose only item is changed by f.
func itemWith(f func(*LineItemParams)) CheckoutSessionCreateParams {
	return checkoutWith(func(p *CheckoutSessionCreateParams) { f(&p.LineItems[0]) })
}

func fiveKeys() Metadata { return Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5"} }

func TestCheckoutCreateParamsValid(t *testing.T) {
	maximal := CheckoutSessionCreateParams{
		LineItems:          items(50),
		Mode:               CheckoutModePayment,
		SuccessURL:         "https://example.com/s",
		CancelURL:          "https://example.com/c",
		Currency:           CurrencyZWG,
		CustomerEmail:      "a@example.com",
		ClientReferenceID:  "cart-1",
		Source:             SourceWeb,
		Metadata:           fiveKeys(),
		ExpandLineItems:    true,
		SubmitType:         SubmitTypeBook,
		PaymentMethodTypes: make([]CheckoutPaymentMethod, 8),
		Shipping:           fullShipping(),
	}
	for i := range maximal.PaymentMethodTypes {
		maximal.PaymentMethodTypes[i] = CheckoutPaymentMethodEcoCash
	}
	maximal.LineItems[0] = LineItemParams{Name: "ab", UnitAmount: 1, Description: "abcd", Quantity: 1, Images: []string{"u1", "u2"}}
	maximal.LineItems[1] = LineItemParams{Name: rep("x", 70), UnitAmount: 1 << 40, Description: rep("d", 150), Quantity: 99, Images: []string{"u1"}}
	maximal.LineItems[2] = LineItemParams{Name: rep("é", 70), UnitAmount: 5}
	for name, p := range map[string]CheckoutSessionCreateParams{"minimal": validCheckout(), "maximal": maximal} {
		t.Run(name, func(t *testing.T) { problemsEqual(t, p.validate(), nil) })
	}
}

func TestCheckoutCreateParamsValidate(t *testing.T) {
	tests := []struct {
		name string
		p    CheckoutSessionCreateParams
		want []Problem
	}{
		{"nil items", checkoutWith(func(p *CheckoutSessionCreateParams) { p.LineItems = nil }),
			[]Problem{{Param: "line_items", Rule: "is required"}}},
		{"empty items", checkoutWith(func(p *CheckoutSessionCreateParams) { p.LineItems = []LineItemParams{} }),
			[]Problem{{Param: "line_items", Rule: "is required"}}},
		{"50 items", checkoutWith(func(p *CheckoutSessionCreateParams) { p.LineItems = items(50) }), nil},
		{"51 items", checkoutWith(func(p *CheckoutSessionCreateParams) { p.LineItems = items(51) }),
			[]Problem{{Param: "line_items", Rule: "must have at most 50 items", Got: "51 items"}}},
		{"name empty", itemWith(func(i *LineItemParams) { i.Name = "" }),
			[]Problem{{Param: "line_items[0].name", Rule: "is required"}}},
		{"name 1 char", itemWith(func(i *LineItemParams) { i.Name = "a" }),
			[]Problem{{Param: "line_items[0].name", Rule: "must be 2 to 70 characters", Got: "1 character"}}},
		{"name 2 chars", itemWith(func(i *LineItemParams) { i.Name = "ab" }), nil},
		{"name 70 chars", itemWith(func(i *LineItemParams) { i.Name = rep("a", 70) }), nil},
		{"name 71 chars", itemWith(func(i *LineItemParams) { i.Name = rep("a", 71) }),
			[]Problem{{Param: "line_items[0].name", Rule: "must be 2 to 70 characters", Got: "71 characters"}}},
		{"name 70 runes of 2 bytes", itemWith(func(i *LineItemParams) { i.Name = rep("é", 70) }), nil},
		{"name 71 runes of 2 bytes", itemWith(func(i *LineItemParams) { i.Name = rep("é", 71) }),
			[]Problem{{Param: "line_items[0].name", Rule: "must be 2 to 70 characters", Got: "71 characters"}}},
		{"unit amount 0", itemWith(func(i *LineItemParams) { i.UnitAmount = 0 }),
			[]Problem{{Param: "line_items[0].unit_amount", Rule: "must be at least 1 (minor units)", Got: "0"}}},
		{"unit amount -1", itemWith(func(i *LineItemParams) { i.UnitAmount = -1 }),
			[]Problem{{Param: "line_items[0].unit_amount", Rule: "must be at least 1 (minor units)", Got: "-1"}}},
		{"unit amount 1", itemWith(func(i *LineItemParams) { i.UnitAmount = 1 }), nil},
		{"description 3", itemWith(func(i *LineItemParams) { i.Description = "abc" }),
			[]Problem{{Param: "line_items[0].description", Rule: "must be 4 to 150 characters", Got: "3 characters"}}},
		{"description 4", itemWith(func(i *LineItemParams) { i.Description = "abcd" }), nil},
		{"description 150", itemWith(func(i *LineItemParams) { i.Description = rep("a", 150) }), nil},
		{"description 151", itemWith(func(i *LineItemParams) { i.Description = rep("a", 151) }),
			[]Problem{{Param: "line_items[0].description", Rule: "must be 4 to 150 characters", Got: "151 characters"}}},
		{"quantity 0 is omitted", itemWith(func(i *LineItemParams) { i.Quantity = 0 }), nil},
		{"quantity 1", itemWith(func(i *LineItemParams) { i.Quantity = 1 }), nil},
		{"quantity 99", itemWith(func(i *LineItemParams) { i.Quantity = 99 }), nil},
		{"quantity 100", itemWith(func(i *LineItemParams) { i.Quantity = 100 }),
			[]Problem{{Param: "line_items[0].quantity", Rule: "must be between 1 and 99", Got: "100"}}},
		{"quantity -1", itemWith(func(i *LineItemParams) { i.Quantity = -1 }),
			[]Problem{{Param: "line_items[0].quantity", Rule: "must be between 1 and 99", Got: "-1"}}},
		{"2 images", itemWith(func(i *LineItemParams) { i.Images = []string{"a", "b"} }), nil},
		{"3 images", itemWith(func(i *LineItemParams) { i.Images = []string{"a", "b", "c"} }),
			[]Problem{{Param: "line_items[0].images", Rule: "must have at most 2 URLs", Got: "3 URLs"}}},
		{"fourth item is index 3", checkoutWith(func(p *CheckoutSessionCreateParams) {
			p.LineItems = items(5)
			p.LineItems[3].Name = ""
		}), []Problem{{Param: "line_items[3].name", Rule: "is required"}}},
		{"items 0 and 2 in order", checkoutWith(func(p *CheckoutSessionCreateParams) {
			p.LineItems = items(3)
			p.LineItems[2].UnitAmount = 0
			p.LineItems[0].Quantity = 100
		}), []Problem{
			{Param: "line_items[0].quantity", Rule: "must be between 1 and 99", Got: "100"},
			{Param: "line_items[2].unit_amount", Rule: "must be at least 1 (minor units)", Got: "0"},
		}},
		{"no success url", checkoutWith(func(p *CheckoutSessionCreateParams) { p.SuccessURL = "" }),
			[]Problem{{Param: "success_url", Rule: "is required"}}},
		{"no cancel url", checkoutWith(func(p *CheckoutSessionCreateParams) { p.CancelURL = "" }),
			[]Problem{{Param: "cancel_url", Rule: "is required"}}},
		{"no currency", checkoutWith(func(p *CheckoutSessionCreateParams) { p.Currency = "" }),
			[]Problem{{Param: "currency", Rule: "is required"}}},
		{"url format is not checked", checkoutWith(func(p *CheckoutSessionCreateParams) { p.SuccessURL, p.CancelURL = "not a url", "::" }), nil},
		{"enums are not checked", checkoutWith(func(p *CheckoutSessionCreateParams) {
			p.Mode, p.Currency, p.Source, p.SubmitType = "subscription", "eur", "fax", "tip"
			p.PaymentMethodTypes = []CheckoutPaymentMethod{"bitcoin"}
			p.CustomerEmail = "not an email"
		}), nil},
		{"card with zwg is not checked", checkoutWith(func(p *CheckoutSessionCreateParams) {
			p.Currency = CurrencyZWG
			p.PaymentMethodTypes = []CheckoutPaymentMethod{CheckoutPaymentMethodCard}
		}), nil},
		{"8 methods", checkoutWith(func(p *CheckoutSessionCreateParams) { p.PaymentMethodTypes = make([]CheckoutPaymentMethod, 8) }), nil},
		{"9 methods", checkoutWith(func(p *CheckoutSessionCreateParams) { p.PaymentMethodTypes = make([]CheckoutPaymentMethod, 9) }),
			[]Problem{{Param: "payment_method_types", Rule: "must have at most 8 methods", Got: "9 methods"}}},
		{"5 metadata keys", checkoutWith(func(p *CheckoutSessionCreateParams) { p.Metadata = fiveKeys() }), nil},
		{"6 metadata keys", checkoutWith(func(p *CheckoutSessionCreateParams) {
			p.Metadata = fiveKeys()
			p.Metadata["f"] = "6"
		}), []Problem{{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

// everyCheckoutProblem breaks every rule at once, with two of the 51 items broken. The golden file
// validation_checkout_create.golden is its rendering.
func everyCheckoutProblem() CheckoutSessionCreateParams {
	p := CheckoutSessionCreateParams{
		LineItems: items(51),
		Metadata:  Metadata{"a": "1", "b": "2", "c": "3", "d": "4", "e": "5", "f": "6"},
		Shipping:  &Shipping{Address: Address{Line1: "1 Main", City: "Joburg", Country: "ZA"}},
	}
	p.LineItems[0] = LineItemParams{Name: "a", UnitAmount: 0, Description: "abc", Quantity: 100, Images: []string{"1", "2", "3"}}
	p.LineItems[3] = LineItemParams{Name: "", UnitAmount: -1, Quantity: -1}
	p.PaymentMethodTypes = make([]CheckoutPaymentMethod, 9)
	return p
}

func TestCheckoutCreateParamsEveryProblem(t *testing.T) {
	p := everyCheckoutProblem()
	want := []Problem{
		{Param: "line_items", Rule: "must have at most 50 items", Got: "51 items"},
		{Param: "line_items[0].name", Rule: "must be 2 to 70 characters", Got: "1 character"},
		{Param: "line_items[0].unit_amount", Rule: "must be at least 1 (minor units)", Got: "0"},
		{Param: "line_items[0].description", Rule: "must be 4 to 150 characters", Got: "3 characters"},
		{Param: "line_items[0].quantity", Rule: "must be between 1 and 99", Got: "100"},
		{Param: "line_items[0].images", Rule: "must have at most 2 URLs", Got: "3 URLs"},
		{Param: "line_items[3].name", Rule: "is required"},
		{Param: "line_items[3].unit_amount", Rule: "must be at least 1 (minor units)", Got: "-1"},
		{Param: "line_items[3].quantity", Rule: "must be between 1 and 99", Got: "-1"},
		{Param: "success_url", Rule: "is required"},
		{Param: "cancel_url", Rule: "is required"},
		{Param: "currency", Rule: "is required"},
		{Param: "payment_method_types", Rule: "must have at most 8 methods", Got: "9 methods"},
		{Param: "metadata", Rule: "must have at most 5 keys", Got: "6 keys"},
		{Param: "shipping.name", Rule: "is required"},
		{Param: "shipping.address.country", Rule: "must be ZW; only Zimbabwe is supported", Got: `"ZA"`},
	}
	problemsEqual(t, p.validate(), want)
	// The golden file holds the same problems, rendered.
	e := &ValidationError{Op: "Checkout.Sessions.Create", Problems: p.validate()}
	if got := fmt.Sprintf("%+v", e); !strings.HasPrefix(got, "payonify: Checkout.Sessions.Create: 16 invalid params, request not sent") {
		t.Errorf("header = %q", strings.SplitN(got, "\n", 2)[0])
	}
}

func TestCheckoutShippingMatchesCharges(t *testing.T) {
	sh := &Shipping{Address: Address{Line1: "1 Main", City: "Joburg", Country: "ZA"}}
	got := checkoutWith(func(p *CheckoutSessionCreateParams) { p.Shipping = sh }).validate()
	charge := validCreate()
	charge.Shipping = sh
	want := charge.validate()
	if len(want) != 2 {
		t.Fatalf("charge problems = %#v, want 2", want)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checkout shipping problems =\n%#v\ncharge shipping problems =\n%#v", got, want)
	}
}

func decodeAny(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := wire.Decode(b, &v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return v
}

func TestCheckoutCreateParamsJSON(t *testing.T) {
	full := CheckoutSessionCreateParams{
		LineItems:          []LineItemParams{{Name: "Pizza", UnitAmount: 111, Description: "Small pizza", Quantity: 2, Images: []string{"http://x/1.png"}}},
		Mode:               "payment",
		SuccessURL:         "https://e.com/s",
		CancelURL:          "https://e.com/c",
		Currency:           CurrencyUSD,
		CustomerEmail:      "a@e.com",
		ClientReferenceID:  "ref-1",
		Source:             SourceWeb,
		Metadata:           Metadata{"k": "v"},
		ExpandLineItems:    true,
		SubmitType:         SubmitTypeDonate,
		PaymentMethodTypes: []CheckoutPaymentMethod{CheckoutPaymentMethodEcoCash, CheckoutPaymentMethodCard},
		Shipping:           &Shipping{Name: "L", Address: Address{Line1: "1", City: "Harare", Country: "ZW"}},
	}
	tests := []struct {
		name, want string
		p          CheckoutSessionCreateParams
	}{
		{"minimal", `{"line_items":[{"name":"Pizza","unit_amount":111}],"mode":"payment","success_url":"https://example.com/success?session_id={CHECKOUT_SESSION_ID}","cancel_url":"https://example.com/cancel","currency":"usd"}`, validCheckout()},
		{"expand", `{"line_items":[{"name":"Pizza","unit_amount":111}],"mode":"payment","success_url":"https://example.com/success?session_id={CHECKOUT_SESSION_ID}","cancel_url":"https://example.com/cancel","currency":"usd","expand":["line_items"]}`,
			checkoutWith(func(p *CheckoutSessionCreateParams) { p.ExpandLineItems = true })},
		{"every field", `{"line_items":[{"name":"Pizza","unit_amount":111,"description":"Small pizza","quantity":2,"images":["http://x/1.png"]}],"mode":"payment","success_url":"https://e.com/s","cancel_url":"https://e.com/c","currency":"usd","customer_email":"a@e.com","client_reference_id":"ref-1","source":"web","metadata":{"k":"v"},"expand":["line_items"],"submit_type":"donate","payment_method_types":["ecocash","card"],"shipping":{"name":"L","address":{"line1":"1","city":"Harare","country":"ZW"}}}`, full},
		{"explicit mode kept", `{"line_items":[{"name":"Pizza","unit_amount":111}],"mode":"subscription","success_url":"https://example.com/success?session_id={CHECKOUT_SESSION_ID}","cancel_url":"https://example.com/cancel","currency":"usd"}`,
			checkoutWith(func(p *CheckoutSessionCreateParams) { p.Mode = "subscription" })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := encodeJSON(tt.p)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := decodeAny(t, b), decodeAny(t, []byte(tt.want)); !reflect.DeepEqual(got, want) {
				t.Errorf("json = %s\nwant   %s", b, tt.want)
			}
		})
	}
	t.Run("no expand key without the flag", func(t *testing.T) {
		b, _ := encodeJSON(validCheckout())
		if strings.Contains(string(b), "expand") || strings.Contains(string(b), "ExpandLineItems") {
			t.Errorf("json = %s", b)
		}
	})
	t.Run("placeholder is raw bytes", func(t *testing.T) {
		b, _ := encodeJSON(validCheckout())
		if !strings.Contains(string(b), `session_id={CHECKOUT_SESSION_ID}"`) {
			t.Errorf("placeholder changed: %s", b)
		}
	})
	t.Run("pointer encodes the same", func(t *testing.T) {
		p := validCheckout()
		a, _ := encodeJSON(&p)
		b, _ := encodeJSON(p)
		if string(a) != string(b) {
			t.Errorf("%s != %s", a, b)
		}
	})
}

const checkoutStatusRule = "is not a filter value: use open, complete or expired"

func TestCheckoutListParamsValidate(t *testing.T) {
	d := func(y, m, day int) Date { return Date{y, time.Month(m), day} }
	tests := []struct {
		name string
		p    CheckoutSessionListParams
		want []Problem
	}{
		{"zero", CheckoutSessionListParams{}, nil},
		{"open", CheckoutSessionListParams{Status: CheckoutSessionStatusOpen}, nil},
		{"complete", CheckoutSessionListParams{Status: CheckoutSessionStatusComplete}, nil},
		{"expired", CheckoutSessionListParams{Status: CheckoutSessionStatusExpired}, nil},
		{"bogus", CheckoutSessionListParams{Status: "bogus"}, []Problem{{Param: "status", Rule: checkoutStatusRule, Got: `"bogus"`}}},
		{"processing", CheckoutSessionListParams{Status: "processing"}, []Problem{{Param: "status", Rule: checkoutStatusRule, Got: `"processing"`}}},
		{"cased", CheckoutSessionListParams{Status: "Open"}, []Problem{{Param: "status", Rule: checkoutStatusRule, Got: `"Open"`}}},
		{"usd", CheckoutSessionListParams{Currency: CurrencyUSD}, nil},
		{"bad currency", CheckoutSessionListParams{Currency: "eur"}, []Problem{{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"eur"`}}},
		{"paging", CheckoutSessionListParams{ListParams: ListParams{First: 101}}, []Problem{{Param: "first", Rule: "must be between 1 and 100", Got: "101"}}},
		{"bad date", CheckoutSessionListParams{StartDate: d(2024, 2, 30)}, []Problem{{Param: "start_date", Rule: "must be a real calendar date", Got: "2024-02-30"}}},
		{"order", CheckoutSessionListParams{StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"}}},
		{"everything in order", CheckoutSessionListParams{ListParams: ListParams{Last: 200}, Status: "x", Currency: "y", StartDate: d(2024, 3, 6), EndDate: d(2024, 3, 5)},
			[]Problem{
				{Param: "last", Rule: "must be between 1 and 100", Got: "200"},
				{Param: "status", Rule: checkoutStatusRule, Got: `"x"`},
				{Param: "currency", Rule: "is not a filter value: use usd or zwg", Got: `"y"`},
				{Param: "end_date", Rule: "must be on or after start_date", Got: "2024-03-05 before 2024-03-06"},
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { problemsEqual(t, tt.p.validate(), tt.want) })
	}
}

func TestCheckoutListParamsValues(t *testing.T) {
	tests := []struct {
		name string
		p    CheckoutSessionListParams
		want string
	}{
		{"zero", CheckoutSessionListParams{}, ""},
		{"paging", CheckoutSessionListParams{ListParams: ListParams{First: 5, After: "c1"}}, "after=c1&first=5"},
		{"status", CheckoutSessionListParams{Status: CheckoutSessionStatusExpired}, "status=expired"},
		{"currency", CheckoutSessionListParams{Currency: CurrencyZWG}, "currency=zwg"},
		{"all", CheckoutSessionListParams{
			ListParams: ListParams{Last: 3, Before: "b"}, Status: CheckoutSessionStatusComplete, Currency: CurrencyUSD,
			StartDate: Date{2024, 1, 5}, EndDate: Date{2024, 12, 31},
		}, "before=b&currency=usd&end_date=2024-12-31&last=3&start_date=2024-01-05&status=complete"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.values().Encode(); got != tt.want {
				t.Errorf("values = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckoutListFilterSet(t *testing.T) {
	for _, s := range []CheckoutSessionStatus{CheckoutSessionStatusOpen, CheckoutSessionStatusComplete, CheckoutSessionStatusExpired} {
		if got := (CheckoutSessionListParams{Status: s}).validate(); got != nil {
			t.Errorf("status %q refused: %#v", s, got)
		}
	}
}
