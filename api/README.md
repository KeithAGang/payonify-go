# api/

`openapi.yaml` is Payonify's published OpenAPI 3.1 spec. The SDK's contract tests check the Go types against it.

| Field | Value |
| --- | --- |
| Source | https://docs.payonify.com/api/1.0.0/payonify-openapi-spec3.yaml |
| API version | 1.0.0 |
| Fetched | 2026-12-22 |
| sha256 | `a8813d8529cae22d0e60cca26cc10ebe1ed85fd1765a3c041137973da127b17d` |

The file is byte-identical to the source: LF line endings, not edited. To check for upstream changes:

```
curl -sS https://docs.payonify.com/api/1.0.0/payonify-openapi-spec3.yaml | sha256sum
```

If the hash changes, review the diff, update this table, and fix any contract test failures in the same change.
