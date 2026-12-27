package memory

import (
	"context"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PaymentAccountRepository keeps the payment accounts in memory.
type PaymentAccountRepository struct {
	Portfolios app.PortfolioRepository
	mu         sync.Mutex
	items      []app.PaymentAccount
}

var _ app.PaymentAccountRepository = (*PaymentAccountRepository)(nil)

func (r *PaymentAccountRepository) Activate(ctx context.Context, a app.PaymentAccount) error {
	if _, err := r.Portfolios.FindByID(ctx, a.PortfolioID); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.retire(a.PortfolioID, a.CreatedAt)
	r.items = append(r.items, a)
	return nil
}

func (r *PaymentAccountRepository) retire(pid domain.PortfolioID, at time.Time) bool {
	for i, a := range r.items {
		if a.PortfolioID == pid && a.RetiredAt == nil {
			r.items[i].RetiredAt, r.items[i].SecretKey = &at, ""
			return true
		}
	}
	return false
}

func (r *PaymentAccountRepository) find(match func(app.PaymentAccount) bool) (app.PaymentAccount, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.items {
		if match(a) {
			return a, nil
		}
	}
	return app.PaymentAccount{}, app.ErrNoPaymentAccount
}

func (r *PaymentAccountRepository) Active(_ context.Context, pid domain.PortfolioID) (app.PaymentAccount, error) {
	return r.find(func(a app.PaymentAccount) bool { return a.PortfolioID == pid && a.RetiredAt == nil })
}

func (r *PaymentAccountRepository) Find(_ context.Context, pid domain.PortfolioID, id domain.PaymentAccountID) (app.PaymentAccount, error) {
	return r.find(func(a app.PaymentAccount) bool { return a.PortfolioID == pid && a.ID == id })
}

func (r *PaymentAccountRepository) ReplaceKey(_ context.Context, pid domain.PortfolioID, id domain.PaymentAccountID, secretKey, hint string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, a := range r.items {
		if a.PortfolioID == pid && a.ID == id && a.RetiredAt == nil {
			r.items[i].SecretKey, r.items[i].KeyHint = secretKey, hint
			return nil
		}
	}
	return app.ErrNoPaymentAccount
}

func (r *PaymentAccountRepository) Retire(_ context.Context, pid domain.PortfolioID, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.retire(pid, at) {
		return app.ErrNoPaymentAccount
	}
	return nil
}

// Payments gives the same provider to every portfolio, for the tests that need a single account.
type Payments struct{ Provider app.PaymentProvider }

var _ app.Payments = Payments{}

func (p Payments) Available(context.Context, domain.PortfolioID) (bool, error) { return true, nil }

func (p Payments) For(context.Context, domain.PortfolioID) (app.PaymentProvider, error) {
	return p.Provider, nil
}

func (p Payments) ForEndpoint(context.Context, app.PaymentEndpoint) (app.PaymentProvider, error) {
	return p.Provider, nil
}
