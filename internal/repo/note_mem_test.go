package repo_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"example.com/pz16-integration/internal/core"
	"example.com/pz16-integration/internal/repo"
)

func TestConcurrentCreatesAndPartialUpdates(t *testing.T) {
	const count = 64
	r := repo.NewNoteRepoMem()
	ctx := context.Background()
	start := make(chan struct{})
	errors := make(chan error, count*3)
	var creators sync.WaitGroup
	for i := 0; i < count; i++ {
		creators.Add(1)
		go func() {
			defer creators.Done()
			<-start
			if _, err := r.Create(ctx, core.Note{Title: "Original", Content: "Original"}); err != nil {
				errors <- err
			}
		}()
	}
	close(start)
	creators.Wait()
	items, err := r.List(ctx)
	if err != nil || len(items) != count {
		t.Fatalf("concurrent creation: count=%d, error=%v", len(items), err)
	}
	var updates sync.WaitGroup
	updateStart := make(chan struct{})
	for i, item := range items {
		if item.ID != int64(i+1) {
			t.Fatalf("IDs are not unique and ordered: index=%d, id=%d", i, item.ID)
		}
		for _, field := range []string{"title", "content"} {
			updates.Add(1)
			go func(id int64, field string) {
				defer updates.Done()
				<-updateStart
				value := fmt.Sprintf("%s-%d", field, id)
				patch := core.NotePatch{}
				if field == "title" {
					patch.Title = &value
				} else {
					patch.Content = &value
				}
				if _, err := r.Update(ctx, id, patch); err != nil {
					errors <- err
				}
			}(item.ID, field)
		}
	}
	close(updateStart)
	updates.Wait()
	close(errors)
	for err := range errors {
		t.Errorf("concurrent operation failed: %v", err)
	}
	items, err = r.List(ctx)
	if err != nil || len(items) != count {
		t.Fatalf("list after updates: count=%d, error=%v", len(items), err)
	}
	for _, item := range items {
		if item.Title != fmt.Sprintf("title-%d", item.ID) ||
			item.Content != fmt.Sprintf("content-%d", item.ID) || item.UpdatedAt == nil {
			t.Errorf("concurrent partial update lost a field: %+v", item)
		}
	}
}

func TestReturnedNotesDoNotAliasStorage(t *testing.T) {
	r := repo.NewNoteRepoMem()
	ctx := context.Background()
	original := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	inputTime := original
	created, err := r.Create(ctx, core.Note{Title: "Original", UpdatedAt: &inputTime})
	if err != nil {
		t.Fatal(err)
	}
	inputTime = inputTime.Add(time.Hour)
	*created.UpdatedAt = created.UpdatedAt.Add(2 * time.Hour)
	found, err := r.ByID(ctx, created.ID)
	if err != nil || found.UpdatedAt == nil || !found.UpdatedAt.Equal(original) {
		t.Fatalf("Create aliases its input or output: note=%+v, error=%v", found, err)
	}
	*found.UpdatedAt = found.UpdatedAt.Add(3 * time.Hour)
	items, err := r.List(ctx)
	if err != nil || len(items) != 1 || items[0].UpdatedAt == nil || !items[0].UpdatedAt.Equal(original) {
		t.Fatalf("ByID output aliases storage: items=%+v, error=%v", items, err)
	}
	*items[0].UpdatedAt = items[0].UpdatedAt.Add(4 * time.Hour)
	again, err := r.ByID(ctx, created.ID)
	if err != nil || again.UpdatedAt == nil || !again.UpdatedAt.Equal(original) {
		t.Fatalf("List output aliases storage: note=%+v, error=%v", again, err)
	}
	content := "Changed"
	updated, err := r.Update(ctx, created.ID, core.NotePatch{Content: &content})
	if err != nil || updated.UpdatedAt == nil {
		t.Fatalf("update: note=%+v, error=%v", updated, err)
	}
	want := *updated.UpdatedAt
	*updated.UpdatedAt = updated.UpdatedAt.Add(time.Hour)
	again, err = r.ByID(ctx, created.ID)
	if err != nil || again.UpdatedAt == nil || !again.UpdatedAt.Equal(want) {
		t.Fatalf("Update output aliases storage: note=%+v, error=%v", again, err)
	}
}
