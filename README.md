# BLACKBOX backend

BLACKBOX is a self-hosted knowledge manager. This repository currently contains the Go REST backend.

## Run with Docker

```sh
docker compose up --build
```

The API listens on `127.0.0.1:8080` on the host. SQLite data is stored in the `blackbox-data` volume. Check `GET /healthz` to confirm the service and database are available.

## Run locally

```sh
go run ./cmd/blackbox
```

Configuration uses environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `BLACKBOX_ADDR` | `127.0.0.1:8080` | HTTP listen address |
| `BLACKBOX_DB_PATH` | `./data/blackbox.db` | SQLite database file |
| `BLACKBOX_MIGRATIONS_DIR` | `./migrations` | Goose migration directory |

Migrations run automatically at startup. Keep the database file and its containing directory private. If you expose the service outside a trusted machine or network, put authentication and TLS in front of it.

## API

All application endpoints use `/api/v1` and JSON. List endpoints accept `limit` (maximum 100) and `offset` query parameters. Errors have this shape:

```json
{"error":{"code":"validation_error","message":"url is required"}}
```

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/healthz` | Health and database check |
| `GET`, `POST` | `/api/v1/items` | List or create bookmarks (`favorite=true` filters favourites) |
| `GET`, `PATCH`, `DELETE` | `/api/v1/items/{id}` | Retrieve, update, or delete a bookmark |
| `PUT`, `DELETE` | `/api/v1/items/{id}/favorite` | Set or clear favourite state |
| `GET` | `/api/v1/tags` | List tags created through item associations |
| `GET`, `POST` | `/api/v1/collections` | List or create collections |
| `GET`, `PATCH`, `DELETE` | `/api/v1/collections/{id}` | Retrieve, update, or delete a collection |
| `GET`, `POST` | `/api/v1/notes` | List or create Markdown notes |
| `GET`, `PATCH`, `DELETE` | `/api/v1/notes/{id}` | Retrieve, update, or delete a note |
| `GET` | `/api/v1/search?q=...` | Search item and note text using SQLite FTS5 |

Create a bookmark with `url`, and optionally `title`, `description`, `site_name`, `favorite`, `tags` (string array), and `collection_ids` (integer array). When title is omitted, the server attempts to fetch page metadata. A metadata fetch failure does not prevent saving. Duplicate normalized URLs return `409 Conflict`.

Create a note with `title`, `body` (Markdown), and optional `item_ids` to associate bookmarks. Item and note associations are many-to-many.

The metadata fetcher accepts HTTP and HTTPS URLs, blocks non-public destination addresses, follows at most three redirects, has an eight-second timeout, and reads at most 1 MiB of response content.

## Development

```sh
go test ./...
```
