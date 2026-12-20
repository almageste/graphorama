package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // RFC 6238: HMAC-SHA1, the only algorithm every app reads
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Time-based one-time codes (TOTP, RFC 6238): 6 digits, 30-second steps. These are the default
// settings of every authenticator app (Aegis, FreeOTP, Google Authenticator, 1Password…).
const (
	TOTPDigits = 6
	TOTPPeriod = 30 * time.Second
	// TOTPSkew accepts the code of the previous and next step (phone clock out of sync).
	TOTPSkew = 1
)

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret draws a 160-bit secret (length recommended by RFC 4226), in base32.
func NewTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return totpEncoding.EncodeToString(b), nil
}

// TOTPStep returns the time step of time t.
func TOTPStep(t time.Time) int64 { return t.Unix() / int64(TOTPPeriod/time.Second) }

// TOTPCode computes the code of the given step.
func TOTPCode(secret string, step int64) (string, error) {
	key, err := totpEncoding.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil || len(key) < 10 {
		return "", fmt.Errorf("unreadable TOTP secret")
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", TOTPDigits, v%1_000_000), nil
}

// VerifyTOTP checks a code entered at time now. It returns the recognized step, which must be
// strictly later than lastStep: a code already used is refused (replay).
func VerifyTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, code)
	if len(code) != TOTPDigits {
		return 0, false
	}
	current := TOTPStep(now)
	matched, found := int64(0), false
	for d := -TOTPSkew; d <= TOTPSkew; d++ {
		step := current + int64(d)
		want, err := TOTPCode(secret, step)
		if err != nil {
			return 0, false
		}
		// Constant-time comparison, without early exit: the duration gives nothing away.
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && step > lastStep && !found {
			matched, found = step, true
		}
	}
	return matched, found
}

// TOTPURI returns the otpauth:// address to open or copy into the authenticator app (Google's “Key
// Uri” format, read by every app).
func TOTPURI(secret, issuer, account string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{"secret": {secret}, "issuer": {issuer}, "digits": {fmt.Sprint(TOTPDigits)}, "period": {"30"}, "algorithm": {"SHA1"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}
