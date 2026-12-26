package domain

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Rescue code (S-03): lets someone who lost their authenticator app sign in once with their password,
// to set up a new one. Drawn at random by a command on the server, for one account.
//
// Six digits can be guessed: the password is still required, the code dies after RescueCodeTries
// wrong tries, whoever makes them, and after RescueCodeLifetime.
const (
	RescueCodeLifetime = time.Hour
	RescueCodeTries    = 5
)

// NewRescueCode draws a 6-digit code.
func NewRescueCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", TOTPDigits, n.Int64()), nil
}

// CleanCode removes the spaces and hyphens people type in a one-time code; false if the rest is not
// 6 digits.
func CleanCode(code string) (string, bool) {
	code = strings.NewReplacer(" ", "", "-", "").Replace(code)
	if len(code) != TOTPDigits || strings.Trim(code, "0123456789") != "" {
		return "", false
	}
	return code, true
}

// IsTOTPSecret tells whether s has the form of the secrets drawn by NewTOTPSecret.
func IsTOTPSecret(s string) bool {
	key, err := totpEncoding.DecodeString(s)
	return err == nil && len(key) == 20
}
