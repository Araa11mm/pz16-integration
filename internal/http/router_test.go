package httpx_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/pz16-integration/internal/core"
	"example.com/pz16-integration/internal/core/service"
	httpx "example.com/pz16-integration/internal/http"
	"example.com/pz16-integration/internal/http/handlers"
	"example.com/pz16-integration/internal/repo"
)

func newAPI() http.Handler {
	r := repo.NewNoteRepoMem()
	s := service.NewNoteService(r)
	return httpx.NewRouter(handlers.NewHandler(s))
}

func request(t *testing.T, api http.Handler, method, path, body, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	return w
}

func requireStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, want, w.Body.String())
	}
}

func decodeNote(t *testing.T, w *httptest.ResponseRecorder) core.Note {
	t.Helper()
	var note core.Note
	if err := json.Unmarshal(w.Body.Bytes(), &note); err != nil {
		t.Fatal(err)
	}
	return note
}

func TestNotesCRUD(t *testing.T) {
	api := newAPI()
	w := request(t, api, "GET", "/api/v1/notes", "", "")
	requireStatus(t, w, http.StatusOK)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("initial list = %s, want []", w.Body.String())
	}

	w = request(t, api, "POST", "/api/v1/notes",
		`{"title":"  First note  ","content":"Original"}`, "application/json; charset=utf-8")
	requireStatus(t, w, http.StatusCreated)
	created := decodeNote(t, w)
	if created.ID != 1 || created.Title != "First note" || created.Content != "Original" ||
		created.CreatedAt.IsZero() || created.UpdatedAt != nil {
		t.Fatalf("unexpected created note: %+v", created)
	}
	if w.Header().Get("Location") != "/api/v1/notes/1" {
		t.Fatalf("Location = %q", w.Header().Get("Location"))
	}
	if w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("unexpected response headers: %v", w.Header())
	}

	w = request(t, api, "GET", "/api/v1/notes/1", "", "")
	requireStatus(t, w, http.StatusOK)
	found := decodeNote(t, w)
	if found.ID != created.ID || found.Title != created.Title || found.Content != created.Content ||
		!found.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("GET changed the note: %+v", found)
	}

	w = request(t, api, "PATCH", "/api/v1/notes/1", `{"content":"Updated"}`, "application/json")
	requireStatus(t, w, http.StatusOK)
	updated := decodeNote(t, w)
	if updated.ID != created.ID || updated.Title != created.Title ||
		!updated.CreatedAt.Equal(created.CreatedAt) || updated.Content != "Updated" || updated.UpdatedAt == nil {
		t.Fatalf("partial update lost data: %+v", updated)
	}

	w = request(t, api, "PATCH", "/api/v1/notes/1", `{"title":null,"content":""}`, "application/json")
	requireStatus(t, w, http.StatusOK)
	cleared := decodeNote(t, w)
	if cleared.Title != created.Title || cleared.Content != "" {
		t.Fatalf("null title / empty content handled incorrectly: %+v", cleared)
	}

	w = request(t, api, "GET", "/api/v1/notes", "", "")
	requireStatus(t, w, http.StatusOK)
	var items []core.Note
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != created.ID || items[0].Content != "" {
		t.Fatalf("unexpected list: %+v", items)
	}

	w = request(t, api, "DELETE", "/api/v1/notes/1", "", "")
	requireStatus(t, w, http.StatusNoContent)
	if w.Body.Len() != 0 {
		t.Fatalf("204 response has a body: %s", w.Body.String())
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		w = request(t, api, method, "/api/v1/notes/1", `{"content":"missing"}`, "application/json")
		requireStatus(t, w, http.StatusNotFound)
	}
	w = request(t, api, "GET", "/api/v1/notes", "", "")
	requireStatus(t, w, http.StatusOK)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("list after deletion = %s, want []", w.Body.String())
	}
}

func TestNotesRejectInvalidRequests(t *testing.T) {
	longTitle, err := json.Marshal(map[string]string{"title": strings.Repeat("я", 201)})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, method, path, body, contentType string
		status                                int
		code                                  string
	}{
		{"invalid_id", "GET", "/api/v1/notes/abc", "", "", 400, "invalid_id"},
		{"non_positive_id", "DELETE", "/api/v1/notes/0", "", "", 400, "invalid_id"},
		{"empty_title", "POST", "/api/v1/notes", `{"title":"   "}`, "application/json", 400, "title_required"},
		{"unicode_title_too_long", "POST", "/api/v1/notes", string(longTitle), "application/json", 400, "title_max_200_characters"},
		{"empty_patch", "PATCH", "/api/v1/notes/1", `{}`, "application/json", 400, "no_fields_to_update"},
		{"null_patch", "PATCH", "/api/v1/notes/1", `{"title":null,"content":null}`, "application/json", 400, "no_fields_to_update"},
		{"unknown_field", "POST", "/api/v1/notes", `{"title":"OK","id":9}`, "application/json", 400, "invalid_json"},
		{"trailing_json", "POST", "/api/v1/notes", `{"title":"OK"} {}`, "application/json", 400, "invalid_json"},
		{"broken_json", "POST", "/api/v1/notes", `{`, "application/json", 400, "invalid_json"},
		{"missing_media_type", "POST", "/api/v1/notes", `{"title":"OK"}`, "", 415, "application_json_required"},
		{"wrong_method", "PUT", "/api/v1/notes/1", `{}`, "application/json", 405, "method_not_allowed"},
		{"wrong_route", "GET", "/missing", "", "", 404, "route_not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := request(t, newAPI(), tc.method, tc.path, tc.body, tc.contentType)
			requireStatus(t, w, tc.status)
			var reply struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if reply.Error != tc.code {
				t.Fatalf("error = %q, want %q", reply.Error, tc.code)
			}
		})
	}
}

func TestUnicodeTitleBoundary(t *testing.T) {
	title := strings.Repeat("я", 200)
	body, err := json.Marshal(map[string]string{"title": "  " + title + "  "})
	if err != nil {
		t.Fatal(err)
	}
	w := request(t, newAPI(), "POST", "/api/v1/notes", string(body), "application/json")
	requireStatus(t, w, http.StatusCreated)
	if note := decodeNote(t, w); note.Title != title {
		t.Fatalf("Unicode title changed: %q", note.Title)
	}
}
