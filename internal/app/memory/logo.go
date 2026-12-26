package memory

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// LogoRepository implements app.LogoRepository in memory.
type LogoRepository struct {
	Portfolios *PortfolioRepository

	mu    sync.Mutex
	items map[domain.PortfolioID][]app.LogoFile
}

var _ app.LogoRepository = (*LogoRepository)(nil)

func (r *LogoRepository) Save(ctx context.Context, pid domain.PortfolioID, f app.LogoFile) error {
	if _, err := r.Portfolios.FindByID(ctx, pid); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = map[domain.PortfolioID][]app.LogoFile{}
	}
	f.PNG = slices.Clone(f.PNG)
	r.items[pid] = append(r.items[pid], f)
	return nil
}

func (r *LogoRepository) Find(_ context.Context, pid domain.PortfolioID, id domain.LogoID) (app.LogoFile, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, f := range r.items[pid] {
		if f.Logo.ID == id {
			return f, nil
		}
	}
	return app.LogoFile{}, app.ErrLogoNotFound
}

func (r *LogoRepository) DeleteUnused(_ context.Context, pid domain.PortfolioID, keep []domain.LogoID, before time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items[pid] = slices.DeleteFunc(r.items[pid], func(f app.LogoFile) bool {
		return f.CreatedAt.Before(before) && !slices.Contains(keep, f.Logo.ID)
	})
	return nil
}
