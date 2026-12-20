package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTOTPCodeRFC6238(t *testing.T) {
	// RFC 6238 vectors (appendix B, SHA-1), truncated to 6 digits.
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" // “12345678901234567890” in base32
	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"},
		{1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"},
	}
	for _, c := range cases {
		got, err := TOTPCode(secret, TOTPStep(time.Unix(c.unix, 0)))
		if err != nil || got != c.want {
			t.Errorf("T=%d: %q, %v; want %q", c.unix, got, err, c.want)
		}
	}
	if _, err := TOTPCode("not base32!", 1); err == nil {
		t.Error("unreadable secret accepted")
	}
}

func TestVerifyTOTP(t *testing.T) {
	secret, err := NewTOTPSecret()
	if err != nil || len(secret) != 32 {
		t.Fatalf("secret %q, %v", secret, err)
	}
	now := time.Date(2026, 12, 19, 18, 0, 10, 0, time.UTC)
	step := TOTPStep(now)
	code := func(s int64) string { c, _ := TOTPCode(secret, s); return c }

	cases := []struct {
		name     string
		code     string
		lastStep int64
		ok       bool
		want     int64
	}{
		{"current code", code(step), 0, true, step},
		{"with a space", code(step)[:3] + " " + code(step)[3:], 0, true, step},
		{"previous step tolerated", code(step - 1), 0, true, step - 1},
		{"next step tolerated", code(step + 1), 0, true, step + 1},
		{"two steps away refused", code(step - 2), 0, false, 0},
		{"replay refused", code(step), step, false, 0},
		{"code older than the last one used", code(step - 1), step, false, 0},
		{"next code after using the current one", code(step + 1), step, true, step + 1},
		{"wrong code", "000000", 0, code(step) == "000000", step},
		{"too short", "12345", 0, false, 0},
		{"empty", "", 0, false, 0},
	}
	for _, c := range cases {
		got, ok := VerifyTOTP(secret, c.code, now, c.lastStep)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%s: step %d, %v", c.name, got, ok)
		}
	}
}

func TestTOTPURI(t *testing.T) {
	u := TOTPURI("ABCDEFGHIJKLMNOP", "Graphorama", "alex@example.com")
	for _, want := range []string{"otpauth://totp/Graphorama:alex@example.com?", "secret=ABCDEFGHIJKLMNOP", "issuer=Graphorama", "digits=6", "period=30"} {
		if !strings.Contains(u, want) {
			t.Errorf("%s: missing %q", u, want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{
		"Alex@Example.COM":       "alex@example.com",
		"  alex@example.com  ":   "alex@example.com",
		"a.b+c@sous.example.com": "a.b+c@sous.example.com",
	} {
		if got, err := NormalizeEmail(in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "alex", "alex@", "@example.com", "Alex <alex@example.com>", "alex@localhost", "al ex@example.com", "alex@exem\nple.fr"} {
		if _, err := NormalizeEmail(in); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("%q accepted: %v", in, err)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	for pw, ok := range map[string]bool{
		"court":                          false,
		"elevenchar":                     false,
		"twelve-chars":                   true,
		"éééééééééééé":                   true, // 12 characters, 24 bytes
		strings.Repeat("a", 257):         false,
		"twelve characters\x00 and null": false,
	} {
		if err := CheckPassword(pw); (err == nil) != ok {
			t.Errorf("%q: %v", pw, err)
		}
	}
}

func TestNewPassword(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		pw, err := NewPassword()
		if err != nil || len(pw) != 29 || CheckPassword(pw) != nil || seen[pw] {
			t.Fatalf("%q, %v", pw, err)
		}
		seen[pw] = true
	}
}

func TestSessionSecret(t *testing.T) {
	s, csrf, err := NewSessionSecret()
	if err != nil || !LooksLikeSessionSecret(s) || len(csrf) != 43 || HashSessionSecret(s) == s {
		t.Fatalf("%q %q %v", s, csrf, err)
	}
	if LooksLikeSessionSecret("grs_court") || LooksLikeSessionSecret(strings.Repeat("x", 47)) {
		t.Error("fake identifier accepted")
	}
}

func TestSessionValidity(t *testing.T) {
	t0 := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	active := AdminSession{State: SessionActive, CreatedAt: t0, LastSeenAt: t0, ExpiresAt: t0.Add(SessionLifetime)}
	if !active.IsValidAt(t0.Add(time.Hour)) {
		t.Error("recent session refused")
	}
	if active.IsValidAt(t0.Add(SessionIdleTimeout)) {
		t.Error("session idle for 2 h accepted")
	}
	active.LastSeenAt = t0.Add(11 * time.Hour)
	if active.IsValidAt(t0.Add(SessionLifetime)) {
		t.Error("session older than 12 h accepted")
	}
	pending := AdminSession{State: SessionAwaitingTOTP, CreatedAt: t0, LastSeenAt: t0, ExpiresAt: t0.Add(SessionTOTPLifetime)}
	if pending.IsValidAt(t0.Add(SessionTOTPLifetime)) {
		t.Error("code awaited for more than 5 min accepted")
	}
}
