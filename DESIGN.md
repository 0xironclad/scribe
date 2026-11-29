# Scribe

A notes REST API in Go, built with stdlib `net/http`, `pgx` and Postgres, with no framework. Each user has access to their own notes only. No UI.

## Features

- **Accounts:** register and log in with email and password, which returns a JWT.
- **Notes CRUD:** create, read, update and delete. Every note query is scoped by the owner's `user_id`, so one user can never see another user's notes. Another user's note returns 404, not 403, so its existence isn't revealed.
- **Fields:** `title`, `body`, `pinned` and `archived`.
- **Listing:** `?archived=` filter, pinned notes first, then `updated_at` descending, with cursor pagination.
- **Partial updates:** `PATCH` changes only the fields you send.
- **Validation:** limits on email format, password length, title length and body size.
- **Errors:** one JSON error shape and correct status codes everywhere.

## Out of scope

- Sharing
- Tags and folders
- Search
- Markdown rendering and attachments
- Version history and soft delete
- Refresh tokens, password reset and OAuth
- Rate limiting and caching
- Frontend

## Decisions

- **Resources:** `users` and `notes`.
- **IDs:** `bigint` identity columns, not UUIDs.
- **Email:** unique case-insensitively via `lower(email)`, and stored lowercased.
- **`updated_at`:** set by the `UPDATE` query (`updated_at = now()`), with no trigger.
- **Constraints:** `CHECK` constraints back up application validation. Title is 1 to 200 characters and body is at most 50 KB.
- **List order:** pinned first, then `updated_at DESC`, then `id DESC`.
- **Pagination:** cursor-based on `(pinned, updated_at, id)` using row comparison. The cursor is opaque base64 JSON and is omitted on the last page.
- **Errors:** one shape everywhere (see [Errors](#errors)).
- **`PATCH`:** partial. Only the fields sent change.

## Data model

### Users

| Column | Type | Notes |
|---|---|---|
| `id` | `bigint` | Identity, primary key |
| `email` | `text` | Not null, stored lowercased, unique via `lower(email)` |
| `password_hash` | `text` | Not null |
| `created_at` | `timestamptz` | Not null, defaults to `now()` |

### Notes

| Column | Type | Notes |
|---|---|---|
| `id` | `bigint` | Identity, primary key |
| `user_id` | `bigint` | Not null, references `users(id)`, `ON DELETE CASCADE` |
| `title` | `text` | Not null, 1 to 200 characters |
| `body` | `text` | Not null, defaults to `''`, at most 51200 bytes |
| `pinned` | `boolean` | Not null, defaults to `false` |
| `archived` | `boolean` | Not null, defaults to `false` |
| `created_at` | `timestamptz` | Not null, defaults to `now()` |
| `updated_at` | `timestamptz` | Not null, defaults to `now()` |

### Schema

This becomes `001_init.sql` later.

```sql
CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email         text        NOT NULL,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_lower_idx ON users (lower(email));

CREATE TABLE notes (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title      text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    body       text        NOT NULL DEFAULT '' CHECK (octet_length(body) <= 51200),
    pinned     boolean     NOT NULL DEFAULT false,
    archived   boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notes_list_idx
    ON notes (user_id, archived, pinned DESC, updated_at DESC, id DESC);
```

## Data flow

### Request lifecycle

```mermaid
flowchart TD
    Client([Client]) -->|HTTP request| MW[Middleware: logging, panic recovery]
    MW --> Router[Router: ServeMux]
    Router -->|notes routes| Auth[Auth middleware: verify JWT, set user_id in context]
    Router -->|auth routes and healthz| Handler
    Auth --> Handler[Handler: decode, validate, map errors to status codes]
    Handler -->|call with user_id| Repo[Repository interface]
    Repo -->|SQL via pgx| DB[(Postgres)]
    DB -->|rows| Repo
    Repo -->|model or not found| Handler
    Handler -->|JSON response or error shape| Client
```

### Layer responsibilities

| Layer | Owns | Does not do |
|---|---|---|
| Middleware | Logging, panic recovery, JWT verification | Business rules |
| Handler | HTTP concerns: decoding, validation, status codes, JSON output | SQL |
| Repository | SQL, and scoping every notes query by `user_id` | HTTP or JSON |
| Postgres | Storage and constraints (`CHECK`, unique index) | |

Handlers never write SQL, and the repository never knows about HTTP. That lets handler tests use a fake repository.

Ownership is enforced in the repository's SQL (`WHERE id = $1 AND user_id = $2`). A note owned by someone else returns no rows, and the handler turns that into 404.

### Login

```mermaid
sequenceDiagram
    participant C as Client
    participant H as Handler
    participant R as Repository
    participant DB as Postgres
    C->>H: POST /auth/login with email and password
    H->>R: find user by lower(email)
    R->>DB: SELECT from users WHERE lower(email) = $1
    DB-->>R: user row or no rows
    R-->>H: user or not found
    H->>H: bcrypt compare, sign JWT
    H-->>C: 200 with token, or 401
```

An unknown email and a wrong password return the same 401, so the response doesn't reveal which emails are registered.

### List with cursor pagination

```mermaid
sequenceDiagram
    participant C as Client
    participant H as Handler
    participant R as Repository
    participant DB as Postgres
    C->>H: GET /notes with archived, limit and cursor
    Note over H: auth middleware has already set user_id
    H->>H: validate limit, decode cursor
    H->>R: list notes for user_id with filter, cursor and limit
    R->>DB: SELECT with ORDER BY and LIMIT limit+1
    DB-->>R: up to limit+1 rows
    R-->>H: notes and a has-more flag
    H->>H: if has-more, drop the extra row and encode next_cursor
    H-->>C: 200 with notes and next_cursor
```

The repository fetches `limit + 1` rows. The extra row only signals that another page exists, and it is not returned. The cursor is built from the last returned row's `(pinned, updated_at, id)`.

## API

### Conventions

- **Auth:** notes routes require `Authorization: Bearer <jwt>`. A missing or invalid token returns 401.
- **Format:** requests and responses are JSON.
- **Timestamps:** RFC 3339 in UTC.

### Errors

Every error uses this shape:

```json
{ "error": { "code": "not_found", "message": "note not found" } }
```

| Status | Meaning |
|---|---|
| 400 | Invalid input, such as validation failure or malformed JSON |
| 401 | Missing or invalid credentials or token |
| 404 | Note not found, including notes owned by another user |
| 409 | Email already registered |

### Routes

| Method | Path | Auth |
|---|---|---|
| POST | `/auth/register` | No |
| POST | `/auth/login` | No |
| GET | `/notes` | Yes |
| POST | `/notes` | Yes |
| GET | `/notes/{id}` | Yes |
| PATCH | `/notes/{id}` | Yes |
| DELETE | `/notes/{id}` | Yes |
| GET | `/healthz` | No |

#### `POST /auth/register`

Auth: none.

Request:

```json
{ "email": "Ada@Example.com", "password": "correct horse battery" }
```

Response `201 Created`:

```json
{ "id": 1, "email": "ada@example.com", "created_at": "2026-11-30T09:00:00Z" }
```

Errors: `400` invalid email or password, `409` email already registered.

#### `POST /auth/login`

Auth: none.

Request:

```json
{ "email": "ada@example.com", "password": "correct horse battery" }
```

Response `200 OK`:

```json
{ "token": "<jwt>" }
```

Errors: `400` malformed body, `401` wrong email or password.

#### `GET /notes`

Auth: required.

Query parameters: `archived` (`true` or `false`), `limit`, `cursor`.

Response `200 OK`:

```json
{
  "notes": [
    {
      "id": 42,
      "title": "Groceries",
      "body": "milk, eggs",
      "pinned": true,
      "archived": false,
      "created_at": "2026-11-30T09:00:00Z",
      "updated_at": "2026-11-30T09:30:00Z"
    }
  ],
  "next_cursor": "eyJwaW5uZWQiOnRydWUsInVwZGF0ZWRfYXQiOiIyMDI2LTExLTMwVDA5OjMwOjAwWiIsImlkIjo0Mn0="
}
```

`next_cursor` is omitted on the last page.

Errors: `400` invalid `archived`, `limit` or `cursor`, `401` missing or invalid token.

#### `POST /notes`

Auth: required.

Request:

```json
{ "title": "Groceries", "body": "milk, eggs", "pinned": false }
```

Response `201 Created`:

```json
{
  "id": 42,
  "title": "Groceries",
  "body": "milk, eggs",
  "pinned": false,
  "archived": false,
  "created_at": "2026-11-30T09:00:00Z",
  "updated_at": "2026-11-30T09:00:00Z"
}
```

Errors: `400` validation failure (title length, body size), `401` missing or invalid token.

#### `GET /notes/{id}`

Auth: required.

Response `200 OK`: a single note, in the same shape as the `POST /notes` response.

Errors: `400` non-numeric id, `401` missing or invalid token, `404` not found or owned by another user.

#### `PATCH /notes/{id}`

Auth: required.

Request (only the fields you want to change):

```json
{ "pinned": true }
```

Response `200 OK`: the full updated note, with a new `updated_at`.

Errors: `400` validation failure, empty body or non-numeric id, `401` missing or invalid token, `404` not found or owned by another user.

#### `DELETE /notes/{id}`

Auth: required.

Response `204 No Content`, with no body.

Errors: `400` non-numeric id, `401` missing or invalid token, `404` not found or owned by another user.

#### `GET /healthz`

Auth: none.

Response `200 OK`:

```json
{ "status": "ok" }
```

## Operations

- Versioned migrations
- Structured logging with `log/slog`
- Graceful shutdown
- Env-based config
- A health check at `GET /healthz`

## Delivery

- Tests, including integration tests against real Postgres
- Docker Compose
- CI
- A live URL
