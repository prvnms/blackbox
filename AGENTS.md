# Codex instructions for BLACKBOX

Before starting work, read `AGENTS.md`, `PROJECT_STATUS.md`, and `CHANGELOG.md`, then inspect the relevant code and `README.md`. Treat the status as a snapshot and verify it against the repository before relying on it.

## Product scope

- BLACKBOX is a personal, self-hosted knowledge manager. Tagline: **Capture. Connect. Discover.**
- Work on the Go backend only. Do not add a frontend, browser extension, or AI features unless the user changes the scope.
- Keep the design straightforward. Prefer a modular monolith and avoid unnecessary abstractions, services, or dependencies.
- Do not claim a feature is implemented unless the code and tests support that claim.

## Architecture and technology

- Use Go, a JSON REST API, SQLite through `database/sql` and `modernc.org/sqlite`, Goose SQL migrations, and Docker.
- Current code is organized under `cmd/blackbox` and `internal/` (`config`, `fetcher`, `httpapi`, `models`, and `repository`); migrations live in `migrations/`.
- Preserve clear boundaries between HTTP handling, data models, persistence, and external webpage fetching. Add a service layer only when it clarifies application logic.
- Keep SQL parameterized, use transactions for multi-record updates, pass request contexts to I/O, and wrap errors with useful context. Keep API errors stable and avoid returning internal SQL or filesystem details to clients.
- Add schema changes as new Goose migrations. Do not edit an applied migration to change an existing database schema.
- Read configuration from environment variables using the established `BLACKBOX_` names; document new settings.

## Security

- Treat saved URLs and metadata fetching as untrusted input. Preserve protections against SSRF, private/local address access, unsafe redirects, unbounded response bodies, and long-running requests. Add tests when changing these protections.
- Validate request bodies and bound user-controlled input, pagination, and response sizes where appropriate.
- Do not add secrets to source control or logs. Keep the SQLite database and backups private.
- The API currently has no authentication. Do not imply that it is safe to expose publicly; any exposure beyond a trusted machine/network requires an explicit authentication and TLS plan.

## Testing and workflow

- For implementation changes, add or update focused unit and SQLite integration tests. Run `go test ./...` when permitted by the user and report any checks that could not be run.
- Inspect the existing implementation before editing. Make the smallest change that satisfies the request and do not modify frontend or AI scope.
- Update `PROJECT_STATUS.md` and append a dated entry to `CHANGELOG.md` after significant development work. Keep both concise and factual; mark unfinished work as pending or partial.
- Do not overwrite unrelated user changes. Summarize changed files and verification in the final response.
