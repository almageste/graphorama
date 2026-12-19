package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// TagSuggestionRepository keeps suggestions in memory. Like the database, it refuses an unknown
// photo when it knows the photos (Photos set).
type TagSuggestionRepository struct {
	Photos *PhotoRepository
	mu     sync.Mutex
	items  []domain.TagSuggestion
}

var _ app.TagSuggestionRepository = (*TagSuggestionRepository)(nil)

func (r *TagSuggestionRepository) Record(ctx context.Context, pid domain.PortfolioID, in []domain.TagSuggestion) ([]domain.TagSuggestion, error) {
	for _, s := range in {
		if s.PortfolioID != pid {
			return nil, fmt.Errorf("suggestion of another portfolio: %w", domain.ErrInvalidSuggestion)
		}
		if r.Photos != nil {
			if _, err := r.Photos.FindByID(ctx, pid, s.PhotoID); err != nil {
				return nil, err
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.TagSuggestion
	for _, s := range in {
		i := slices.IndexFunc(r.items, func(o domain.TagSuggestion) bool {
			return o.PortfolioID == pid && o.PhotoID == s.PhotoID && o.Label == s.Label
		})
		switch {
		case i < 0:
			r.items = append(r.items, s)
		case r.items[i].Status != domain.SuggestionPending:
			continue // already reviewed (F-37)
		default:
			s.ID, s.CreatedAt = r.items[i].ID, r.items[i].CreatedAt
			r.items[i] = s
		}
		out = append(out, s)
	}
	return out, nil
}

func (r *TagSuggestionRepository) ListByPhoto(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.TagSuggestion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.TagSuggestion
	for _, s := range r.items {
		if s.PortfolioID == pid && s.PhotoID == photo {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.TagSuggestion) int {
		return cmp.Or(cmp.Compare(b.Confidence, a.Confidence), cmp.Compare(a.Label, b.Label))
	})
	return out, nil
}

// TagSuggester is a dummy model: it returns Result, or Err, and remembers the last request. Delay
// simulates a slow provider.
type TagSuggester struct {
	Result app.Suggestions
	Err    error
	Delay  func(ctx context.Context) error
	mu     sync.Mutex
	Last   app.SuggestRequest
	Calls  int
}

var _ app.TagSuggester = (*TagSuggester)(nil)

func (f *TagSuggester) Suggest(ctx context.Context, req app.SuggestRequest) (app.Suggestions, error) {
	f.mu.Lock()
	f.Last, f.Calls = req, f.Calls+1
	f.mu.Unlock()
	if f.Delay != nil {
		if err := f.Delay(ctx); err != nil {
			return app.Suggestions{}, err
		}
	}
	if f.Err != nil {
		return app.Suggestions{}, f.Err
	}
	return f.Result, nil
}
