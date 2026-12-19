package contract

// reporter is the part of *testing.T that checkSchema needs.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// checkSchema reports every disagreement between v and the named schema.
// Later sections call it from their own tests.
func checkSchema(t reporter, sp *Spec, name string, v any) {
	t.Helper()
	for _, p := range diffSchema(sp, name, v) {
		t.Errorf("%s", p)
	}
}
