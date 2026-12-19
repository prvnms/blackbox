# Changelog

Significant backend changes, newest entries first. This project has not published a versioned release yet.

## 2026-12-19

- Added the initial Go REST backend with SQLite persistence, Goose migrations, Docker packaging, and environment-based configuration.
- Implemented bookmark CRUD, URL duplicate detection, favourites, tags and collections, Markdown notes and item associations, FTS5 search, and `/healthz`.
- Added best-effort webpage metadata fetching with limits and private-address protections.
- Added fetcher and SQLite repository tests, including migration and search coverage.
- Refactored application startup into focused database, migration, server, and shutdown helpers; moved shared record types into `internal/models`.
- Added persistent Codex project instructions, current development status, and this changelog.
