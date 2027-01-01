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
	"github.com/almageste/graphorama/internal/adapters/backupdir"
	"github.com/almageste/graphorama/internal/adapters/gelato"
	"github.com/almageste/graphorama/internal/adapters/imaging"
	"github.com/almageste/graphorama/internal/adapters/localfs"
	"github.com/almageste/graphorama/internal/adapters/logmail"
	"github.com/almageste/graphorama/internal/adapters/markdown"
	"github.com/almageste/graphorama/internal/adapters/openai"
	"github.com/almageste/graphorama/internal/adapters/pdf"
	"github.com/almageste/graphorama/internal/adapters/postgres"
	"github.com/almageste/graphorama/internal/adapters/qrcode"
	"github.com/almageste/graphorama/internal/adapters/s3store"
	"github.com/almageste/graphorama/internal/adapters/smtp"
	"github.com/almageste/graphorama/internal/adapters/stripe"
	"github.com/almageste/graphorama/internal/adapters/system"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/config"
	"github.com/almageste/graphorama/internal/demo"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/internal/web"
	"github.com/almageste/graphorama/themes"
)

// version is the number of the release, set when the image is built.
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "show the version and exit")
	healthcheck := flag.Bool("healthcheck", false, "query /healthz on the local server and exit with 0 if it answers 200 (for the Docker HEALTHCHECK)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), `Usage:
  graphorama-server                 start the server
  graphorama-server -healthcheck    check the local server (Docker HEALTHCHECK)
  graphorama-server init -name <site name> -email <address> [-language en|fr] [-hostname <domain>]
                                    prepare a new instance: first site and first account (secrets shown once)
  graphorama-server portfolio create -name <site name> -hostname <domain> -email <address> [-language en|fr] [-slug <identifier>]
                                    add a site to this instance, with its domain name and its account
  graphorama-server portfolio domain <slug> <domain> [<other domain>...]
                                    replace the domain names of a site
  graphorama-server portfolio list
  graphorama-server token create [-portfolio <slug>] <label>
                                    create an API token for the CLI (shown only once)
  graphorama-server token list [-portfolio <slug>]
  graphorama-server token revoke [-portfolio <slug>] <id>
  graphorama-server user create [-portfolio <slug>] [-role portfolio_admin|instance_admin] [-password-stdin] <email>
                                    create a web admin account (password and TOTP code shown once)
  graphorama-server user unlock [-new-password] <email>
  graphorama-server user reset <email>
                                    new password and new TOTP code (lost phone…)
  graphorama-server user list [-portfolio <slug>]
  graphorama-server user revoke [-portfolio <slug>] <email>
                                    withdraw the access to one portfolio, the account stays
  graphorama-server user delete <email>
                                    delete the account from the whole instance`)
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("graphorama-server", version)
		return
	}
	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	lookup, err := config.WithDotEnv(os.LookupEnv, ".env")
	if err == nil && flag.NArg() > 0 {
		switch args := flag.Args()[1:]; flag.Arg(0) {
		case "init":
			err = runInit(ctx, lookup, args, os.Stdout)
		case "token":
			err = runToken(ctx, lookup, args)
		case "portfolio":
			err = runPortfolio(ctx, lookup, args, os.Stdout)
		case "user":
			err = runUser(ctx, lookup, args, os.Stdin, os.Stdout)
		default:
			err = fmt.Errorf("unknown command %q: init | portfolio | token | user, or no command to start the server", flag.Arg(0))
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

	users, err := openUsers(lookup, pool)
	if err != nil {
		return err
	}
	clock := system.Clock{}
	ids := system.UUIDGenerator{}
	portfolios := postgres.PortfolioRepository{Pool: pool}
	sealed, unreadable, err := app.SealTOTPSecrets{Users: users}.Execute(ctx)
	if err != nil {
		return fmt.Errorf("encryption of the secrets: %w", err)
	}
	if sealed > 0 {
		logger.Info("sign-in secrets encrypted", "accounts", sealed)
	}
	if len(unreadable) > 0 {
		logger.Error("sign-in secrets that cannot be read: put the former SECRETS_KEY back, or run “user reset” for each account", "accounts", unreadable)
	}
	gallery := app.Gallery{
		Photos:   postgres.PhotoRepository{Pool: pool},
		Series:   postgres.SeriesRepository{Pool: pool},
		Tags:     postgres.TagRepository{Pool: pool},
		Artists:  postgres.ArtistRepository{Pool: pool},
		Editions: postgres.EditionRepository{Pool: pool},
		Books:    postgres.BookRepository{Pool: pool},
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
		Logos:         postgres.LogoRepository{Pool: pool},
		Markdown:      markdown.New(),
		HTTPS:         strings.HasPrefix(cfg.PublicBaseURL, "https://"),
		PublicBaseURL: cfg.PublicBaseURL,
		BasePath:      cfg.BasePath,
		DemoNotice:    cfg.DemoNotice,
	}

	// Storage: local disk (the minimum) or S3. The PrivateFileStore port will serve orders (J4).
	// Local files are given as paths, without a host: each portfolio serves them on its domain name.
	// The two locations have distinct types: swapping them does not compile (S-01).
	var publicFiles app.PublicUploadTarget
	var privateFiles app.PrivateUploadTarget
	switch cfg.Storage {
	case config.StorageLocal:
		pub, err := localfs.NewPublicStore(filepath.Join(cfg.Local.Dir, "web"), cfg.BasePath+"/media")
		if err != nil {
			return err
		}
		defer pub.Close()
		if pub, err = pub.EnableUploads(cfg.BasePath+"/uploads", cfg.Local.SigningSecret, clock); err != nil {
			return err
		}
		priv, err := localfs.NewPrivateStore(filepath.Join(cfg.Local.Dir, "print"), cfg.BasePath+"/files", cfg.Local.SigningSecret, clock)
		if err != nil {
			return err
		}
		defer priv.Close()
		if priv, err = priv.EnableUploads(cfg.BasePath + "/uploads"); err != nil {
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
	mailTemplates, err := web.NewMailTemplates(theme)
	if err != nil {
		return err
	}

	// Payment (F-40, F-47): each portfolio has its own account, set in the admin. The one of the
	// environment is optional and only serves the first portfolio. Without an account, prices are
	// shown without an “Order” button.
	openStripe := func(secretKey, webhookSecret string) (*stripe.Provider, error) {
		return stripe.New(stripe.Options{SecretKey: secretKey, WebhookSecret: webhookSecret, VerifyOnly: secretKey == "",
			ShippingCountries: cfg.Stripe.ShippingCountries, APIBase: cfg.Stripe.APIURL})
	}
	// Checked even without an account: a wrong country or address shows at startup.
	if _, err := openStripe("", "whsec_check"); err != nil {
		return err
	}
	payment := "none"
	payments := app.SitePayments{Accounts: postgres.PaymentAccountRepository{Pool: pool}, Portfolios: portfolios, Box: users.Box, Clock: clock,
		Open: func(provider, secretKey, webhookSecret string) (app.PaymentProvider, error) {
			if provider != "stripe" {
				return nil, fmt.Errorf("unknown payment provider %q", provider)
			}
			return openStripe(secretKey, webhookSecret)
		}}
	if cfg.Stripe.Enabled() {
		sp, err := openStripe(cfg.Stripe.SecretKey, cfg.Stripe.WebhookSecret)
		if err != nil {
			return err
		}
		payments.Server = sp
		payment = "stripe"
		if sp.TestMode() {
			payment = "stripe (test mode)"
		}
		if cfg.Stripe.APIURL != "" {
			payment = "fake stripe " + cfg.Stripe.APIURL
		}
	}
	orders := postgres.OrderRepository{Pool: pool}
	products := postgres.ProductRepository{Pool: pool}
	shipping := postgres.ShippingGroupRepository{Pool: pool}
	webOpts.Checkout = &app.StartCheckout{Shipping: shipping, Photos: gallery.Photos, Books: gallery.Books, Editions: gallery.Editions, Images: publicFiles, Payments: payments, Holds: orders, Clock: clock, IDs: ids}
	webOpts.Cart = &app.ShowCart{Shipping: shipping, Photos: gallery.Photos, Books: gallery.Books, Editions: gallery.Editions, Payments: payments}
	webOpts.PaymentWebhook = &web.PaymentWebhook{Path: "/webhooks/stripe", SignatureHeader: "Stripe-Signature",
		Record: app.RecordPayment{Books: gallery.Books, Payments: payments, Orders: orders, Photos: gallery.Photos, Products: products, IDs: ids, Clock: clock, Editions: gallery.Editions, Artists: gallery.Artists}}
	webOpts.Thanks = &app.ShowThanks{Books: gallery.Books, Orders: orders, Photos: gallery.Photos, Products: products, Provider: "stripe"}
	webOpts.NotifyOrder = &app.NotifyOrder{Books: gallery.Books, Mailer: mailer, Templates: mailTemplates, Portfolios: portfolios,
		Users: users, Orders: orders, Photos: gallery.Photos, Products: products, Clock: clock}
	webOpts.PaymentBy, webOpts.CheckoutOrigin = "Stripe", stripe.CheckoutOrigin(cfg.Stripe.APIURL)
	// Automatic printing (F-43): each portfolio can connect its Gelato account in the admin. Without
	// one, its orders are sent to the lab by hand.
	openGelato := func(apiKey, webhookSecret string) (app.PrintProvider, error) {
		return gelato.New(gelato.Options{APIKey: apiKey, WebhookSecret: webhookSecret, APIBase: cfg.GelatoAPIURL})
	}
	if _, err := openGelato("check", ""); err != nil {
		return fmt.Errorf("GELATO_API_URL: %w", err)
	}
	lab := "gelato, per site"
	if cfg.GelatoAPIURL != "" {
		lab = "fake gelato " + cfg.GelatoAPIURL
	}
	printing := app.SitePrinting{Accounts: postgres.PrintAccountRepository{Pool: pool}, Box: users.Box, Lab: "gelato", Open: openGelato}
	webOpts.PrintOrder = &app.PrintOrder{Printing: printing, Records: postgres.PrintRecordRepository{Pool: pool}, Orders: orders,
		Portfolios: portfolios, Photos: gallery.Photos, Products: products, Books: gallery.Books, Artists: gallery.Artists, Users: users, PrintFiles: privateFiles, Clock: clock}
	webOpts.Track = &app.TrackOrder{Books: gallery.Books, Orders: orders, Photos: gallery.Photos, Records: postgres.PrintRecordRepository{Pool: pool}, Lab: printing.Lab}
	webOpts.PrintWebhook = &web.PrintWebhook{Path: "/webhooks/gelato", SignatureHeader: gelato.SignatureHeader}
	tokens := postgres.APITokenRepository{Pool: pool}
	suggestions := postgres.TagSuggestionRepository{Pool: pool}
	webOpts.API = &web.API{
		Authenticate: app.AuthenticateAPIToken{Tokens: tokens, Users: users, Clock: clock},
		Presign:      app.PresignUpload{Web: publicFiles, Print: privateFiles, IDs: ids, Photos: gallery.Photos},
		Publish:      app.PublishPhoto{Gallery: gallery, Products: products, WebFiles: publicFiles, PrintFiles: privateFiles, IDs: ids, Clock: clock, Sources: postgres.SourceRepository{Pool: pool}},
		List:         app.ListPhotos{Gallery: gallery},
		Find:         app.FindPhoto{Gallery: gallery},
		Update:       app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock},
		Delete:       app.DeletePhoto{Photos: gallery.Photos, WebFiles: publicFiles, PrintFiles: privateFiles},
		Vocabulary:   app.ListVocabulary{Tags: gallery.Tags},
		Suggestions:  app.RecordSuggestions{Gallery: gallery, Suggestions: suggestions, IDs: ids, Clock: clock},
		ListSuggest:  app.ListSuggestions{Suggestions: suggestions},
	}
	// AI (F-27, F-39): optional; without it, the upload page suggests no tag.
	aiName := "none"
	if cfg.AI.Enabled() {
		model, err := openai.New(openai.Options{BaseURL: cfg.AI.URL, APIKey: cfg.AI.Key, Model: cfg.AI.Model})
		if err != nil {
			return fmt.Errorf("invalid configuration (GRAPHORAMA_AI_…): %w", err)
		}
		webOpts.API.SuggestTags = &app.SuggestForPhoto{Suggest: app.SuggestTags{Suggester: model, Timeout: cfg.AI.Timeout}, Record: webOpts.API.Suggestions}
		aiName = "on"
	}
	sources := &app.Sources{Gallery: gallery, Sources: postgres.SourceRepository{Pool: pool}, Clock: clock}
	webOpts.API.Sources = sources
	webOpts.Health = app.CheckHealth{Probes: probes}
	webOpts.BehindProxy = cfg.BehindProxy

	// Web admin (F-30, S-03): accounts created with “graphorama-server user create”.
	sessions := postgres.AdminSessionRepository{Pool: pool}
	hasher := argon2id.New()
	login := app.Login{Users: users, Sessions: sessions, Throttle: postgres.LoginThrottle{Pool: pool}, Hasher: hasher, Clock: clock}
	webOpts.Admin = &web.Admin{
		Login:          login,
		Enroll:         app.EnrollTOTP{Login: login},
		Auth:           app.AuthenticateAdmin{Users: users, Sessions: sessions, Clock: clock},
		Logout:         app.Logout{Sessions: sessions},
		ChangePassword: app.ChangePassword{Users: users, Sessions: sessions, Hasher: hasher, Throttle: postgres.LoginThrottle{Pool: pool}, Clock: clock},
		QRCode:         qrcode.Path,
		NotifySignIn:   &app.NotifySignIn{Mailer: mailer, Templates: mailTemplates, Users: users, Clock: clock},
		BehindProxy:    cfg.BehindProxy,
		Photos: &web.AdminPhotos{
			List:   app.ListPhotos{Gallery: gallery},
			Find:   app.FindPhoto{Gallery: gallery},
			Update: app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock, Products: products},
			Delete: app.DeletePhoto{Photos: gallery.Photos, WebFiles: publicFiles, PrintFiles: privateFiles},
			Series: app.ListAllSeries{Series: gallery.Series},
		},
		Appearance: &app.EditAppearance{Portfolios: portfolios, Versions: postgres.AppearanceRepository{Pool: pool},
			Logos: postgres.LogoRepository{Pool: pool}, IDs: ids, Clock: clock},
		Taxonomy: &app.Taxonomy{Gallery: gallery, IDs: ids, Suggestions: suggestions},
		Catalog:  &app.Catalog{Products: products, Editions: gallery.Editions, Clock: clock, IDs: ids, CheckLab: printing.CheckProduct},
		Editions: &app.Editions{Editions: gallery.Editions, Artists: gallery.Artists, Photos: gallery.Photos, Orders: postgres.OrderRepository{Pool: pool}, IDs: ids, Clock: clock},
		Artists:  &app.Artists{Artists: gallery.Artists, IDs: ids},
		Sources:  sources,
		Books: &app.Books{Books: gallery.Books, WebFiles: publicFiles, PrintFiles: privateFiles,
			Inspector: pdf.Inspector{}, IDs: ids, Clock: clock, CheckLab: printing.CheckProduct},
		Shipping: &app.ShippingGroups{Groups: shipping, IDs: ids},
		Orders: &app.ManageOrders{Books: gallery.Books, Editions: gallery.Editions, Orders: orders, Photos: gallery.Photos, Products: products,
			PrintFiles: privateFiles, Clock: clock, Printing: webOpts.PrintOrder},
		Suggestions: &app.ReviewSuggestions{Gallery: gallery, Suggestions: suggestions, IDs: ids, Clock: clock},
		Settings:    &app.ManageSettings{Portfolios: portfolios},
		Printing: &web.AdminPrinting{
			Manage:  app.ManagePrintAccount{Printing: printing, Clock: clock},
			Confirm: app.ConfirmPassword{Hasher: hasher, Throttle: login.Throttle, Clock: clock},
		},
		Payment: &web.AdminPayment{
			Manage: app.ManagePaymentAccount{Payments: payments, IDs: ids, Connector: stripe.Connector{APIBase: cfg.Stripe.APIURL},
				WebhookBase: cfg.PublicBaseURL + cfg.BasePath + webOpts.PaymentWebhook.Path},
			Confirm: app.ConfirmPassword{Hasher: hasher, Throttle: login.Throttle, Clock: clock},
		},
		Tokens: &app.APITokens{Tokens: tokens, IDs: ids, Clock: clock},
	}

	// Web files made again from the private copies, for example with another watermark (F-93).
	webOpts.Admin.Redo = &app.RedoWebFiles{Photos: gallery.Photos, WebFiles: publicFiles, PrintFiles: privateFiles, Images: imaging.Processor{},
		IDs: ids, Clock: clock, Lifetime: ctx, Report: func(photo domain.PhotoID, err error) {
			logger.Error("web files not made again", "photo", photo, "err", err)
		}}

	// Copies outside the server (F-69): made by the machine, only requested and shown here.
	backup := "none"
	if cfg.BackupDir != "" {
		uc := &app.Backups{Runner: backupdir.Runner{Dir: cfg.BackupDir}, Clock: clock}
		webOpts.API.Backups, webOpts.Admin.Backups = uc, uc
		backup = "on"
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
			Orders: orders,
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
		"payment", payment, "email", mailName, "lab", lab, "ai", aiName, "backup", backup,
	)

	errc := make(chan error, 1)
	go func() {
		logger.Info("server ready", "version", version, "address", srv.Addr, "url", cfg.PublicBaseURL+cfg.BasePath)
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
		logger.Warn("stopped before the end of the background tasks: the emails not sent will be retried at the next notification")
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
