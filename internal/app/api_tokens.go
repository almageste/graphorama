package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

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
	return uc.WithValidity(ctx, pid, "", label, 0)
}

// MaxTokenLabel is the maximum length of a token label.
const MaxTokenLabel = 80

// WithValidity creates a token valid for validity; 0: never expires. user is the account it belongs
// to, empty for a token created on the server.
func (uc CreateAPIToken) WithValidity(ctx context.Context, pid domain.PortfolioID, user domain.UserID, label string, validity time.Duration) (domain.APIToken, string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return domain.APIToken{}, "", domain.ErrEmptyLabel
	}
	if err := domain.CheckText(label, false); err != nil {
		return domain.APIToken{}, "", fmt.Errorf("label: %w", err)
	}
	if utf8.RuneCountInString(label) > MaxTokenLabel {
		return domain.APIToken{}, "", fmt.Errorf("label: %w", domain.ErrTextTooLong)
	}
	if validity < 0 {
		return domain.APIToken{}, "", errors.New("negative validity period")
	}
	secret, err := domain.NewAPITokenSecret()
	if err != nil {
		return domain.APIToken{}, "", err
	}
	t := domain.APIToken{
		ID: domain.APITokenID(uc.IDs.NewID()), PortfolioID: pid, UserID: user, Hash: domain.HashAPIToken(secret),
		Label: label, CreatedAt: uc.Clock.Now().UTC(),
	}
	if validity > 0 {
		exp := t.CreatedAt.Add(validity)
		t.ExpiresAt = &exp
	}
	if err := uc.Tokens.Create(ctx, t); err != nil {
		return domain.APIToken{}, "", err
	}
	return t, secret, nil
}

// AuthenticateAPIToken checks a token received by the admin API and returns its portfolio. An
// unknown, revoked, expired or malformed token always gives domain.ErrInvalidToken, as does the token
// of an account that no longer has access to the portfolio. The last use is recorded to the minute, to
// limit writes.
type AuthenticateAPIToken struct {
	Tokens APITokenRepository
	Users  UserRepository
	Clock  Clock
}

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
	now := uc.Clock.Now().UTC()
	if !t.UsableAt(now) {
		return "", domain.ErrInvalidToken
	}
	if t.UserID != "" {
		if _, err := adminRole(ctx, uc.Users, t.PortfolioID, t.UserID); errors.Is(err, ErrUserNotFound) {
			return "", domain.ErrInvalidToken
		} else if err != nil {
			return "", err
		}
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= time.Minute {
		if err := uc.Tokens.Touch(ctx, t.ID, now); err != nil {
			return "", fmt.Errorf("token %s: %w", t.ID, err)
		}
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

// APITokens manages the tokens of a portfolio from the web admin (S-04).
type APITokens struct {
	Tokens APITokenRepository
	IDs    IDGenerator
	Clock  Clock
}

func (uc APITokens) List(ctx context.Context, pid domain.PortfolioID) ([]domain.APIToken, error) {
	return uc.Tokens.List(ctx, pid)
}

// Create returns the token and its secret, shown only once.
func (uc APITokens) Create(ctx context.Context, pid domain.PortfolioID, user domain.UserID, label string, validity time.Duration) (domain.APIToken, string, error) {
	return CreateAPIToken(uc).WithValidity(ctx, pid, user, label, validity)
}

func (uc APITokens) Revoke(ctx context.Context, pid domain.PortfolioID, id domain.APITokenID) error {
	return RevokeAPIToken{Tokens: uc.Tokens, Clock: uc.Clock}.Execute(ctx, pid, id)
}

// ActiveServerTokens counts the usable tokens of a portfolio that belong to no account: withdrawing an
// account does not stop them, the commands say so.
func ActiveServerTokens(ctx context.Context, tokens APITokenRepository, clock Clock, pid domain.PortfolioID) (int, error) {
	list, err := tokens.List(ctx, pid)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range list {
		if t.UserID == "" && t.UsableAt(clock.Now().UTC()) {
			n++
		}
	}
	return n, nil
}

// Now returns the time of the use case's clock (to display the state of the tokens).
func (uc APITokens) Now() time.Time { return uc.Clock.Now().UTC() }
