package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Shipping costs of the portfolio (F-80).

// ShippingRow is a group of the list.
type ShippingRow struct {
	ID, Name, First, Extra string
	// Above is the other price from a given amount; empty: none.
	Above    string
	Products int
}

// ShippingFormView is the form of a group (creation or editing), as typed.
type ShippingFormView struct {
	ID, Name, First, Extra, From, FromPrice string
	Products                                int
}

type AdminShippingView struct {
	Groups []ShippingRow
	Form   ShippingFormView
	// Unassigned are the products for sale without shipping costs, while there are groups.
	Unassigned []Link
}

// ProductShipping is the shipping part of the form of a product.
type ProductShipping struct {
	Groups       []Option
	First, Extra string
}

func (s *server) registerAdminShipping(admin *http.ServeMux) {
	if s.opts.Admin.Shipping == nil {
		return
	}
	admin.HandleFunc("GET /admin/shipping", s.withAdmin(s.adminShipping))
	admin.HandleFunc("POST /admin/shipping", s.withAdmin(s.adminShippingCreate))
	admin.HandleFunc("GET /admin/shipping/{id}", s.withAdmin(s.adminShippingForm))
	admin.HandleFunc("POST /admin/shipping/{id}", s.withAdmin(s.adminShippingSave))
	admin.HandleFunc("POST /admin/shipping/{id}/delete", s.withAdmin(s.adminShippingDelete))
}

// optionalPrices reads two prices that go together: both empty (set is false), or both given.
func optionalPrices(a, b string) (first, second int, set bool, err error) {
	if strings.TrimSpace(a) == "" && strings.TrimSpace(b) == "" {
		return 0, 0, false, nil
	}
	if first, err = domain.ParsePrice(a); err == nil {
		second, err = domain.ParsePrice(b)
	}
	return first, second, err == nil, err
}

// shippingInput reads the form; non-empty message: input refused.
func shippingInput(tr *translator, r *http.Request) (domain.ShippingGroup, ShippingFormView, string) {
	f := ShippingFormView{Name: r.PostFormValue("name"), First: r.PostFormValue("first"), Extra: r.PostFormValue("extra"),
		From: r.PostFormValue("from"), FromPrice: r.PostFormValue("from_price")}
	g := domain.ShippingGroup{Name: f.Name}
	var err1, err2 error
	g.Rate.FirstCents, err1 = domain.ParsePrice(f.First)
	g.Rate.ExtraCents, err2 = domain.ParsePrice(f.Extra)
	if err1 != nil || err2 != nil {
		return g, f, tr.T("Enter both prices in euros, for example 5 or 5.50. Enter 0 for free shipping.")
	}
	from, price, set, err := optionalPrices(f.From, f.FromPrice)
	if err != nil || set && from == 0 {
		return g, f, tr.T("For another price from a given amount, enter both the amount and the price, or leave both empty.")
	}
	g.FromCents, g.FromPriceCents = from, price
	return g, f, ""
}

func shippingError(tr *translator, err error) string {
	if errors.Is(err, domain.ErrInvalidShippingGroupName) {
		return tr.T("The name of the group is required (%d characters at most).", domain.MaxShippingGroupName)
	}
	return ""
}

func shippingForm(tr *translator, u app.ShippingGroupUsage) ShippingFormView {
	g := u.Group
	f := ShippingFormView{ID: string(g.ID), Name: g.Name, First: priceInput(tr, g.Rate.FirstCents), Extra: priceInput(tr, g.Rate.ExtraCents), Products: u.Products}
	if g.FromCents > 0 {
		f.From, f.FromPrice = priceInput(tr, g.FromCents), priceInput(tr, g.FromPriceCents)
	}
	return f
}

// shippingPrice writes a shipping cost: “Free” rather than “€0”.
func shippingPrice(tr *translator, cents int) string {
	if cents == 0 {
		return tr.T("Free")
	}
	return tr.Price(cents, "EUR")
}

