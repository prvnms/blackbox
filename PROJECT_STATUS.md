# BLACKBOX project status

Last reviewed: 2026-12-19

## Current phase

Initial backend feature implementation is in place. Work is now at the verification and hardening stage; the backend is not yet ready for unauthenticated public exposure.

## Completed

- Go application startup, environment configuration, graceful HTTP shutdown, Docker image, and Docker Compose setup.
- SQLite database access with `database/sql` and `modernc.org/sqlite`; Goose applies the initial migration at startup.
- Bookmark create/read/update/delete, URL normalization and duplicate detection, favourite actions, tag assignment/listing, and collection CRUD/associations.
- Markdown note create/read/update/delete and many-to-many associations with bookmarks.
- SQLite FTS5 search across bookmark and note content, plus a database-backed health endpoint.
- Best-effort webpage title/metadata fetching with HTTP(S) restrictions, address checks, redirect limits, request timeout, and response-size limit.
- Fetcher parsing tests and SQLite repository integration coverage for migration, records, associations, duplicate URLs, and search.
- Repository data types are in `internal/models`; startup responsibilities are split into named helpers in `cmd/blackbox/main.go`.

## Ongoing

- Backend hardening and filling test coverage gaps after the initial implementation.

## Pending

- Add HTTP API tests for request validation, error responses, and endpoint behavior.
- Add focused tests for metadata-fetch network restrictions and redirects.
- Decide whether tags need dedicated create/update/delete endpoints; currently tags are created through item associations and can be listed.
- Define authentication and deployment access controls before enabling access beyond a trusted network.
- Document and verify a backup/restore procedure for the SQLite database.

## Known issues and limits

- There is no authentication or authorization in the API.
- `docker-compose.yml` publishes port 8080 without a host loopback address, so Docker may expose it on all host interfaces. Restrict the port mapping or network access when needed.
- HTTP handlers currently coordinate application workflows directly with the repository; there is no separate service package.
- The existing test suite does not yet provide broad HTTP handler or metadata-network security coverage.
