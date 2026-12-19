package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"
)

var (
	specOnce sync.Once
	specVal  *Spec
	specErr  error
)

func loadShared(t *testing.T) *Spec {
	t.Helper()
	specOnce.Do(func() { specVal, specErr = LoadSpec("../api/openapi.yaml") })
	if specErr != nil {
		t.Fatalf("LoadSpec: %v", specErr)
	}
	return specVal
}

func expect(t *testing.T, name string, v any, want ...string) {
	t.Helper()
	got := diffSchema(loadShared(t), name, v)
	if !slices.Equal(got, want) {
		t.Errorf("diffSchema(%q)\n got: %q\nwant: %q", name, got, want)
	}
}

// Fixtures. The generic ones let a test swap one nested part for a broken one.

type addr struct {
	City     string `json:"city"`
	Country  string `json:"country"`
	Line1    string `json:"line1"`
	Line2    string `json:"line2"`
	Province string `json:"province"`
}

type addrNoCity struct {
	Country  string `json:"country"`
	Line1    string `json:"line1"`
	Line2    string `json:"line2"`
	Province string `json:"province"`
}

type shippingG[A any] struct {
	Name           string `json:"name"`
	Carrier        string `json:"carrier"`
	TrackingNumber string `json:"tracking_number"`
	Phone          string `json:"phone"`
	Address        A      `json:"address"`
}

type shipping = shippingG[addr]

type amount struct {
	Value    int64  `json:"value"`
	Currency string `json:"currency"`
}

type amountNoCurrency struct {
	Value int64 `json:"value"`
}

type amountFloat struct {
	Value    float64 `json:"value"`
	Currency string  `json:"currency"`
}

type paymentCode struct {
	Value     string `json:"value"`
	QRImage   string `json:"qr_image"`
	AppURL    string `json:"app_url"`
	ExpiresAt int64  `json:"expires_at"`
}

type otp struct {
	Reference string `json:"reference"`
	SentAt    int64  `json:"sent_at"`
}

type mobileMoney struct {
	Brand          string       `json:"brand"`
	Reference      *string      `json:"reference"`
	CustomerNumber *string      `json:"customer_number"`
	MerchantCode   *string      `json:"merchant_code"`
	MerchantNumber *string      `json:"merchant_number"`
	MerchantName   *string      `json:"merchant_name"`
	HeadName       *string      `json:"head_name"`
	Type           string       `json:"type"`
	Network        string       `json:"network"`
	PaymentCode    *paymentCode `json:"payment_code"`
	OTP            *otp         `json:"otp"`
}

type card struct {
	Brand         string  `json:"brand"`
	Last4         string  `json:"last4"`
	ExpMonth      string  `json:"exp_month"`
	ExpYear       string  `json:"exp_year"`
	Holder        string  `json:"holder"`
	Country       string  `json:"country"`
	Network       string  `json:"network"`
	Funding       string  `json:"funding"`
	Issuer        string  `json:"issuer"`
	ThreeDSecure  *string `json:"three_d_secure"`
	Reference     *string `json:"reference"`
	CustomerEmail *string `json:"customer_email"`
}

type pmDetails struct {
	Type        string      `json:"type"`
	MobileMoney mobileMoney `json:"mobile_money"`
	Card        card        `json:"card"`
}

type chargeBody[A, S, M any] struct {
	Object              string     `json:"object"`
	Amount              A          `json:"amount"`
	Livemode            string     `json:"livemode"`
	Created             int64      `json:"created"`
	Paid                bool       `json:"paid"`
	Metadata            M          `json:"metadata"`
	ClientSecret        string     `json:"client_secret"`
	PaymentMethod       *string    `json:"payment_method"`
	Description         *string    `json:"description"`
	ReceiptEmail        *string    `json:"receipt_email"`
	ReturnURL           *string    `json:"return_url"`
	StatementDescriptor *string    `json:"statement_descriptor"`
	Shipping            *S         `json:"shipping"`
	RefundReference     *string    `json:"refund_reference"`
	Status              string     `json:"status"`
	FailureCode         *string    `json:"failure_code"`
	FailureReason       *string    `json:"failure_reason"`
	CancelledAt         *int64     `json:"cancelled_at"`
	CancellationReason  *string    `json:"cancellation_reason"`
	PaymentMethodDetail *pmDetails `json:"payment_method_details"`
}

