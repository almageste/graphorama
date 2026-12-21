// Command graphorama-server: composition root (SPEC §6). It is the only place that picks the
// adapters from the configuration.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/almageste/graphorama/internal/adapters/argon2id"
	"github.com/almageste/graphorama/internal/adapters/localfs"
	"github.com/almageste/graphorama/internal/adapters/logmail"
	"github.com/almageste/graphorama/internal/adapters/markdown"
	"github.com/almageste/graphorama/internal/adapters/postgres"
	"github.com/almageste/graphorama/internal/adapters/s3store"
	"github.com/almageste/graphorama/internal/adapters/smtp"
	"github.com/almageste/graphorama/internal/adapters/stripe"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/demo"
	"github.com/almageste/graphorama/internal/web"
	"github.com/almageste/graphorama/themes"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "query /healthz on the local server and exit with 0 if it answers 200 (for the Docker HEALTHCHECK)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), `Usage:
  graphorama-server                 start the server
  graphorama-server -healthcheck    check the local server (Docker HEALTHCHECK)
  graphorama-server token create [-portfolio <slug>] <label>
                                    create an API token for the CLI (shown only once)
  graphorama-server token list [-portfolio <slug>]
  graphorama-server token revoke [-portfolio <slug>] <id>
  graphorama-server user create [-portfolio <slug>] [-role portfolio_admin|instance_admin] [-password-stdin] <email>
                                    create a web admin account (password and TOTP code shown once)
  graphorama-server user reset <email>
                                    new password and new TOTP code (lost phone…)
  graphorama-server user list [-portfolio <slug>]
  graphorama-server user delete <email>`)
	}
	flag.Parse()
	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	lookup, err := config.WithDotEnv(os.LookupEnv, ".env")
	if err == nil && (flag.Arg(0) == "token" || flag.Arg(0) == "user") {
		if flag.Arg(0) == "token" {
			err = runToken(ctx, lookup, flag.Args()[1:])
		} else {
			err = runUser(ctx, lookup, flag.Args()[1:], os.Stdin, os.Stdout)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if err == nil {
		err = run(ctx, logger, lookup)
	}
	if err != nil {
		logger.Error("stopped on an error", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, lookup config.Lookup) error {
	cfg, err := config.Load(lookup)
	if err != nil {
		return err
	}

	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.MigrateOnStart {
		applied, err := postgres.Migrate(ctx, pool)
		if err != nil {
			return err
		}
		logger.Info("migrations", "applied", applied)
	}

	clock := system.Clock{}
	ids := system.UUIDGenerator{}
	portfolios := postgres.PortfolioRepository{Pool: pool}
	gallery := app.Gallery{
		Photos: postgres.PhotoRepository{Pool: pool},
		Series: postgres.SeriesRepository{Pool: pool},
		Tags:   postgres.TagRepository{Pool: pool},
	}
	probes := []app.HealthProbe{postgres.HealthProbe{Pool: pool}}
	theme, themeCache := themes.Default(), "public, max-age=3600"
	if cfg.ThemeDir != "" {
		if theme, err = themes.Overlay(cfg.ThemeDir, theme); err != nil {
			return err
		}
		// Theme on disk: the browser revalidates, so a change shows on reload.
		themeCache = "no-cache"
		logger.Info("custom theme", "folder", cfg.ThemeDir)
	}
	var extraThemes map[string]fs.FS
	if cfg.ThemesDir != "" {
		if extraThemes, err = themes.Dir(cfg.ThemesDir, theme); err != nil {
			return err
		}
		themeCache = "no-cache"
		logger.Info("available themes", "folder", cfg.ThemesDir, "count", len(extraThemes))
	}
	webOpts := web.Options{
		Logger:        logger,
		Theme:         theme,
		Themes:        extraThemes,
		ThemeCache:    themeCache,
		Portfolios:    app.ResolvePortfolio{Portfolios: portfolios},
		Gallery:       gallery,
		Markdown:      markdown.New(),
		HTTPS:         strings.HasPrefix(cfg.PublicBaseURL, "https://"),
		PublicBaseURL: cfg.PublicBaseURL,
		BasePath:      cfg.BasePath,
	}

	// Address of the gallery, subfolder included (F-54): base of the files served by the site.
	siteURL := cfg.PublicBaseURL + cfg.BasePath

	// Storage: local disk (the minimum) or S3. The PrivateFileStore port will serve orders (J4).
	// The two locations have distinct types: swapping them does not compile (S-01).
	var publicFiles app.PublicUploadTarget
	var privateFiles app.PrivateUploadTarget
	switch cfg.Storage {
	case config.StorageLocal:
		pub, err := localfs.NewPublicStore(filepath.Join(cfg.Local.Dir, "web"), siteURL+"/media")
		if err != nil {
			return err
		}
		defer pub.Close()
		if pub, err = pub.EnableUploads(siteURL+"/uploads", cfg.Local.SigningSecret, clock); err != nil {
			return err
		}
		priv, err := localfs.NewPrivateStore(filepath.Join(cfg.Local.Dir, "print"), siteURL+"/files", cfg.Local.SigningSecret, clock)
		if err != nil {
			return err
		}
		defer priv.Close()
		if priv, err = priv.EnableUploads(siteURL + "/uploads"); err != nil {
			return err
		}
		publicFiles, privateFiles = pub, priv
		webOpts.PublicFiles, webOpts.PrivateFiles = pub, priv
		webOpts.Uploads = map[string]web.UploadReceiver{"web": pub, "print": priv}
	case config.StorageS3:
		client := s3store.NewClient(s3store.Options{
			Endpoint: cfg.S3.Endpoint, Region: cfg.S3.Region,
			AccessKeyID: cfg.S3.AccessKeyID, SecretAccessKey: cfg.S3.SecretAccessKey,
			UsePathStyle: cfg.S3.ForcePathStyle,
		})
		publicFiles = s3store.NewPublicStore(client, cfg.S3.BucketWeb, cfg.S3.PublicBaseURL)
		privateFiles = s3store.NewPrivateStore(client, cfg.S3.BucketPrint)
		probes = append(probes,
			s3store.HealthProbe{ProbeName: "storage-web", Client: client, Bucket: cfg.S3.BucketWeb},
			s3store.HealthProbe{ProbeName: "storage-print", Client: client, Bucket: cfg.S3.BucketPrint},
		)
	}
	webOpts.Images = publicFiles

	// Email (F-41, F-42): optional; without an SMTP server, emails go to the log.
	var mailer app.Mailer = logmail.Mailer{Logger: logger}
	mailName := "log"
	if cfg.SMTP.Enabled() {
		m, err := smtp.New(smtp.Options{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Security: smtp.Security(cfg.SMTP.TLS),
			Username: cfg.SMTP.Username, Password: cfg.SMTP.Password, From: cfg.SMTP.From})
		if err != nil {
			return err
		}
		mailer, mailName = m, "smtp "+cfg.SMTP.Host
	}

	// Payment (F-40): optional; without it, prices are shown without an “Order” button.
	payment := "none"
	if cfg.Stripe.Enabled() {
		sp, err := stripe.New(stripe.Options{SecretKey: cfg.Stripe.SecretKey, WebhookSecret: cfg.Stripe.WebhookSecret,
			ShippingCountries: cfg.Stripe.ShippingCountries, APIBase: cfg.Stripe.APIURL})
		if err != nil {
			return err
		}
		orders := postgres.OrderRepository{Pool: pool}
		webOpts.Checkout = &app.StartCheckout{Photos: gallery.Photos, Images: publicFiles, Payments: sp, Holds: orders, Clock: clock}
		webOpts.Cart = &app.ShowCart{Photos: gallery.Photos}
		products := postgres.ProductRepository{Pool: pool}
		webOpts.PaymentWebhook = &web.PaymentWebhook{Path: "/webhooks/stripe", SignatureHeader: "Stripe-Signature",
			Record: app.RecordPayment{Payments: sp, Orders: orders, Photos: gallery.Photos, Products: products, IDs: ids, Clock: clock}}
		webOpts.Thanks = &app.ShowThanks{Orders: orders, Photos: gallery.Photos, Products: products, Payments: sp}
		mailTemplates, err := web.NewMailTemplates(theme)
		if err != nil {
			return err
		}
		webOpts.NotifyOrder = &app.NotifyOrder{Mailer: mailer, Templates: mailTemplates, Portfolios: portfolios,
			Users: postgres.UserRepository{Pool: pool}, Orders: orders, Photos: gallery.Photos, Products: products, Clock: clock}
		webOpts.PaymentBy, webOpts.CheckoutOrigin = "Stripe", sp.CheckoutOrigin()
		payment = "stripe"
		if sp.TestMode() {
			payment = "stripe (test mode)"
		}
		if cfg.Stripe.APIURL != "" {
			payment = "fake stripe " + cfg.Stripe.APIURL
		}
	}
	products := postgres.ProductRepository{Pool: pool}
	tokens := postgres.APITokenRepository{Pool: pool}
	suggestions := postgres.TagSuggestionRepository{Pool: pool}
	webOpts.API = &web.API{
		Authenticate: app.AuthenticateAPIToken{Tokens: tokens, Clock: clock},
		Presign:      app.PresignUpload{Web: publicFiles, Print: privateFiles, IDs: ids, Photos: gallery.Photos},
		Publish:      app.PublishPhoto{Gallery: gallery, Products: products, WebFiles: publicFiles, PrintFiles: privateFiles, IDs: ids, Clock: clock},
		List:         app.ListPhotos{Gallery: gallery},
		Find:         app.FindPhoto{Gallery: gallery},
		Update:       app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock},
		Delete:       app.DeletePhoto{Photos: gallery.Photos, WebFiles: publicFiles, PrintFiles: privateFiles},
		Vocabulary:   app.ListVocabulary{Tags: gallery.Tags},
		Suggestions:  app.RecordSuggestions{Gallery: gallery, Suggestions: suggestions, IDs: ids, Clock: clock},
		ListSuggest:  app.ListSuggestions{Suggestions: suggestions},
	}
	webOpts.Health = app.CheckHealth{Probes: probes}
	webOpts.BehindProxy = cfg.BehindProxy

	// Web admin (F-30, S-03): accounts created with “graphorama-server user create”.
	users := postgres.UserRepository{Pool: pool}
	sessions := postgres.AdminSessionRepository{Pool: pool}
	hasher := argon2id.New()
	webOpts.Admin = &web.Admin{
		Login:          app.Login{Users: users, Sessions: sessions, Throttle: postgres.LoginThrottle{Pool: pool}, Hasher: hasher, Clock: clock},
		Auth:           app.AuthenticateAdmin{Users: users, Sessions: sessions, Clock: clock},
		Logout:         app.Logout{Sessions: sessions},
		ChangePassword: app.ChangePassword{Users: users, Sessions: sessions, Hasher: hasher, Throttle: postgres.LoginThrottle{Pool: pool}, Clock: clock},
		BehindProxy:    cfg.BehindProxy,
		Photos: &web.AdminPhotos{
			List:   app.ListPhotos{Gallery: gallery},
			Find:   app.FindPhoto{Gallery: gallery},
			Update: app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock, Products: products},
			Delete: app.DeletePhoto{Photos: gallery.Photos, WebFiles: publicFiles, PrintFiles: privateFiles},
			Series: app.ListAllSeries{Series: gallery.Series},
		},
		Taxonomy: &app.Taxonomy{Gallery: gallery, IDs: ids, Suggestions: suggestions},
		Catalog:  &app.Catalog{Products: products, IDs: ids},
		Orders: &app.ManageOrders{Orders: postgres.OrderRepository{Pool: pool}, Photos: gallery.Photos, Products: products,
			PrintFiles: privateFiles, Clock: clock},
		Suggestions: &app.ReviewSuggestions{Gallery: gallery, Suggestions: suggestions, IDs: ids, Clock: clock},
		Settings:    &app.ManageSettings{Portfolios: portfolios},
		Tokens:      &app.APITokens{Tokens: tokens, IDs: ids, Clock: clock},
	}

	p, created, err := app.EnsureDefaultPortfolio{Portfolios: portfolios, IDs: ids, Clock: clock}.
		Execute(ctx, app.DefaultPortfolio{Slug: cfg.DefaultPortfolio.Slug, Name: cfg.DefaultPortfolio.Name, Hostnames: cfg.DefaultPortfolio.Hostnames})
	if err != nil {
		return fmt.Errorf("default portfolio: %w", err)
	}
	if created {
		logger.Info("default portfolio created", "slug", p.Slug)
	}
	if cfg.DemoContent {
		deps := demo.Deps{
			Portfolios: portfolios, Photos: gallery.Photos, Series: gallery.Series, Tags: gallery.Tags,
			Products: products, Files: publicFiles, PrintFiles: privateFiles, IDs: ids, Clock: clock,
			Orders: postgres.OrderRepository{Pool: pool},
		}
		count := 0
		if cfg.DemoDir != "" {
			count, err = demo.SeedFromDir(ctx, deps, p, os.DirFS(cfg.DemoDir))
		} else {
			var seeded bool
			if seeded, err = demo.Seed(ctx, deps, p); seeded {
				count = demo.PhotoCount
			}
		}
		if err != nil {
			return fmt.Errorf("demo content: %w", err)
		}
		if count > 0 {
			logger.Info("demo content created", "photos", count, "folder", cfg.DemoDir)
		} else {
			// Demo already in place: add what recent versions put in it.
			added, err := demo.Complete(ctx, deps, p)
			if err != nil {
				return fmt.Errorf("demo content: %w", err)
			}
			if added > 0 {
				logger.Info("demo content completed", "added", added)
			}
		}
	}

	// Tasks started after a response (order emails): awaited on shutdown.
	var tasks sync.WaitGroup
	webOpts.Background = func(task func()) { tasks.Go(task) }
	handler, err := web.NewHandler(webOpts)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	logger.Info("active integrations",
		"database", "postgresql",
		"storage", string(cfg.Storage),
		"payment", payment, "email", mailName, "lab", "none", "ai", "none",
	)

	errc := make(chan error, 1)
	go func() {
		logger.Info("server ready", "address", srv.Addr, "url", cfg.PublicBaseURL+cfg.BasePath)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { tasks.Wait(); close(done) }()
	select {
	case <-done:
	case <-shutdownCtx.Done():
		logger.Warn("stopped before all emails were sent: they will be retried at the next notification")
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// runHealthcheck serves the HEALTHCHECK of the image, which contains neither shell nor curl.
func runHealthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	if _, err := strconv.Atoi(port); err != nil {
		fmt.Fprintln(os.Stderr, "invalid PORT:", port)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthz:", resp.Status)
		return 1
	}
	return 0
}
