//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/pz16-integration/internal/app"
	"example.com/pz16-integration/internal/core"
	dbx "example.com/pz16-integration/internal/db"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//go:embed testdata/notes.sql
var fixture string

type environment struct {
	pool   *sql.DB
	server *httptest.Server
}

func newEnvironment(t *testing.T, seed bool) *environment {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	require.NotEmpty(t, dsn, "set TEST_DB_DSN and start docker compose")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := dbx.Open(ctx, dsn, "public")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	var random [12]byte
	_, err = rand.Read(random[:])
	require.NoError(t, err)
	schema := "pz16_it_" + hex.EncodeToString(random[:])
	require.True(t, dbx.SchemaName.MatchString(schema))
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	env := &environment{}
	t.Cleanup(func() {
		if env.server != nil {
			env.server.Close()
		}
		if env.pool != nil {
			require.NoError(t, env.pool.Close())
		}
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_, e := admin.ExecContext(cleanup, "DROP SCHEMA "+quoted+" CASCADE")
		require.NoError(t, e)
		var exists bool
		require.NoError(t, admin.QueryRowContext(cleanup, "SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname=$1)", schema).Scan(&exists))
		assert.False(t, exists, "owned schema must be removed")
	})
	env.pool, err = dbx.Open(ctx, dsn, schema)
	require.NoError(t, err)
	require.NoError(t, dbx.Migrate(ctx, env.pool))
	// Reapplying the migration must preserve its usable state.
	require.NoError(t, dbx.Migrate(ctx, env.pool))
	if seed {
		_, err = env.pool.ExecContext(ctx, fixture)
		require.NoError(t, err)
	}
	env.server = httptest.NewServer(app.NewRouter(env.pool))
	env.server.Client().Timeout = 10 * time.Second
	return env
}

type reply struct {
	status int
	header http.Header
	body   []byte
}

func (e *environment) request(t *testing.T, method, path, body, contentType string) reply {
	t.Helper()
	req, err := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	response, err := e.server.Client().Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	require.NoError(t, err)
	t.Logf("%s %s -> %d", method, path, response.StatusCode)
	return reply{response.StatusCode, response.Header, data}
}
func decode[T any](t *testing.T, r reply, status int) T {
	t.Helper()
	require.Equal(t, status, r.status, string(r.body))
	require.Contains(t, r.header.Get("Content-Type"), "application/json")
	require.Equal(t, "no-store", r.header.Get("Cache-Control"))
	var value T
	decoder := json.NewDecoder(bytes.NewReader(r.body))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&value))
	var extra any
	require.ErrorIs(t, decoder.Decode(&extra), io.EOF)
	return value
}

const notes = "/api/v1/notes"

