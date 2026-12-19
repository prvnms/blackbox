# Changelog

Significant backend changes, newest entries first. This project has not published a versioned release yet.

## 2026-12-19

- Added note-content validation on create and update: at least one of title or Markdown body must contain non-whitespace text. Added tests for title-only/body-only notes, empty and whitespace-only values, updates, and preserved data after rejected updates.
- Focused note tests and the complete `go test ./...` suite pass.
- Fixed JSON body-limit handling: requests larger than 2 MiB return `413 body_too_large`, valid JSON at the limit remains accepted, malformed/empty bodies remain `400`, and the request body is closed. Added focused regression tests.
- Focused body-decoder tests pass. The full suite still fails on the unrelated empty-note validation case.
- Fixed unsupported-method responses for all registered route patterns with JSON `405 method_not_allowed` errors and endpoint-specific `Allow` headers. Added table-driven coverage and verified unknown paths still return 404.
- The focused method tests pass. At the time, the complete suite still failed on unrelated cases.
- Fixed search error handling: recognized FTS5 syntax/column errors map to `400 invalid_query`; unexpected repository/database errors map to generic `500 internal_error` without exposing database details. Added malformed-query and closed-database API tests.
- Focused search tests pass. At the time, the complete suite still failed on unrelated API cases.
- Fixed item PATCH field handling: omitted values are preserved, explicit `false` and empty strings are applied, empty arrays clear associations, and `null` is rejected with a validation error. Documented the contract and added regression tests.
- The focused PATCH tests pass. At the time, the complete suite still failed on unrelated HTTP behavior cases.
- Fixed `GET /api/v1/notes` blocking with SQLite's single-connection pool. Note pages and their item associations are now loaded by one joined query; the regression test verifies the response and associations.
- The focused notes-list regression and repository tests pass. The complete suite still reports the previously identified unrelated HTTP behavior failures.
- Added isolated SQLite HTTP handler tests for health, request validation, resource CRUD, duplicate records, tags, collections, notes and associations, search, pagination, and API status/error responses.
- Kept bookmark tests offline by supplying titles, which skips the best-effort metadata fetcher.
- Recorded test-discovered failures for notes listing with one SQLite connection, PATCH field semantics, search database error mapping, unsupported-method error formatting, oversized JSON status handling, and empty-note validation.
- Added the initial Go REST backend with SQLite persistence, Goose migrations, Docker packaging, and environment-based configuration.
- Implemented bookmark CRUD, URL duplicate detection, favourites, tags and collections, Markdown notes and item associations, FTS5 search, and `/healthz`.
- Added best-effort webpage metadata fetching with limits and private-address protections.
- Added fetcher and SQLite repository tests, including migration and search coverage.
- Refactored application startup into focused database, migration, server, and shutdown helpers; moved shared record types into `internal/models`.
- Added persistent Codex project instructions, current development status, and this changelog.
