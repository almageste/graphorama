package app

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// ---- Print account of a portfolio (F-43) ----

// PrintAccount is the account of a portfolio at a print provider.
type PrintAccount struct {
	PortfolioID domain.PortfolioID
	// Provider is one of domain.PrintLabs (“gelato”).
	Provider string
	// APIKey and WebhookSecret are sealed by a SecretBox. WebhookSecret signs the notifications of
	// the provider: Graphorama draws it, the photographer copies it at the provider.
	APIKey, WebhookSecret string
	// KeyHint is the end of the key, to recognize it in the admin.
	KeyHint string
	// Draft: the orders wait for a confirmation, nothing is printed nor billed without it.
	Draft     bool
	CreatedAt time.Time
}

// PrintAccountRepository stores the print accounts.
type PrintAccountRepository interface {
	// Save creates the account, or replaces the one of the portfolio at this provider.
	// ErrPortfolioNotFound for an unknown portfolio.
	Save(ctx context.Context, a PrintAccount) error
	// Find returns ErrNoPrintAccount if there is none.
	Find(ctx context.Context, portfolio domain.PortfolioID, provider string) (PrintAccount, error)
	Delete(ctx context.Context, portfolio domain.PortfolioID, provider string) error
}

// ErrNoPrintAccount: the portfolio has no account at this print provider.
var ErrNoPrintAccount = errors.New("no print account")

func printKeyContext(a PrintAccount) string {
	return "print-key:" + string(a.PortfolioID) + ":" + a.Provider
}

func printWebhookContext(a PrintAccount) string {
	return "print-webhook:" + string(a.PortfolioID) + ":" + a.Provider
}

// SitePrinting gives the print provider of each portfolio.
type SitePrinting struct {
	Accounts PrintAccountRepository
	Box      SecretBox
	// Lab is the provider (“gelato”).
	Lab string
	// Open builds the provider from its clear secrets.
	Open func(apiKey, webhookSecret string) (PrintProvider, error)
}

// For returns the provider of the portfolio and its account: ErrNoPrintAccount without an account,
// ErrPrintUnavailable if its key cannot be read.
func (s SitePrinting) For(ctx context.Context, pid domain.PortfolioID) (PrintProvider, PrintAccount, error) {
	a, err := s.Accounts.Find(ctx, pid, s.Lab)
	if err != nil {
		return nil, a, err
	}
	key, err := s.Box.Open(a.APIKey, printKeyContext(a))
	if err != nil {
		return nil, a, errors.Join(ErrPrintKey, err)
	}
	secret, err := s.Box.Open(a.WebhookSecret, printWebhookContext(a))
	if err != nil {
		return nil, a, errors.Join(ErrPrintKey, err)
	}
	p, err := s.Open(key, secret)
	return p, a, err
}

// CheckProduct refuses a product for sale that the lab does not know (ErrPrintProduct). Nothing is
// refused if the lab cannot answer.
func (s SitePrinting) CheckProduct(ctx context.Context, pid domain.PortfolioID, lab, ref string) error {
	if lab != s.Lab {
		return nil
	}
	p, _, err := s.For(ctx, pid)
	if err != nil {
		return nil
	}
	if err := p.CheckProduct(ctx, ref); errors.Is(err, ErrPrintProduct) {
		return err
	}
	return nil
}

// ManagePrintAccount shows and changes the print account of a portfolio.
type ManagePrintAccount struct {
	Printing SitePrinting
	Clock    Clock
}

// PrintAccountState describes the automatic printing of a portfolio for the admin.
type PrintAccountState struct {
	// Account is nil without an account.
	Account    *PrintAccount
	Unreadable bool
	CanStore   bool
}

func (uc ManagePrintAccount) State(ctx context.Context, pid domain.PortfolioID) (PrintAccountState, error) {
	st := PrintAccountState{CanStore: uc.Printing.Box.Configured()}
	_, a, err := uc.Printing.For(ctx, pid)
	switch {
	case errors.Is(err, ErrNoPrintAccount):
		return st, nil
	case errors.Is(err, ErrPrintKey):
		st.Unreadable = true
	case err != nil:
		return st, err
	}
	st.Account = &a
	return st, nil
}

// Connect checks the key at the provider, then saves it. A new account starts with drafts: the
// first real print is a decision of the photographer (SetDraft).
func (uc ManagePrintAccount) Connect(ctx context.Context, pid domain.PortfolioID, apiKey string) error {
	apiKey = strings.TrimSpace(apiKey)
	s := uc.Printing
	if !s.Box.Configured() {
		return ErrNoSecretsKey
	}
	p, err := s.Open(apiKey, "")
	if err != nil {
		return err
	}
	if err := p.Check(ctx); err != nil {
		return err
	}
	a, err := s.Accounts.Find(ctx, pid, s.Lab)
	if errors.Is(err, ErrNoPrintAccount) {
		a = PrintAccount{PortfolioID: pid, Provider: s.Lab, Draft: true, CreatedAt: uc.Clock.Now().UTC()}
	} else if err != nil {
		return err
	}
	// The secret of the webhook stays when the key changes: it is already copied at the provider.
	if _, err := s.Box.Open(a.WebhookSecret, printWebhookContext(a)); a.WebhookSecret == "" || err != nil {
		if a.WebhookSecret, err = s.Box.Seal(rand.Text(), printWebhookContext(a)); err != nil {
			return err
		}
	}
	if a.APIKey, err = s.Box.Seal(apiKey, printKeyContext(a)); err != nil {
		return err
	}
	a.KeyHint = apiKey[max(0, len(apiKey)-4):]
	return s.Accounts.Save(ctx, a)
}

// SetDraft chooses between drafts to confirm and orders printed without intervention.
func (uc ManagePrintAccount) SetDraft(ctx context.Context, pid domain.PortfolioID, draft bool) error {
	a, err := uc.Printing.Accounts.Find(ctx, pid, uc.Printing.Lab)
	if err != nil {
		return err
	}
	a.Draft = draft
	return uc.Printing.Accounts.Save(ctx, a)
}

// Disconnect erases the key: the next orders are printed by hand.
func (uc ManagePrintAccount) Disconnect(ctx context.Context, pid domain.PortfolioID) error {
	return uc.Printing.Accounts.Delete(ctx, pid, uc.Printing.Lab)
}
