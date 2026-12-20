package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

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

func (r *TagSuggestionRepository) ListPending(_ context.Context, pid domain.PortfolioID) ([]domain.TagSuggestion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.TagSuggestion
	for _, s := range r.items {
		if s.PortfolioID == pid && s.Status == domain.SuggestionPending {
			if r.Photos != nil {
				if _, err := r.Photos.FindByID(context.Background(), pid, s.PhotoID); err != nil {
					continue // deleted photo: the database deletes in cascade
				}
			}
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.TagSuggestion) int {
		return cmp.Or(cmp.Compare(a.PhotoID, b.PhotoID), cmp.Compare(b.Confidence, a.Confidence), cmp.Compare(a.Label, b.Label))
	})
	return out, nil
}

func (r *TagSuggestionRepository) FindByID(_ context.Context, pid domain.PortfolioID, id domain.TagSuggestionID) (domain.TagSuggestion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.items {
		if s.PortfolioID == pid && s.ID == id {
			return s, nil
		}
	}
	return domain.TagSuggestion{}, app.ErrSuggestionNotFound
}

func (r *TagSuggestionRepository) Decide(_ context.Context, pid domain.PortfolioID, id domain.TagSuggestionID, status domain.SuggestionStatus, tag domain.TagID, at time.Time) error {
	if status != domain.SuggestionAccepted && status != domain.SuggestionRejected {
		return fmt.Errorf("status %q: %w", status, domain.ErrInvalidSuggestion)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, s := range r.items {
		if s.PortfolioID == pid && s.ID == id && s.Status == domain.SuggestionPending {
			r.items[i].Status, r.items[i].DecidedAt = status, &at
			if tag != "" {
				r.items[i].ExistingTagID = tag
			}
			return nil
		}
	}
	return app.ErrSuggestionNotFound
}

func (r *TagSuggestionRepository) RetargetTag(_ context.Context, pid domain.PortfolioID, from, into domain.TagID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, s := range r.items {
		if s.PortfolioID == pid && s.ExistingTagID == from {
			r.items[i].ExistingTagID = into
		}
	}
	return nil
}

func (r *TagSuggestionRepository) Stats(_ context.Context, pid domain.PortfolioID) ([]app.SuggestionStats, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []app.SuggestionStats
	for _, s := range r.items {
		if s.PortfolioID != pid {
			continue
		}
		i := slices.IndexFunc(out, func(o app.SuggestionStats) bool { return o.Provider == s.Provider && o.Model == s.Model })
		if i < 0 {
			out = append(out, app.SuggestionStats{Provider: s.Provider, Model: s.Model})
			i = len(out) - 1
		}
		switch s.Status {
		case domain.SuggestionPending:
			out[i].Pending++
		case domain.SuggestionAccepted:
			out[i].Accepted++
		case domain.SuggestionRejected:
			out[i].Rejected++
		}
	}
	slices.SortFunc(out, func(a, b app.SuggestionStats) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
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
