// Package webhook checks the deliveries Payonify sends to a merchant's webhook URL.
//
// Payonify signs every delivery, because a delivery tells the merchant that money has moved. Verify
// proves that a delivery is genuine and fresh. The Payonify-Signature header reads
// "t=<ts>, v1=<hex>". Verify checks that:
//   - t is a Unix time in nanoseconds, and is within the tolerance of now, in either direction;
//   - v1 is the lowercase hex HMAC-SHA256 of t, then ".", then the raw body bytes, keyed with the
//     whole whsec_ secret string, prefix included;
//   - any one v1 matching is enough, so a secret can be rotated.
//
// The body must be the raw bytes exactly as received. Never re-encode the JSON before checking it.
//
// Duplicates happen: deduplicate on the event id.
//
// Answer 2xx within 3 s. Payonify never retries a 4xx, so answer 400 only for a bad signature,
// and 5xx when your own processing fails.
package webhook
