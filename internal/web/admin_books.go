package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Photo books (F-44). The details of a book are a plain form. Its pictures and its PDF are sent by
// the script of the page straight to the storage; three routes answer it in JSON.

// AdminBookRow is a book of the list.
type AdminBookRow struct {
	ID, Title, Label, Price, Thumb string
	Pages                          int
	Published, ForSale             bool
}

// BookFormView holds the details of a book.
type BookFormView struct {
	Title, Description, Label, Price string
	Published, ForSale               bool
	ProviderRef                      string
	Providers                        []Option
	// SeriesID is the series chosen, among Series (F-79).
	SeriesID string
	Series   []Option
	// Shipping is nil without shipping costs in the admin.
	Shipping *ProductShipping
}

type AdminBooksView struct {
	Books []AdminBookRow
	Form  BookFormView
}

// AdminBookPicture is a picture of a book; Key designates it in the forms.
type AdminBookPicture struct {
	Key, URL string
	Cover    bool
}

// AdminBookFile is the PDF of a book.
type AdminBookFile struct {
	Name, Size string
	Pages      int
}

type AdminBookView struct {
	ID, Name string
	Form     BookFormView
	// Config is the JSON read by the script (imageConfig).
	Config        string
	Pictures      []AdminBookPicture
	MaxPictures   int
	MaxBytes      int64
	CanAddPicture bool
	File          *AdminBookFile
}

func (s *server) canManageBooks() bool { return s.opts.Admin.Books != nil && s.canUpload() }

func (s *server) registerAdminBooks(admin *http.ServeMux) {
	if !s.canManageBooks() {
		return
	}
	admin.HandleFunc("GET /admin/books", s.withAdmin(s.adminBooks))
	admin.HandleFunc("POST /admin/books", s.withAdmin(s.adminBookCreate))
	admin.HandleFunc("GET /admin/books/{id}", s.withAdmin(s.adminBook))
	admin.HandleFunc("POST /admin/books/{id}", s.withAdmin(s.adminBookSave))
	admin.HandleFunc("POST /admin/books/{id}/delete", s.withAdmin(s.adminBookDelete))
	admin.HandleFunc("POST /admin/books/{id}/cover", s.withAdmin(s.adminBookCover))
	admin.HandleFunc("POST /admin/books/{id}/remove-picture", s.withAdmin(s.adminBookRemovePicture))
	admin.HandleFunc("GET /admin/books/{id}/file", s.withAdmin(s.adminBookFile))
	admin.HandleFunc("POST /admin/books/{id}/remove-file", s.withAdmin(s.adminBookRemoveFile))
	// Called by the script.
	admin.HandleFunc("POST /admin/books/{id}/presign", s.withAdmin(s.adminBookPresign))
	admin.HandleFunc("POST /admin/books/{id}/picture", s.withAdmin(s.adminBookAddPicture))
	admin.HandleFunc("POST /admin/books/{id}/file", s.withAdmin(s.adminBookSetFile))
}

