package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Product catalog (F-33).

// ProductChoice is a product offered (or not) on the page of a photo.
type ProductChoice struct {
	ID, Label, Price string
	Active, Checked  bool
	// Numbered: sold only in limited editions. Waiting: offered, but hidden until its edition exists.
	Numbered, Waiting bool
}

// AdminProductRow is a product of the catalog.
type AdminProductRow struct {
	ID, Kind, KindLabel, Label, Price, Provider, ProviderRef string
	// Shipping names the group, the rate of the product, or both; empty: not charged.
	Shipping string
	Active   bool
	Photos   int
}

// Option is a choice of a drop-down list.
type Option struct {
	Value, Label string
	Selected     bool
}

// ProductFormView is the form of a product (creation or editing).
type ProductFormView struct {
	ID, Label, Price, ProviderRef string
	Active                        bool
	Kinds, Providers              []Option
	Photos                        int
	// Shipping is nil without shipping costs in the admin.
	Shipping *ProductShipping
}

type AdminProductsView struct {
	Products []AdminProductRow
	// HasShipping: at least one product has shipping costs.
	HasShipping bool
	Form        ProductFormView
}

// productKindLabels and printLabLabels are message keys.
var productKindLabels = map[domain.ProductKind]string{
	domain.ProductPrint: msg("Print"), domain.ProductNumbered: msg("Numbered art print"), domain.ProductObject: msg("Object"), domain.ProductBook: msg("Book"),
}

var printLabLabels = map[string]string{"manual": msg("By hand"), "gelato": "Gelato"}

func (s *server) registerAdminCatalog(admin *http.ServeMux) {
	if s.opts.Admin.Catalog == nil {
		return
	}
	admin.HandleFunc("GET /admin/products", s.withAdmin(s.adminProducts))
	admin.HandleFunc("POST /admin/products", s.withAdmin(s.adminProductCreate))
	admin.HandleFunc("GET /admin/products/{id}", s.withAdmin(s.adminProductForm))
	admin.HandleFunc("POST /admin/products/{id}", s.withAdmin(s.adminProductSave))
	admin.HandleFunc("POST /admin/products/{id}/delete", s.withAdmin(s.adminProductDelete))
}

func productForm(tr *translator, p domain.Product, price string) ProductFormView {
	f := ProductFormView{ID: string(p.ID), Label: p.Label, Price: price, ProviderRef: p.ProviderRef, Active: p.Active}
	for _, k := range domain.ProductKinds {
		// Older catalogs could offer a “book” on a photo; new ones have their own page (F-44).
		if k == domain.ProductBook && p.Kind != k {
			continue
		}
		f.Kinds = append(f.Kinds, Option{Value: string(k), Label: tr.T(productKindLabels[k]), Selected: k == p.Kind})
	}
	f.Providers = printLabOptions(tr, p.Provider)
	return f
}

func printLabOptions(tr *translator, selected string) (out []Option) {
	for _, l := range domain.PrintLabs {
		out = append(out, Option{Value: l, Label: tr.T(printLabLabels[l]), Selected: l == selected})
	}
	return out
}

// priceInput shows a price in a field: “65” or “65.50”.
func priceInput(tr *translator, cents int) string {
	point := "."
	if tr.locale == domain.LocaleFrench {
		point = ","
	}
	if cents%100 == 0 {
		return strconv.Itoa(cents / 100)
	}
	return strconv.Itoa(cents/100) + point + strconv.Itoa(cents%100/10) + strconv.Itoa(cents%10)
}

