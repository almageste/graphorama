package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Limited editions of a photo (F-70): list and creation on the page of the photo, one page each.

// EditionRow is an edition on the page of its photo.
type EditionRow struct {
	ID, Label, Size, Left string
	Signed, Closed        bool
}

// PhotoEditionsView is the section of the editions on the page of a photo.
type PhotoEditionsView struct {
	Editions []EditionRow
	// Sizes are the numbered prints offered by the photo that wait for their edition.
	Sizes []Option
	// Total is set when the editions exceed domain.ArtPrintLimit together.
	Total int
	Limit int
}

// AdminEditionView is the page of an edition.
type AdminEditionView struct {
	ID, PhotoID, Photo, Label string
	Size                      string
	Max                       int
	Signed                    bool
	Left                      string
	// Started: a print has a number, the promises are made. InUse: the register is not empty.
	Started, InUse bool
	ClosedAt       string
	// Copies is the register (F-73); Today the date offered for a signature.
	Copies []CopyRow
	// HasTest: some lines come from purchases with a test card, a sentence explains them.
	HasTest bool
	Today   string
}

func (s *server) registerAdminEditions(admin *http.ServeMux) {
	if s.opts.Admin.Editions == nil || s.opts.Admin.Photos == nil || s.opts.Admin.Catalog == nil {
		return
	}
	admin.HandleFunc("POST /admin/photos/{id}/editions", s.withAdmin(s.adminEditionCreate))
	admin.HandleFunc("GET /admin/editions/{id}", s.withAdmin(s.adminEdition))
	admin.HandleFunc("POST /admin/editions/{id}", s.withAdmin(s.adminEditionSave))
	admin.HandleFunc("POST /admin/editions/{id}/close", s.withAdmin(s.adminEditionClose))
	s.registerAdminRegister(admin)
	admin.HandleFunc("POST /admin/editions/{id}/delete", s.withAdmin(s.adminEditionDelete))
}

// photoEditions is nil when the photo offers no numbered print. It marks the products that wait for
// their edition.
func (s *server) photoEditions(r *http.Request, a adminRequest, p domain.Photo, products []ProductChoice, catalog []app.ProductUsage) (*PhotoEditionsView, error) {
	list, err := s.opts.Admin.Editions.ListByPhoto(r.Context(), a.Portfolio.ID, p.ID)
	if err != nil {
		return nil, err
	}
	v := &PhotoEditionsView{Limit: domain.ArtPrintLimit}
	limited, labels, total := map[domain.ProductID]bool{}, map[domain.ProductID]string{}, 0
	for _, u := range catalog {
		labels[u.Product.ID] = u.Product.Label
	}
	for _, e := range list {
		limited[e.ProductID] = true
		total += e.Size
		v.Editions = append(v.Editions, EditionRow{ID: string(e.ID), Label: labels[e.ProductID], Size: a.N("%d print|%d prints", e.Size),
			Left: strconv.Itoa(e.Left(false)), Signed: e.Signed, Closed: e.ClosedAt != nil})
	}
	if total > domain.ArtPrintLimit {
		v.Total = total
	}
	for i, u := range catalog {
		if products[i].Checked && u.Product.Active && products[i].Numbered && !limited[u.Product.ID] {
			products[i].Waiting = true
			v.Sizes = append(v.Sizes, Option{Value: string(u.Product.ID), Label: u.Product.Label})
		}
	}
	if len(v.Editions) == 0 && len(v.Sizes) == 0 {
		return nil, nil
	}
	return v, nil
}

// editionErrors are the refused inputs, by the code put in the address. The texts are message keys.
var editionErrors = map[string]struct {
	err error
	msg string
}{
	"size":      {domain.ErrInvalidEditionSize, msg("Enter a number of prints from 1 to 1,000.")},
	"grows":     {domain.ErrEditionGrows, msg("A print is already numbered: the number of prints can only go down.")},
	"numbered":  {domain.ErrEditionTooSmall, msg("A print already has a higher number: choose a larger number of prints.")},
	"signed":    {domain.ErrEditionSigned, msg("A print is already numbered: the prints stay announced as signed.")},
	"duplicate": {app.ErrDuplicateEdition, msg("This size already has a limited edition.")},
	"paying":    {domain.ErrEditionReserved, msg("A visitor is paying for a print of this edition: try again in 40 minutes.")},
	"number":    {domain.ErrNumberTaken, msg("This number is already taken, or is not in the edition.")},
	"full":      {domain.ErrEditionSoldOut, msg("Every number of this edition is taken.")},
	"text":      {domain.ErrInvalidCopyText, msg("Text too long (200 characters at most), or with a character that is not allowed.")},
	"copy":      {domain.ErrCopyState, msg("This print changed in the meantime: here is its current state.")},
	"missing":   {domain.ErrCopyNotFound, msg("This print is not in the register.")},
	"ordered":   {app.ErrCopyOrdered, msg("This print belongs to a buyer: cancel the order first.")},
	"date":      {errSignatureDate, msg("Enter the date of the signature, from 1900 to today.")},
	"product":   {app.ErrProductNotOffered, msg("This photo does not offer this numbered art print: tick it on its page and save first.")},
	"used":      {app.ErrEditionInUse, msg("The register of this edition is not empty: close the edition instead.")},
	"confirm":   {errors.New("not confirmed"), msg("Tick the box to confirm the end of the sale.")},
}

