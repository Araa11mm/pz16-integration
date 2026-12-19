package repo

import (
	"context"
	"example.com/pz16-integration/internal/core"
	"strings"
)

func (r *NoteRepoMem) ListPage(ctx context.Context, limit, offset int, q string) ([]core.Note, error) {
	notes, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	matches := make([]core.Note, 0)
	for _, n := range notes {
		if strings.Contains(strings.ToLower(n.Title), strings.ToLower(q)) {
			matches = append(matches, n)
		}
	}
	if offset >= len(matches) {
		return []core.Note{}, nil
	}
	matches = matches[offset:]
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}
