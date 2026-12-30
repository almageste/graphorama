package apiclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/adapters/apiclient"
	"github.com/almageste/graphorama/internal/adapters/localfs"
	"github.com/almageste/graphorama/internal/adapters/markdown"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/contracttest"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/internal/web"
	"github.com/almageste/graphorama/themes"
)

const secret = "0123456789abcdef0123456789abcdef"

// server starts a real HTTP server (admin API, local storage with direct upload) and returns its
// address and a valid token.
func server(t *testing.T) (string, string) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	clock := memory.NewClock(at)
	ids := &memory.IDGenerator{}
	portfolios := &memory.PortfolioRepository{}
	p, err := domain.NewPortfolio("p1", "alex", "Photos d'Alex", nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := portfolios.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	g := memory.NewGallery()
	_ = g.Products.Save(ctx, domain.Product{ID: "pr1", PortfolioID: "p1", Kind: domain.ProductPrint, Label: "Tirage A4",
		PriceCents: 4000, Currency: "EUR", Active: true})
	tokens := memory.NewAPITokenRepository()
	_, token, err := app.CreateAPIToken{Tokens: tokens, IDs: ids, Clock: clock}.Execute(ctx, "p1", "CLI")
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewUnstartedServer(nil)
	srv.Start()
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	pub, err := localfs.NewPublicStore(filepath.Join(dir, "web"), srv.URL+"/media")
	if err != nil {
		t.Fatal(err)
	}
	// The real clock: upload URLs expire relative to the server's time.
	if pub, err = pub.EnableUploads(srv.URL+"/uploads", secret, realClock{}); err != nil {
		t.Fatal(err)
	}
	priv, err := localfs.NewPrivateStore(filepath.Join(dir, "print"), srv.URL+"/files", secret, realClock{})
	if err != nil {
		t.Fatal(err)
	}
	if priv, err = priv.EnableUploads(srv.URL + "/uploads"); err != nil {
		t.Fatal(err)
	}
	gallery := app.Gallery{Photos: g.Photos, Series: g.Series, Tags: g.Tags}
	suggestions := &memory.TagSuggestionRepository{Photos: g.Photos}
	h, err := web.NewHandler(web.Options{
		Theme: themes.Default(), Portfolios: app.ResolvePortfolio{Portfolios: portfolios}, Gallery: gallery,
		Images: pub, PublicFiles: pub, PrivateFiles: priv, Markdown: markdown.New(), PublicBaseURL: srv.URL,
		Uploads: map[string]web.UploadReceiver{"web": pub, "print": priv},
		API: &web.API{
			Authenticate: app.AuthenticateAPIToken{Tokens: tokens, Clock: clock},
			Presign:      app.PresignUpload{Web: pub, Print: priv, IDs: ids, Photos: gallery.Photos},
			Publish:      app.PublishPhoto{Gallery: gallery, Products: g.Products, WebFiles: pub, PrintFiles: priv, IDs: ids, Clock: clock, Sources: g.Sources},
			List:         app.ListPhotos{Gallery: gallery},
			Find:         app.FindPhoto{Gallery: gallery},
			Update:       app.UpdatePhoto{Gallery: gallery, IDs: ids, Clock: clock},
			Delete:       app.DeletePhoto{Photos: g.Photos, WebFiles: pub, PrintFiles: priv},
			Vocabulary:   app.ListVocabulary{Tags: g.Tags},
			Sources:      &app.Sources{Gallery: gallery, Sources: g.Sources, Clock: clock},
			Suggestions:  app.RecordSuggestions{Gallery: gallery, Suggestions: suggestions, IDs: ids, Clock: clock},
			ListSuggest:  app.ListSuggestions{Suggestions: suggestions},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	return srv.URL, token
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func TestContract(t *testing.T) {
	contracttest.GalleryClient(t, func(t *testing.T) app.GalleryClient {
		url, token := server(t)
		c, err := apiclient.New(url, token, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	})
}

func TestRefusesBadToken(t *testing.T) {
	url, token := server(t)
	ctx := context.Background()
	other := "gra_" + token[len(token)-43:len(token)-1] + "A"
	if other == token {
		other = "gra_" + token[len(token)-43:len(token)-1] + "B"
	}
	c, err := apiclient.New(url, other, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Portfolio(ctx); !errors.Is(err, app.ErrUnauthorized) {
		t.Errorf("unknown token: %v", err)
	}
	if _, err := apiclient.New(url, "not-a-token", nil); !errors.Is(err, app.ErrUnauthorized) {
		t.Errorf("malformed token: %v", err)
	}
}

func TestRequiresHTTPSOutsideLocalhost(t *testing.T) {
	token := "gra_" + "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ"
	for _, tc := range []struct {
		url string
		ok  bool
	}{
		{"https://photos.example", true},
		{"http://localhost:8080", true},
		{"http://127.0.0.1:3000/", true},
		{"http://photos.example", false},
		{"ftp://photos.example", false},
		{"photos.example", false},
	} {
		_, err := apiclient.New(tc.url, token, nil)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.url, err)
		}
	}
}

// A redirect from https to http, on the same host, must not carry the token (S-04): Go's HTTP
// client would otherwise send the Authorization header again in clear text.
func TestDoesNotFollowRedirectsWithToken(t *testing.T) {
	leaked := make(chan string, 1)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case leaked <- r.Header.Get("Authorization"):
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusFound)
	}))
	defer tls.Close()

	c, err := apiclient.New(tls.URL, "gra_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ", tls.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Portfolio(context.Background()); err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Errorf("redirect followed or badly reported: %v", err)
	}
	select {
	case got := <-leaked:
		t.Errorf("the request followed the redirect in clear text (Authorization: %q)", got)
	default:
	}
}

func TestUploadRefusesPlainHTTPElsewhere(t *testing.T) {
	c, err := apiclient.New("https://photos.example", "gra_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ", http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	err = c.Upload(context.Background(), app.SignedUpload{URL: "http://evil.example/x", Method: "PUT"}, []byte("x"))
	if !errors.Is(err, app.ErrInvalidUpload) {
		t.Errorf("clear text upload accepted: %v", err)
	}
}

// Too many requests: the client waits as long as the server asks, then goes on.
func TestClientWaitsForABusyServer(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if calls%2 == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.Method == http.MethodPut && len(body) == 0 {
			t.Error("empty body on the second try")
		}
		_, _ = w.Write([]byte(`{"masters": []}`))
	}))
	defer srv.Close()
	c, err := apiclient.New(srv.URL, "gra_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ", nil)
	if err != nil {
		t.Fatal(err)
	}
	waits := 0
	c.OnWait = func(time.Duration) { waits++ }
	if _, err := c.Masters(t.Context()); err != nil {
		t.Error(err)
	}
	if err := c.SaveMaster(t.Context(), "id", "Disk"); err != nil {
		t.Error(err)
	}
	if err := c.Upload(t.Context(), app.SignedUpload{Method: http.MethodPut, URL: srv.URL}, []byte("image")); err != nil {
		t.Error(err)
	}
	if waits != 3 {
		t.Errorf("%d waits", waits)
	}
}
