package db

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

var SchemaName = regexp.MustCompile(`^pz16_it_[a-f0-9]{24}$`)

// Open is restricted to the educational notes_test database.
// Connection configuration is never included in returned error messages.
func Open(ctx context.Context, dsn, schema string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || cfg.Database != "notes_test" {
		return nil, errors.New("a valid DSN for notes_test is required")
	}
	if schema != "public" && !SchemaName.MatchString(schema) {
		return nil, errors.New("invalid test schema")
	}
	cfg.RuntimeParams["search_path"] = pgx.Identifier{schema}.Sanitize()
	pool := stdlib.OpenDB(*cfg)
	pool.SetMaxOpenConns(4)
	pool.SetMaxIdleConns(4)
	pool.SetConnMaxLifetime(30 * time.Minute)
	pool.SetConnMaxIdleTime(5 * time.Minute)
	if err = pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, errors.New("cannot connect to test PostgreSQL")
	}
	var name string
	if err = pool.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "notes_test" {
		pool.Close()
		return nil, errors.New("expected database notes_test")
	}
	return pool, nil
}
