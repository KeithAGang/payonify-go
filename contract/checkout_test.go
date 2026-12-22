package contract

import (
	"maps"
	"os"
	"reflect"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"go.yaml.in/yaml/v3"
)

func TestCheckoutTypesMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "CheckoutSession", payonify.CheckoutSession{})
	checkSchema(t, sp, "CheckoutSessionList", payonify.List[payonify.CheckoutSession]{})
}

func TestCheckoutEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	session := sp.Schemas["CheckoutSession"].Properties
	checkEnum(t, "CheckoutSession.status", enumStrings(t, session["status"]), []string{
		string(payonify.CheckoutSessionStatusOpen), string(payonify.CheckoutSessionStatusComplete),
		string(payonify.CheckoutSessionStatusExpired),
	})
	checkEnum(t, "CheckoutSession.payment_status", enumStrings(t, session["payment_status"]), []string{
		string(payonify.CheckoutPaymentStatusRequiresPaymentMethod), string(payonify.CheckoutPaymentStatusRequiresAuthorization),
		string(payonify.CheckoutPaymentStatusPending), string(payonify.CheckoutPaymentStatusSucceeded),
		string(payonify.CheckoutPaymentStatusFailed), string(payonify.CheckoutPaymentStatusCancelled),
	})
	checkEnum(t, "CheckoutSession.mode", enumStrings(t, session["mode"]), []string{string(payonify.CheckoutModePayment)})
	// submit_type's enum also lists a literal null, which enumStrings skips.
	checkEnum(t, "CheckoutSession.submit_type", enumStrings(t, session["submit_type"]), []string{
		string(payonify.SubmitTypePay), string(payonify.SubmitTypeDonate), string(payonify.SubmitTypeBook),
	})
	// The response's payment_method_types items have no enum, so pin the create request's.
	req := sp.Schemas["CheckoutSessionCreateRequest"].Properties["payment_method_types"]
	if req == nil || req.Items == nil {
		t.Fatal("CheckoutSessionCreateRequest.payment_method_types has no items schema")
	}
	checkEnum(t, "CheckoutSessionCreateRequest.payment_method_types.items", enumStrings(t, req.Items), []string{
		string(payonify.CheckoutPaymentMethodEcoCash), string(payonify.CheckoutPaymentMethodOneMoney),
		string(payonify.CheckoutPaymentMethodInnBucks), string(payonify.CheckoutPaymentMethodOmari),
		string(payonify.CheckoutPaymentMethodCard), string(payonify.CheckoutPaymentMethodZimswitch),
	})
}

// TestCheckoutListFilterEnumsMatchSpec pins the filter values of GET /v1/checkout/sessions against
// literal lists. The root package's TestCheckoutListFilterSet checks that CheckoutSessionListParams.validate
// accepts exactly these statuses.
func TestCheckoutListFilterEnumsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string `yaml:"name"`
					Schema struct {
						Enum []string `yaml:"enum"`
					} `yaml:"schema"`
				} `yaml:"parameters"`
			} `yaml:"get"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	enums := map[string][]string{}
	for _, p := range doc.Paths["/v1/checkout/sessions"].Get.Parameters {
		enums[p.Name] = p.Schema.Enum
	}
	checkEnum(t, "GET /v1/checkout/sessions status", enums["status"], []string{"open", "complete", "expired"})
	checkEnum(t, "GET /v1/checkout/sessions currency", enums["currency"], []string{"usd", "zwg"})
}

// TestCheckoutCreateParamsMatchSpec checks the create params against CheckoutSessionCreateRequest.
//
// The spec's expand property has no Go field of its own: ExpandLineItems is tagged json:"-" and
// CheckoutSessionCreateParams.MarshalJSON writes expand from it. The two-way name check would call
// expand "in spec, no Go field", so this test takes expand out of a copy of the schema and checks
// it by hand instead: it must still be in the spec, as an array of at most one "line_items", and
// ExpandLineItems must be a bool tagged json:"-". Everything else goes through checkSchema as usual.
func TestCheckoutCreateParamsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	req := sp.Schemas["CheckoutSessionCreateRequest"]
	if req == nil {
		t.Fatal("no CheckoutSessionCreateRequest in spec")
	}
	expand := req.Properties["expand"]
	if expand == nil || !expand.is("array") || expand.Items == nil {
		t.Fatal("CheckoutSessionCreateRequest.expand is not an array in the spec")
	}
	checkEnum(t, "CheckoutSessionCreateRequest.expand.items", enumStrings(t, expand.Items), []string{"line_items"})
	f, ok := reflect.TypeFor[payonify.CheckoutSessionCreateParams]().FieldByName("ExpandLineItems")
	if !ok || f.Type.Kind() != reflect.Bool || f.Tag.Get("json") != "-" {
		t.Errorf("ExpandLineItems = %v (tag %q); want a bool tagged json:\"-\"", f.Type, f.Tag.Get("json"))
	}

	trimmed := *req
	trimmed.Properties = maps.Clone(req.Properties)
	delete(trimmed.Properties, "expand")
	copied := &Spec{Schemas: maps.Clone(sp.Schemas)}
	copied.Schemas["CheckoutSessionCreateRequest"] = &trimmed
	checkSchema(t, copied, "CheckoutSessionCreateRequest", payonify.CheckoutSessionCreateParams{})
}

func TestCheckoutCreateParamEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	props := sp.Schemas["CheckoutSessionCreateRequest"].Properties
	checkEnum(t, "CheckoutSessionCreateRequest.source", enumStrings(t, props["source"]), []string{
		string(payonify.SourcePOS), string(payonify.SourceWeb), string(payonify.SourceMobile), string(payonify.SourceUSSD),
	})
	checkEnum(t, "CheckoutSessionCreateRequest.submit_type", enumStrings(t, props["submit_type"]), []string{
		string(payonify.SubmitTypePay), string(payonify.SubmitTypeDonate), string(payonify.SubmitTypeBook),
	})
	checkEnum(t, "CheckoutSessionCreateRequest.mode", enumStrings(t, props["mode"]), []string{string(payonify.CheckoutModePayment)})
}