type chargeG[A, S, M any] struct {
	ID string `json:"id"`
	chargeBody[A, S, M]
}

type charge = chargeG[amount, shipping, map[string]string]

type paging struct {
	HasPreviousPage bool    `json:"has_previous_page"`
	HasNextPage     bool    `json:"has_next_page"`
	StartCursor     *string `json:"start_cursor"`
	EndCursor       *string `json:"end_cursor"`
	PageSize        int64   `json:"page_size"`
}

type chargeListG[C any] struct {
	Object string `json:"object"`
	Data   []C    `json:"data"`
	Paging paging `json:"paging"`
}

func TestLoadSpec(t *testing.T) {
	sp := loadShared(t)
	if len(sp.Schemas) != 28 {
		t.Errorf("schemas = %d, want 28", len(sp.Schemas))
	}
	for _, n := range []string{"Shipping", "Charge", "ChargeList"} {
		if sp.Schemas[n] == nil {
			t.Errorf("schema %s missing", n)
		}
	}
	if _, err := LoadSpec("../api/nope.yaml"); err == nil {
		t.Error("LoadSpec on a missing path: want error, got nil")
	}
}

func TestSpecPinnedToReadme(t *testing.T) {
	raw, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	readme, err := os.ReadFile("../api/README.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?m)^\\| sha256 \\| `([0-9a-f]{64})` \\|").FindSubmatch(readme)
	if m == nil {
		t.Fatal("no sha256 row in api/README.md")
	}
	if want := string(m[1]); got != want {
		t.Errorf("api/openapi.yaml sha256 differs from api/README.md\n file: %s\n readme: %s", got, want)
	}
}

func TestShippingExact(t *testing.T) { expect(t, "Shipping", shipping{}) }

func TestChargeExact(t *testing.T) { expect(t, "Charge", charge{}) }

func TestChargeListExact(t *testing.T) { expect(t, "ChargeList", chargeListG[charge]{}) }

func TestMissingField(t *testing.T) {
	type s struct {
		Name           string `json:"name"`
		Carrier        string `json:"carrier"`
		TrackingNumber string `json:"tracking_number"`
		Address        addr   `json:"address"`
	}
	expect(t, "Shipping", s{}, "Shipping.phone: in spec, no Go field")
}

func TestExtraField(t *testing.T) {
	type s struct {
		shipping
		Notes string `json:"notes"`
	}
	expect(t, "Shipping", s{}, "Shipping.notes: Go field Notes is not in spec")
}

type wrongCase struct {
	Name           string `json:"Name"`
	Carrier        string `json:"carrier"`
	TrackingNumber string `json:"tracking_number"`
	Phone          string `json:"phone"`
	Address        addr   `json:"address"`
}

var wrongCaseWant = []string{
	"Shipping.Name: Go field Name is not in spec",
	"Shipping.name: in spec, no Go field",
}

func TestWrongCase(t *testing.T) { expect(t, "Shipping", wrongCase{}, wrongCaseWant...) }

func TestUntaggedField(t *testing.T) {
	type s struct {
		Name           string `json:"name"`
		Carrier        string
		TrackingNumber string `json:"tracking_number"`
		Phone          string `json:"phone"`
		Address        addr   `json:"address"`
	}
	expect(t, "Shipping", s{},
		"Shipping.Carrier: Go field has no json tag",
		"Shipping.carrier: in spec, no Go field")
}

func TestIgnoredFields(t *testing.T) {
	type s struct {
		shipping
		hidden  string
		Skipped string `json:"-"`
	}
	expect(t, "Shipping", s{hidden: "x"})
}

