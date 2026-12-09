package store

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/0xironclad/scribe/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresNoteRepositoryIntegration(t *testing.T) {
	pool := startTestPostgres(t)
	ctx := context.Background()
	repo := NewPostgresNoteRepository(pool)

	var ownerID, otherUserID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id`, "owner@example.test", "test").Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id`, "other@example.test", "test").Scan(&otherUserID); err != nil {
		t.Fatal(err)
	}

	create := func(title string, userID int64, pinned, archived bool) Note {
		t.Helper()
		n, err := repo.Create(ctx, Note{UserID: userID, Title: title, Body: "body", Pinned: pinned})
		if err != nil {
			t.Fatalf("Create(%q): %v", title, err)
		}
		if archived {
			value := true
			updated, err := repo.Update(ctx, userID, n.ID, NoteUpdate{Archived: &value})
			if err != nil {
				t.Fatalf("archive %q: %v", title, err)
			}
			return updated
		}
		return n
	}

	pinned := create("pinned", ownerID, true, false)
	first := create("first", ownerID, false, false)
	second := create("second", ownerID, false, false)
	archived := create("archived", ownerID, false, true)
	foreign := create("foreign", otherUserID, false, false)

	for _, item := range []struct {
		note Note
		at   time.Time
	}{
		{pinned, time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)},
		{first, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)},
		{second, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		{archived, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{foreign, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)},
	} {
		if _, err := pool.Exec(ctx, `UPDATE notes SET updated_at = $1 WHERE id = $2`, item.at, item.note.ID); err != nil {
			t.Fatal(err)
		}
	}

	got, err := repo.Get(ctx, ownerID, first.ID)
	if err != nil || got.Title != "first" || got.UserID != ownerID {
		t.Fatalf("Get own note = %+v, %v", got, err)
	}
	if _, err := repo.Get(ctx, otherUserID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get another user's note error = %v, want ErrNotFound", err)
	}

	newTitle := "updated second"
	pinnedValue := true
	updated, err := repo.Update(ctx, ownerID, second.ID, NoteUpdate{Title: &newTitle, Pinned: &pinnedValue})
	if err != nil || updated.Title != newTitle || !updated.Pinned || updated.Body != "body" {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	if _, err := repo.Update(ctx, otherUserID, first.ID, NoteUpdate{Title: &newTitle}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update another user's note error = %v, want ErrNotFound", err)
	}

	archivedNotes, hasMore, err := repo.List(ctx, ownerID, ListParams{Archived: true, Limit: 10})
	if err != nil || hasMore || len(archivedNotes) != 1 || archivedNotes[0].ID != archived.ID {
		t.Fatalf("List archived = %+v, hasMore=%v, err=%v", archivedNotes, hasMore, err)
	}

	page, hasMore, err := repo.List(ctx, ownerID, ListParams{Limit: 2})
	if err != nil || !hasMore || len(page) != 2 || page[0].ID != second.ID || page[1].ID != pinned.ID {
		t.Fatalf("first active page = %+v, hasMore=%v, err=%v", page, hasMore, err)
	}
	cursor := &Cursor{Pinned: page[1].Pinned, UpdatedAt: page[1].UpdatedAt, ID: page[1].ID}
	nextPage, hasMore, err := repo.List(ctx, ownerID, ListParams{Limit: 2, After: cursor})
	if err != nil || hasMore || len(nextPage) != 1 || nextPage[0].ID != first.ID {
		t.Fatalf("second active page = %+v, hasMore=%v, err=%v", nextPage, hasMore, err)
	}

	if err := repo.Delete(ctx, ownerID, archived.ID); err != nil {
		t.Fatalf("Delete own note: %v", err)
	}
	if err := repo.Delete(ctx, otherUserID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete another user's note error = %v, want ErrNotFound", err)
	}
	if _, err := repo.Get(ctx, ownerID, archived.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get deleted note error = %v, want ErrNotFound", err)
	}
}

func startTestPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()

	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("Docker is unavailable; skipping Postgres integration test")
	}
	if output, err := exec.Command(docker, "info").CombinedOutput(); err != nil {
		t.Skipf("Docker daemon is unavailable; skipping Postgres integration test: %s", strings.TrimSpace(string(output)))
	}

	name := fmt.Sprintf("scribe-test-%d-%d", time.Now().UnixNano(), time.Now().Nanosecond())
	const user, password, database = "scribe_test", "scribe_test", "scribe_test"
	output, err := exec.Command(docker, "run", "--rm", "-d", "--name", name,
		"-e", "POSTGRES_USER="+user,
		"-e", "POSTGRES_PASSWORD="+password,
		"-e", "POSTGRES_DB="+database,
		"-p", "127.0.0.1::5432",
		"postgres:16-alpine",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("start Dockerized Postgres: %v: %s", err, strings.TrimSpace(string(output)))
	}
	t.Cleanup(func() {
		_ = exec.Command(docker, "rm", "-f", name).Run()
	})

	output, err = exec.Command(docker, "port", name, "5432/tcp").CombinedOutput()
	if err != nil {
		t.Fatalf("get Postgres mapped port: %v: %s", err, strings.TrimSpace(string(output)))
	}
	_, port, err := net.SplitHostPort(strings.TrimSpace(string(output)))
	if err != nil {
		t.Fatalf("parse Postgres mapped address %q: %v", strings.TrimSpace(string(output)), err)
	}

	connectionURL := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   net.JoinHostPort("127.0.0.1", port),
		Path:   database,
	}
	query := connectionURL.Query()
	query.Set("sslmode", "disable")
	connectionURL.RawQuery = query.Encode()
	connString := connectionURL.String()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var pool *pgxpool.Pool
	for ctx.Err() == nil {
		pool, err = pgxpool.New(ctx, connString)
		if err == nil {
			err = pool.Ping(ctx)
			if err == nil {
				break
			}
			pool.Close()
			pool = nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	if pool == nil {
		t.Fatalf("connect to Dockerized Postgres: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := db.Migrate(connString); err != nil {
		t.Fatalf("apply migrations to test Postgres: %v", err)
	}
	return pool
}
