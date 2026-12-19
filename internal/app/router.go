package app

import (
	"database/sql"
	"net/http"

	"example.com/pz16-integration/internal/core/service"
	httpx "example.com/pz16-integration/internal/http"
	"example.com/pz16-integration/internal/http/handlers"
	"example.com/pz16-integration/internal/repo"
)

// NewRouter wires the same real layers for the API binary and integration tests.
func NewRouter(pool *sql.DB) http.Handler {
	repository := &repo.NoteRepoSQL{DB: pool}
	return httpx.NewRouter(handlers.NewHandler(service.NewNoteService(repository)))
}