func TestCreateAndGetNote(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, false)
	r := e.request(t, "POST", notes, `{"title":" Hello ","content":"World"}`, "application/json")
	created := decode[core.Note](t, r, 201)
	require.Positive(t, created.ID)
	assert.Equal(t, "Hello", created.Title)
	assert.Equal(t, "World", created.Content)
	assert.False(t, created.CreatedAt.IsZero())
	require.NotNil(t, created.UpdatedAt)
	path := notes + "/" + strconv.FormatInt(created.ID, 10)
	assert.Equal(t, path, r.header.Get("Location"))
	fetched := decode[core.Note](t, e.request(t, "GET", path, "", ""), 200)
	assert.Equal(t, created, fetched)
	var title, content string
	var createdAt, updatedAt time.Time
	require.NoError(t, e.pool.QueryRow("SELECT title,content,created_at,updated_at FROM notes WHERE id=$1", created.ID).Scan(&title, &content, &createdAt, &updatedAt))
	assert.Equal(t, created.Title, title)
	assert.Equal(t, created.Content, content)
	assert.True(t, created.CreatedAt.Equal(createdAt))
	assert.True(t, created.UpdatedAt.Equal(updatedAt))
}
func TestUpdateNoteAndDatabaseTrigger(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, true)
	old := decode[core.Note](t, e.request(t, "GET", notes+"/1", "", ""), 200)
	changed := decode[core.Note](t, e.request(t, "PATCH", notes+"/1", `{"content":"changed"}`, "application/json"), 200)
	assert.Equal(t, old.ID, changed.ID)
	assert.Equal(t, old.Title, changed.Title)
	assert.True(t, old.CreatedAt.Equal(changed.CreatedAt))
	require.NotNil(t, changed.UpdatedAt)
	require.NotNil(t, old.UpdatedAt)
	assert.True(t, changed.UpdatedAt.After(*old.UpdatedAt))
	var content string
	var updated time.Time
	require.NoError(t, e.pool.QueryRow("SELECT content,updated_at FROM notes WHERE id=1").Scan(&content, &updated))
	assert.Equal(t, "changed", content)
	assert.True(t, changed.UpdatedAt.Equal(updated))
	// A direct SQL update independently proves that the DB trigger owns updated_at.
	var triggered time.Time
	require.NoError(t, e.pool.QueryRow("UPDATE notes SET content=$1 WHERE id=2 RETURNING updated_at", "direct SQL").Scan(&triggered))
	assert.True(t, triggered.After(time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)))
}
func TestDeleteNote(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, true)
	r := e.request(t, "DELETE", notes+"/1", "", "")
	require.Equal(t, 204, r.status)
	assert.Empty(t, r.body)
	var exists bool
	require.NoError(t, e.pool.QueryRow("SELECT EXISTS(SELECT 1 FROM notes WHERE id=1)").Scan(&exists))
	assert.False(t, exists)
	result := decode[map[string]string](t, e.request(t, "GET", notes+"/1", "", ""), 404)
	assert.Equal(t, "note_not_found", result["error"])
	assert.Equal(t, 404, e.request(t, "DELETE", notes+"/1", "", "").status)
}
func TestListPaginationAndFilter(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, true)
	all := decode[[]core.Note](t, e.request(t, "GET", notes, "", ""), 200)
	require.Len(t, all, 3)
	assert.Equal(t, []int64{1, 2, 3}, []int64{all[0].ID, all[1].ID, all[2].ID})
	page := decode[[]core.Note](t, e.request(t, "GET", notes+"?limit=1&offset=1&q=ALP", "", ""), 200)
	require.Len(t, page, 1)
	assert.Equal(t, "alphabet", page[0].Title)
	assert.Equal(t, int64(3), page[0].ID)
	empty := e.request(t, "GET", notes+"?offset=100", "", "")
	assert.Equal(t, "[]", strings.TrimSpace(string(empty.body)))
	assert.Empty(t, decode[[]core.Note](t, empty, 200))
}
func TestMissingNote(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, false)
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			r := e.request(t, method, notes+"/999999", `{"title":"missing"}`, "application/json")
			v := decode[map[string]string](t, r, 404)
			assert.Equal(t, "note_not_found", v["error"])
		})
	}
}
func TestInvalidRequestsLeaveDatabaseUnchanged(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, true)
	cases := []struct {
		name, method, path, body, contentType, code string
		status                                      int
	}{
		{"bad_id", "GET", notes + "/abc", "", "", "invalid_id", 400},
		{"zero_id", "GET", notes + "/0", "", "", "invalid_id", 400},
		{"bad_json", "POST", notes, `{`, "application/json", "invalid_json", 400},
		{"unknown_field", "POST", notes, `{"title":"ok","extra":1}`, "application/json", "invalid_json", 400},
		{"blank_title", "POST", notes, `{"title":"   "}`, "application/json", "title_required", 400},
		{"long_title", "POST", notes, `{"title":"` + strings.Repeat("я", 201) + `"}`, "application/json", "title_max_200_characters", 400},
		{"empty_patch", "PATCH", notes + "/1", `{}`, "application/json", "no_fields_to_update", 400},
		{"wrong_content_type", "POST", notes, `{"title":"ok"}`, "text/plain", "application_json_required", 415},
		{"zero_limit", "GET", notes + "?limit=0", "", "", "invalid_pagination", 400},
		{"negative_offset", "GET", notes + "?offset=-1", "", "", "invalid_pagination", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := decode[map[string]string](t, e.request(t, tc.method, tc.path, tc.body, tc.contentType), tc.status)
			assert.Equal(t, tc.code, v["error"])
		})
	}
	var count int
	var content string
	require.NoError(t, e.pool.QueryRow("SELECT count(*) FROM notes").Scan(&count))
	assert.Equal(t, 3, count)
	require.NoError(t, e.pool.QueryRow("SELECT content FROM notes WHERE id=1").Scan(&content))
	assert.Equal(t, "first", content)
	// CHECK constraint is enforced by PostgreSQL independently of HTTP validation.
	_, err := e.pool.Exec("INSERT INTO notes(title,content) VALUES($1,$2)", "", "")
	require.Error(t, err)
}
func TestDatabaseTransactionRollback(t *testing.T) {
	t.Parallel()
	e := newEnvironment(t, false)
	tx, err := e.pool.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var id int64
	require.NoError(t, tx.QueryRow("INSERT INTO notes(title,content) VALUES($1,$2) RETURNING id", "rollback", "").Scan(&id))
	require.NoError(t, tx.Rollback())
	var exists bool
	require.NoError(t, e.pool.QueryRow("SELECT EXISTS(SELECT 1 FROM notes WHERE id=$1)", id).Scan(&exists))
	assert.False(t, exists)
	assert.Equal(t, 404, e.request(t, "GET", notes+"/"+strconv.FormatInt(id, 10), "", "").status)
}
