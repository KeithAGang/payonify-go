package webhook

import "time"

// withNow replaces the clock. Test-only.
func withNow(f func() time.Time) Option {
	return func(c *config) error { c.now = f; return nil }
}