func (s *server) shippingPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, f ShippingFormView, notice, msg string) {
	list, err := s.opts.Admin.Shipping.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := AdminShippingView{Form: f}
	for _, u := range list {
		g := u.Group
		row := ShippingRow{ID: string(g.ID), Name: g.Name, First: shippingPrice(a.translator, g.Rate.FirstCents), Extra: shippingPrice(a.translator, g.Rate.ExtraCents), Products: u.Products}
		if g.FromCents > 0 {
			row.Above = a.T("%s from %s", shippingPrice(a.translator, g.FromPriceCents), a.Price(g.FromCents, "EUR"))
		}
		v.Groups = append(v.Groups, row)
	}
	if len(list) > 0 && s.opts.Admin.Catalog != nil {
		products, err := s.opts.Admin.Catalog.List(r.Context(), a.Portfolio.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, u := range products {
			if p := u.Product; p.Active && p.ShippingGroup == "" && !p.OwnShipping {
				v.Unassigned = append(v.Unassigned, Link{URL: s.path("/admin/products/" + string(p.ID)), Label: p.Label})
			}
		}
	}
	if len(list) > 0 && s.canManageBooks() {
		books, err := s.opts.Admin.Books.List(r.Context(), a.Portfolio.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, b := range books {
			if p := b.Product; p.Active && p.ShippingGroup == "" && !p.OwnShipping {
				v.Unassigned = append(v.Unassigned, Link{URL: s.path("/admin/books/" + string(b.ID)), Label: b.Title})
			}
		}
	}
	data := s.adminPage(a, a.T("Shipping costs"), "shipping", v)
	data.Notice, data.Error = notice, msg
	s.renderAdmin(w, r, status, "shipping", data)
}

func (s *server) adminShipping(w http.ResponseWriter, r *http.Request, a adminRequest) {
	notice := ""
	switch r.URL.Query().Get("ok") {
	case "created":
		notice = a.T("Group added. Choose it on the page of each product concerned.")
	case "saved":
		notice = a.T("Group saved.")
	case "deleted":
		notice = a.T("Group deleted.")
	}
	s.shippingPage(w, r, a, http.StatusOK, ShippingFormView{}, notice, "")
}

func (s *server) adminShippingCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	g, f, msg := shippingInput(a.translator, r)
	if msg == "" {
		err := s.opts.Admin.Shipping.Create(r.Context(), a.Portfolio.ID, g)
		if err == nil {
			s.redirect(w, r, "/admin/shipping?ok=created", http.StatusSeeOther)
			return
		}
		if msg = shippingError(a.translator, err); msg == "" {
			s.serverError(w, r, err)
			return
		}
	}
	s.shippingPage(w, r, a, http.StatusUnprocessableEntity, f, "", msg)
}

func (s *server) shippingGroupPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, name string, f ShippingFormView, msg string) {
	data := s.adminPage(a, name, "shipping", f)
	data.Error = msg
	s.renderAdmin(w, r, status, "shipping-group", data)
}

func (s *server) shippingNotFound(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrShippingGroupNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Group not found", "This shipping group does not exist or has been deleted.")
		return
	}
	s.serverError(w, r, err)
}

func (s *server) adminShippingForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	u, err := s.opts.Admin.Shipping.Find(r.Context(), a.Portfolio.ID, domain.ShippingGroupID(r.PathValue("id")))
	if err != nil {
		s.shippingNotFound(w, r, a, err)
		return
	}
	msg := ""
	if r.URL.Query().Get("error") == "products" {
		msg = a.T("Products are still in this group: choose another group on their pages first.")
	}
	s.shippingGroupPage(w, r, a, http.StatusOK, u.Group.Name, shippingForm(a.translator, u), msg)
}

