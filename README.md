# scribe

## Live API

The API is deployed at <https://scribe-jqvc.onrender.com>. Check service health at <https://scribe-jqvc.onrender.com/healthz>. Interactive API documentation is available at <https://scribe-jqvc.onrender.com/docs>, backed by the [OpenAPI spec](https://scribe-jqvc.onrender.com/openapi.yaml). The free-tier service may take about a minute to wake after a period without traffic.

## Run

```sh
cp .env.example .env.local   # then fill in DATABASE_URL
go run .
```

Migrations in `migrations/` run automatically on startup. Ctrl-C shuts down gracefully.

## Run with Docker Compose

```sh
docker compose up --build
```

Compose builds the API image, starts Postgres, waits for its health check, then starts the API. The first run applies the embedded migrations automatically. The API is available at <http://localhost:8080/healthz>; set `API_PORT` to change the host port. Compose uses local-development credentials by default. Set `JWT_SECRET_KEY` and the `POSTGRES_*` variables for non-local use; do not use the defaults in production.

Stop the services with `docker compose down`. The database data remains in the `postgres_data` volume; `docker compose down -v` also deletes it.

## Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/healthz` | Health check |
| GET | `/docs` | Scalar API reference |
| GET | `/openapi.yaml` | OpenAPI document |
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

The repository integration test starts a disposable `postgres:16-alpine` container and runs the embedded migrations against it. It requires Docker with a running daemon; when Docker is unavailable, that integration test is skipped so the unit suite remains runnable on machines without Docker. GitHub Actions runs `go test -count=1 ./...` and builds the Docker image on pushes and pull requests.
