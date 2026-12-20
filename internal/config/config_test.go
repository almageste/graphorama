package config

import (
	"os"
	"strings"
	"testing"
)

const secret = "0123456789abcdef0123456789abcdef"

func env(vars map[string]string) Lookup {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

func minimal() map[string]string {
	return map[string]string{"DATABASE_URL": "postgres://u:p@localhost/db", "FILE_SIGNING_SECRET": secret}
}

func TestDefaults(t *testing.T) {
	c, err := Load(env(minimal()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr() != "0.0.0.0:3000" || c.PublicBaseURL != "http://localhost:3000" || !c.MigrateOnStart {
		t.Errorf("unexpected default values: %+v", c)
	}
	if c.Storage != StorageLocal || c.Local.Dir != "./data" || c.Local.SigningSecret != secret {
		t.Errorf("unexpected default storage: %+v", c)
	}
	if c.DefaultPortfolio.Slug != "portfolio" || c.DefaultPortfolio.Name != "My portfolio · Photographs" || c.DefaultPortfolio.Hostnames != nil {
		t.Errorf("unexpected default portfolio: %+v", c.DefaultPortfolio)
	}
}

func TestOverrides(t *testing.T) {
	vars := minimal()
	vars["PORT"] = "8080"
	vars["PUBLIC_BASE_URL"] = "https://photos.example.com/"
	vars["MIGRATE_ON_START"] = "false"
	vars["DEMO_CONTENT"] = "true"
	vars["DEMO_DIR"] = "/demo"
	vars["BEHIND_PROXY"] = "true"
	vars["DEFAULT_PORTFOLIO_HOSTNAMES"] = " photos.example.com , ,www.example.com"
	c, err := Load(env(vars))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 8080 || c.PublicBaseURL != "https://photos.example.com" || c.MigrateOnStart || !c.DemoContent || c.DemoDir != "/demo" || !c.BehindProxy {
		t.Errorf("overrides ignored: %+v", c)
	}
	if got := strings.Join(c.DefaultPortfolio.Hostnames, "|"); got != "photos.example.com|www.example.com" {
		t.Errorf("host names: %q", got)
	}
}

func TestEmptyValueMeansUnset(t *testing.T) {
	vars := minimal()
	vars["PORT"] = ""
	vars["S3_BUCKET_WEB"] = "  "
	if _, err := Load(env(vars)); err != nil {
		t.Fatalf("an empty variable must be ignored: %v", err)
	}
}

func TestErrorsAreCollected(t *testing.T) {
	_, err := Load(env(map[string]string{"PORT": "abc", "FILE_SIGNING_SECRET": "court", "BEHIND_PROXY": "maybe"}))
	if err == nil {
		t.Fatal("error expected")
	}
	for _, want := range []string{"DATABASE_URL", "PORT", "FILE_SIGNING_SECRET", "BEHIND_PROXY"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message should mention %s: %v", want, err)
		}
	}
}

// The secret of compose.yaml is public: it only serves a local gallery (S-07).
func TestDevSigningSecretOnlyLocally(t *testing.T) {
	for _, c := range []struct {
		base, secret string
		ok           bool
	}{
		{"", DevSigningSecret, true},
		{"http://localhost:8080", DevSigningSecret, true},
		{"http://127.0.0.1:3000", DevSigningSecret, true},
		{"http://[::1]:3000", DevSigningSecret, true},
		{"http://galerie.localhost", DevSigningSecret, true},
		{"https://photos.example.com", DevSigningSecret, false},
		{"http://192.168.1.20:8080", DevSigningSecret, false},
		{"http://localhost.example.com", DevSigningSecret, false},
		{"https://photos.example.com", "mon-secret-a-changer-change-me-0123456789", false},
		{"https://photos.example.com", secret, true},
	} {
		vars := minimal()
		vars["FILE_SIGNING_SECRET"] = c.secret
		if c.base != "" {
			vars["PUBLIC_BASE_URL"] = c.base
		}
		_, err := Load(env(vars))
		if c.ok && err != nil {
			t.Errorf("%s with %q: wrongly refused: %v", c.base, c.secret, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "FILE_SIGNING_SECRET")) {
			t.Errorf("%s with %q: accepted (%v)", c.base, c.secret, err)
		}
	}
}

// DevSigningSecret must remain the default value of compose.yaml.
func TestDevSigningSecretMatchesCompose(t *testing.T) {
	b, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "FILE_SIGNING_SECRET:-"+DevSigningSecret+"}") {
		t.Error("compose.yaml no longer uses DevSigningSecret: update both together")
	}
}

func TestStrayS3VariablesWithLocalStorage(t *testing.T) {
	vars := minimal()
	vars["S3_BUCKET_WEB"] = "web"
	_, err := Load(env(vars))
	if err == nil || !strings.Contains(err.Error(), "S3_BUCKET_WEB") {
		t.Fatalf("a lone S3 variable must be refused: %v", err)
	}
}

func s3Env() map[string]string {
	return map[string]string{
		"DATABASE_URL":         "postgres://u:p@localhost/db",
		"STORAGE_DRIVER":       "s3",
		"S3_ENDPOINT":          "https://s3.fr-par.scw.cloud",
		"S3_REGION":            "fr-par",
		"S3_ACCESS_KEY_ID":     "id",
		"S3_SECRET_ACCESS_KEY": "secret",
		"S3_BUCKET_WEB":        "web",
		"S3_BUCKET_PRINT":      "print",
		"S3_PUBLIC_BASE_URL":   "https://web.s3.fr-par.scw.cloud/",
	}
}

func TestS3(t *testing.T) {
	c, err := Load(env(s3Env()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage != StorageS3 || c.S3.BucketPrint != "print" || c.S3.PublicBaseURL != "https://web.s3.fr-par.scw.cloud" || c.S3.ForcePathStyle {
		t.Errorf("unexpected S3 configuration: %+v", c.S3)
	}
}

func TestS3Incomplete(t *testing.T) {
	vars := s3Env()
	delete(vars, "S3_BUCKET_PRINT")
	vars["S3_SECRET_ACCESS_KEY"] = ""
	_, err := Load(env(vars))
	if err == nil || !strings.Contains(err.Error(), "S3_SECRET_ACCESS_KEY, S3_BUCKET_PRINT") {
		t.Fatalf("missing variables expected in the message: %v", err)
	}
}

func TestS3SameBucketRefused(t *testing.T) {
	vars := s3Env()
	vars["S3_BUCKET_PRINT"] = "web"
	if _, err := Load(env(vars)); err == nil {
		t.Fatal("the same bucket for public and private must be refused")
	}
}

func TestS3WithLocalSecretRefused(t *testing.T) {
	vars := s3Env()
	vars["FILE_SIGNING_SECRET"] = secret
	if _, err := Load(env(vars)); err == nil {
		t.Fatal("FILE_SIGNING_SECRET with S3 must be refused")
	}
}

func TestUnknownDriver(t *testing.T) {
	vars := minimal()
	vars["STORAGE_DRIVER"] = "ftp"
	if _, err := Load(env(vars)); err == nil {
		t.Fatal("unknown driver accepted")
	}
}
