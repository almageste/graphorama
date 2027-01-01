package config

import (
	"os"
	"strings"
	"testing"
	"time"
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
	vars["DEMO_NOTICE"] = "true"
	vars["BEHIND_PROXY"] = "true"
	vars["DEFAULT_PORTFOLIO_HOSTNAMES"] = " photos.example.com , ,www.example.com"
	c, err := Load(env(vars))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 8080 || c.PublicBaseURL != "https://photos.example.com" || c.MigrateOnStart || !c.DemoContent || c.DemoDir != "/demo" || !c.DemoNotice || !c.BehindProxy {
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
		"S3_ENDPOINT":          "https://s3.example.com",
		"S3_REGION":            "fr-par",
		"S3_ACCESS_KEY_ID":     "id",
		"S3_SECRET_ACCESS_KEY": "secret",
		"S3_BUCKET_WEB":        "web",
		"S3_BUCKET_PRINT":      "print",
		"S3_PUBLIC_BASE_URL":   "https://web.s3.example.com/",
	}
}

func TestS3(t *testing.T) {
	c, err := Load(env(s3Env()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage != StorageS3 || c.S3.BucketPrint != "print" || c.S3.PublicBaseURL != "https://web.s3.example.com" || c.S3.ForcePathStyle {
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

func TestStripe(t *testing.T) {
	vars := minimal()
	if c, err := Load(env(vars)); err != nil || c.Stripe.Enabled() {
		t.Fatalf("payment enabled by default: %+v, %v", c.Stripe, err)
	}
	vars["STRIPE_SECRET_KEY"] = "sk_test_abc"
	vars["STRIPE_WEBHOOK_SECRET"] = "whsec_abc"
	vars["STRIPE_SHIPPING_COUNTRIES"] = "FR, BE"
	c, err := Load(env(vars))
	if err != nil || !c.Stripe.Enabled() || strings.Join(c.Stripe.ShippingCountries, "|") != "FR|BE" {
		t.Fatalf("%+v, %v", c.Stripe, err)
	}
	for name, change := range map[string]map[string]string{
		"key without webhook secret": {"STRIPE_WEBHOOK_SECRET": ""},
		"webhook secret without key": {"STRIPE_SECRET_KEY": ""},
		"live key on an http site":   {"STRIPE_SECRET_KEY": "sk_live_abc"},
		"live key and fake Stripe":   {"STRIPE_SECRET_KEY": "sk_live_abc", "PUBLIC_BASE_URL": "https://photos.example.com", "STRIPE_API_URL": "http://localhost:12111"},
	} {
		v := minimal()
		v["STRIPE_SECRET_KEY"], v["STRIPE_WEBHOOK_SECRET"] = "sk_test_abc", "whsec_abc"
		for k, x := range change {
			v[k] = x
		}
		if _, err := Load(env(v)); err == nil || !strings.Contains(err.Error(), "STRIPE") && !strings.Contains(err.Error(), "Stripe") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSMTP(t *testing.T) {
	if c, err := Load(env(minimal())); err != nil || c.SMTP.Enabled() {
		t.Fatalf("email enabled by default: %+v, %v", c.SMTP, err)
	}
	vars := minimal()
	vars["SMTP_HOST"], vars["SMTP_PORT"], vars["SMTP_USERNAME"], vars["SMTP_PASSWORD"] = "sandbox.smtp.mailtrap.io", "2525", "u", "p"
	vars["MAIL_FROM"] = "Galerie <galerie@example.com>"
	c, err := Load(env(vars))
	if err != nil || !c.SMTP.Enabled() || c.SMTP.Port != 2525 || c.SMTP.From != "Galerie <galerie@example.com>" {
		t.Fatalf("%+v, %v", c.SMTP, err)
	}
	for name, change := range map[string]map[string]string{
		"without sender":     {"MAIL_FROM": ""},
		"without a server":   {"SMTP_HOST": ""},
		"password alone":     {"SMTP_USERNAME": ""},
		"invalid port":       {"SMTP_PORT": "smtp"},
		"unknown encryption": {"SMTP_TLS": "ssl"},
	} {
		v := map[string]string{}
		for k, x := range vars {
			v[k] = x
		}
		for k, x := range change {
			v[k] = x
		}
		if _, err := Load(env(v)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAI(t *testing.T) {
	load := func(change map[string]string) (AI, error) {
		vars := minimal()
		for k, v := range change {
			vars[k] = v
		}
		c, err := Load(env(vars))
		return c.AI, err
	}
	for name, c := range map[string]struct {
		vars map[string]string
		want AI
		on   bool
	}{
		"nothing set": {nil, AI{}, false},
		"key alone":   {map[string]string{"GRAPHORAMA_AI_KEY": "k"}, AI{Key: "k"}, true},
		"local model": {map[string]string{"GRAPHORAMA_AI_URL": "http://localhost:11434/v1", "GRAPHORAMA_AI_MODEL": "m", "GRAPHORAMA_AI_TIMEOUT": "45s"},
			AI{URL: "http://localhost:11434/v1", Model: "m", Timeout: 45 * time.Second}, true},
		"turned off": {map[string]string{"GRAPHORAMA_AI": "off", "GRAPHORAMA_AI_KEY": "k"}, AI{}, false},
	} {
		if got, err := load(c.vars); err != nil || got != c.want || got.Enabled() != c.on {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for name, vars := range map[string]map[string]string{
		"model alone":      {"GRAPHORAMA_AI_MODEL": "m"},
		"timeout alone":    {"GRAPHORAMA_AI_TIMEOUT": "5s"},
		"unreadable":       {"GRAPHORAMA_AI_KEY": "k", "GRAPHORAMA_AI_TIMEOUT": "soon"},
		"longer than 50 s": {"GRAPHORAMA_AI_KEY": "k", "GRAPHORAMA_AI_TIMEOUT": "2m"},
	} {
		if _, err := load(vars); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBasePath(t *testing.T) {
	for _, tc := range []struct {
		base, want, publicURL string
		ok                    bool
	}{
		{"", "", "", true},
		{"/gallery", "/gallery", "", true},
		{"/gallery/", "/gallery", "", true},
		{"/photos/alex-2026", "/photos/alex-2026", "", true},
		{"gallery", "", "", false},
		{"/Galerie", "", "", false},
		{"/a b", "", "", false},
		{"/../x", "", "", false},
		{"//evil.fr", "", "", false},
		// The subfolder is set with BASE_PATH, never in PUBLIC_BASE_URL.
		{"", "", "https://photos.example.com/gallery", false},
		{"", "", "https://photos.example.com/?x=1", false},
		{"/gallery", "/gallery", "https://photos.example.com/", true},
	} {
		vars := minimal()
		vars["BASE_PATH"] = tc.base
		if tc.publicURL != "" {
			vars["PUBLIC_BASE_URL"] = tc.publicURL
		}
		c, err := Load(env(vars))
		if tc.ok != (err == nil) || (tc.ok && c.BasePath != tc.want) {
			t.Errorf("BASE_PATH=%q PUBLIC_BASE_URL=%q: %q, %v", tc.base, tc.publicURL, c.BasePath, err)
		}
	}
}

func TestSecretsKey(t *testing.T) {
	for value, ok := range map[string]bool{"": true, strings.Repeat("a1", 16): true, "short": false, "change-me-change-me-change-me-change-me": false} {
		got, err := SecretsKey(func(string) (string, bool) { return value, true })
		if (err == nil) != ok || (ok && got != value) {
			t.Errorf("%q: %q, %v", value, got, err)
		}
	}
}
