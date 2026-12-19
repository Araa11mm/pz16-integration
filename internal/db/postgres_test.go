package db

import (
	"context"
	"testing"
)

func TestOpenRejectsNonTestDatabaseAndUnsafeSchema(t *testing.T) {
	for _, tc := range []struct{ name, dsn, schema string }{
		{"wrong_database", "postgres://test:test@127.0.0.1:54321/production?sslmode=disable", "public"},
		{"invalid_schema", "postgres://test:test@127.0.0.1:54321/notes_test?sslmode=disable", "public;DROP SCHEMA public"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, err := Open(context.Background(), tc.dsn, tc.schema)
			if err == nil || pool != nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
}
