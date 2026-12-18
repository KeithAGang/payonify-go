# api/

`openapi.yaml` is Payonify's published OpenAPI 3.1 spec. The SDK's contract tests check the Go types against it.

| Field | Value |
| --- | --- |
| Source | https://docs.payonify.com/api/1.0.0/payonify-openapi-spec3.yaml |
| API version | 1.0.0 |
| Fetched | 2026-12-18 |
| sha256 | `e252d51e9d21de65df1677785a7d6e3aed698617dd7915d93116f6edf2dfbe9f` |

The file is byte-identical to the source: LF line endings, not edited. To check for upstream changes:

```
curl -sS https://docs.payonify.com/api/1.0.0/payonify-openapi-spec3.yaml | sha256sum
```

If the hash changes, review the diff, update this table, and fix any contract test failures in the same change.
