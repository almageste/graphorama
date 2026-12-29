package web

import (
	"context"
	"errors"
	"html/template"
	"net/http"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Public pages of the photo books (F-44): /books and /books/{slug}.

type BooksView struct {
	Books []PhotoCard
}

type BookView struct {
	Title string
	// Format describes the object: “Hardcover, 21 × 28 cm, 60 pages”.
	Format      string
	Description template.HTML
	// Series is the series the book tells (F-79); nil: none.
	Series *Link
	Cover  ImageView
	// Pictures are the pages shown, without the cover.
	Pictures []ImageView
	// Price is empty for a book that is only shown.
	Price string
	// Purchase is nil if the site does not sell online.
	Purchase *BookPurchase
	// PurchaseError and CartNotice answer the last try.
	PurchaseError, CartNotice string
}

// BookPurchase is the order form of a book.
type BookPurchase struct {
	Slug, Product           string
	PriceCents, MaxQuantity int
	PaymentBy               string
	// Shipping gives the shipping costs of one copy; empty: none. ShippingExtra: they come on top of
	// the price (F-80).
	Shipping      string
	ShippingExtra bool
}

func bookURL(slug string) string { return "/books/" + slug }

// asPhoto names a picture of a book.
func asPhoto(p domain.BookPicture, title string) domain.Photo {
	ph := p.Photo()
	ph.Title = title
	return ph
}

func (s *server) books(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	list, err := s.opts.Gallery.PublishedBooks(r.Context(), p.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(list) == 0 {
		s.notFound(w, r, p)
		return
	}
	tr, view := s.tr(p), BooksView{}
	for i, b := range list {
		cover, _ := b.Cover()
		img, err := s.image(asPhoto(cover, tr.T("Cover of “%s”", b.Title)), gridSizes, 480, i < eagerImages)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		card := PhotoCard{URL: s.path(bookURL(b.Slug)), Title: b.Title, Image: img}
		if b.Product.Active {
			card.Meta = tr.Price(b.Product.PriceCents, b.Product.Currency)
		}
		view.Books = append(view.Books, card)
	}
	data := s.newPage(p, tr.T("Books"), "")
	data.Nav, data.Body = "books", view
	cover, _ := list[0].Cover()
	ph := asPhoto(cover, list[0].Title)
	s.withOpenGraph(r, &data, p, &ph)
	data.OG.Type = "website"
	s.render(w, r, http.StatusOK, "books", data)
}

func (s *server) book(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	b, err := s.opts.Gallery.PublishedBook(r.Context(), p.ID, r.PathValue("slug"))
	if errors.Is(err, app.ErrBookNotFound) {
		s.notFound(w, r, p)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	tr := s.tr(p)
	view := BookView{Title: b.Title, Format: b.Product.Label}
	if b.Product.Active {
		view.Price = tr.Price(b.Product.PriceCents, b.Product.Currency)
		view.PurchaseError, view.CartNotice = purchaseError(tr, r.URL.Query().Get("purchase")), cartNotice(tr, r.URL.Query().Get("cart"))
	}
	if b.SoldOnline() && s.canSell(r.Context(), p.ID) {
		view.Purchase = &BookPurchase{Slug: b.Slug, Product: string(b.Product.ID), PriceCents: b.Product.PriceCents,
			MaxQuantity: domain.MaxOrderQuantity, PaymentBy: s.opts.PaymentBy}
		shipping, err := s.opts.Checkout.ShippingRates(r.Context(), p.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		view.Purchase.Shipping, view.Purchase.ShippingExtra = shippingOfOne(tr, shipping, b.Product)
	}
	if view.Description, err = s.markdown(b.DescriptionMD); err != nil {
		s.serverError(w, r, err)
		return
	}
	series, err := s.opts.Gallery.SeriesOfBook(r.Context(), b)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if series != nil {
		view.Series = &Link{URL: s.path(seriesURL(series.Slug)), Label: series.Title}
	}
	for i, pic := range b.Pictures {
		alt, sizes, width := tr.T("Cover of “%s”", b.Title), photoSizes, 1200
		if i > 0 {
			alt, sizes, width = tr.T("Inside “%s”, picture %d", b.Title, i), gridSizes, 480
		}
		img, err := s.image(asPhoto(pic, alt), sizes, width, i == 0)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if i == 0 {
			view.Cover = img
		} else {
			view.Pictures = append(view.Pictures, img)
		}
	}
	data := s.newPage(p, b.Title, b.DescriptionMD)
	data.Nav, data.Body, data.BodyClass = "books", view, "page-book"
	cover, _ := b.Cover()
	ph := asPhoto(cover, tr.T("Cover of “%s”", b.Title))
	s.withOpenGraph(r, &data, p, &ph)
	s.render(w, r, http.StatusOK, "book", data)
}

// seriesBooks prepares the books of a series for its page (F-79), and the link that announces them at
// the top: to the book, or to the list if there are several.
func (s *server) seriesBooks(ctx context.Context, p domain.Portfolio, list []domain.Book) ([]SeriesBook, *Link, error) {
	if len(list) == 0 {
		return nil, nil, nil
	}
	tr, online, sold := s.tr(p), s.canSell(ctx, p.ID), false
	var out []SeriesBook
	for _, b := range list {
		cover, _ := b.Cover()
		img, err := s.image(asPhoto(cover, tr.T("Cover of “%s”", b.Title)), gridSizes, 480, false)
		if err != nil {
			return nil, nil, err
		}
		v := SeriesBook{URL: s.path(bookURL(b.Slug)), Title: b.Title, Format: b.Product.Label, CanBuy: online && b.SoldOnline(), Image: img}
		if b.Product.Active {
			v.Price = tr.Price(b.Product.PriceCents, b.Product.Currency)
		}
		sold = sold || v.CanBuy
		out = append(out, v)
	}
	link := &Link{URL: out[0].URL, Label: tr.T("See the book of the series")}
	if sold {
		link.Label = tr.T("Buy the book of the series")
	}
	if len(out) > 1 {
		link.URL = "#books"
	}
	return out, link, nil
}
