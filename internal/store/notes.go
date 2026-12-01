package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Note struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"-"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Pinned    bool      `json:"pinned"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

var ErrNotFound = errors.New("note not found")

type NoteRepository interface {
	Create(ctx context.Context, n Note) (Note, error)
	Get(ctx context.Context, userID, id int64) (Note, error)
	// Delete(ctx context.Context, userID, id int64) error
}

type PostgresNoteRepository struct {
	pool *pgxpool.Pool
}

var _ NoteRepository = (*PostgresNoteRepository)(nil)

func NewPostgresNoteRepository(pool *pgxpool.Pool) *PostgresNoteRepository {
	return &PostgresNoteRepository{pool: pool}
}

func (r *PostgresNoteRepository) Create(ctx context.Context, n Note) (Note, error) {
	err := r.pool.QueryRow(ctx, `
						   INSERT INTO notes (user_id, title, body, pinned)
						   VALUES ($1, $2, $3, $4)
						   RETURNING id, user_id, title, body, pinned, archived, created_at, updated_at`,
						   n.UserID, n.Title, n.Body, n.Pinned,
						  ).Scan(&n.ID, &n.UserID, &n.Title, &n.Body, &n.Pinned, &n.Archived, &n.CreatedAt, &n.UpdatedAt)
	if err != nil {
		return Note{}, err
	}
	return n, nil
}

func (r *PostgresNoteRepository) Get(ctx context.Context, userID, id int64) (Note, error) {
	var n Note
	err := r.pool.QueryRow(ctx, `
						   SELECT id, user_id, title, body, pinned, archived, created_at, updated_at
						   FROM notes
						   WHERE id = $1 AND user_id = $2`,
						   id, userID,
						  ).Scan(&n.ID, &n.UserID, &n.Title, &n.Body, &n.Pinned, &n.Archived, &n.CreatedAt, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	return n, nil
}


