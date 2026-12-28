package web

import (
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
	Cover       ImageView
	// Pictures are the pages shown, without the cover.
	Pictures []ImageView
	// Price is empty for a book that is only shown.
	Price string
}

func bookURL(slug string) string { return "/books/" + slug }

// asPhoto lends a picture of a book to the code that shows the web sizes of a photo.
func asPhoto(p domain.BookPicture, title string) domain.Photo {
	return domain.Photo{WebKeyPrefix: p.WebKeyPrefix, Width: p.Width, Height: p.Height, Title: title}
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
	}
	if view.Description, err = s.markdown(b.DescriptionMD); err != nil {
		s.serverError(w, r, err)
		return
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