func (s *server) productsView(r *http.Request, a adminRequest) (AdminProductsView, error) {
	list, err := s.opts.Admin.Catalog.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		return AdminProductsView{}, err
	}
	v := AdminProductsView{Form: productForm(a.translator, domain.Product{Kind: domain.ProductPrint, Provider: "manual", Active: true}, "")}
	if v.Form.Shipping, err = s.productShipping(r.Context(), a.translator, domain.Product{PortfolioID: a.Portfolio.ID}); err != nil {
		return v, err
	}
	groups := map[string]string{}
	if v.Form.Shipping != nil {
		for _, g := range v.Form.Shipping.Groups[1:] {
			groups[g.Value] = g.Label
		}
	}
	for _, u := range list {
		p := u.Product
		shipping := groups[string(p.ShippingGroup)]
		if p.OwnShipping {
			own := a.T("%s, then %s", shippingPrice(a.translator, p.Shipping.FirstCents), shippingPrice(a.translator, p.Shipping.ExtraCents))
			shipping = strings.TrimPrefix(shipping+" · "+own, " · ")
		}
		v.HasShipping = v.HasShipping || shipping != ""
		v.Products = append(v.Products, AdminProductRow{ID: string(p.ID), Kind: string(p.Kind), KindLabel: a.T(productKindLabels[p.Kind]), Label: p.Label,
			Price: a.Price(p.PriceCents, p.Currency), Provider: a.T(printLabLabels[p.Provider]), ProviderRef: p.ProviderRef, Active: p.Active, Photos: u.Photos, Shipping: shipping})
	}
	return v, nil
}

func (s *server) adminProducts(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.productsView(r, a)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.adminPage(a, a.T("Products"), "products", v)
	switch r.URL.Query().Get("ok") {
	case "created":
		data.Notice = a.T("Product added. Offer it on a photo from the page of that photo.")
	case "saved":
		data.Notice = a.T("Product saved.")
	case "deleted":
		data.Notice = a.T("Product deleted from the catalog and from the photos.")
	}
	s.renderAdmin(w, r, http.StatusOK, "products", data)
}

// productInput reads the form; non-empty message: input refused.
func productInput(tr *translator, r *http.Request) (app.ProductInput, string) {
	in := app.ProductInput{Kind: domain.ProductKind(r.PostFormValue("kind")), Label: r.PostFormValue("label"),
		Provider: r.PostFormValue("provider"), ProviderRef: r.PostFormValue("provider_ref"), Active: r.PostFormValue("active") == "1"}
	cents, err := domain.ParsePrice(r.PostFormValue("price"))
	if err != nil {
		return in, tr.T("Enter the price in euros, for example 65 or 65.50 (€100,000 at most).")
	}
	in.PriceCents = cents
	var msg string
	in.ShippingGroup, in.OwnShipping, in.Shipping, msg = productShippingInput(tr, r)
	return in, msg
}

func productError(tr *translator, err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidProductLabel):
		return tr.T("The label is required (120 characters at most), for example “30 × 40 cm print, matte paper”.")
	case errors.Is(err, domain.ErrInvalidPrice):
		return tr.T("Enter the price in euros, for example 65 or 65.50 (€100,000 at most).")
	case errors.Is(err, domain.ErrInvalidProductKind):
		return tr.T("Unknown product type.")
	case errors.Is(err, app.ErrProductNumbered):
		return tr.T("Limited prints are already numbered or being paid for in this size: its name and its type can no longer change. Add another product instead.")
	case errors.Is(err, app.ErrProductLimited):
		return tr.T("A photo has a limited edition in this size: its type can no longer change. Add another product instead.")
	case errors.Is(err, app.ErrPrintProduct):
		return tr.T("Gelato does not know this lab reference: copy the product UID from your Gelato account.")
	case errors.Is(err, app.ErrShippingGroupNotFound):
		return tr.T("This shipping group does not exist any more: choose another one.")
	case errors.Is(err, domain.ErrInvalidPrintLab):
		return tr.T("Unknown print provider.")
	}
	return ""
}

// formBack puts the refused input back in the form.
func (s *server) formBack(a adminRequest, r *http.Request, in app.ProductInput, id string) (ProductFormView, error) {
	f := productForm(a.translator, domain.Product{ID: domain.ProductID(id), Kind: in.Kind, Label: in.Label, Provider: in.Provider, ProviderRef: in.ProviderRef, Active: in.Active},
		strings.TrimSpace(r.PostFormValue("price")))
	var err error
	f.Shipping, err = s.productShipping(r.Context(), a.translator, domain.Product{PortfolioID: a.Portfolio.ID,
		ShippingGroup: domain.ShippingGroupID(r.PostFormValue("shipping_group"))})
	if f.Shipping != nil {
		f.Shipping.First, f.Shipping.Extra = r.PostFormValue("shipping_first"), r.PostFormValue("shipping_extra")
	}
	return f, err
}

