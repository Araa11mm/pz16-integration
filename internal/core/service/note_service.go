package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/pz16-integration/internal/core"
)

type NoteRepository interface {
	Create(ctx context.Context, note core.Note) (core.Note, error)
	ByID(ctx context.Context, id int64) (core.Note, error)
	List(ctx context.Context) ([]core.Note, error)
	ListPage(ctx context.Context, limit, offset int, query string) ([]core.Note, error)
	Update(
		ctx context.Context,
		id int64,
		patch core.NotePatch,
	) (core.Note, error)
	Delete(ctx context.Context, id int64) error
}

type NoteService struct {
	repo NoteRepository
}

func NewNoteService(repository NoteRepository) *NoteService {
	return &NoteService{repo: repository}
}

func (s *NoteService) Create(
	ctx context.Context,
	title string,
	content string,
) (core.Note, error) {
	title, err := validateTitle(title)
	if err != nil {
		return core.Note{}, err
	}

	note := core.Note{
		Title:     title,
		Content:   content,
		CreatedAt: time.Now().UTC(),
	}

	return s.repo.Create(ctx, note)
}

func (s *NoteService) ByID(
	ctx context.Context,
	id int64,
) (core.Note, error) {
	return s.repo.ByID(ctx, id)
}

func (s *NoteService) List(ctx context.Context) ([]core.Note, error) {
	return s.repo.List(ctx)
}

func (s *NoteService) ListPage(ctx context.Context, limit, offset int, query string) ([]core.Note, error) {
	return s.repo.ListPage(ctx, limit, offset, query)
}

func (s *NoteService) Update(
	ctx context.Context,
	id int64,
	patch core.NotePatch,
) (core.Note, error) {
	if patch.Title == nil && patch.Content == nil {
		return core.Note{}, core.ErrNoFieldsToUpdate
	}

	if patch.Title != nil {
		title, err := validateTitle(*patch.Title)
		if err != nil {
			return core.Note{}, err
		}

		patch.Title = &title
	}

	return s.repo.Update(ctx, id, patch)
}

func (s *NoteService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func validateTitle(title string) (string, error) {
	title = strings.TrimSpace(title)

	if title == "" {
		return "", core.ErrTitleRequired
	}

	if utf8.RuneCountInString(title) > 200 {
		return "", core.ErrTitleTooLong
	}

	return title, nil
}