func TestEmbeddedFlattened(t *testing.T) {
	type who struct {
		Name    string `json:"name"`
		Carrier string `json:"carrier"`
	}
	type rest struct {
		TrackingNumber string `json:"tracking_number"`
		Phone          string `json:"phone"`
		Address        addr   `json:"address"`
	}
	type s struct {
		who
		rest
	}
	expect(t, "Shipping", s{})
}

func TestNestedInlineMissing(t *testing.T) {
	expect(t, "Charge", chargeG[amountNoCurrency, shipping, map[string]string]{},
		"Charge.amount.currency: in spec, no Go field")
}

func TestThroughRefAndAnyOf(t *testing.T) {
	expect(t, "Charge", chargeG[amount, shippingG[addrNoCity], map[string]string]{},
		"Charge.shipping.address.city: in spec, no Go field")
}

func TestThroughArray(t *testing.T) {
	expect(t, "ChargeList", chargeListG[chargeBody[amount, shipping, map[string]string]]{},
		"ChargeList.data[].id: in spec, no Go field")
}

func TestFloatRejected(t *testing.T) {
	const tail = "; floats are not allowed (money is int64 minor units)"
	expect(t, "Charge", chargeG[amountFloat, shipping, map[string]string]{},
		"Charge.amount: Go field Value is float64"+tail)
	expect(t, "Charge", chargeG[amount, shipping, map[string]float64]{},
		"Charge: Go field Metadata is map[string]float64"+tail)
}

func TestNestedNotStruct(t *testing.T) {
	expect(t, "Shipping", shippingG[string]{},
		"Shipping.address: spec has a nested object, Go field Address is string")
}

func TestUnknownSchema(t *testing.T) {
	expect(t, "Nope", shipping{}, `no schema "Nope" in spec`)
}

func TestDeterministic(t *testing.T) {
	type s struct {
		Name    string  `json:"name"`
		Notes   string  `json:"notes"`
		Extra   string  `json:"extra"`
		Phone   float32 `json:"phone"`
		Address addr    `json:"address"`
	}
	first := diffSchema(loadShared(t), "Shipping", s{})
	if len(first) < 4 {
		t.Fatalf("fixture should have several problems, got %q", first)
	}
	if !slices.IsSorted(first) {
		t.Errorf("not sorted: %q", first)
	}
	for i := range 20 {
		if got := diffSchema(loadShared(t), "Shipping", s{}); !slices.Equal(got, first) {
			t.Fatalf("run %d differs\n got: %q\nwant: %q", i, got, first)
		}
	}
}

type fakeReporter struct {
	helper int
	errs   []string
}

func (f *fakeReporter) Helper() { f.helper++ }
func (f *fakeReporter) Errorf(format string, args ...any) {
	f.errs = append(f.errs, fmt.Sprintf(format, args...))
}

func TestCheckSchemaReports(t *testing.T) {
	sp := loadShared(t)
	var bad fakeReporter
	checkSchema(&bad, sp, "Shipping", wrongCase{})
	if bad.helper == 0 {
		t.Error("Helper not called")
	}
	if !slices.Equal(bad.errs, wrongCaseWant) {
		t.Errorf("Errorf calls\n got: %q\nwant: %q", bad.errs, wrongCaseWant)
	}
	var good fakeReporter
	checkSchema(&good, sp, "Shipping", shipping{})
	if len(good.errs) != 0 {
		t.Errorf("correct fixture produced %q", good.errs)
	}
}

// scalarDiff walks a hand-made schema against goType, as a field named F would be.
func scalarDiff(s *Schema, goType reflect.Type) []string {
	d := &differ{sp: &Spec{}, out: map[string]bool{}}
	d.walk("X.f", s, goType, "F", goType)
	return slices.Sorted(maps.Keys(d.out))
}

type Timestamp struct{ time.Time }
type namedBool bool
type namedString string

