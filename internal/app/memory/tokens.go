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

// APITokenRepository keeps API tokens in memory.
type APITokenRepository struct {
	mu     sync.Mutex
	tokens map[domain.APITokenID]domain.APIToken
}

var _ app.APITokenRepository = (*APITokenRepository)(nil)

func NewAPITokenRepository() *APITokenRepository {
	return &APITokenRepository{tokens: map[domain.APITokenID]domain.APIToken{}}
}

func (r *APITokenRepository) Create(_ context.Context, t domain.APIToken) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, other := range r.tokens {
		if other.ID == t.ID || other.Hash == t.Hash {
			return fmt.Errorf("token %s: already exists", t.ID)
		}
	}
	r.tokens[t.ID] = t
	return nil
}

func (r *APITokenRepository) FindByHash(_ context.Context, hash string) (domain.APIToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.tokens {
		if t.Hash == hash {
			return t, nil
		}
	}
	return domain.APIToken{}, app.ErrAPITokenNotFound
}

func (r *APITokenRepository) List(_ context.Context, pid domain.PortfolioID) ([]domain.APIToken, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []domain.APIToken{}
	for _, t := range r.tokens {
		if t.PortfolioID == pid {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b domain.APIToken) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (r *APITokenRepository) Revoke(_ context.Context, pid domain.PortfolioID, id domain.APITokenID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tokens[id]
	if !ok || t.PortfolioID != pid {
		return app.ErrAPITokenNotFound
	}
	if t.RevokedAt == nil {
		t.RevokedAt = &at
		r.tokens[id] = t
	}
	return nil
}

func (r *APITokenRepository) RevokeForUser(_ context.Context, user domain.UserID, pid domain.PortfolioID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, t := range r.tokens {
		if user != "" && t.UserID == user && (pid == "" || t.PortfolioID == pid) && t.RevokedAt == nil {
			t.RevokedAt = &at
			r.tokens[id] = t
		}
	}
	return nil
}

func (r *APITokenRepository) Touch(_ context.Context, id domain.APITokenID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tokens[id]; ok {
		t.LastUsedAt = &at
		r.tokens[id] = t
	}
	return nil
}
