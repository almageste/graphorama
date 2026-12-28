package memory

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PrintAccountRepository keeps the print accounts in memory. Portfolios tells which exist.
type PrintAccountRepository struct {
	Portfolios app.PortfolioRepository
	mu         sync.Mutex
	items      map[string]app.PrintAccount
}

var _ app.PrintAccountRepository = (*PrintAccountRepository)(nil)

func (r *PrintAccountRepository) Save(ctx context.Context, a app.PrintAccount) error {
	if _, err := r.Portfolios.FindByID(ctx, a.PortfolioID); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = map[string]app.PrintAccount{}
	}
	r.items[string(a.PortfolioID)+"/"+a.Provider] = a
	return nil
}

func (r *PrintAccountRepository) Find(_ context.Context, pid domain.PortfolioID, provider string) (app.PrintAccount, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[string(pid)+"/"+provider]
	if !ok {
		return a, app.ErrNoPrintAccount
	}
	return a, nil
}

func (r *PrintAccountRepository) Delete(_ context.Context, pid domain.PortfolioID, provider string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, string(pid)+"/"+provider)
	return nil
}

// PrintRecordRepository keeps the print records in memory.
type PrintRecordRepository struct {
	Orders app.OrderRepository
	mu     sync.Mutex
	items  []app.PrintRecord
}

var _ app.PrintRecordRepository = (*PrintRecordRepository)(nil)

func (r *PrintRecordRepository) index(pid domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string) int {
	return slices.IndexFunc(r.items, func(x app.PrintRecord) bool {
		return x.PortfolioID == pid && x.OrderID == order && x.ArtistID == artist && x.Provider == provider
	})
}

func (r *PrintRecordRepository) Claim(ctx context.Context, pid domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string, at, staleBefore time.Time) (app.PrintRecord, bool, error) {
	if _, err := r.Orders.FindByID(ctx, pid, order); err != nil {
		return app.PrintRecord{}, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	at = at.UTC()
	i := r.index(pid, order, artist, provider)
	if i < 0 {
		r.items = append(r.items, app.PrintRecord{PortfolioID: pid, OrderID: order, ArtistID: artist, Provider: provider, State: domain.PrintPending, Attempts: 1, ClaimedAt: &at, UpdatedAt: at})
		return r.items[len(r.items)-1], true, nil
	}
	x := &r.items[i]
	if x.Ref != "" || x.State == domain.PrintCancelled || (x.ClaimedAt != nil && !x.ClaimedAt.Before(staleBefore)) {
		return app.PrintRecord{}, false, nil
	}
	x.ClaimedAt = &at
	x.Attempts++
	return *x, true, nil
}

func (r *PrintRecordRepository) Sending(_ context.Context, x app.PrintRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(x.PortfolioID, x.OrderID, x.ArtistID, x.Provider)
	if i < 0 || x.ClaimedAt == nil || r.items[i].ClaimedAt == nil || !r.items[i].ClaimedAt.Equal(*x.ClaimedAt) {
		return app.ErrOrderChanged
	}
	r.items[i].KeyHint, r.items[i].Problem, r.items[i].Country = x.KeyHint, "", x.Country
	return nil
}

func (r *PrintRecordRepository) Save(_ context.Context, x app.PrintRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(x.PortfolioID, x.OrderID, x.ArtistID, x.Provider)
	if i < 0 {
		return app.ErrNoPrintRecord
	}
	x.ClaimedAt, x.Shipments = nil, slices.Clone(x.Shipments)
	r.items[i] = x
	return nil
}

func (r *PrintRecordRepository) Follow(_ context.Context, x, seen app.PrintRecord) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(x.PortfolioID, x.OrderID, x.ArtistID, x.Provider)
	if i < 0 {
		return false, nil
	}
	now := &r.items[i]
	if now.Ref != seen.Ref || now.State != seen.State || now.ProviderState != seen.ProviderState || !slices.Equal(now.Shipments, seen.Shipments) {
		return false, nil
	}
	now.Ref, now.State, now.ProviderState, now.Problem, now.UpdatedAt = x.Ref, x.State, x.ProviderState, x.Problem, x.UpdatedAt
	now.Shipments = slices.Clone(x.Shipments)
	return true, nil
}

func (r *PrintRecordRepository) Find(_ context.Context, pid domain.PortfolioID, order domain.OrderID, artist domain.ArtistID, provider string) (app.PrintRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.index(pid, order, artist, provider)
	if i < 0 {
		return app.PrintRecord{}, app.ErrNoPrintRecord
	}
	return r.items[i], nil
}

func (r *PrintRecordRepository) List(_ context.Context, pid domain.PortfolioID, order domain.OrderID, provider string) ([]app.PrintRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []app.PrintRecord
	for _, x := range r.items {
		if x.PortfolioID == pid && x.OrderID == order && x.Provider == provider {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b app.PrintRecord) int { return cmp.Compare(a.ArtistID, b.ArtistID) })
	return out, nil
}