func TestScalarTypesFailInSpecFixtures(t *testing.T) {
	type amountInt struct {
		Value    int    `json:"value"`
		Currency string `json:"currency"`
	}
	type amountStrValue struct {
		Value    string `json:"value"`
		Currency string `json:"currency"`
	}
	type amountIntCurrency struct {
		Value    int64 `json:"value"`
		Currency int64 `json:"currency"`
	}
	expect(t, "Charge", chargeG[amountInt, shipping, map[string]string]{},
		"Charge.amount.value: spec type integer, Go field Value is int")
	expect(t, "Charge", chargeG[amountStrValue, shipping, map[string]string]{},
		"Charge.amount.value: spec type integer, Go field Value is string")
	expect(t, "Charge", chargeG[amountIntCurrency, shipping, map[string]string]{},
		"Charge.amount.currency: spec type string, Go field Currency is int64")
}

func TestScalarTypeMessages(t *testing.T) {
	typ := func(v any) reflect.Type { return reflect.TypeOf(v) }
	tests := []struct {
		name   string
		schema *Schema
		goType reflect.Type
		want   []string
	}{
		{"integer int", &Schema{Type: "integer"}, typ(int(0)), []string{"X.f: spec type integer, Go field F is int"}},
		{"integer string", &Schema{Type: "integer"}, typ(""), []string{"X.f: spec type integer, Go field F is string"}},
		{"integer int64", &Schema{Type: "integer"}, typ(int64(0)), nil},
		{"integer Timestamp", &Schema{Type: "integer"}, typ(Timestamp{}), nil},
		{"integer pointer Timestamp", &Schema{Type: "integer"}, typ(&Timestamp{}), nil},
		{"integer other struct", &Schema{Type: "integer"}, typ(struct{ A int64 }{}), []string{"X.f: spec type integer, Go field F is struct { A int64 }"}},
		{"nullable integer *int64", &Schema{Type: []any{"integer", "null"}}, typ(new(int64)), nil},
		{"nullable integer *int", &Schema{Type: []any{"integer", "null"}}, typ(new(int)), []string{"X.f: spec type integer, Go field F is *int"}},
		{"boolean string", &Schema{Type: "boolean"}, typ(""), []string{"X.f: spec type boolean, Go field F is string"}},
		{"boolean bool", &Schema{Type: "boolean"}, typ(true), nil},
		{"boolean named bool", &Schema{Type: "boolean"}, typ(namedBool(false)), nil},
		{"string int64", &Schema{Type: "string"}, typ(int64(0)), []string{"X.f: spec type string, Go field F is int64"}},
		{"string named string", &Schema{Type: "string"}, typ(namedString("")), nil},
		{"nullable string plain", &Schema{Type: []any{"string", "null"}}, typ(""), nil},
		{"nullable string pointer", &Schema{Type: []any{"string", "null"}}, typ(new(string)), nil},
		{"nullable string int", &Schema{Type: []any{"string", "null"}}, typ(0), []string{"X.f: spec type string, Go field F is int"}},
		{"string bool-kind with true/false enum", &Schema{Type: "string", Enum: []any{"true", "false"}}, typ(namedBool(false)), nil},
		{"string bool-kind without enum", &Schema{Type: "string"}, typ(namedBool(false)), []string{"X.f: spec type string, Go field F is contract.namedBool"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scalarDiff(tt.schema, tt.goType); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestScalarInsideArray(t *testing.T) {
	got := scalarDiff(&Schema{Type: "array", Items: &Schema{Type: "string"}}, reflect.TypeOf([]int{}))
	want := []string{"X.f[]: spec type string, Go field F is []int"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEnumRead(t *testing.T) {
	sp := loadShared(t)
	st := sp.Schemas["Charge"].Properties["status"]
	if len(st.Enum) != 8 || st.Enum[0] != "requires_payment_method" || st.Enum[7] != "cancelled" {
		t.Errorf("status enum = %v", st.Enum)
	}
	pm := sp.Schemas["Charge"].Properties["payment_method"].Enum
	if len(pm) != 3 || pm[2] != nil {
		t.Errorf("payment_method enum = %#v, want mobile_money, card, nil", pm)
	}
}