func editionErrorCode(err error) string {
	for code, e := range editionErrors {
		if errors.Is(err, e.err) {
			return code
		}
	}
	return ""
}

func editionMessage(tr *translator, r *http.Request) (notice, errMsg string) {
	switch r.URL.Query().Get("ok") {
	case "edition":
		notice = tr.T("Limited edition created.")
	case "register":
		notice = tr.T("Register updated.")
	case "edition-saved":
		notice = tr.T("Edition saved.")
	case "edition-closed":
		notice = tr.T("Edition closed: no more prints will be sold.")
	case "edition-deleted":
		notice = tr.T("Edition deleted: this photo no longer offers this size.")
	}
	if e, ok := editionErrors[r.URL.Query().Get("edition")]; ok {
		errMsg = tr.T(e.msg)
	}
	return notice, errMsg
}

func editionInput(r *http.Request) (size int, signed bool) {
	size, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("size")))
	if err != nil {
		size = 0 // refused by the domain
	}
	return size, r.PostFormValue("signed") == "1"
}

func (s *server) adminEditionCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ap, ok := s.findAdminPhoto(w, r, a)
	if !ok {
		return
	}
	size, signed := editionInput(r)
	page := "/admin/photos/" + url.PathEscape(string(ap.Photo.ID))
	_, err := s.opts.Admin.Editions.Create(r.Context(), a.Portfolio.ID, ap.Photo.ID, domain.ProductID(r.PostFormValue("product")), size, signed)
	if err != nil {
		code := editionErrorCode(err)
		if code == "" {
			s.serverError(w, r, err)
			return
		}
		s.redirect(w, r, page+"?edition="+code, http.StatusSeeOther)
		return
	}
	s.redirect(w, r, page+"?ok=edition", http.StatusSeeOther)
}

// editionFailed sends a refused change back to the page of the edition.
func (s *server) editionFailed(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrEditionNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Edition not found", "This edition does not exist or has been deleted.")
		return
	}
	code := editionErrorCode(err)
	if code == "" {
		s.serverError(w, r, err)
		return
	}
	s.redirect(w, r, "/admin/editions/"+url.PathEscape(r.PathValue("id"))+"?edition="+code, http.StatusSeeOther)
}

func (s *server) adminEdition(w http.ResponseWriter, r *http.Request, a adminRequest) {
	e, err := s.opts.Admin.Editions.Register(r.Context(), a.Portfolio.ID, domain.EditionID(r.PathValue("id")))
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	ap, err := s.opts.Admin.Photos.Find.Execute(r.Context(), a.Portfolio.ID, string(e.PhotoID))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	product, err := s.opts.Admin.Catalog.Find(r.Context(), a.Portfolio.ID, e.ProductID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := AdminEditionView{ID: string(e.ID), PhotoID: string(e.PhotoID), Photo: ap.Photo.Title, Label: product.Label,
		Size: strconv.Itoa(e.Size), Max: domain.MaxEditionSize, Signed: e.Signed, Left: a.N("%d print left out of|%d prints left out of", e.Left(false)),
		Started: e.Started(), InUse: len(e.Copies) > 0, Copies: s.copyRows(a.translator, e),
		HasTest: slices.ContainsFunc(e.Copies, func(c domain.EditionCopy) bool { return c.Test }),
		Today:   s.opts.Admin.Editions.Clock.Now().In(adminZone).Format(time.DateOnly)}
	if v.Started {
		v.Max = e.Size
	}
	if e.ClosedAt != nil {
		v.ClosedAt = a.Date(*e.ClosedAt)
	}
	data := s.adminPage(a, a.T("Limited edition"), "photos", v)
	data.Notice, data.Error = editionMessage(a.translator, r)
	s.renderAdmin(w, r, http.StatusOK, "edition", data)
}

func (s *server) adminEditionSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	size, signed := editionInput(r)
	e, err := s.opts.Admin.Editions.Update(r.Context(), a.Portfolio.ID, domain.EditionID(r.PathValue("id")), size, signed)
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/editions/"+string(e.ID)+"?ok=edition-saved", http.StatusSeeOther)
}

func (s *server) adminEditionClose(w http.ResponseWriter, r *http.Request, a adminRequest) {
	if r.PostFormValue("confirm") != "1" {
		s.editionFailed(w, r, a, editionErrors["confirm"].err)
		return
	}
	e, err := s.opts.Admin.Editions.Close(r.Context(), a.Portfolio.ID, domain.EditionID(r.PathValue("id")))
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/editions/"+string(e.ID)+"?ok=edition-closed", http.StatusSeeOther)
}

func (s *server) adminEditionDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := domain.EditionID(r.PathValue("id"))
	e, err := s.opts.Admin.Editions.Find(r.Context(), a.Portfolio.ID, id)
	if err == nil {
		err = s.opts.Admin.Editions.Delete(r.Context(), a.Portfolio.ID, id)
	}
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/photos/"+string(e.PhotoID)+"?ok=edition-deleted", http.StatusSeeOther)
}
