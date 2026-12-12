package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWithDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "# comment\n\nPORT=4000\nexport HOST=127.0.0.1\nDEFAULT_PORTFOLIO_NAME=\"Photo club\"\nDATABASE_URL=from-the-file\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	lookup, err := WithDotEnv(env(map[string]string{"DATABASE_URL": "from-the-environment"}), path)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"PORT": "4000", "HOST": "127.0.0.1", "DEFAULT_PORTFOLIO_NAME": "Photo club",
		"DATABASE_URL": "from-the-environment",
	} {
		if got, _ := lookup(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, ok := lookup("MISSING"); ok {
		t.Error("missing variable found")
	}
}

func TestWithDotEnvMissingFile(t *testing.T) {
	if _, err := WithDotEnv(env(nil), filepath.Join(t.TempDir(), ".env")); err != nil {
		t.Fatal(err)
	}
}

func TestWithDotEnvInvalidLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("NO_VALUE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := WithDotEnv(env(nil), path); err == nil {
		t.Fatal("invalid line accepted")
	}
}
