package web

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Register of a limited edition (F-73), on its page: every print, its owner and what became of it.

// CopyRow is a line of the register.
type CopyRow struct {
	ID, Number, Date string
	// OrderURL and Order lead to the order; empty for a print entered by hand.
	OrderURL, Order  string
	OrderCancelled   bool
	Holder, Note     string
	Signed           string
	Status, StatusAt string
	Proof, Test      bool
	// Held: the print still has an owner, its line can change. CanRelease: the number can be sold again.
	Held, CanRelease bool
	// CertificateURL is the certificate to print (F-75); empty for a test sale.
	CertificateURL string
}

// copyStatusLabels are message keys.
var copyStatusLabels = map[domain.CopyStatus]string{
	domain.CopyHeld: msg("Assigned"), domain.CopyReleased: msg("Cancelled, number free again"),
	domain.CopyDestroyed: msg("Destroyed, number withdrawn"), domain.CopyReplaced: msg("Replaced by a new print"),
}

func (s *server) registerAdminRegister(admin *http.ServeMux) {
	admin.HandleFunc("GET /admin/editions/{id}/register.csv", s.withAdmin(s.adminRegisterCSV))
	admin.HandleFunc("GET /admin/editions/{id}/copies/{copy}/certificate", s.withAdmin(s.adminCertificate))
	admin.HandleFunc("POST /admin/editions/{id}/copies", s.withAdmin(s.adminCopyRecord))
	admin.HandleFunc("POST /admin/editions/{id}/copies/{copy}", s.withAdmin(s.adminCopyChange))
}

func copyNumber(tr *translator, c domain.EditionCopy) string {
	if c.Proof {
		return tr.T("AP %d", c.Number)
	}
	if c.Test { // numbered apart: never to be confused with the real print of the same number
		return tr.T("Test %d", c.Number)
	}
	return strconv.Itoa(c.Number)
}

func (s *server) copyRows(tr *translator, v app.RegisterView) []CopyRow {
	day := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return tr.Date(t.In(adminZone))
	}
	var out []CopyRow
	for _, c := range v.Copies {
		row := CopyRow{ID: string(c.ID), Number: copyNumber(tr, c), Date: day(&c.AssignedAt), Holder: c.Holder, Note: c.Note, Signed: day(c.SignedAt),
			Status: tr.T(copyStatusLabels[c.Status]), StatusAt: day(c.EndedAt), Proof: c.Proof, Test: c.Test, Held: c.Status == domain.CopyHeld}
		row.CanRelease = row.Held && c.SignedAt == nil
		if row.Held && !c.Test {
			row.CertificateURL = s.path("/admin/editions/" + string(v.ID) + "/copies/" + string(c.ID) + "/certificate")
		}
		if o, ok := v.Orders[c.OrderID]; ok {
			row.OrderURL, row.Order, row.OrderCancelled = s.path("/admin/orders/"+string(o.ID)), o.Reference(), o.Status == domain.OrderCancelled
			row.Holder = o.CustomerName
			row.CanRelease = row.CanRelease && row.OrderCancelled
		}
		out = append(out, row)
	}
	return out
}

func (s *server) adminCopyRecord(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in := app.CopyInput{Proof: r.PostFormValue("kind") == "proof", Holder: r.PostFormValue("holder"), Note: r.PostFormValue("note")}
	if n := strings.TrimSpace(r.PostFormValue("number")); n != "" && !in.Proof {
		var err error
		if in.Number, err = strconv.Atoi(n); err != nil || in.Number < 1 {
			s.editionFailed(w, r, a, domain.ErrNumberTaken)
			return
		}
	}
	if _, err := s.opts.Admin.Editions.Record(r.Context(), a.Portfolio.ID, domain.EditionID(r.PathValue("id")), in); err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/editions/"+r.PathValue("id")+"?ok=register", http.StatusSeeOther)
}

// errSignatureDate: missing or future date, or a year typed by mistake.
var errSignatureDate = errors.New("invalid signature date")

