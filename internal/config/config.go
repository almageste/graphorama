// Package config reads and validates the configuration from environment variables (SPEC §5). A
// half-configured integration is an error: the server refuses to start and says what to fix.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Lookup reads an environment variable (os.LookupEnv in production).
type Lookup func(name string) (string, bool)

type StorageDriver string

const (
	StorageLocal StorageDriver = "local"
	StorageS3    StorageDriver = "s3"
)

// MinSigningSecretLength is the minimum length of FILE_SIGNING_SECRET and SECRETS_KEY.
const MinSigningSecretLength = 32

// DevSigningSecret is the development secret of compose.yaml. Known to everyone, it would allow
// forging uploads to the storage: it is only accepted for a gallery served to the local machine
// (S-07).
const DevSigningSecret = "dev-only-secret-change-me-0123456789abcdef"

type Config struct {
	Host          string
	Port          int
	PublicBaseURL string // public origin (scheme and host), without a path or trailing “/”
	// BasePath (BASE_PATH) is the subfolder where the gallery lives (“/gallery”), behind a reverse
	// proxy or on a shared domain (F-54); empty: at the root of the domain.
	BasePath       string
	DatabaseURL    string
	MigrateOnStart bool
	// ThemeDir is a custom theme folder, laid over the default theme (F-63).
	ThemeDir string
	// ThemesDir contains other themes, one subfolder per theme, which each portfolio can choose in
	// the admin (F-62, F-63).
	ThemesDir string
	// DemoContent fills an empty portfolio with demo photos.
	DemoContent bool
	// DemoDir is a demo folder (manifest.json + JPEG) used instead of the landscapes drawn by the
	// program when DemoContent is true.
	DemoDir string
	// DemoNotice shows on every public page that the site is a demonstration (F-91).
	DemoNotice bool

	// BehindProxy (BEHIND_PROXY): the server is behind the host's proxy, which adds the client
	// address to X-Forwarded-For (sign-in attempt limit, S-03).
	BehindProxy bool

	// SecretsKey (SECRETS_KEY) encrypts the secrets kept in the database (S-07); empty: they stay
	// readable by whoever reads the database.
	SecretsKey string
	// GelatoAPIURL (GELATO_API_URL) replaces the API of Gelato (fake Gelato, for tests only).
	GelatoAPIURL string

	DefaultPortfolio DefaultPortfolio

	Storage StorageDriver
	Local   Local
	S3      S3

	// Stripe is online payment (F-40); disabled if SecretKey is empty.
	Stripe Stripe
	// SMTP sends the order emails (F-41, F-42); disabled if Host is empty.
	SMTP SMTP
	// AI suggests tags for the photos uploaded from the admin (F-27, F-39); disabled if both URL and
	// Key are empty.
	AI AI

	// BackupDir (BACKUP_DIR) is the folder shared with the program of the machine that copies the
	// server outside it (F-69); empty: no copy is shown in the admin.
	BackupDir string
}

// AI configures the vision model that suggests tags. Same variables as the command line.
type AI struct {
	// URL is the address of an OpenAI-compatible API; empty: Scaleway Generative APIs.
	URL, Key, Model string
	// Timeout bounds the wait for a reply; 0: the default of the application.
	Timeout time.Duration
}

// Enabled reports whether an AI provider is configured: a key, or the address of a local model.
func (a AI) Enabled() bool { return a.Key != "" || a.URL != "" }

// MaxAITimeout keeps the wait under the time the server gives itself to answer a request (60 s).
const MaxAITimeout = 50 * time.Second

// SMTP configures email sending.
type SMTP struct {
	Host string
	// Port is 0 if SMTP_PORT is empty: the adapter chooses according to TLS (587 by default).
	Port               int
	TLS                string // starttls (default), tls or none
	Username, Password string
	// From is the sender (MAIL_FROM): “Name <address>” or “address”.
	From string
}

// Enabled reports whether an SMTP server is configured.
func (s SMTP) Enabled() bool { return s.Host != "" }

// Stripe configures payment through Stripe Checkout. The two secrets are the account of the server,
// for its first portfolio; the other settings also apply to the accounts of the portfolios (F-47).
type Stripe struct {
	SecretKey     string
	WebhookSecret string
	// ShippingCountries are the delivery countries offered (STRIPE_SHIPPING_COUNTRIES, FR by
	// default).
	ShippingCountries []string
	// APIURL replaces the Stripe API (local fake Stripe); empty in production.
	APIURL string
}

