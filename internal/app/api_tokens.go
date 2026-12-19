package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// CreateAPIToken creates an API token for a portfolio (S-04). The token itself is only returned
// here: just its hash is stored.
type CreateAPIToken struct {
	Tokens APITokenRepository
	IDs    IDGenerator
	Clock  Clock
}

func (uc CreateAPIToken) Execute(ctx context.Context, pid domain.PortfolioID, label string) (domain.APIToken, string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return domain.APIToken{}, "", domain.ErrEmptyLabel
	}
	if err := domain.CheckText(label, false); err != nil {
		return domain.APIToken{}, "", fmt.Errorf("label: %w", err)
	}
	secret, err := domain.NewAPITokenSecret()
	if err != nil {
		return domain.APIToken{}, "", err
	}
	t := domain.APIToken{
		ID: domain.APITokenID(uc.IDs.NewID()), PortfolioID: pid, Hash: domain.HashAPIToken(secret),
		Label: label, CreatedAt: uc.Clock.Now().UTC(),
	}
	if err := uc.Tokens.Create(ctx, t); err != nil {
		return domain.APIToken{}, "", err
	}
	return t, secret, nil
}

// AuthenticateAPIToken checks a token received by the admin API and returns its portfolio. An
// unknown, revoked or malformed token always gives domain.ErrInvalidToken.
type AuthenticateAPIToken struct{ Tokens APITokenRepository }

func (uc AuthenticateAPIToken) Execute(ctx context.Context, secret string) (domain.PortfolioID, error) {
	if !domain.LooksLikeAPIToken(secret) {
		return "", domain.ErrInvalidToken
	}
	t, err := uc.Tokens.FindByHash(ctx, domain.HashAPIToken(secret))
	if errors.Is(err, ErrAPITokenNotFound) {
		return "", domain.ErrInvalidToken
	}
	if err != nil {
		return "", err
	}
	if !t.IsActive() {
		return "", domain.ErrInvalidToken
	}
	return t.PortfolioID, nil
}

// RevokeAPIToken revokes a token; an already revoked token stays revoked.
type RevokeAPIToken struct {
	Tokens APITokenRepository
	Clock  Clock
}

func (uc RevokeAPIToken) Execute(ctx context.Context, pid domain.PortfolioID, id domain.APITokenID) error {
	if err := uc.Tokens.Revoke(ctx, pid, id, uc.Clock.Now().UTC()); err != nil {
		return fmt.Errorf("token %s: %w", id, err)
	}
	return nil
}
