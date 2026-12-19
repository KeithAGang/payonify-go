package payonify

import (
	"fmt"
	"strings"
	"testing"
)

func fakeEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLiveKeys(t *testing.T) {
	const loadHint = "load them with: set -a && source .env && set +a"
	tests := []struct {
		name    string
		env     map[string]string
		wantErr []string // substrings; nil means success
	}{
		{"test keys", map[string]string{"PAYONIFY_TEST_PK": "pk_test_aaa", "PAYONIFY_TEST_SK": "sk_test_bbb"}, nil},
		{"both missing", map[string]string{}, []string{"PAYONIFY_TEST_PK", loadHint}},
		{"pk missing", map[string]string{"PAYONIFY_TEST_SK": "sk_test_bbb"}, []string{"PAYONIFY_TEST_PK", loadHint}},
		{"sk missing", map[string]string{"PAYONIFY_TEST_PK": "pk_test_aaa"}, []string{"PAYONIFY_TEST_SK", loadHint}},
		{"live sk", map[string]string{"PAYONIFY_TEST_PK": "pk_test_aaa", "PAYONIFY_TEST_SK": "sk_live_bbb"},
			[]string{"PAYONIFY_TEST_SK is not a test key (sk_live_…)", "the live suite runs only on test keys"}},
		{"live pk", map[string]string{"PAYONIFY_TEST_PK": "pk_live_aaa", "PAYONIFY_TEST_SK": "sk_test_bbb"},
			[]string{"PAYONIFY_TEST_PK is not a test key (pk_live_…)"}},
		{"swapped", map[string]string{"PAYONIFY_TEST_PK": "sk_test_bbb", "PAYONIFY_TEST_SK": "pk_test_aaa"},
			[]string{"PAYONIFY_TEST_PK is not a test key (sk_test_…)"}},
		{"junk sk", map[string]string{"PAYONIFY_TEST_PK": "pk_test_aaa", "PAYONIFY_TEST_SK": "hunter2"},
			[]string{"PAYONIFY_TEST_SK is not a test key (…)"}},
		{"junk pk", map[string]string{"PAYONIFY_TEST_PK": "nonsense", "PAYONIFY_TEST_SK": "sk_test_bbb"},
			[]string{"PAYONIFY_TEST_PK is not a test key (…)"}},
		{"bare prefix is a test key", map[string]string{"PAYONIFY_TEST_PK": "pk_test_", "PAYONIFY_TEST_SK": "sk_test_"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pk, sk, err := liveKeys(fakeEnv(tc.env))
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if pk != tc.env["PAYONIFY_TEST_PK"] || sk != tc.env["PAYONIFY_TEST_SK"] {
					t.Fatalf("keys not returned as given: %q %q", pk, sk)
				}
				return
			}
			if err == nil {
				t.Fatal("want an error, got nil")
			}
			if pk != "" || sk != "" {
				t.Errorf("keys returned alongside an error: %q %q", pk, sk)
			}
			for _, s := range tc.wantErr {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q lacks %q", err, s)
				}
			}
		})
	}
}

// The error text may carry a key prefix, but never a character of the key after it.
func TestLiveKeysNoLeak(t *testing.T) {
	cases := []struct{ pk, sk string }{
		{"pk_test_PKCANARYzq9", "sk_live_SKCANARYxw7"},
		{"pk_live_PKCANARYzq9", "sk_test_SKCANARYxw7"},
		{"sk_test_PKCANARYzq9", "pk_test_SKCANARYxw7"},
		{"PKCANARYzq9", "SKCANARYxw7"},
		{"pk_test_PKCANARYzq9", "SKCANARYxw7"},
	}
	for _, tc := range cases {
		_, _, err := liveKeys(fakeEnv(map[string]string{"PAYONIFY_TEST_PK": tc.pk, "PAYONIFY_TEST_SK": tc.sk}))
		if err == nil {
			t.Fatalf("%q %q: want an error", tc.pk[:3], tc.sk[:3])
		}
		for _, canary := range []string{"CANARY", "zq9", "xw7", "PKCANARY", "SKCANARY"} {
			if strings.Contains(err.Error(), canary) {
				t.Errorf("error leaks %q: %v", canary, err)
			}
		}
	}
}

// liveKeys reads the test keys through getenv. It refuses anything but test keys.
func liveKeys(getenv func(string) string) (pk, sk string, err error) {
	const hint = "load them with: set -a && source .env && set +a"
	pk, sk = getenv("PAYONIFY_TEST_PK"), getenv("PAYONIFY_TEST_SK")
	for _, k := range []struct{ name, val string }{{"PAYONIFY_TEST_PK", pk}, {"PAYONIFY_TEST_SK", sk}} {
		if k.val == "" {
			return "", "", fmt.Errorf("%s is not set; %s", k.name, hint)
		}
	}
	for _, k := range []struct{ name, val, prefix string }{
		{"PAYONIFY_TEST_PK", pk, "pk_test_"},
		{"PAYONIFY_TEST_SK", sk, "sk_test_"},
	} {
		if !strings.HasPrefix(k.val, k.prefix) {
			return "", "", fmt.Errorf("%s is not a test key (%s); the live suite runs only on test keys", k.name, redactKey(k.val))
		}
	}
	return pk, sk, nil
}
