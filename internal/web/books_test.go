package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func testBook(t *testing.T, pid domain.PortfolioID, slug string, change func(*domain.Book)) domain.Book {
	t.Helper()
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	b := domain.Book{ID: domain.BookID("bk-" + string(pid) + slug), PortfolioID: pid, Slug: slug, Title: "Book " + slug, DescriptionMD: "Text of " + slug, Published: true,
		Pictures: []domain.BookPicture{{WebKeyPrefix: "p/" + slug + "-cover", Width: 3000, Height: 2000}, {WebKeyPrefix: "p/" + slug + "-in", Width: 3000, Height: 2000}},
		File:     domain.BookFile{Key: "private/" + slug + "/book.pdf", Name: "layout.pdf", Bytes: 10, Pages: 60},
		Product:  domain.Product{ID: domain.ProductID("pr-" + string(pid) + slug), Label: "Hardcover <60>", PriceCents: 4500, Provider: "manual", Active: true}, CreatedAt: at, UpdatedAt: at}
	if change != nil {
		change(&b)
	}
	b, err := domain.NewBook(b)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPublicBooks(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, portfolio(t, "p1", "alex", "Alex", "photos.alex.example"), portfolio(t, "p2", "other", "Other", "other.example"))
	page := func(host, path string) (int, string) {
		w := get(f.handler, host, path)
		return w.Code, w.Body.String()
	}
	const host = "photos.alex.example"
	hidden := testBook(t, "p1", "hidden", func(b *domain.Book) { b.Published = false })
	if err := f.gallery.Books.Save(ctx, hidden); err != nil {
		t.Fatal(err)
	}
	if code, _ := page(host, "/books"); code != http.StatusNotFound {
		t.Errorf("list without a shown book: %d", code)
	}
	if _, body := page(host, "/about-nothing"); strings.Contains(body, `href="/books"`) {
		t.Error("menu entry without a shown book")
	}
	for _, b := range []domain.Book{
		testBook(t, "p1", "north", nil),
		testBook(t, "p1", "display", func(b *domain.Book) { b.Product.Active = false }),
		testBook(t, "p2", "secret", nil),
	} {
		if err := f.gallery.Books.Save(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	code, list := page(host, "/books")
	if code != http.StatusOK || !strings.Contains(list, `href="/books/north"`) || !strings.Contains(list, `href="/books/display"`) || strings.Contains(list, "books/hidden") || strings.Contains(list, "books/secret") {
		t.Errorf("list: %d", code)
	}
	if !strings.Contains(list, `href="/books" aria-current="page"`) || strings.Count(list, `class="cap__meta"`) != 1 {
		t.Error("menu entry, or a single price expected")
	}
	code, book := page(host, "/books/north")
	for _, want := range []string{"Book north", "Text of north", "Hardcover &lt;60&gt;", "p/north-cover/1200.jpg", "p/north-in/480.jpg", `property="og:image" content="https://cdn.test/p/north-cover/1200.jpg"`, "https://photos.alex.example/books/north"} {
		if !strings.Contains(book, want) {
			t.Errorf("page of the book (%d) without %q", code, want)
		}
	}
	// S-01: nothing tells where the PDF is, nor its name.
	if strings.Contains(book, "private/") || strings.Contains(book, "layout.pdf") {
		t.Error("the PDF shows on the public page")
	}
	if _, body := page(host, "/books/display"); strings.Contains(body, `class="purchase`) {
		t.Error("purchase offered for a book that is not for sale")
	}
	for _, path := range []string{"/books/hidden", "/books/secret", "/books/none"} {
		if code, _ := page(host, path); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	_, sitemap := page(host, "/sitemap.xml")
	if !strings.Contains(sitemap, "https://photos.alex.example/books/north") || !strings.Contains(sitemap, "/books</loc>") || strings.Contains(sitemap, "hidden") {
		t.Error("sitemap: only the shown books are expected")
	}
}

// F-79: the page of a series offers its shown books, and they lead back to it.
func TestBookOfSeries(t *testing.T) {
	ctx := context.Background()
	const host = "photos.alex.example"
	for name, sells := range map[string]bool{"with online sale": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			f := newFixtureWith(t, func(o *Options, g memory.Gallery) {
				if sells {
					o.Checkout = &app.StartCheckout{Photos: g.Photos, Books: g.Books, Payments: memory.Payments{Provider: &memory.PaymentProvider{}}}
				}
			}, portfolio(t, "p1", "alex", "Alex", host))
			seedGallery(t, f)
			if err := f.gallery.Series.Save(ctx, domain.Series{ID: "s-empty", PortfolioID: "p1", Slug: "empty", Title: "Empty"}); err != nil {
				t.Fatal(err)
			}
			save := func(slug string, change func(*domain.Book)) {
				t.Helper()
				if err := f.gallery.Books.Save(ctx, testBook(t, "p1", slug, change)); err != nil {
					t.Fatal(err)
				}
			}
			page := func(path string) string { return get(f.handler, host, path).Body.String() }
			save("unlinked", nil)
			save("hidden", func(b *domain.Book) { b.SeriesID, b.Published = "s1", false })
			save("other", func(b *domain.Book) { b.SeriesID = "s-empty" })
			if body := page("/series/alpes"); strings.Contains(body, "/books/") || strings.Contains(body, "series-book") {
				t.Error("a book that is hidden or of no series is offered")
			}
			if strings.Contains(page("/books/other"), "/series/empty") {
				t.Error("link to a series that visitors cannot see")
			}
			save("soft", func(b *domain.Book) { b.SeriesID = "s1" })
			label := "Voir le livre de la série"
			if sells {
				label = "Acheter le livre de la série"
			}
			price := `<p class="format__price">`
			if body := page("/series/alpes"); !strings.Contains(body, `href="/books/soft">`+label) || strings.Count(body, price) != 1 || !strings.Contains(body, "Hardcover &lt;60&gt;") {
				t.Error("book of the series missing")
			}
			if !strings.Contains(page("/books/soft"), `href="/series/alpes">Alpes</a>`) {
				t.Error("the book does not lead back to its series")
			}
			save("shown", func(b *domain.Book) { b.SeriesID, b.Product.Active = "s1", false })
			if body := page("/series/alpes"); strings.Count(body, `<article class="series-book`) != 2 || !strings.Contains(body, `href="#books">`+label) || strings.Count(body, price) != 1 {
				t.Error("two books expected, only one with a price")
			}
		})
	}
}
