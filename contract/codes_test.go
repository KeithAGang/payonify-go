package contract

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// collectErrorCodes walks the YAML and gathers every string error.code, the shape of the
// example error bodies. Schema properties named "code" hold maps, not strings, so they're skipped.
func collectErrorCodes(n any, into map[string]bool) {
	switch v := n.(type) {
	case map[string]any:
		if e, ok := v["error"].(map[string]any); ok {
			if c, ok := e["code"].(string); ok {
				into[c] = true
			}
		}
		for _, c := range v {
			collectErrorCodes(c, into)
		}
	case []any:
		for _, c := range v {
			collectErrorCodes(c, into)
		}
	}
}

func TestErrorCodesFileMatchesSpec(t *testing.T) {
	raw, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	spec := map[string]bool{}
	collectErrorCodes(doc, spec)
	if len(spec) < 30 {
		t.Fatalf("found only %d error codes in the YAML examples; the walk is broken", len(spec))
	}
	// SPEC.md, cross-cutting rules: with no webhook endpoint configured, every request is refused
	// with 422 invalid_webhook. The YAML has no example of it.
	spec["invalid_webhook"] = true

	file, err := os.ReadFile("../testdata/error_codes.txt")
	if err != nil {
		t.Fatal(err)
	}
	inFile := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSuffix(string(file), "\n"), "\n") {
		inFile[l] = true
	}
	for _, c := range slices.Sorted(mapKeys(spec)) {
		if !inFile[c] {
			t.Errorf("code %q is in the spec but missing from testdata/error_codes.txt", c)
		}
	}
	for _, c := range slices.Sorted(mapKeys(inFile)) {
		if !spec[c] {
			t.Errorf("code %q is in testdata/error_codes.txt but not in the spec", c)
		}
	}
}

func mapKeys(m map[string]bool) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
