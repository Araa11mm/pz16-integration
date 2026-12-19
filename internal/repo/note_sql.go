package repo

import (
	"context"
	"database/sql"
	"errors"

	"example.com/pz16-integration/internal/core"
)

const columns = "id,title,content,created_at,updated_at"

type NoteRepoSQL struct{ DB *sql.DB }
type scanner interface{ Scan(...any) error }

func scan(row scanner) (core.Note, error) {
	var n core.Note
	var updated sql.NullTime
	err := row.Scan(&n.ID, &n.Title, &n.Content, &n.CreatedAt, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return n, core.ErrNoteNotFound
	}
	n.CreatedAt = n.CreatedAt.UTC()
	if updated.Valid {
		v := updated.Time.UTC()
		n.UpdatedAt = &v
	}
	return n, err
}
func (r *NoteRepoSQL) Create(ctx context.Context, n core.Note) (core.Note, error) {
	return scan(r.DB.QueryRowContext(ctx, "INSERT INTO notes(title,content,created_at) VALUES($1,$2,$3) RETURNING "+columns, n.Title, n.Content, n.CreatedAt))
}
func (r *NoteRepoSQL) ByID(ctx context.Context, id int64) (core.Note, error) {
	return scan(r.DB.QueryRowContext(ctx, "SELECT "+columns+" FROM notes WHERE id=$1", id))
}
func (r *NoteRepoSQL) List(ctx context.Context) ([]core.Note, error) {
	return r.ListPage(ctx, 50, 0, "")
}
func (r *NoteRepoSQL) ListPage(ctx context.Context, limit, offset int, q string) ([]core.Note, error) {
	rows, err := r.DB.QueryContext(ctx, "SELECT "+columns+" FROM notes WHERE strpos(lower(title),lower($1))>0 ORDER BY id LIMIT $2 OFFSET $3", q, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := make([]core.Note, 0)
	for rows.Next() {
		n, e := scan(rows)
		if e != nil {
			return nil, e
		}
		notes = append(notes, n)
	}
	return notes, rows.Err()
}
func (r *NoteRepoSQL) Update(ctx context.Context, id int64, p core.NotePatch) (core.Note, error) {
	// updated_at is maintained by the database trigger, not application code.
	return scan(r.DB.QueryRowContext(ctx, "UPDATE notes SET title=COALESCE($2,title),content=COALESCE($3,content) WHERE id=$1 RETURNING "+columns, id, p.Title, p.Content))
}
func (r *NoteRepoSQL) Delete(ctx context.Context, id int64) error {
	result, err := r.DB.ExecContext(ctx, "DELETE FROM notes WHERE id=$1", id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return core.ErrNoteNotFound
	}
	return err
}
