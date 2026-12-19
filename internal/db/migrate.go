package db

import (
	"context"
	"database/sql"
	"fmt"
)

// Migrate applies all DDL atomically in the connection's isolated search_path.
func Migrate(ctx context.Context, pool *sql.DB) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS notes (
   id BIGSERIAL PRIMARY KEY,
   title TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
   content TEXT NOT NULL,
   created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
   updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
  )`,
		`CREATE INDEX IF NOT EXISTS idx_notes_created_id ON notes(created_at DESC,id DESC)`,
		`CREATE OR REPLACE FUNCTION set_updated_at() RETURNS TRIGGER AS $$
   BEGIN NEW.updated_at = clock_timestamp(); RETURN NEW; END;
   $$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_notes_updated ON notes`,
		`CREATE TRIGGER trg_notes_updated BEFORE UPDATE ON notes FOR EACH ROW EXECUTE FUNCTION set_updated_at()`,
	}
	for i, statement := range statements {
		if _, err = tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migration step %d: %w", i+1, err)
		}
	}
	return tx.Commit()
}