// bookError is the message of an expected error; empty: internal error.
func bookError(tr *translator, err error) string {
	switch {
	case errors.Is(err, domain.ErrEmptyTitle):
		return tr.T("The title is required.")
	case errors.Is(err, domain.ErrTextTooLong), errors.Is(err, domain.ErrInvalidText):
		return tr.T("The title or the text is too long, or contains characters that cannot be shown.")
	case errors.Is(err, domain.ErrInvalidProductLabel):
		return tr.T("The format is required (120 characters at most), for example “Hardcover, 21 × 28 cm, 60 pages”.")
	case errors.Is(err, domain.ErrInvalidPrice):
		return tr.T("Enter the price in euros, for example 65 or 65.50 (€100,000 at most).")
	case errors.Is(err, domain.ErrBookWithoutPicture):
		return tr.T("A book on the site needs at least one picture: add its cover first, or hide the book.")
	case errors.Is(err, domain.ErrBookWithoutFile):
		return tr.T("A book printed by a lab needs its PDF: send another one, or withdraw the book from sale first.")
	case errors.Is(err, app.ErrPrintProduct):
		return tr.T("Gelato does not know this lab reference: copy the product UID from your Gelato account.")
	case errors.Is(err, domain.ErrInvalidPrintLab):
		return tr.T("Unknown print provider.")
	case errors.Is(err, app.ErrSeriesNotFound):
		return tr.T("This series no longer exists: choose another one.")
	case errors.Is(err, domain.ErrTooManyPictures):
		return tr.T("A book has %d pictures at most.", domain.MaxBookPictures)
	case errors.Is(err, app.ErrBookHasOrders):
		return tr.T("This book has been ordered: it cannot be deleted. Hide it or withdraw it from sale.")
	case errors.Is(err, app.ErrCheckoutOpen):
		return tr.T("A visitor opened the payment of this book less than 40 minutes ago: if they pay, the order must be recorded. Hide it now and delete it later.")
	case errors.Is(err, app.ErrUnknownPicture):
		return tr.T("This picture is no longer in the book.")
	case errors.Is(err, app.ErrProtectedBookFile):
		return tr.T("This PDF is protected: export it without a password nor restrictions.")
	case errors.Is(err, app.ErrUnreadableBookFile):
		return tr.T("This file is not a PDF the site can read. Export it again, as PDF/X-4 if your software offers it.")
	case errors.Is(err, app.ErrBookFileTooBig):
		return tr.T("This PDF is too large: %d GB at most.", domain.MaxBookFileBytes>>30)
	case errors.Is(err, app.ErrBookFileTooLong):
		return tr.T("This PDF has too many pages: %d at most.", domain.MaxBookPages)
	case errors.Is(err, app.ErrMissingFile), errors.Is(err, app.ErrInvalidUpload), errors.Is(err, domain.ErrInvalidWebFile),
		errors.Is(err, domain.ErrInvalidSize):
		return tr.T("The upload failed. Try again.")
	}
	return productShippingError(tr, err)
}

func (s *server) bookInput(a adminRequest, r *http.Request) (app.BookInput, BookFormView, error) {
	tr := a.translator
	f := BookFormView{Title: r.PostFormValue("title"), Description: r.PostFormValue("description"), Label: r.PostFormValue("label"),
		Price: strings.TrimSpace(r.PostFormValue("price")), Published: r.PostFormValue("published") == "1", ForSale: r.PostFormValue("for_sale") == "1",
		ProviderRef: r.PostFormValue("provider_ref"), Providers: printLabOptions(tr, r.PostFormValue("provider")),
		SeriesID: r.PostFormValue("series")}
	in := app.BookInput{Title: f.Title, DescriptionMD: f.Description, Label: f.Label, Published: f.Published, ForSale: f.ForSale,
		Provider: r.PostFormValue("provider"), ProviderRef: f.ProviderRef, SeriesID: domain.SeriesID(f.SeriesID)}
	var err, shippingErr, formErr error
	in.PriceCents, err = domain.ParsePrice(f.Price)
	in.ShippingGroup, in.OwnShipping, in.Shipping, shippingErr = productShippingInput(r)
	f.Shipping, formErr = s.typedShipping(a, r)
	return in, f, cmp.Or(formErr, err, shippingErr)
}

// bookSeries lists the series a book can be linked to (F-79).
func (s *server) bookSeries(ctx context.Context, a adminRequest, selected string) ([]Option, error) {
	all, err := s.opts.Admin.Photos.Series.Execute(ctx, a.Portfolio.ID)
	if err != nil {
		return nil, err
	}
	out := []Option{{Label: a.T("No series"), Selected: selected == ""}}
	for _, se := range all {
		out = append(out, Option{Value: string(se.ID), Label: se.Title, Selected: string(se.ID) == selected})
	}
	return out, nil
}

// ---- List and creation ----

func (s *server) booksPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, f BookFormView, notice, msg string) {
	list, err := s.opts.Admin.Books.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if f.Series, err = s.bookSeries(r.Context(), a, f.SeriesID); err != nil {
		s.serverError(w, r, err)
		return
	}
	v := AdminBooksView{Form: f}
	for _, b := range list {
		cover, _ := b.Cover()
		v.Books = append(v.Books, AdminBookRow{ID: string(b.ID), Title: b.Title, Label: b.Product.Label, Price: a.Price(b.Product.PriceCents, b.Product.Currency),
			Thumb: s.thumb(cover.WebKeyPrefix, domain.WebWidths[0]), Pages: b.File.Pages, Published: b.Published, ForSale: b.Product.Active})
	}
	data := s.adminPage(a, a.T("Books"), "books", v)
	data.Notice, data.Error = notice, msg
	s.renderAdmin(w, r, status, "books", data)
}

