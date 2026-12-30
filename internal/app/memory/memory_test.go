package memory_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/contracttest"
	"github.com/almageste/graphorama/internal/domain"
)

func TestContracts(t *testing.T) {
	t.Run("PortfolioRepository", func(t *testing.T) {
		contracttest.PortfolioRepository(t, func(*testing.T) app.PortfolioRepository { return &memory.PortfolioRepository{} })
	})
	t.Run("PublicFileStore", func(t *testing.T) {
		contracttest.PublicFileStore(t, func(*testing.T) app.PublicFileStore { return &memory.PublicFileStore{} })
	})
	t.Run("PrivateFileStore", func(t *testing.T) {
		contracttest.PrivateFileStore(t, func(*testing.T) app.PrivateFileStore { return &memory.PrivateFileStore{} })
	})
	t.Run("UploadSigner", func(t *testing.T) {
		contracttest.UploadSigner(t, func(*testing.T) app.UploadSigner { return &memory.PublicFileStore{} })
	})
	t.Run("APITokenRepository", func(t *testing.T) {
		contracttest.APITokens(t, func(*testing.T) (app.APITokenRepository, domain.PortfolioID, domain.PortfolioID) {
			return memory.NewAPITokenRepository(), "a", "b"
		})
	})
	t.Run("Accounts", func(t *testing.T) {
		contracttest.Accounts(t, func(*testing.T) contracttest.AccountRepos {
			sessions := memory.NewAdminSessionRepository()
			users := memory.NewUserRepository()
			users.Sessions = sessions
			return contracttest.AccountRepos{Portfolios: &memory.PortfolioRepository{}, Users: users, Sessions: sessions, Throttle: memory.NewLoginThrottle(), Tokens: memory.NewAPITokenRepository()}
		})
	})
	t.Run("PasswordHasher", func(t *testing.T) { contracttest.PasswordHasher(t, memory.PasswordHasher{}) })
}

func TestGalleryContract(t *testing.T) {
	contracttest.Gallery(t, func(*testing.T) contracttest.GalleryRepos {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}
	})
}

func TestTagSuggestionsContract(t *testing.T) {
	contracttest.TagSuggestions(t, func(*testing.T) (contracttest.GalleryRepos, app.TagSuggestionRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists},
			&memory.TagSuggestionRepository{Photos: g.Photos}
	})
}

func TestClientContracts(t *testing.T) {
	t.Run("ArchiveStore", func(t *testing.T) {
		contracttest.ArchiveStore(t, func(*testing.T) app.ArchiveStore { return &memory.ArchiveStore{} })
	})
	t.Run("GalleryClient", func(t *testing.T) {
		contracttest.GalleryClient(t, func(t *testing.T) app.GalleryClient {
			at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
			p, err := domain.NewPortfolio("p1", "alex", "Photos d'Alex", nil, at)
			if err != nil {
				t.Fatal(err)
			}
			c := memory.NewGalleryClient(p, "https://alex.test", memory.NewClock(at))
			_ = c.Gallery.Products.Save(context.Background(), domain.Product{ID: "pr1", PortfolioID: "p1", Kind: domain.ProductPrint,
				Label: "Tirage A4", PriceCents: 4000, Currency: "EUR", Active: true})
			return c
		})
	})
}

func TestBackupRunnerContract(t *testing.T) {
	contracttest.BackupRunner(t, func(*testing.T) (app.BackupRunner, func(app.BackupState)) {
		r := &memory.BackupRunner{Clock: memory.NewClock(time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC))}
		return r, r.Set
	})
}

func TestTagSuggesterContract(t *testing.T) {
	contracttest.TagSuggester(t, func(_ *testing.T, b contracttest.SuggesterBehavior) app.TagSuggester {
		f := &memory.TagSuggester{Result: app.Suggestions{Provider: "fake", Model: "m", Tags: []app.SuggestedTag{
			{Label: "Lac", Confidence: 0.9}, {Label: "Brume", Confidence: 0.7}, {Label: "Aube", Confidence: 0.5}}}}
		switch b {
		case contracttest.SuggesterFails:
			f.Err = app.ErrSuggesterUnavailable
		case contracttest.SuggesterHangs:
			f.Delay = func(ctx context.Context) error {
				<-ctx.Done()
				return fmt.Errorf("%w: %v", app.ErrSuggesterUnavailable, ctx.Err())
			}
		}
		return f
	})
}

func TestAppearancesContract(t *testing.T) {
	contracttest.Appearances(t, func(*testing.T) (app.PortfolioRepository, app.AppearanceRepository) {
		portfolios := &memory.PortfolioRepository{}
		return portfolios, &memory.AppearanceRepository{Portfolios: portfolios}
	})
}

func TestLogosContract(t *testing.T) {
	contracttest.Logos(t, func(*testing.T) (app.PortfolioRepository, app.LogoRepository) {
		portfolios := &memory.PortfolioRepository{}
		return portfolios, &memory.LogoRepository{Portfolios: portfolios}
	})
}

func TestTaxonomyContract(t *testing.T) {
	contracttest.Taxonomy(t, func(*testing.T) contracttest.GalleryRepos {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}
	})
}

func TestCatalogContract(t *testing.T) {
	contracttest.Catalog(t, func(*testing.T) contracttest.GalleryRepos {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}
	})
}

func TestPaymentAccounts(t *testing.T) {
	contracttest.PaymentAccounts(t, func(*testing.T) (app.PortfolioRepository, app.PaymentAccountRepository) {
		p := &memory.PortfolioRepository{}
		return p, &memory.PaymentAccountRepository{Portfolios: p}
	})
}

