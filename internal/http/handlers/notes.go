package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"example.com/pz16-integration/internal/core"
	"example.com/pz16-integration/internal/core/service"
)

type Handler struct {
	service *service.NoteService
}

func NewHandler(noteService *service.NoteService) *Handler {
	return &Handler{service: noteService}
}

func (h *Handler) CreateNote(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}

	if !readJSON(w, r, &input) {
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	note, err := h.service.Create(ctx, input.Title, input.Content)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set(
		"Location",
		"/api/v1/notes/"+strconv.FormatInt(note.ID, 10),
	)
	writeJSON(w, http.StatusCreated, note)
}

func (h *Handler) ListNotes(w http.ResponseWriter, r *http.Request) {
	limit, offset := 50, 0
	for _, p := range []struct {
		name     string
		value    *int
		min, max int
	}{{"limit", &limit, 1, 200}, {"offset", &offset, 0, 1000000}} {
		if value := r.URL.Query().Get(p.name); value != "" {
			n, e := strconv.Atoi(value)
			if e != nil || n < p.min || n > p.max {
				writeError(w, 400, "invalid_pagination")
				return
			}
			*p.value = n
		}
	}
	ctx, cancel := requestContext(r)
	defer cancel()

	notes, err := h.service.ListPage(ctx, limit, offset, r.URL.Query().Get("q"))
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, notes)
}

func (h *Handler) GetNote(w http.ResponseWriter, r *http.Request) {
	id, ok := noteID(w, r)
	if !ok {
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	note, err := h.service.ByID(ctx, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, note)
}

func (h *Handler) UpdateNote(w http.ResponseWriter, r *http.Request) {
	id, ok := noteID(w, r)
	if !ok {
		return
	}

	var input core.NotePatch
	if !readJSON(w, r, &input) {
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	note, err := h.service.Update(ctx, id, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, note)
}

func (h *Handler) DeleteNote(w http.ResponseWriter, r *http.Request) {
	id, ok := noteID(w, r)
	if !ok {
		return
	}

	ctx, cancel := requestContext(r)
	defer cancel()

	if err := h.service.Delete(ctx, id); err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func requestContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 5*time.Second)
}

func noteID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_id")
		return 0, false
	}

	return id, true
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "application_json_required")
		return false
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return false
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_json")
		return false
	}

	return true
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrNoteNotFound):
		writeError(w, http.StatusNotFound, "note_not_found")
	case errors.Is(err, core.ErrTitleRequired):
		writeError(w, http.StatusBadRequest, "title_required")
	case errors.Is(err, core.ErrTitleTooLong):
		writeError(w, http.StatusBadRequest, "title_max_200_characters")
	case errors.Is(err, core.ErrNoFieldsToUpdate):
		writeError(w, http.StatusBadRequest, "no_fields_to_update")
	default:
		log.Printf("notes operation failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error")
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
	})
}
