package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Setting of the payment account of a portfolio from the admin (F-47).

// ConnectedAccount is what the provider gives back when an account is connected.
type ConnectedAccount struct {
	WebhookSecret, EndpointRef string
	TestMode                   bool
}

// PaymentConnector prepares an account of the payment provider from its key alone: it creates the
// webhook that notifies the portfolio.
type PaymentConnector interface {
	// Name is that of the PaymentProvider the account will be used with.
	Name() string
	// TestMode checks the shape of a key, without any call: true if it moves no real money.
	// ErrPaymentKey if it is not a key of this provider.
	TestMode(secretKey string) (bool, error)
	// Connect checks the key, then creates the webhook. ErrPaymentKey if the provider refuses the
	// key, ErrPaymentKeyRights if it lacks a permission, ErrPaymentAddress if the provider cannot
	// call webhookURL, ErrPaymentUnavailable if it is unreachable.
	Connect(ctx context.Context, secretKey, webhookURL string) (ConnectedAccount, error)
	// Owns tells whether the key belongs to the account that holds this active webhook: the key was
	// only renewed. Same errors as Connect.
	Owns(ctx context.Context, secretKey, endpointRef, webhookURL string) (bool, error)
	// Disconnect deletes the webhook; nothing happens if it no longer exists.
	Disconnect(ctx context.Context, secretKey, endpointRef string) error
}

var (
	ErrPaymentKey       = errors.New("payment key refused")
	ErrPaymentKeyRights = errors.New("the payment key lacks a permission")
	ErrPaymentAddress   = errors.New("the payment provider cannot call this address")
	// ErrLiveKeyNeedsHTTPS: real payments require a site served over https.
	ErrLiveKeyNeedsHTTPS = errors.New("a live key requires an https site")
)

// ManagePaymentAccount shows and changes the payment account of a portfolio.
type ManagePaymentAccount struct {
	Payments  SitePayments
	Connector PaymentConnector
	IDs       IDGenerator
	// WebhookBase is the public address of the webhooks (“https://example.com/webhooks/stripe”). It
	// does not depend on the domain name of the portfolio, which can change.
	WebhookBase string
}

// PaymentAccountState describes the sales of a portfolio for the admin.
type PaymentAccountState struct {
	// Account is the account of the portfolio, nil if it has none.
	Account *PaymentAccount
	// Unreadable: the key of the account cannot be decrypted, so it has to be entered again.
	Unreadable bool
	// Server: without its own account, the portfolio is paid on the account of the server.
	Server bool
	// CanStore: the server has the key that encrypts the accounts (SECRETS_KEY).
	CanStore bool
}

func (uc ManagePaymentAccount) State(ctx context.Context, pid domain.PortfolioID) (PaymentAccountState, error) {
	st := PaymentAccountState{CanStore: uc.Payments.Box.Configured()}
	a, err := uc.Payments.Accounts.Active(ctx, pid)
	if errors.Is(err, ErrNoPaymentAccount) {
		st.Server, err = uc.Payments.servedByServer(ctx, pid)
		return st, err
	}
	if err != nil {
		return st, err
	}
	_, err = uc.Payments.open(a)
	st.Account, st.Unreadable = &a, err != nil
	return st, nil
}

// Connect pays the portfolio on the account of this key. Entering another key of the same account
// keeps its webhook. ErrNoSecretsKey if the server cannot encrypt it.
func (uc ManagePaymentAccount) Connect(ctx context.Context, pid domain.PortfolioID, secretKey string) error {
	secretKey = strings.TrimSpace(secretKey)
	box, accounts := uc.Payments.Box, uc.Payments.Accounts
	if !box.Configured() {
		return ErrNoSecretsKey
	}
	test, err := uc.Connector.TestMode(secretKey)
	if err != nil {
		return err
	}
	if !test && !strings.HasPrefix(uc.WebhookBase, "https://") {
		return ErrLiveKeyNeedsHTTPS
	}
	hint := secretKey[max(0, len(secretKey)-4):]
	old, err := accounts.Active(ctx, pid)
	if err != nil && !errors.Is(err, ErrNoPaymentAccount) {
		return err
	}
	if err == nil && old.Provider == uc.Connector.Name() && old.TestMode == test {
		same, err := uc.Connector.Owns(ctx, secretKey, old.EndpointRef, uc.webhookURL(old))
		if err != nil {
			return err
		}
		if _, werr := box.Open(old.WebhookSecret, PaymentWebhookContext(old)); same && werr == nil {
			sealed, err := box.Seal(secretKey, PaymentKeyContext(old))
			if err != nil {
				return err
			}
			return accounts.ReplaceKey(ctx, pid, old.ID, sealed, hint)
		}
	}

	a := PaymentAccount{ID: domain.PaymentAccountID(uc.IDs.NewID()), PortfolioID: pid, Provider: uc.Connector.Name(),
		KeyHint: hint, TestMode: test, CreatedAt: uc.Payments.Clock.Now().UTC()}
	c, err := uc.Connector.Connect(ctx, secretKey, uc.webhookURL(a))
	if err != nil {
		return err
	}
	a.EndpointRef, a.TestMode = c.EndpointRef, c.TestMode
	if a.SecretKey, err = box.Seal(secretKey, PaymentKeyContext(a)); err == nil {
		if a.WebhookSecret, err = box.Seal(c.WebhookSecret, PaymentWebhookContext(a)); err == nil {
			err = accounts.Activate(ctx, a)
		}
	}
	if err != nil {
		// A webhook whose account was not saved would only bring refused notifications.
		if derr := uc.Connector.Disconnect(context.WithoutCancel(ctx), secretKey, c.EndpointRef); derr != nil {
			err = errors.Join(err, fmt.Errorf("webhook %s left at the provider: %w", c.EndpointRef, derr))
		}
	}
	return err
}

func (uc ManagePaymentAccount) webhookURL(a PaymentAccount) string {
	return uc.WebhookBase + "/" + string(a.PortfolioID) + "/" + string(a.ID)
}

// Withdraw forgets the key of the account. Its webhook stays at the provider: a payment that was
// already open still gives an order. ErrNoPaymentAccount if there is no account.
func (uc ManagePaymentAccount) Withdraw(ctx context.Context, pid domain.PortfolioID) error {
	return uc.Payments.Accounts.Retire(ctx, pid, uc.Payments.Clock.Now().UTC())
}
