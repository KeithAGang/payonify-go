package contract

import (
	"os"
	"testing"

	payonify "github.com/KeithAGang/payonify-go"
	"go.yaml.in/yaml/v3"
)

func TestReversalTypesMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkSchema(t, sp, "TransferReversal", payonify.Reversal{})
	checkSchema(t, sp, "TransferReversalCreateRequest", payonify.ReversalCreateParams{})
	checkSchema(t, sp, "TransferReversalList", payonify.List[payonify.Reversal]{})
}

func TestReversalEnumsMatchSpec(t *testing.T) {
	sp := loadShared(t)
	checkEnum(t, "TransferReversal.status", enumStrings(t, sp.Schemas["TransferReversal"].Properties["status"]), []string{
		string(payonify.ReversalStatusProcessing), string(payonify.ReversalStatusSucceeded), string(payonify.ReversalStatusFailed),
	})
}

// TestReversalListFilterEnumsMatchSpec pins the filter values of GET /v1/reversals. The list's currency filter
// has no enum in the spec, so only the status filter is checked here.
func TestReversalListFilterEnumsMatchSpec(t *testing.T) {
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
	for _, p := range doc.Paths["/v1/reversals"].Get.Parameters {
		enums[p.Name] = p.Schema.Enum
	}
	checkEnum(t, "GET /v1/reversals status", enums["status"], []string{
		string(payonify.ReversalStatusProcessing), string(payonify.ReversalStatusSucceeded), string(payonify.ReversalStatusFailed),
	})
	if len(enums["currency"]) != 0 {
		t.Errorf("GET /v1/reversals currency now has an enum %v: check it like the status", enums["currency"])
	}
}
