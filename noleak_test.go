package payonify

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
)

// A malformed value may hold customer data, so the cause names only the kind of JSON found.
func TestDecodeCauseHasNoResponseData(t *testing.T) {
	const canary = "CANARY5521"
	for _, tc := range []struct{ body, cause string }{
		{`{"id":"ch_1","created":"` + canary + `"}`, `want Unix seconds, got JSON string`},
		{`{"id":"ch_1","created":{"a":"` + canary + `"}}`, `want Unix seconds, got JSON object`},
		{`{"id":"ch_1","created":["` + canary + `"]}`, `want Unix seconds, got JSON array`},
		{`{"id":"ch_1","created":true}`, `want Unix seconds, got JSON bool`},
		{`{"id":"ch_1","created":5521.5}`, `want Unix seconds, got another JSON number`},
		{`{"id":"ch_1","livemode":"` + canary + `"}`, `want "true", "false", true or false, got JSON string`},
		{`{"id":"ch_1","livemode":{"a":"` + canary + `"}}`, `want "true", "false", true or false, got JSON object`},
		{`{"id":"ch_1","livemode":["` + canary + `"]}`, `want "true", "false", true or false, got JSON array`},
		{`{"id":"ch_1","livemode":5521}`, `want "true", "false", true or false, got JSON number`},
	} {
		synctest.Test(t, func(t *testing.T) {
			f := newFake(t, step{status: 200, body: tc.body})
			_, err := newTestClient(t, f, &jit{}).Charges.Get(context.Background(), "ch_1")
			if err == nil {
				t.Fatalf("%s: no error", tc.body)
			}
			if want := "payonify: Charges.Get: decode response: " + tc.cause; err.Error() != want {
				t.Errorf("%s\n got %s\nwant %s", tc.body, err, want)
			}
			var tb, jb bytes.Buffer
			slog.New(slog.NewTextHandler(&tb, nil)).Info("m", "err", err)
			slog.New(slog.NewJSONHandler(&jb, nil)).Info("m", "err", err)
			for _, out := range []string{err.Error(), tb.String(), jb.String()} {
				if strings.Contains(out, canary) || strings.Contains(out, "5521") {
					t.Errorf("%s: leaks the value: %s", tc.body, out)
				}
			}
		})
	}
}
