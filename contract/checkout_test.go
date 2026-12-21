package contract

import (
	"os"
	"testing"

	payonify "github.com/keithgang/payonify-go"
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
// literal lists. Task 4.3 adds the Go filter set and checks it against the same lists.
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
