# scribe

## Run

```sh
cp .env.example .env.local   # then fill in DATABASE_URL
go run .
```

Migrations in `migrations/` run automatically on startup. Ctrl-C shuts down gracefully.

## Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/healthz` | Health check |
| POST | `/notes` | Create a note |
| GET | `/notes` | List notes (`?archived=`, `?limit=`, `?cursor=`) |
| GET | `/notes/{id}` | Get a note |
| PATCH | `/notes/{id}` | Update some fields |
| DELETE | `/notes/{id}` | Delete a note |

Notes routes require `Authorization: Bearer <jwt>`. Register and login endpoints are in progress.

## Test

```sh
go test ./...
```

The repository integration test starts a disposable `postgres:16-alpine` container and runs the embedded migrations against it. It requires Docker with a running daemon; when Docker is unavailable, that integration test is skipped so the unit suite remains runnable on machines without Docker.