func (s *server) adminShippingSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := domain.ShippingGroupID(r.PathValue("id"))
	u, err := s.opts.Admin.Shipping.Find(r.Context(), a.Portfolio.ID, id)
	if err != nil {
		s.shippingNotFound(w, r, a, err)
		return
	}
	g, f, msg := shippingInput(a.translator, r)
	if msg == "" {
		err := s.opts.Admin.Shipping.Update(r.Context(), a.Portfolio.ID, id, g)
		if err == nil {
			s.redirect(w, r, "/admin/shipping?ok=saved", http.StatusSeeOther)
			return
		}
		if msg = shippingError(a.translator, err); msg == "" {
			s.shippingNotFound(w, r, a, err)
			return
		}
	}
	f.ID, f.Products = string(id), u.Products
	s.shippingGroupPage(w, r, a, http.StatusUnprocessableEntity, u.Group.Name, f, msg)
}

func (s *server) adminShippingDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	err := s.opts.Admin.Shipping.Delete(r.Context(), a.Portfolio.ID, domain.ShippingGroupID(id))
	switch {
	case err == nil:
		s.redirect(w, r, "/admin/shipping?ok=deleted", http.StatusSeeOther)
	case errors.Is(err, app.ErrShippingGroupUsed):
		s.redirect(w, r, "/admin/shipping/"+id+"?error=products", http.StatusSeeOther)
	default:
		s.shippingNotFound(w, r, a, err)
	}
}

// ---- Shipping of a product ----

var errHalfShippingRate = errors.New("incomplete or invalid shipping rate")

// productShippingInput reads the shipping fields of a product or of a book.
func productShippingInput(r *http.Request) (group domain.ShippingGroupID, own bool, rate domain.ShippingRate, err error) {
	group = domain.ShippingGroupID(r.PostFormValue("shipping_group"))
	first, extra, own, err := optionalPrices(r.PostFormValue("shipping_first"), r.PostFormValue("shipping_extra"))
	if err != nil {
		return group, false, rate, errHalfShippingRate
	}
	return group, own, domain.ShippingRate{FirstCents: first, ExtraCents: extra}, nil
}

// productShippingError is the message of an expected error of these fields; empty: another error.
func productShippingError(tr *translator, err error) string {
	switch {
	case errors.Is(err, errHalfShippingRate):
		return tr.T("For a shipping rate of its own, enter both prices, or leave both empty.")
	case errors.Is(err, app.ErrShippingGroupNotFound):
		return tr.T("This shipping group does not exist any more: choose another one.")
	}
	return ""
}

// typedShipping puts the refused input back in these fields.
func (s *server) typedShipping(a adminRequest, r *http.Request) (*ProductShipping, error) {
	v, err := s.productShipping(r.Context(), a.translator, domain.Product{PortfolioID: a.Portfolio.ID,
		ShippingGroup: domain.ShippingGroupID(r.PostFormValue("shipping_group"))})
	if v != nil {
		v.First, v.Extra = r.PostFormValue("shipping_first"), r.PostFormValue("shipping_extra")
	}
	return v, err
}

// productShipping fills the shipping part of the form of a product; nil without shipping groups in
// the admin.
func (s *server) productShipping(ctx context.Context, tr *translator, p domain.Product) (*ProductShipping, error) {
	if s.opts.Admin.Shipping == nil {
		return nil, nil
	}
	list, err := s.opts.Admin.Shipping.List(ctx, p.PortfolioID)
	if err != nil {
		return nil, err
	}
	v := &ProductShipping{Groups: []Option{{Label: tr.T("No group"), Selected: p.ShippingGroup == ""}}}
	for _, u := range list {
		v.Groups = append(v.Groups, Option{Value: string(u.Group.ID), Label: u.Group.Name, Selected: u.Group.ID == p.ShippingGroup})
	}
	if p.OwnShipping {
		v.First, v.Extra = priceInput(tr, p.Shipping.FirstCents), priceInput(tr, p.Shipping.ExtraCents)
	}
	return v, nil
}
