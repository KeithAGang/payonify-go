package wire

import (
	"strings"
	"testing"
)

func TestSnippet(t *testing.T) {
	const R = "[redacted]"
	long := strings.Repeat("a", 300)
	straddle := strings.Repeat("a", 255) + "€" + "tail"
	tests := []struct{ name, in, want string }{
		{"short", "hello", "hello"},
		{"long", long, strings.Repeat("a", 256) + "…"},
		{"straddle", straddle, strings.Repeat("a", 255) + "…"},
		{"invalid utf8", "a\xffb", "a�b"},
		{"whole value", `{"client_secret":"abc"}`, `{"client_secret":"` + R + `"}`},
		{"spaces around colon", `{"client_secret" : "abc","x":1}`, `{"client_secret" : "` + R + `","x":1}`},
		{"escaped quote", `{"client_secret":"ab\"cd","x":"y"}`, `{"client_secret":"` + R + `","x":"y"}`},
		{"two keys", `{"client_secret":"one","n":{"client_secret":"two"}}`, `{"client_secret":"` + R + `","n":{"client_secret":"` + R + `"}}`},
		{"cut by end of input", `{"id":"x","client_secret":"abcdef`, `{"id":"x","client_secret":"` + R},
		{"null untouched", `{"client_secret":null}`, `{"client_secret":null}`},
		{"collected information and the rest", `{"id":"x","collected_information":{"email":"a@b.c","custom":{"t":"}"}},"n":1}`, `{"id":"x","collected_information":` + R},
		{"collected information spaced", "{\"collected_information\" :\n  {\"name\":\"n\"}}", "{\"collected_information\" :\n  " + R},
		{"collected information null", `{"collected_information":null,"n":1}`, `{"collected_information":null,"n":1}`},
		{"empty", ``, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Snippet([]byte(tt.in)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("secret straddling the cut", func(t *testing.T) {
		in := `{"x":"` + strings.Repeat("p", 200) + `","client_secret":"` + strings.Repeat("S", 300) + `"}`
		got := Snippet([]byte(in))
		if strings.Contains(got, "S") {
			t.Errorf("secret leaked: %q", got)
		}
	})
}

func TestFailure(t *testing.T) {
	var s struct {
		Amount struct {
			Value int64 `json:"value"`
		} `json:"amount"`
	}
	err := Decode([]byte(`{"amount":{"value":"12"}}`), &s)
	field, want, got := Failure(err)
	if field != "amount.value" || want != "int64" || got != "JSON string" {
		t.Errorf("type mismatch: %q %q %q", field, want, got)
	}
	err = Decode([]byte(`{"id":`), &s)
	if err == nil {
		t.Fatal("want error")
	}
	if f, w, g := Failure(err); f != "" || w != "" || g != "" {
		t.Errorf("syntax error: %q %q %q", f, w, g)
	}
	if f, w, g := Failure(nil); f != "" || w != "" || g != "" {
		t.Errorf("nil: %q %q %q", f, w, g)
	}
}

func TestRoundTrip(t *testing.T) {
	type T struct {
		A string `json:"a"`
		B int64  `json:"b"`
	}
	b, err := Encode(T{"x", 7})
	if err != nil || string(b) != `{"a":"x","b":7}` {
		t.Fatalf("Encode = %q, %v", b, err)
	}
	var out T
	if err := Decode(b, &out); err != nil || out != (T{"x", 7}) {
		t.Fatalf("Decode = %+v, %v", out, err)
	}
}