func (s *server) adminBooks(w http.ResponseWriter, r *http.Request, a adminRequest) {
	shipping, err := s.productShipping(r.Context(), a.translator, domain.Product{PortfolioID: a.Portfolio.ID})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	notice := ""
	if r.URL.Query().Get("ok") == "deleted" {
		notice = a.T("Book deleted.")
	}
	s.booksPage(w, r, a, http.StatusOK, BookFormView{Providers: printLabOptions(a.translator, ""), Shipping: shipping}, notice, "")
}

func (s *server) adminBookCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in, f, err := s.bookInput(a, r)
	if err == nil {
		var b domain.Book
		if b, err = s.opts.Admin.Books.Create(r.Context(), a.Portfolio.ID, in); err == nil {
			s.redirect(w, r, "/admin/books/"+string(b.ID)+"?ok=created", http.StatusSeeOther)
			return
		}
	}
	msg := bookError(a.translator, err)
	if msg == "" {
		s.serverError(w, r, err)
		return
	}
	s.booksPage(w, r, a, http.StatusUnprocessableEntity, f, "", msg)
}

// ---- Page of a book ----

// bookSize writes the size of a PDF: “12.3 MB”.
func bookSize(tr *translator, bytes int64) string {
	mb := strconv.FormatFloat(max(float64(bytes)/1e6, 0.1), 'f', 1, 64)
	if tr.locale == domain.LocaleFrench {
		mb = strings.Replace(mb, ".", ",", 1)
	}
	return mb + "\u00a0" + tr.T("MB")
}