func (s *server) adminProductCreate(w http.ResponseWriter, r *http.Request, a adminRequest) {
	in, msg := productInput(a.translator, r)
	if msg == "" {
		_, err := s.opts.Admin.Catalog.Create(r.Context(), a.Portfolio.ID, in)
		if err == nil {
			s.redirect(w, r, "/admin/products?ok=created", http.StatusSeeOther)
			return
		}
		if msg = productError(a.translator, err); msg == "" {
			s.serverError(w, r, err)
			return
		}
	}
	v, err := s.productsView(r, a)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if v.Form, err = s.formBack(a, r, in, ""); err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.adminPage(a, a.T("Products"), "products", v)
	data.Error = msg
	s.renderAdmin(w, r, http.StatusUnprocessableEntity, "products", data)
}

func (s *server) productNotFound(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrProductNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Product not found", "This product does not exist or has been deleted.")
		return
	}
	s.serverError(w, r, err)
}

func (s *server) productPage(w http.ResponseWriter, r *http.Request, a adminRequest, status int, f ProductFormView, msg string) {
	counts, err := s.opts.Admin.Catalog.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, u := range counts {
		if string(u.Product.ID) == f.ID {
			f.Photos = u.Photos
		}
	}
	data := s.adminPage(a, f.Label, "products", f)
	data.Error = msg
	s.renderAdmin(w, r, status, "product", data)
}

func (s *server) adminProductForm(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p, err := s.opts.Admin.Catalog.Find(r.Context(), a.Portfolio.ID, domain.ProductID(r.PathValue("id")))
	if err != nil {
		s.productNotFound(w, r, a, err)
		return
	}
	var msg string
	if r.URL.Query().Get("error") == "orders" {
		msg = a.T("This product is part of orders, or has numbered prints: it stays in the catalog for the record. Untick “For sale” to remove it from the photos.")
	}
	if r.URL.Query().Get("error") == "payment" {
		msg = a.T("A visitor opened the payment of this product less than 40 minutes ago: untick “For sale” now and delete it later.")
	}
	f := productForm(a.translator, p, priceInput(a.translator, p.PriceCents))
	if f.Shipping, err = s.productShipping(r.Context(), a.translator, p); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.productPage(w, r, a, http.StatusOK, f, msg)
}

func (s *server) adminProductSave(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	in, msg := productInput(a.translator, r)
	if msg == "" {
		_, err := s.opts.Admin.Catalog.Update(r.Context(), a.Portfolio.ID, domain.ProductID(id), in)
		if err == nil {
			s.redirect(w, r, "/admin/products?ok=saved", http.StatusSeeOther)
			return
		}
		if msg = productError(a.translator, err); msg == "" {
			s.productNotFound(w, r, a, err)
			return
		}
	}
	if _, err := s.opts.Admin.Catalog.Find(r.Context(), a.Portfolio.ID, domain.ProductID(id)); err != nil {
		s.productNotFound(w, r, a, err)
		return
	}
	f, err := s.formBack(a, r, in, id)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.productPage(w, r, a, http.StatusUnprocessableEntity, f, msg)
}

func (s *server) adminProductDelete(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	err := s.opts.Admin.Catalog.Delete(r.Context(), a.Portfolio.ID, domain.ProductID(id))
	switch {
	case err == nil:
		s.redirect(w, r, "/admin/products?ok=deleted", http.StatusSeeOther)
	case errors.Is(err, app.ErrCheckoutOpen):
		s.redirect(w, r, "/admin/products/"+id+"?error=payment", http.StatusSeeOther)
	case errors.Is(err, app.ErrProductHasOrders):
		s.redirect(w, r, "/admin/products/"+id+"?error=orders", http.StatusSeeOther)
	default:
		s.productNotFound(w, r, a, err)
	}
}