// Enabled reports whether online payment is configured.
func (s Stripe) Enabled() bool { return s.SecretKey != "" }

type DefaultPortfolio struct {
	Slug      string
	Name      string
	Hostnames []string
}

type Local struct {
	Dir           string
	SigningSecret string
}

type S3 struct {
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	BucketWeb       string
	BucketPrint     string
	PublicBaseURL   string
	ForcePathStyle  bool
}

// Addr returns the listening address.
func (c Config) Addr() string { return c.Host + ":" + strconv.Itoa(c.Port) }

var s3Vars = []string{
	"S3_ENDPOINT", "S3_REGION", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY",
	"S3_BUCKET_WEB", "S3_BUCKET_PRINT", "S3_PUBLIC_BASE_URL", "S3_FORCE_PATH_STYLE",
}

// Load reads the configuration. An empty variable is treated as missing. All errors are returned
// together.
func Load(lookup Lookup) (Config, error) {
	get := func(name string) string {
		v, _ := lookup(name)
		return strings.TrimSpace(v)
	}
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	c := Config{
		Host:        orDefault(get("HOST"), "0.0.0.0"),
		DatabaseURL: get("DATABASE_URL"),
		DefaultPortfolio: DefaultPortfolio{
			Slug:      orDefault(get("DEFAULT_PORTFOLIO_SLUG"), "portfolio"),
			Name:      orDefault(get("DEFAULT_PORTFOLIO_NAME"), "My portfolio · Photographs"),
			Hostnames: splitList(get("DEFAULT_PORTFOLIO_HOSTNAMES")),
		},
	}

	c.Port = 3000
	if v := get("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			fail("PORT must be an integer between 1 and 65535 (got %q)", v)
		} else {
			c.Port = p
		}
	}

	if c.DatabaseURL == "" {
		fail("DATABASE_URL is required (for example postgres://graphorama:graphorama@localhost:5432/graphorama)")
	}

	c.MigrateOnStart = true
	if v := get("MIGRATE_ON_START"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			fail("MIGRATE_ON_START must be true or false (got %q)", v)
		}
		c.MigrateOnStart = b
	}

	c.ThemeDir = get("THEME_DIR")
	c.ThemesDir = get("THEMES_DIR")

	if v := get("DEMO_CONTENT"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			fail("DEMO_CONTENT must be true or false (got %q)", v)
		}
		c.DemoContent = b
	}
	c.DemoDir = get("DEMO_DIR")
	if v := get("DEMO_NOTICE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			fail("DEMO_NOTICE must be true or false (got %q)", v)
		}
		c.DemoNotice = b
	}

	if v := get("BEHIND_PROXY"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			fail("BEHIND_PROXY must be true or false (got %q)", v)
		}
		c.BehindProxy = b
	}

	c.PublicBaseURL = strings.TrimSuffix(orDefault(get("PUBLIC_BASE_URL"), "http://localhost:"+strconv.Itoa(c.Port)), "/")
	if !isHTTPURL(c.PublicBaseURL) {
		fail("PUBLIC_BASE_URL must be an http(s) URL (got %q)", c.PublicBaseURL)
	} else if u, _ := url.Parse(c.PublicBaseURL); u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		fail("PUBLIC_BASE_URL only gives the scheme and the host name (got %q): set a subfolder with BASE_PATH", c.PublicBaseURL)
	}

	c.BasePath = strings.TrimSuffix(get("BASE_PATH"), "/")
	if c.BasePath != "" && !basePathPattern.MatchString(c.BasePath) {
		fail("BASE_PATH must be a path such as /gallery: “/” then lowercase letters, digits, “-” or “_”, possibly several folders (got %q)", get("BASE_PATH"))
	}

	secretsKey, err := SecretsKey(lookup)
	if err != nil {
		errs = append(errs, err)
	}
	c.SecretsKey = secretsKey

	switch driver := StorageDriver(orDefault(get("STORAGE_DRIVER"), string(StorageLocal))); driver {
	case StorageLocal:
		c.Storage = StorageLocal
		c.Local = Local{Dir: orDefault(get("LOCAL_STORAGE_DIR"), "./data"), SigningSecret: get("FILE_SIGNING_SECRET")}
		if len(c.Local.SigningSecret) < MinSigningSecretLength {
			fail("FILE_SIGNING_SECRET must be at least %d characters long with local storage (generate it with: openssl rand -hex 32)", MinSigningSecretLength)
		} else if isPlaceholderSecret(c.Local.SigningSecret) && !isLocalURL(c.PublicBaseURL) {
			fail("FILE_SIGNING_SECRET is an example value, known to everyone: it is only for local use (PUBLIC_BASE_URL on localhost). Generate a secret with: openssl rand -hex 32")
		}
		var stray []string
		for _, name := range s3Vars {
			if get(name) != "" {
				stray = append(stray, name)
			}
		}
		if len(stray) > 0 {
			fail("%s set while STORAGE_DRIVER=local: switch to STORAGE_DRIVER=s3 or remove these variables", strings.Join(stray, ", "))
		}
	case StorageS3:
		c.Storage = StorageS3
		c.S3 = S3{
			Endpoint:        get("S3_ENDPOINT"),
			Region:          get("S3_REGION"),
			AccessKeyID:     get("S3_ACCESS_KEY_ID"),
			SecretAccessKey: get("S3_SECRET_ACCESS_KEY"),
			BucketWeb:       get("S3_BUCKET_WEB"),
			BucketPrint:     get("S3_BUCKET_PRINT"),
			PublicBaseURL:   strings.TrimSuffix(get("S3_PUBLIC_BASE_URL"), "/"),
		}
		required := map[string]string{
			"S3_REGION": c.S3.Region, "S3_ACCESS_KEY_ID": c.S3.AccessKeyID,
			"S3_SECRET_ACCESS_KEY": c.S3.SecretAccessKey, "S3_BUCKET_WEB": c.S3.BucketWeb,
			"S3_BUCKET_PRINT": c.S3.BucketPrint, "S3_PUBLIC_BASE_URL": c.S3.PublicBaseURL,
		}
		var missing []string
		for _, name := range s3Vars {
			if v, ok := required[name]; ok && v == "" {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			fail("STORAGE_DRIVER=s3 also requires: %s", strings.Join(missing, ", "))
		}
		if c.S3.Endpoint != "" && !isHTTPURL(c.S3.Endpoint) {
			fail("S3_ENDPOINT must be an http(s) URL (got %q)", c.S3.Endpoint)
		}
		if c.S3.PublicBaseURL != "" && !isHTTPURL(c.S3.PublicBaseURL) {
			fail("S3_PUBLIC_BASE_URL must be an http(s) URL (got %q)", c.S3.PublicBaseURL)
		}
		if c.S3.BucketWeb != "" && c.S3.BucketWeb == c.S3.BucketPrint {
			fail("S3_BUCKET_WEB and S3_BUCKET_PRINT must be two different buckets: the first is public, the second private")
		}
		if v := get("S3_FORCE_PATH_STYLE"); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				fail("S3_FORCE_PATH_STYLE must be true or false (got %q)", v)
			}
			c.S3.ForcePathStyle = b
		}
		if get("FILE_SIGNING_SECRET") != "" || get("LOCAL_STORAGE_DIR") != "" {
			fail("FILE_SIGNING_SECRET and LOCAL_STORAGE_DIR are only for local storage: remove them with STORAGE_DRIVER=s3")
		}
	default:
		fail("STORAGE_DRIVER must be local or s3 (got %q)", driver)
	}

	c.Stripe = Stripe{
		SecretKey: get("STRIPE_SECRET_KEY"), WebhookSecret: get("STRIPE_WEBHOOK_SECRET"),
		ShippingCountries: splitList(get("STRIPE_SHIPPING_COUNTRIES")), APIURL: get("STRIPE_API_URL"),
	}
	switch {
	case c.Stripe.SecretKey == "" && (c.Stripe.WebhookSecret != ""):
		fail("STRIPE_WEBHOOK_SECRET requires STRIPE_SECRET_KEY: set it or remove both")
	case c.Stripe.SecretKey != "" && c.Stripe.WebhookSecret == "":
		fail("STRIPE_SECRET_KEY also requires STRIPE_WEBHOOK_SECRET (whsec_…, given by Stripe when the webhook is created): without it, no order would be recorded")
	case strings.HasPrefix(c.Stripe.SecretKey, "sk_live_") || strings.HasPrefix(c.Stripe.SecretKey, "rk_live_"):
		if !strings.HasPrefix(c.PublicBaseURL, "https://") {
			fail("a live Stripe key (sk_live_…) requires an https site (PUBLIC_BASE_URL)")
		}
		if c.Stripe.APIURL != "" {
			fail("STRIPE_API_URL is only for testing: remove it with a live Stripe key")
		}
	}

	c.GelatoAPIURL = get("GELATO_API_URL")

	c.SMTP = SMTP{Host: get("SMTP_HOST"), TLS: get("SMTP_TLS"), Username: get("SMTP_USERNAME"), Password: get("SMTP_PASSWORD"), From: get("MAIL_FROM")}
	if v := get("SMTP_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			fail("SMTP_PORT must be an integer between 1 and 65535 (got %q)", v)
		}
		c.SMTP.Port = p
	}
	switch {
	case c.SMTP.Host == "" && (c.SMTP.Port != 0 || c.SMTP.TLS != "" || c.SMTP.Username != "" || c.SMTP.Password != "" || c.SMTP.From != ""):
		fail("SMTP_PORT, SMTP_TLS, SMTP_USERNAME, SMTP_PASSWORD and MAIL_FROM require SMTP_HOST: set it or remove them")
	case c.SMTP.Host != "" && c.SMTP.From == "":
		fail("SMTP_HOST also requires MAIL_FROM, the sender of the emails (for example “Lou's gallery <gallery@example.com>”)")
	case c.SMTP.Host != "" && (c.SMTP.Username == "") != (c.SMTP.Password == ""):
		fail("SMTP_USERNAME and SMTP_PASSWORD go together")
	}
	if c.SMTP.TLS != "" && c.SMTP.TLS != "starttls" && c.SMTP.TLS != "tls" && c.SMTP.TLS != "none" {
		fail("SMTP_TLS must be starttls, tls or none (got %q)", c.SMTP.TLS)
	}

	c.BackupDir = get("BACKUP_DIR")

	if !strings.EqualFold(get("GRAPHORAMA_AI"), "off") {
		c.AI = AI{URL: get("GRAPHORAMA_AI_URL"), Key: get("GRAPHORAMA_AI_KEY"), Model: get("GRAPHORAMA_AI_MODEL")}
		if v := get("GRAPHORAMA_AI_TIMEOUT"); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 || d > MaxAITimeout {
				fail("GRAPHORAMA_AI_TIMEOUT must be a duration of at most %s, for example 20s (got %q)", MaxAITimeout, v)
			}
			c.AI.Timeout = d
		}
		if !c.AI.Enabled() && (c.AI.Model != "" || c.AI.Timeout != 0) {
			fail("GRAPHORAMA_AI_MODEL and GRAPHORAMA_AI_TIMEOUT require GRAPHORAMA_AI_KEY (or GRAPHORAMA_AI_URL for a local model): set it or remove them")
		}
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return c, nil
}

// SecretsKey reads SECRETS_KEY, which the commands on the accounts need without the rest of the
// configuration. Empty if it is not set.
func SecretsKey(lookup Lookup) (string, error) {
	v, _ := lookup("SECRETS_KEY")
	if v = strings.TrimSpace(v); v != "" && (len(v) < MinSigningSecretLength || isPlaceholderSecret(v)) {
		return "", fmt.Errorf("SECRETS_KEY must be a random value of at least %d characters (generate it with: openssl rand -hex 32), or empty", MinSigningSecretLength)
	}
	return v, nil
}

// isPlaceholderSecret recognizes the secret of compose.yaml and any “change me” value.
func isPlaceholderSecret(s string) bool {
	return s == DevSigningSecret || strings.Contains(strings.ToLower(s), "change-me")
}

// isLocalURL reports whether the URL points to the local machine: localhost, *.localhost or a
// loopback address (127.0.0.0/8, ::1).
func isLocalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// basePathPattern only allows a simple path, without any character to escape: it is copied as is
// into links, redirects and the Path attribute of cookies.
var basePathPattern = regexp.MustCompile(`^(/[a-z0-9_-]+)+$`)

func isHTTPURL(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
