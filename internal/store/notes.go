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

type NoteUpdate struct {
	Title    *string
	Body     *string
	Pinned   *bool
	Archived *bool
}

type Cursor struct {
	Pinned    bool      `json:"pinned"`
	UpdatedAt time.Time `json:"updated_at"`
	ID        int64     `json:"id"`
}

type ListParams struct {
	Archived bool
	Limit    int
	After    *Cursor
}

var ErrNotFound = errors.New("note not found")

type NoteRepository interface {
	Create(ctx context.Context, n Note) (Note, error)
	Get(ctx context.Context, userID, id int64) (Note, error)
	Delete(ctx context.Context, userID, id int64) error
	Update(ctx context.Context, userID, id int64, u NoteUpdate) (Note, error)
	List(ctx context.Context, userID int64, p ListParams) ([]Note, bool, error)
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

func (r *PostgresNoteRepository) Delete(ctx context.Context, userID, id int64) error {
	var deletedID int64
	err := r.pool.QueryRow(ctx, `
		DELETE FROM notes
		WHERE id = $1 AND user_id = $2
		RETURNING id`,
		id, userID,
	).Scan(&deletedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return nil
}

func (r *PostgresNoteRepository) Update(ctx context.Context, userID, id int64, u NoteUpdate) (Note, error) {
	var n Note
	err := r.pool.QueryRow(ctx, `
		UPDATE notes
		SET title      = COALESCE($3, title),
		    body       = COALESCE($4, body),
		    pinned     = COALESCE($5, pinned),
		    archived   = COALESCE($6, archived),
		    updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, title, body, pinned, archived, created_at, updated_at`,
		id, userID, u.Title, u.Body, u.Pinned, u.Archived,
	).Scan(&n.ID, &n.UserID, &n.Title, &n.Body, &n.Pinned, &n.Archived, &n.CreatedAt, &n.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	return n, nil
}

func (r *PostgresNoteRepository) List(ctx context.Context, userID int64, p ListParams) ([]Note, bool, error) {
	const cols = `id, user_id, title, body, pinned, archived, created_at, updated_at`

	var rows pgx.Rows
	var err error
	if p.After == nil {
		rows, err = r.pool.Query(ctx, `
			SELECT `+cols+`
			FROM notes
			WHERE user_id = $1 AND archived = $2
			ORDER BY pinned DESC, updated_at DESC, id DESC
			LIMIT $3`,
			userID, p.Archived, p.Limit+1,
		)
	} else {
		rows, err = r.pool.Query(ctx, `
			SELECT `+cols+`
			FROM notes
			WHERE user_id = $1 AND archived = $2
			  AND (pinned, updated_at, id) < ($3, $4, $5)
			ORDER BY pinned DESC, updated_at DESC, id DESC
			LIMIT $6`,
			userID, p.Archived, p.After.Pinned, p.After.UpdatedAt, p.After.ID, p.Limit+1,
		)
	}
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	notes := make([]Note, 0, p.Limit+1)
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.ID, &n.UserID, &n.Title, &n.Body, &n.Pinned, &n.Archived, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, false, err
		}
		notes = append(notes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	hasMore := len(notes) > p.Limit
	if hasMore {
		notes = notes[:p.Limit]
	}
	return notes, hasMore, nil
}
