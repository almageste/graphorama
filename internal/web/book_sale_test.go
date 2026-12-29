package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
	"github.com/almageste/graphorama/themes"
)

// F-44: a book is bought like a print, alone or in the same cart.
func TestBookSale(t *testing.T) {
	ctx := context.Background()
	track := &app.TrackOrder{}
	f, pay := salesFixture(t, func(o *Options) { o.Track = track })
	*track = app.TrackOrder{Orders: f.gallery.Orders, Photos: f.gallery.Photos, Books: f.gallery.Books}
	north := testBook(t, "p1", "north", nil)
	hidden := testBook(t, "p1", "hidden", func(b *domain.Book) { b.Published = false })
	shown := testBook(t, "p1", "shown", func(b *domain.Book) { b.Product.Active = false })
	for _, b := range []domain.Book{north, hidden, shown} {
		if err := f.gallery.Books.Save(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	product := string(north.Product.ID)
	page := func(path string, header map[string]string) string {
		t.Helper()
		w := getWith(f.handler, path, header)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	contains := func(where, body string, want ...string) {
		t.Helper()
		for _, x := range want {
			if !strings.Contains(body, x) {
				t.Errorf("%s: %q missing", where, x)
			}
		}
	}

	contains("page of the book", page("/books/north", nil), `action="/checkout" data-checkout`, `name="book" value="north"`,
		`name="product" value="`+product+`" data-price="4500"`, `max="10"`, `formaction="/cart/add"`)
	if body := page("/books/shown", nil); strings.Contains(body, "/checkout") {
		t.Error("order form of a book that is not for sale")
	}

	form := func(book, product, quantity string) url.Values {
		return url.Values{"book": {book}, "product": {product}, "quantity": {quantity}}
	}
	for name, c := range map[string]struct {
		path     string
		form     url.Values
		cart     string
		code     int
		location string
		after    string
	}{
		"added":               {"/cart/add", form("north", product, "1"), "lac:pr2:1", 303, "/books/north?cart=book#purchase", "lac:pr2:1|:" + product + ":1"},
		"capped":              {"/cart/add", form("north", product, "4"), ":" + product + ":8", 303, "/books/north?cart=book-capped#purchase", ":" + product + ":10"},
		"too many":            {"/cart/add", form("north", product, "11"), "", 303, "/books/north?purchase=quantity#purchase", ""},
		"hidden book":         {"/cart/add", form("hidden", string(hidden.Product.ID), "1"), "", 303, "/books/hidden?purchase=quantity#purchase", ""},
		"not for sale":        {"/cart/add", form("shown", string(shown.Product.ID), "1"), "", 303, "/books/shown?purchase=quantity#purchase", ""},
		"size of a photo":     {"/cart/add", form("north", "pr2", "1"), "", 303, "/books/north?purchase=quantity#purchase", ""},
		"neither of them":     {"/cart/add", url.Values{"product": {product}}, "", 400, "", ""},
		"address out of here": {"/cart/add", form("../admin", product, "1"), "", 400, "", ""},
		"changed":             {"/cart/update", form("north", product, "3"), "lac:pr2:1|:" + product + ":1", 303, "/cart", "lac:pr2:1|:" + product + ":3"},
		"removed":             {"/cart/update", form("north", product, "0"), "lac:pr2:1|:" + product + ":1", 303, "/cart?cart=removed", "lac:pr2:1"},
		"bought, too many":    {"/checkout", form("north", product, "11"), "", 303, "/books/north?purchase=quantity#purchase", ""},
		"bought, cart in use": {"/checkout", form("north", product, "2"), "lac:pr2:1", 303, "/cart?cart=together", "lac:pr2:1|:" + product + ":2"},
		"bought, hidden":      {"/checkout", form("hidden", string(hidden.Product.ID), "1"), "", 404, "", ""},
	} {
		w := postForm(f.handler, c.path, c.form, withCart(c.cart))
		got := ""
		if cookie := cartCookieOf(w); cookie != nil {
			got = cookie.Value
		}
		if w.Code != c.code || w.Header().Get("Location") != c.location || got != c.after {
			t.Errorf("%s: %d %q %q", name, w.Code, w.Header().Get("Location"), got)
		}
	}
	contains("messages", page("/books/north?cart=book", nil)+page("/books/north?purchase=quantity", nil), "Le livre est dans votre panier.", "Choisissez une quantité de 1 à 10.")

	cart := "lac:pr2:1|:" + product + ":2|:" + string(hidden.Product.ID) + ":1"
	contains("cart", page("/cart", withCart(cart)), "Book north", `href="/books/north"`, "p/north-cover/480.jpg", `name="book" value="north"`, "3 articles",
		french.Price(6550+2*4500, "EUR"), "ne sont plus proposés")

	// One payment for a print and a book; hiding the book meanwhile changes nothing for its buyer.
	w := postForm(f.handler, "/checkout", url.Values{"cart": {"1"}}, withCart("lac:pr2:1|:"+product+":2"))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("checkout: %d", w.Code)
	}
	req, _ := pay.Session("pay_1")
	if len(req.Items) != 2 || req.Items[1].Photo != "" || req.Items[1].Product != north.Product.ID || req.Items[1].UnitAmountCents != 4500 ||
		req.Items[1].Label != "Book north · Hardcover <60>" || !strings.Contains(req.Items[1].ImageURL, "p/north-cover/") {
		t.Errorf("request: %+v", req.Items)
	}
	north.Published = false
	if err := f.gallery.Books.Save(ctx, north); err != nil {
		t.Fatal(err)
	}
	payload, sig := pay.Notify("paid", "pay_1", "Camille", "camille@example.com", domain.Address{Name: "Camille", Line1: "1 rue", City: "Rennes", Country: "FR"})
	if w := deliver(f.handler, payload, sig); w.Code != http.StatusOK {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	o, err := f.gallery.Orders.FindByPayment(ctx, "p1", "memory", "pay_1")
	if err != nil || len(o.Items) != 2 || o.Items[1].PhotoID != "" || o.Items[1].ProductID != north.Product.ID || o.Items[1].PhotoTitle != "Book north" || o.Items[1].Quantity != 2 {
		t.Fatalf("order: %+v, %v", o, err)
	}
	for name, path := range map[string]string{"thanks": "/thanks?order=pay_1", "tracking": app.TrackingPath(o)} {
		body := page(path, nil)
		contains(name, body, "Book north", "Hardcover &lt;60&gt;")
		if strings.Contains(body, "/books/north") || strings.Contains(body, "private/") {
			t.Errorf("%s: leads to a hidden book, or to its PDF", name)
		}
		north.Published = true
		if err := f.gallery.Books.Save(ctx, north); err != nil {
			t.Fatal(err)
		}
		contains(name, page(path, nil), "p/north-cover/480.jpg")
		north.Published = false
		_ = f.gallery.Books.Save(ctx, north)
	}
	contains("thanks", page("/thanks?order=pay_1", nil), "Votre commande est préparée sous quelques jours")
}

// The photographer downloads the PDF of an ordered book from the order (S-01).
func TestAdminBookOrder(t *testing.T) {
	ctx := context.Background()
	f := newUploadFixture(t)
	f.seedPhotos(t)
	book := testBook(t, f.alpha.ID, "north", nil)
	if err := f.gallery.Books.Save(ctx, book); err != nil {
		t.Fatal(err)
	}
	o := f.order(t, "", book.Product.ID, "cs_book")
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	for _, path := range []string{"/admin/orders", "/admin/orders/" + string(o.ID)} {
		if body := b.do("GET", path, nil).Body.String(); !strings.Contains(body, "Book north") || !strings.Contains(body, "p/north-cover/") || strings.Contains(body, "private/") {
			t.Errorf("%s: title and cover expected, not the PDF", path)
		}
	}
	if body := b.do("GET", "/admin/orders/"+string(o.ID), nil).Body.String(); !strings.Contains(body, `href="/admin/books/`+string(book.ID)+`"`) {
		t.Error("link to the book")
	}
	file := func() string {
		return b.do("POST", "/admin/orders/"+string(o.ID)+"/file", url.Values{"csrf": {csrf}, "item": {"0"}}).Header().Get("Location")
	}
	if loc := file(); !strings.Contains(loc, "private/north/book.pdf") {
		t.Errorf("PDF: %q", loc)
	}
	book.File = domain.BookFile{}
	if err := f.gallery.Books.Save(ctx, book); err != nil {
		t.Fatal(err)
	}
	if loc := file(); loc != "/admin/orders/"+string(o.ID)+"?error=file" {
		t.Errorf("without a PDF: %q", loc)
	}
	if loc := b.do("POST", "/admin/books/"+string(book.ID)+"/delete", url.Values{"csrf": {csrf}}); !strings.Contains(loc.Body.String(), "a été commandé") {
		t.Errorf("deletion of an ordered book: %d", loc.Code)
	}
}

func TestBookOrderMail(t *testing.T) {
	mt, err := NewMailTemplates(themes.Default())
	if err != nil {
		t.Fatal(err)
	}
	ctx, g := context.Background(), memory.NewGallery()
	for locale, want := range map[domain.Locale]map[domain.OrderRecipient][]string{
		domain.LocaleFrench: {domain.RecipientAdmin: {"Livre     Shores\nFormat    Hardcover"},
			domain.RecipientCustomer: {"Livre     Shores\n          https://x.example/books/north\nFormat    Hardcover", "Votre commande est préparée sous quelques jours."}},
		domain.LocaleEnglish: {domain.RecipientAdmin: {"Book      Shores\nFormat    Hardcover"},
			domain.RecipientCustomer: {"Book      Shores\n          https://x.example/books/north\nFormat    Hardcover", "Your order is prepared within a few days."}},
	} {
		p := portfolio(t, "p1", "alex", "Alex", "x.example")
		p.Settings.Locale, p.Settings.NotifyEmail = locale, "alex@example.com"
		b := testBook(t, "p1", "north", nil)
		if err := g.Books.Save(ctx, b); err != nil {
			t.Fatal(err)
		}
		o, err := g.Orders.Create(ctx, domain.Order{ID: domain.OrderID("o-" + locale), PortfolioID: "p1", Status: domain.OrderPaid, PaymentProvider: "m", PaymentRef: string(locale),
			Items:       []domain.OrderItem{{ProductID: b.Product.ID, Quantity: 1, UnitAmountCents: 4500, PhotoTitle: "Shores", ProductLabel: "Hardcover"}},
			AmountCents: 4500, Currency: "EUR", CustomerEmail: "camille@example.com", CreatedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		mailer := &memory.Mailer{}
		repo := &memory.PortfolioRepository{}
		if err := repo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		uc := app.NotifyOrder{Mailer: mailer, Templates: mt, Portfolios: repo, Users: memory.NewUserRepository(), Orders: g.Orders, Photos: g.Photos,
			Products: g.Products, Books: g.Books, Clock: memory.NewClock(time.Now())}
		if _, err := uc.Execute(ctx, "p1", o.ID, func(domain.Portfolio) string { return "https://x.example" }); err != nil {
			t.Fatal(err)
		}
		for i, to := range []domain.OrderRecipient{domain.RecipientAdmin, domain.RecipientCustomer} {
			text := mailer.Sent()[i].Text
			for _, x := range want[to] {
				if !strings.Contains(text, x) {
					t.Errorf("%s, %s: %q missing in\n%s", locale, to, x, text)
				}
			}
			if strings.Contains(text, "private/") {
				t.Errorf("%s, %s: the PDF shows", locale, to)
			}
		}
	}
}

func getWith(h http.Handler, target string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Host = "localhost"
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