func (s *server) adminCopyChange(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ctx, pid, uc := r.Context(), a.Portfolio.ID, s.opts.Admin.Editions
	id, c := domain.EditionID(r.PathValue("id")), domain.CopyID(r.PathValue("copy"))
	var err error
	switch r.PostFormValue("do") {
	case "sign":
		at, perr := time.ParseInLocation(time.DateOnly, r.PostFormValue("date"), adminZone)
		if perr != nil || at.Year() < 1900 || at.After(uc.Clock.Now()) {
			err = errSignatureDate
			break
		}
		err = uc.Sign(ctx, pid, id, c, &at)
	case "unsign":
		err = uc.Sign(ctx, pid, id, c, nil)
	case "release":
		err = uc.Release(ctx, pid, id, c)
	case "destroy":
		err = uc.Destroy(ctx, pid, id, c)
	case "replace":
		err = uc.Replace(ctx, pid, id, c)
	default:
		http.Error(w, a.T("The form could not be read."), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	s.redirect(w, r, "/admin/editions/"+string(id)+"?ok=register", http.StatusSeeOther)
}

// csvText keeps a spreadsheet from reading a text typed by a buyer as a formula.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (s *server) adminRegisterCSV(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.opts.Admin.Editions.Register(r.Context(), a.Portfolio.ID, domain.EditionID(r.PathValue("id")))
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	ap, err := s.opts.Admin.Photos.Find.Execute(r.Context(), a.Portfolio.ID, string(v.PhotoID))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	product, err := s.opts.Admin.Catalog.Find(r.Context(), a.Portfolio.ID, v.ProductID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+ap.Photo.Slug+"-"+strconv.Itoa(v.Size)+`.csv"`)
	h.Set("Cache-Control", "no-store")
	day := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.In(adminZone).Format(time.DateOnly)
	}
	yes := func(b bool) string {
		if b {
			return a.T("yes")
		}
		return ""
	}
	_, _ = w.Write([]byte("\ufeff")) // spreadsheets then read the accents
	out := csv.NewWriter(w)
	_ = out.Write([]string{a.T("Photo"), a.T("Size"), a.T("Edition"), a.T("Number"), a.T("Date"), a.T("Order number"), a.T("Owner"), a.T("Note"),
		a.T("Signed on"), a.T("State"), a.T("State changed on"), a.T("Test")})
	for i, row := range s.copyRows(a.translator, v) {
		c := v.Copies[i]
		_ = out.Write([]string{csvText(ap.Photo.Title), csvText(product.Label), strconv.Itoa(v.Size), row.Number, day(&c.AssignedAt), row.Order,
			csvText(row.Holder), csvText(row.Note), day(c.SignedAt), row.Status, day(c.EndedAt), yes(c.Test)})
	}
	out.Flush()
}

// CertificateView is a certificate of authenticity to print (F-75).
type CertificateView struct {
	EditionID, Site, Photo, Author, Size, Number, Edition string
	// Signed is empty as long as the print is not signed: the date is then written by hand.
	Signed string
	// Image is the address of the web size of the photo.
	Image string
}

func (s *server) adminCertificate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := domain.EditionID(r.PathValue("id"))
	c, err := s.opts.Admin.Editions.Certificate(r.Context(), a.Portfolio.ID, id, domain.CopyID(r.PathValue("copy")))
	if err != nil {
		s.editionFailed(w, r, a, err)
		return
	}
	product, err := s.opts.Admin.Catalog.Find(r.Context(), a.Portfolio.ID, c.Edition.ProductID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	view := CertificateView{EditionID: string(id), Site: a.Portfolio.Name, Photo: c.Photo.Title, Author: c.Author, Size: product.Label,
		Number: a.T("No. %d of %d", c.Copy.Number, c.Edition.Size), Edition: a.N("Limited edition of %d print in this size|Limited edition of %d prints in this size", c.Edition.Size)}
	if c.Copy.Proof {
		view.Number = a.T("Artist's proof no. %d", c.Copy.Number)
	}
	if c.Copy.SignedAt != nil {
		view.Signed = a.translator.Date(c.Copy.SignedAt.In(adminZone))
	}
	if img, err := s.image(c.Photo, "24rem", 960, true); err == nil {
		view.Image = img.Src
	}
	s.renderAdmin(w, r, http.StatusOK, "certificate", s.adminPage(a, a.T("Certificate of authenticity"), "photos", view))
}
