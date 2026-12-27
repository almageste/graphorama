package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// ---- One payment account per portfolio (F-47) ----
//
// Each portfolio is paid on its own account. The account set in the environment of the server only
// serves the first portfolio of the instance: the sales of another one never reach it.

// PaymentAccount is the account of a portfolio at a payment provider. A replaced or withdrawn account
// is retired, not deleted: a payment opened just before still produces its order.
type PaymentAccount struct {
	ID          domain.PaymentAccountID
	PortfolioID domain.PortfolioID
	// Provider is the name of the provider (“stripe”).
	Provider string
	// SecretKey and WebhookSecret are sealed by a SecretBox. SecretKey is empty once the account is
	// retired: it can no longer open a payment.
	SecretKey, WebhookSecret string
	// EndpointRef identifies, at the provider, the webhook that notifies the portfolio.
	EndpointRef string
	// KeyHint is the end of the key, to recognize it in the admin.
	KeyHint   string
	TestMode  bool
	CreatedAt time.Time
	RetiredAt *time.Time
}

// PaymentAccountRepository stores the payment accounts of the portfolios.
type PaymentAccountRepository interface {
	// Activate saves the account and retires the previous one of the portfolio, in one step.
	// ErrPortfolioNotFound for an unknown portfolio.
	Activate(ctx context.Context, a PaymentAccount) error
	// Active returns the account in use, or ErrNoPaymentAccount.
	Active(ctx context.Context, portfolio domain.PortfolioID) (PaymentAccount, error)
	// Find returns an account of the portfolio, retired or not, or ErrNoPaymentAccount.
	Find(ctx context.Context, portfolio domain.PortfolioID, id domain.PaymentAccountID) (PaymentAccount, error)
	// ReplaceKey changes the key of the account in use, the rest stays; ErrNoPaymentAccount if this
	// account is no longer in use.
	ReplaceKey(ctx context.Context, portfolio domain.PortfolioID, id domain.PaymentAccountID, secretKey, hint string) error
	// Retire withdraws the account in use and erases its key; ErrNoPaymentAccount if there is none.
	Retire(ctx context.Context, portfolio domain.PortfolioID, at time.Time) error
}

// ErrNoPaymentAccount: the portfolio has no such payment account.
var ErrNoPaymentAccount = errors.New("no payment account")

// RetiredAccountGrace: how long the notifications of a retired account are still accepted. A payment
// page lives half an hour, and the provider retries a notification for three days.
const RetiredAccountGrace = 7 * 24 * time.Hour

// PaymentKeyContext and PaymentWebhookContext name the place of each sealed secret (SecretBox).
func PaymentKeyContext(a PaymentAccount) string {
	return "payment-key:" + string(a.PortfolioID) + ":" + string(a.ID)
}

func PaymentWebhookContext(a PaymentAccount) string {
	return "payment-webhook:" + string(a.PortfolioID) + ":" + string(a.ID)
}

// PaymentEndpoint is the webhook address that received a notification. The zero value is the one of
// the account of the server; the others belong to an account of a portfolio.
type PaymentEndpoint struct {
	Portfolio domain.PortfolioID
	Account   domain.PaymentAccountID
}

// Payments picks the payment provider of a portfolio.
type Payments interface {
	// Available tells whether the portfolio can sell online.
	Available(ctx context.Context, portfolio domain.PortfolioID) (bool, error)
	// For returns the provider that collects the payments of the portfolio: ErrSalesClosed without
	// an account, ErrPaymentUnavailable if its account cannot be used.
	For(ctx context.Context, portfolio domain.PortfolioID) (PaymentProvider, error)
	// ForEndpoint returns the provider that checks the notifications received at an address;
	// ErrNoPaymentAccount if the address is unknown or retired for too long.
	ForEndpoint(ctx context.Context, e PaymentEndpoint) (PaymentProvider, error)
}

// SitePayments is the Payments of the server.
type SitePayments struct {
	Accounts   PaymentAccountRepository
	Portfolios PortfolioRepository
	Box        SecretBox
	Clock      Clock
	// Open builds the provider of an account from its clear secrets. The key is empty for a retired
	// account, which only checks notifications.
	Open func(provider, secretKey, webhookSecret string) (PaymentProvider, error)
	// Server is the provider set in the environment, for the first portfolio; nil: none.
	Server PaymentProvider
}

var _ Payments = SitePayments{}

// servedByServer tells whether the account of the server collects the payments of a portfolio that
// has no account.
func (s SitePayments) servedByServer(ctx context.Context, pid domain.PortfolioID) (bool, error) {
	if s.Server == nil {
		return false, nil
	}
	first, err := s.Portfolios.First(ctx)
	if err != nil {
		return false, err
	}
	return first.ID == pid, nil
}

func (s SitePayments) Available(ctx context.Context, pid domain.PortfolioID) (bool, error) {
	_, err := s.Accounts.Active(ctx, pid)
	if errors.Is(err, ErrNoPaymentAccount) {
		return s.servedByServer(ctx, pid)
	}
	return err == nil, err
}

func (s SitePayments) For(ctx context.Context, pid domain.PortfolioID) (PaymentProvider, error) {
	a, err := s.Accounts.Active(ctx, pid)
	if errors.Is(err, ErrNoPaymentAccount) {
		ok, err := s.servedByServer(ctx, pid)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrSalesClosed
		}
		return s.Server, nil
	}
	if err != nil {
		return nil, err
	}
	// An unreadable key never falls back on the account of the server: the money would go to
	// someone else.
	p, err := s.open(a)
	if err != nil {
		return nil, fmt.Errorf("%w: account %s: %w", ErrPaymentUnavailable, a.ID, err)
	}
	return p, nil
}

func (s SitePayments) ForEndpoint(ctx context.Context, e PaymentEndpoint) (PaymentProvider, error) {
	if e == (PaymentEndpoint{}) {
		if s.Server == nil {
			return nil, ErrNoPaymentAccount
		}
		return s.Server, nil
	}
	a, err := s.Accounts.Find(ctx, e.Portfolio, e.Account)
	if err != nil {
		return nil, err
	}
	if a.RetiredAt != nil && s.Clock.Now().Sub(*a.RetiredAt) > RetiredAccountGrace {
		return nil, ErrNoPaymentAccount
	}
	return s.open(a)
}

func (s SitePayments) open(a PaymentAccount) (PaymentProvider, error) {
	key := ""
	if a.RetiredAt == nil {
		var err error
		if key, err = s.Box.Open(a.SecretKey, PaymentKeyContext(a)); err != nil {
			return nil, err
		}
	}
	secret, err := s.Box.Open(a.WebhookSecret, PaymentWebhookContext(a))
	if err != nil {
		return nil, err
	}
	return s.Open(a.Provider, key, secret)
}