// bookPage shows a book; f, if given, is a refused input put back in the form.
func (s *server) bookPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, f *BookFormView, notice, msg string) {
	b, err := s.opts.Admin.Books.Find(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")))
	if err != nil {
		s.bookFailure(w, r, a, err)
		return
	}
	v := AdminBookView{ID: string(b.ID), Name: b.Title, Config: imageConfig(a.Portfolio), MaxPictures: domain.MaxBookPictures, MaxBytes: domain.MaxBookFileBytes,
		CanAddPicture: len(b.Pictures) < domain.MaxBookPictures,
		Form: BookFormView{Title: b.Title, Description: b.DescriptionMD, Label: b.Product.Label, Price: priceInput(a.translator, b.Product.PriceCents),
			Published: b.Published, ForSale: b.Product.Active,
			ProviderRef: b.Product.ProviderRef, Providers: printLabOptions(a.translator, b.Product.Provider), SeriesID: string(b.SeriesID)}}
	if f != nil {
		v.Form = *f
	} else if v.Form.Shipping, err = s.productShipping(r.Context(), a.translator, b.Product); err != nil {
		s.serverError(w, r, err)
		return
	}
	if v.Form.Series, err = s.bookSeries(r.Context(), a, v.Form.SeriesID); err != nil {
		s.serverError(w, r, err)
		return
	}
	for i, p := range b.Pictures {
		v.Pictures = append(v.Pictures, AdminBookPicture{Key: p.WebKeyPrefix, URL: s.thumb(p.WebKeyPrefix, domain.WebWidths[0]), Cover: i == 0})
	}
	if b.File.Key != "" {
		v.File = &AdminBookFile{Name: b.File.Name, Size: bookSize(a.translator, b.File.Bytes), Pages: b.File.Pages}
	}
	policy, err := s.uploadPolicy(r, a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Security-Policy", policy)
	data := s.adminPage(a, b.Title, "books", v)
	data.Notice, data.Error = notice, msg
	s.renderAdmin(w, r, status, "book", data)
}

// bookFailure answers an error of a form of the page of a book.
func (s *server) bookFailure(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrBookNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Book not found", "This book does not exist or has been deleted.")
		return
	}
	if msg := bookError(a.translator, err); msg != "" {
		s.bookPage(w, r, a, http.StatusUnprocessableEntity, nil, "", msg)
		return
	}
	s.serverError(w, r, err)
}

func (s *server) adminBook(w http.ResponseWriter, r *http.Request, a adminRequest) {
	notice := ""
	switch r.URL.Query().Get("ok") {
	case "created":
		notice = a.T("Book created. Add its pictures and its PDF, then show it on the site.")
	case "saved":
		notice = a.T("Book saved.")
	}
	s.bookPage(w, r, a, http.StatusOK, nil, notice, "")
}

// bookDone goes back to the page of the book after a change.
func (s *server) bookDone(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if err != nil {
		s.bookFailure(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/books/"+r.PathValue("id")+"?ok=saved", http.StatusSeeOther)
}

func (s *server) adminBookSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in, f, err := s.bookInput(a, r)
	if err == nil {
		_, err = s.opts.Admin.Books.Update(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")), in)
	}
	if msg := bookError(a.translator, err); err != nil && msg != "" {
		s.bookPage(w, r, a, http.StatusUnprocessableEntity, &f, "", msg)
		return
	}
	s.bookDone(w, r, a, err)
}

func (s *server) adminBookDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if err := s.opts.Admin.Books.Delete(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id"))); err != nil {
		s.bookFailure(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/books?ok=deleted", http.StatusSeeOther)
}

func (s *server) adminBookCover(w http.ResponseWriter, r *http.Request, a adminRequest) {
	s.bookDone(w, r, a, s.opts.Admin.Books.SetCover(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")), r.PostFormValue("picture")))
}

func (s *server) adminBookRemovePicture(w http.ResponseWriter, r *http.Request, a adminRequest) {
	s.bookDone(w, r, a, s.opts.Admin.Books.RemovePicture(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")), r.PostFormValue("picture")))
}

func (s *server) adminBookRemoveFile(w http.ResponseWriter, r *http.Request, a adminRequest) {
	s.bookDone(w, r, a, s.opts.Admin.Books.RemoveFile(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id"))))
}

// adminBookFile downloads the PDF through a signed link of 15 minutes (S-01).
func (s *server) adminBookFile(w http.ResponseWriter, r *http.Request, a adminRequest) {
	u, err := s.opts.Admin.Books.FileURL(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")))
	if errors.Is(err, app.ErrFileNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "File not found", "This book has no PDF.")
		return
	}
	if err != nil {
		s.bookFailure(w, r, a, err)
		return
	}
	http.Redirect(w, r, u, http.StatusSeeOther)
}

// ---- Routes of the script ----

// bookJSON answers the script; a refusal comes with a message to show as it is.
func (s *server) bookJSON(w http.ResponseWriter, r *http.Request, a adminRequest, v any, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, v)
		return
	}
	if msg := bookError(a.translator, err); msg != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error(), "message": msg})
		return
	}
	if errors.Is(err, app.ErrBookNotFound) {
		writeAPIError(w, http.StatusNotFound, err.Error())
		return
	}
	s.apiError(w, r, err)
}

func bookPayload(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.Unmarshal([]byte(r.PostFormValue("payload")), v); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

// adminBookPresign signs the uploads of a picture, or of the PDF.
func (s *server) adminBookPresign(w http.ResponseWriter, r *http.Request, a adminRequest) {
	var in struct {
		File bool `json:"file"`
	}
	if !bookPayload(w, r, &in) {
		return
	}
	if in.File {
		key, u, err := s.opts.Admin.Books.PresignFile(r.Context(), a.Portfolio.ID)
		s.bookJSON(w, r, a, map[string]any{"key": key, "file": u}, err)
		return
	}
	plan, err := s.opts.API.Presign.Execute(r.Context(), a.Portfolio.ID, app.UploadRequest{Widths: domain.WebWidths})
	s.bookJSON(w, r, a, map[string]any{"web_key_prefix": plan.WebKeyPrefix, "web": plan.Web}, err)
}

func (s *server) adminBookAddPicture(w http.ResponseWriter, r *http.Request, a adminRequest) {
	var in domain.BookPicture
	if !bookPayload(w, r, &in) {
		return
	}
	b, err := s.opts.Admin.Books.AddPicture(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")), in)
	s.bookJSON(w, r, a, map[string]int{"pictures": len(b.Pictures)}, err)
}

func (s *server) adminBookSetFile(w http.ResponseWriter, r *http.Request, a adminRequest) {
	var in struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	if !bookPayload(w, r, &in) {
		return
	}
	b, err := s.opts.Admin.Books.SetFile(r.Context(), a.Portfolio.ID, domain.BookID(r.PathValue("id")), in.Key, in.Name)
	s.bookJSON(w, r, a, map[string]int{"pages": b.File.Pages}, err)
}
