package repo

import (
	"context"
	"sort"
	"sync"
	"time"

	"example.com/pz16-integration/internal/core"
)

type NoteRepoMem struct {
	mu    sync.RWMutex
	notes map[int64]core.Note
	next  int64
}

func NewNoteRepoMem() *NoteRepoMem {
	return &NoteRepoMem{
		notes: make(map[int64]core.Note),
	}
}

func (r *NoteRepoMem) Create(
	ctx context.Context,
	note core.Note,
) (core.Note, error) {
	if err := ctx.Err(); err != nil {
		return core.Note{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.next++
	note.ID = r.next

	stored := cloneNote(note)
	r.notes[note.ID] = stored

	return cloneNote(stored), nil
}

func (r *NoteRepoMem) ByID(
	ctx context.Context,
	id int64,
) (core.Note, error) {
	if err := ctx.Err(); err != nil {
		return core.Note{}, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	note, found := r.notes[id]
	if !found {
		return core.Note{}, core.ErrNoteNotFound
	}

	return cloneNote(note), nil
}

func (r *NoteRepoMem) List(ctx context.Context) ([]core.Note, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()

	items := make([]core.Note, 0, len(r.notes))
	for _, note := range r.notes {
		items = append(items, cloneNote(note))
	}

	r.mu.RUnlock()

	sort.Slice(items, func(i, j int) bool {
		return items[i].ID < items[j].ID
	})

	return items, nil
}

func (r *NoteRepoMem) Update(
	ctx context.Context,
	id int64,
	patch core.NotePatch,
) (core.Note, error) {
	if err := ctx.Err(); err != nil {
		return core.Note{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	note, found := r.notes[id]
	if !found {
		return core.Note{}, core.ErrNoteNotFound
	}

	if patch.Title != nil {
		note.Title = *patch.Title
	}
	if patch.Content != nil {
		note.Content = *patch.Content
	}

	now := time.Now().UTC()
	note.UpdatedAt = &now

	r.notes[id] = cloneNote(note)

	return cloneNote(note), nil
}

func (r *NoteRepoMem) Delete(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, found := r.notes[id]; !found {
		return core.ErrNoteNotFound
	}

	delete(r.notes, id)
	return nil
}

func cloneNote(note core.Note) core.Note {
	if note.UpdatedAt != nil {
		updatedAt := *note.UpdatedAt
		note.UpdatedAt = &updatedAt
	}

	return note
}
