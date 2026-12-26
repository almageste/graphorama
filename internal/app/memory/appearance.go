package memory

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// AppearanceRepository implements app.AppearanceRepository in memory.
type AppearanceRepository struct {
	Portfolios *PortfolioRepository

	mu    sync.Mutex
	items map[domain.PortfolioID]domain.AppearanceVersions
}

var _ app.AppearanceRepository = (*AppearanceRepository)(nil)

// copyAppearance goes through JSON, like the database.
func copyAppearance(a *domain.Appearance) *domain.Appearance {
	if a == nil {
		return nil
	}
	data, _ := json.Marshal(a)
	out := &domain.Appearance{}
	_ = json.Unmarshal(data, out)
	return out
}

func (r *AppearanceRepository) Versions(_ context.Context, pid domain.PortfolioID) (domain.AppearanceVersions, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.items[pid]
	return domain.AppearanceVersions{Draft: copyAppearance(v.Draft), Previous: copyAppearance(v.Previous)}, nil
}

func (r *AppearanceRepository) save(pid domain.PortfolioID, change func(*domain.AppearanceVersions)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = map[domain.PortfolioID]domain.AppearanceVersions{}
	}
	v := r.items[pid]
	change(&v)
	r.items[pid] = v
}

func (r *AppearanceRepository) SaveDraft(ctx context.Context, pid domain.PortfolioID, draft *domain.Appearance) error {
	if _, err := r.Portfolios.FindByID(ctx, pid); err != nil {
		return err
	}
	r.save(pid, func(v *domain.AppearanceVersions) { v.Draft = copyAppearance(draft) })
	return nil
}

func (r *AppearanceRepository) Publish(ctx context.Context, p domain.Portfolio, previous domain.Appearance, draft *domain.Appearance) error {
	if err := r.Portfolios.SaveSettings(ctx, p.ID, p.Settings); err != nil {
		return err
	}
	if err := r.Portfolios.saveName(p.ID, p.Name); err != nil {
		return err
	}
	r.save(p.ID, func(v *domain.AppearanceVersions) {
		v.Draft, v.Previous = copyAppearance(draft), copyAppearance(&previous)
	})
	return nil
}
