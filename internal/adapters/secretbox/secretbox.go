// Package secretbox encrypts the secrets kept in the database with AES-256-GCM and a key from the
// environment (S-07), using the standard library.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/almageste/graphorama/internal/app"
)

// Box encrypts with one key. The zero value has none: it refuses to seal and to open.
type Box struct{ aead cipher.AEAD }

var _ app.SecretBox = Box{}

// New derives the encryption key from a long random text (SECRETS_KEY, whose length the
// configuration checks). An empty text gives a Box without a key.
func New(key string) (Box, error) {
	if key == "" {
		return Box{}, nil
	}
	derived, err := hkdf.Key(sha256.New, []byte(key), nil, "graphorama secrets v1", 32)
	if err != nil {
		return Box{}, err
	}
	block, err := aes.NewCipher(derived)
	if err != nil {
		return Box{}, err
	}
	// The random nonce is written at the start of the encrypted text.
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return Box{aead}, err
}

func (b Box) Configured() bool { return b.aead != nil }

func (b Box) Seal(plaintext, context string) (string, error) {
	if !b.Configured() {
		return "", app.ErrNoSecretsKey
	}
	return app.SealedPrefix + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nil, nil, []byte(plaintext), []byte(context))), nil
}

func (b Box) Open(sealed, context string) (string, error) {
	if !b.Configured() {
		return "", app.ErrNoSecretsKey
	}
	text, ok := strings.CutPrefix(sealed, app.SealedPrefix)
	if !ok {
		return "", fmt.Errorf("not a sealed value: %w", app.ErrUnreadableSecret)
	}
	raw, err := base64.RawStdEncoding.Strict().DecodeString(text)
	if err != nil {
		return "", app.ErrUnreadableSecret
	}
	plain, err := b.aead.Open(nil, nil, raw, []byte(context))
	if err != nil {
		return "", app.ErrUnreadableSecret
	}
	return string(plain), nil
}
