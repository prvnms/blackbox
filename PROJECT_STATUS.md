# BLACKBOX project status

Last reviewed: 2026-12-19

## Current phase

Initial backend feature implementation is in place. Work is in HTTP verification and hardening; the backend is not yet ready for unauthenticated public exposure.

## Completed

- Go application startup, environment configuration, graceful HTTP shutdown, Docker image, and Docker Compose setup.
- SQLite database access with `database/sql` and `modernc.org/sqlite`; Goose applies the initial migration at startup.
- Bookmark create/read/update/delete, URL normalization and duplicate detection, favourite actions, tag assignment/listing, and collection CRUD/associations.
- Item PATCH preserves omitted fields, applies explicit `false` and empty strings, replaces/clears association arrays, and rejects explicit `null` values.
- Notes require a non-whitespace title or Markdown body on creation and after updates; title-only and body-only notes are valid.
- Markdown note create/read/update/delete and many-to-many associations with bookmarks.
- Note listing loads each paginated result and its item associations in one SQLite query, including with a single open database connection.
- Search returns `400 invalid_query` for recognized FTS5 query errors and a generic `500 internal_error` for database failures.
- Unsupported methods on registered route paths return the standard JSON `405 method_not_allowed` error and an `Allow` header.
- JSON request bodies above 2 MiB return `413 body_too_large`; valid bodies at the limit are accepted, malformed/empty bodies remain `400`, and decoded request bodies are closed.
- SQLite FTS5 search across bookmark and note content, plus a database-backed health endpoint.
- Best-effort webpage title/metadata fetching with HTTP(S) restrictions, address checks, redirect limits, request timeout, and response-size limit.
- Fetcher parsing tests and SQLite repository integration coverage for migration, records, associations, duplicate URLs, and search.
- HTTP handler tests using isolated, migrated SQLite databases cover health, validation, status/error responses, item and collection CRUD, favourites, tags, notes, associations, search, and pagination. Bookmark fixtures provide titles so tests do not fetch external pages.
- Repository data types are in `internal/models`; startup responsibilities are split into named helpers in `cmd/blackbox/main.go`.

## Ongoing

- Continue backend hardening and fill the remaining coverage gaps.

## Pending

- Add focused tests for metadata-fetch network restrictions and redirects.
- Decide whether tags need dedicated create/update/delete endpoints; currently tags are created through item associations and can be listed.
- Define authentication and deployment access controls before enabling access beyond a trusted network.
- Document and verify a backup/restore procedure for the SQLite database.

## Known issues and limits

- There is no authentication or authorization in the API.
- `docker-compose.yml` publishes port 8080 without a host loopback address, so Docker may expose it on all host interfaces. Restrict the port mapping or network access when needed.
- HTTP handlers currently coordinate application workflows directly with the repository; there is no separate service package.
- The HTTP suite covers the current API behavior; metadata-network security coverage remains limited.
