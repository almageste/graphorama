package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// ---- Secrets kept in the database (S-07) ----
//
// Encryption is optional: without a key in the environment, there is nothing to encrypt with. Whoever
// only holds a copy of the database, such as a backup, then cannot use the secrets it contains.

// SecretBox encrypts the secrets that the application must read again (a password is hashed instead).
type SecretBox interface {
	// Configured tells whether a key is set.
	Configured() bool
	// Seal encrypts a text. context names the only place where it can be read back, for example
	// “totp:<account>”: a value copied to another row is refused. ErrNoSecretsKey without a key.
	Seal(plaintext, context string) (string, error)
	// Open returns ErrUnreadableSecret if the value was altered or sealed with another key or another
	// context, and ErrNoSecretsKey without a key.
	Open(sealed, context string) (string, error)
}

var (
	ErrNoSecretsKey     = errors.New("no encryption key (SECRETS_KEY)")
	ErrUnreadableSecret = errors.New("this secret cannot be decrypted: SECRETS_KEY has changed, or the value was altered")
)

// SealedPrefix starts every sealed value. Its version leaves room for another format.
const SealedPrefix = "v1:"

// IsSealed tells a sealed value from a clear one, written before a key was set.
func IsSealed(value string) bool { return strings.HasPrefix(value, SealedPrefix) }

func totpContext(id domain.UserID) string { return "totp:" + string(id) }

// SealedUsers encrypts the TOTP secrets on their way to the repository (S-03), and decrypts them when
// an account is found. Clear secrets are still read, and ListMembers returns them as stored.
type SealedUsers struct {
	UserRepository
	Box SecretBox
}

var _ UserRepository = SealedUsers{}

func (r SealedUsers) seal(id domain.UserID, secret string) (string, error) {
	if secret == "" || !r.Box.Configured() {
		return secret, nil
	}
	return r.Box.Seal(secret, totpContext(id))
}

// open leaves an unreadable secret empty: the account cannot sign in, but “user reset” still gives it
// a new one. SealTOTPSecrets reports it when the server starts.
func (r SealedUsers) open(u domain.User, err error) (domain.User, error) {
	if err != nil || !IsSealed(u.TOTPSecret) {
		return u, err
	}
	if u.TOTPSecret, err = r.Box.Open(u.TOTPSecret, totpContext(u.ID)); err != nil {
		u.TOTPSecret = ""
	}
	return u, nil
}

func (r SealedUsers) Create(ctx context.Context, u domain.User) error {
	var err error
	if u.TOTPSecret, err = r.seal(u.ID, u.TOTPSecret); err != nil {
		return err
	}
	return r.UserRepository.Create(ctx, u)
}

func (r SealedUsers) SetTOTPSecret(ctx context.Context, id domain.UserID, secret string) error {
	secret, err := r.seal(id, secret)
	if err != nil {
		return err
	}
	return r.UserRepository.SetTOTPSecret(ctx, id, secret)
}

func (r SealedUsers) FindByEmail(ctx context.Context, email string) (domain.User, error) {
	return r.open(r.UserRepository.FindByEmail(ctx, email))
}

func (r SealedUsers) FindByID(ctx context.Context, id domain.UserID) (domain.User, error) {
	return r.open(r.UserRepository.FindByID(ctx, id))
}

// SealTOTPSecrets encrypts the secrets written before a key was set, when the server starts.
type SealTOTPSecrets struct {
	Users SealedUsers
}

// Execute returns the number of secrets just encrypted, and the accounts whose secret cannot be read
// with the current key.
func (uc SealTOTPSecrets) Execute(ctx context.Context) (sealed int, unreadable []domain.UserID, err error) {
	secrets, err := uc.Users.TOTPSecrets(ctx)
	if err != nil {
		return 0, nil, err
	}
	for id, secret := range secrets {
		if IsSealed(secret) {
			if _, err := uc.Users.Box.Open(secret, totpContext(id)); err != nil {
				unreadable = append(unreadable, id)
			}
			continue
		}
		if !uc.Users.Box.Configured() {
			continue
		}
		value, err := uc.Users.seal(id, secret)
		if err != nil {
			return sealed, unreadable, fmt.Errorf("account %s: %w", id, err)
		}
		if err := uc.Users.ReplaceTOTPSecret(ctx, id, secret, value); err != nil {
			return sealed, unreadable, fmt.Errorf("account %s: %w", id, err)
		}
		sealed++
	}
	return sealed, unreadable, nil
}