func TestPrinting(t *testing.T) {
	contracttest.Printing(t, func(*testing.T) (contracttest.GalleryRepos, app.OrderRepository, app.PrintAccountRepository, app.PrintRecordRepository) {
		g, p := memory.NewGallery(), &memory.PortfolioRepository{}
		return contracttest.GalleryRepos{Portfolios: p, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Orders,
			&memory.PrintAccountRepository{Portfolios: p}, &memory.PrintRecordRepository{Orders: g.Orders}
	})
}

func TestOrdersContract(t *testing.T) {
	contracttest.Orders(t, func(*testing.T) (contracttest.GalleryRepos, app.OrderRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Orders
	})
}

func TestEditionsContract(t *testing.T) {
	contracttest.Editions(t, func(*testing.T) (contracttest.GalleryRepos, app.OrderRepository, app.EditionRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Orders, g.Editions
	})
}

func TestBookInspectorContract(t *testing.T) {
	contracttest.BookInspector(t, memory.BookInspector{}, memory.PDF)
}

func TestBooksContract(t *testing.T) {
	contracttest.Books(t, func(*testing.T) (contracttest.GalleryRepos, app.BookRepository, app.OrderRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Books, g.Orders
	})
}

func TestArtistsContract(t *testing.T) {
	contracttest.Artists(t, func(*testing.T) (contracttest.GalleryRepos, app.ArtistRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Artists
	})
}

func TestSourcesContract(t *testing.T) {
	contracttest.Sources(t, func(*testing.T) (contracttest.GalleryRepos, app.SourceRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Sources
	})
}

func TestShippingContract(t *testing.T) {
	contracttest.ShippingGroups(t, func(*testing.T) (contracttest.GalleryRepos, app.BookRepository, app.ShippingGroupRepository) {
		g := memory.NewGallery()
		return contracttest.GalleryRepos{Portfolios: &memory.PortfolioRepository{}, Photos: g.Photos, Series: g.Series, Tags: g.Tags, Products: g.Products, Artists: g.Artists}, g.Books, g.Shipping
	})
}

// paymentSim drives the in-memory payment provider for the contract suite.
type paymentSim struct{ p *memory.PaymentProvider }

func (s paymentSim) Pay(_ *testing.T, ref string, b contracttest.Buyer) ([]byte, string) {
	return s.p.Notify("paid", ref, b.Name, b.Email, b.Shipping)
}
func (s paymentSim) Pending(_ *testing.T, ref string, b contracttest.Buyer) ([]byte, string) {
	return s.p.Notify("pending", ref, b.Name, b.Email, b.Shipping)
}
func (s paymentSim) Unrelated(*testing.T) ([]byte, string) {
	return s.p.Notify("refund", "", "", "", domain.Address{})
}
func (s paymentSim) SetDown(down bool) { s.p.Down = down }

func TestPaymentProviderContract(t *testing.T) {
	contracttest.PaymentProvider(t, func(*testing.T) (app.PaymentProvider, contracttest.PaymentSimulator) {
		p := &memory.PaymentProvider{}
		return p, paymentSim{p}
	})
}

func TestSecretBoxContract(t *testing.T) {
	contracttest.SecretBox(t, &memory.SecretBox{Off: true}, func(*testing.T) app.SecretBox { return &memory.SecretBox{} })
}

type mailBox struct{ m *memory.Mailer }

func (b mailBox) Received() []contracttest.ReceivedMail {
	var out []contracttest.ReceivedMail
	for _, e := range b.m.Sent() {
		out = append(out, contracttest.ReceivedMail{To: e.To, Raw: memory.Raw(e)})
	}
	return out
}
func (b mailBox) SetDown(down bool) { b.m.Down = down }

func TestMailerContract(t *testing.T) {
	contracttest.Mailer(t, func(*testing.T) (app.Mailer, contracttest.MailBox) {
		m := &memory.Mailer{}
		return m, mailBox{m}
	})
}

func TestMemoryPaymentConnector(t *testing.T) {
	contracttest.PaymentConnector(t, func(*testing.T) (app.PaymentConnector, contracttest.ConnectorKeys) {
		c := &memory.PaymentConnector{}
		return c, contracttest.ConnectorKeys{Key: "test-a-1", Renewed: "test-a-2", Other: "test-b-1", Malformed: "a",
			Unknown: "test-unknown-1", Limited: "test-a-limited", SetDown: func(down bool) { c.Down = down }}
	})
}

type printSim struct{ *memory.PrintProvider }

func (s printSim) Produce(ref string)                       { s.Advance(ref, domain.PrintInProduction) }
func (s printSim) Ship(ref string, p domain.Shipment)       { s.Advance(ref, domain.PrintShipped, p) }
func (s printSim) Notification(ref string) ([]byte, string) { return s.Notify(ref) }
func (s printSim) Signed(payload []byte) string             { return memory.Sign(payload) }
func (s printSim) SetDown(down bool)                        { s.Down = down }
func (s printSim) SetLoseReplies(lose bool)                 { s.LoseReplies = lose }
func (s printSim) Files(reference string) map[string]string {
	out := map[string]string{}
	for _, r := range s.Requests() {
		if r.Reference == reference {
			for _, it := range r.Items {
				out[it.Reference] = it.FileURL
			}
		}
	}
	return out
}

func TestMemoryPrintProvider(t *testing.T) {
	contracttest.PrintProvider(t, func(*testing.T) (app.PrintProvider, contracttest.PrintSimulator) {
		p := &memory.PrintProvider{}
		return p, printSim{p}
	})
}
