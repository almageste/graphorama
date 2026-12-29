package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Cart (Q-03, F-40): kept in a browser cookie, without an account or storage on the server. The
// cookie only contains the visitor's choices (photo or book, format, quantity): prices are always read
// again from the catalog. It is a cookie needed for the requested service, not a tracker.

const (
	cartCookie = "graphorama_cart"
	// cartCookieMaxAge: a forgotten cart is erased after 30 days.
	cartCookieMaxAge = 30 * 24 * time.Hour
	// maxCartEntries bounds the reading of the cookie (duplicate lines included).
	maxCartEntries = 2 * domain.MaxCartLines
)

// readCart reads the visitor's cart: “photo:product:quantity” separated by “|”, “:product:quantity” for a
// book. An unreadable entry is ignored: the cookie may have been edited by hand.
func readCart(r *http.Request) []app.CartLine {
	c, err := r.Cookie(cartCookie)
	if err != nil {
		return nil
	}
	var lines []app.CartLine
	for i, entry := range strings.Split(c.Value, "|") {
		if i == maxCartEntries {
			break
		}
		parts := strings.Split(entry, ":")
		if len(parts) != 3 || (parts[0] != "" && !domain.IsValidSlug(parts[0])) || !validProductID(parts[1]) {
			continue
		}
		qty, err := strconv.Atoi(parts[2])
		if err != nil || qty < 1 || qty > domain.MaxOrderQuantity {
			continue
		}
		lines = append(lines, app.CartLine{PhotoSlug: parts[0], Product: domain.ProductID(parts[1]), Quantity: qty})
	}
	return lines
}

// validProductID accepts a product identifier (UUID, or short in-memory identifier).
func validProductID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// writeCart saves the cart; an empty cart deletes the cookie. The cookie stays readable by
// JavaScript: the menu shows the number of items without making the page specific to the visitor.
func (s *server) writeCart(w http.ResponseWriter, lines []app.CartLine) {
	c := &http.Cookie{Name: cartCookie, Path: s.cookiePath("/"), Secure: s.opts.HTTPS, SameSite: http.SameSiteLaxMode}
	if len(lines) == 0 {
		c.MaxAge = -1
	} else {
		entries := make([]string, len(lines))
		for i, l := range lines {
			entries[i] = l.PhotoSlug + ":" + string(l.Product) + ":" + strconv.Itoa(l.Quantity)
		}
		c.Value, c.MaxAge = strings.Join(entries, "|"), int(cartCookieMaxAge.Seconds())
	}
	http.SetCookie(w, c)
}

func sameLines(a, b []app.CartLine) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// CartView is the “Cart” page.
type CartView struct {
	Items []CartItemView
	Total string
	// Shipping is included in Total; empty: the site charges none (F-80).
	Shipping string
	// Count is the number of prints, or of items if there is a book (sum of the quantities).
	Count string
	// Notice reports an addition or removed items; Error a payment that could not be opened.
	Notice, Error string
	PaymentBy     string
	// Quantities are the quantities offered (1 to domain.MaxOrderQuantity).
	Quantities []int
}

// CartItemView is an item of the cart.
type CartItemView struct {
	Title    string
	PhotoURL string
	Image    *ImageView
	// Photo or Book, and Product, identify the item in the edit forms.
	Photo, Book, Product string
	Format               string
	Unit                 string
	Quantity             int
	Amount               string
	// Edition describes a limited print, whose quantity stays at one.
	Edition string
}

// cartNotice is the message of the "Cart" page for its "cart" parameter.
func cartNotice(tr *translator, key string) string {
	switch key {
	case "added":
		return tr.T("The print is in your cart.")
	case "limited":
		return tr.T("The print is in your cart: an order holds one print of a limited edition at most.")
	case "book":
		return tr.T("The book is in your cart.")
	case "book-capped":
		return tr.T("The book is in your cart, with %d copies: this is the maximum.", domain.MaxOrderQuantity)
	case "together":
		return tr.T("Your cart already held items: here is the whole order, check it before paying.")
	case "removed":
		return tr.T("The item has been removed from your cart.")
	case "capped":
		return tr.T("The print is in your cart, with %d copies: this is the maximum per print, so the quantity has been lowered to %d.", domain.MaxOrderQuantity, domain.MaxOrderQuantity)
	}
	return ""
}

func (s *server) cart(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	lines := readCart(r)
	v, err := s.opts.Cart.Execute(r.Context(), p.ID, lines)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	// The cart read again (duplicates grouped, unavailable items removed) replaces the old one.
	if !sameLines(v.Lines, lines) {
		s.writeCart(w, v.Lines)
	}
	q, tr := r.URL.Query(), s.tr(p)
	view := CartView{Notice: cartNotice(tr, q.Get("cart")), Error: purchaseError(tr, q.Get("purchase")), PaymentBy: s.opts.PaymentBy}
	if v.Dropped > 0 {
		view.Notice = tr.T("Some items are no longer on offer: they have been removed from your cart.")
	}
	for n := 1; n <= domain.MaxOrderQuantity; n++ {
		view.Quantities = append(view.Quantities, n)
	}
	var stock func(domain.EditionRegister) app.Stock
	count, books := 0, false
	for _, it := range v.Items {
		item := CartItemView{Title: it.Title(), PhotoURL: s.path(photoURL(it.Photo.Slug)), Photo: it.Photo.Slug, Product: string(it.Product.ID),
			Format: it.Product.Label, Unit: tr.Price(it.Product.PriceCents, it.Product.Currency), Quantity: it.Quantity,
			Amount: tr.Price(it.AmountCents(), it.Product.Currency)}
		picture := it.Photo
		if b := it.Book; b != nil {
			cover, _ := b.Cover()
			books, item.Book, item.PhotoURL, picture = true, b.Slug, s.path(bookURL(b.Slug)), asPhoto(cover, b.Title)
		}
		if img, err := s.image(picture, "8rem", 480, false); err == nil {
			item.Image = &img
		}
		if it.Edition != nil {
			if stock == nil {
				stock = s.opts.Checkout.Stock(r.Context(), p.ID)
			}
			item.Edition = editionText(tr, *it.Edition, stock(*it.Edition))
		}
		view.Items = append(view.Items, item)
		count += it.Quantity
	}
	if len(v.Items) > 0 {
		view.Total, view.Count = tr.Price(v.TotalCents+v.Shipping.Cents, v.Currency), tr.N("%d print|%d prints", count)
		if books {
			view.Count = tr.N("%d item|%d items", count)
		}
	}
	if v.Shipping.Charged {
		view.Shipping = shippingPrice(tr, v.Shipping.Cents)
	}
	data := s.newPage(p, tr.T("Cart"), "")
	data.NoStore, data.Nav = true, "cart"
	data.Body = view
	s.render(w, r, http.StatusOK, "cart", data)
}

// itemPage is the page an order form was sent from: the one of a photo, or of a book.
func itemPage(form url.Values) string {
	if book := form.Get("book"); book != "" && form.Get("photo") == "" {
		return "/books/" + url.PathEscape(book)
	}
	return "/photos/" + url.PathEscape(form.Get("photo"))
}

// badChoice is the reason of a refused purchase: a book has a single format.
func badChoice(photo string) string {
	if photo == "" {
		return "quantity"
	}
	return "format"
}

// cartForm reads the item of a cart form: photo or book, product and quantity.
func cartForm(w http.ResponseWriter, r *http.Request) (app.CartLine, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		return app.CartLine{}, false
	}
	l := app.CartLine{PhotoSlug: r.PostForm.Get("photo"), Product: domain.ProductID(r.PostForm.Get("product")), Quantity: 1}
	if v := strings.TrimSpace(r.PostForm.Get("quantity")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			n = -1
		}
		l.Quantity = n
	}
	slug := l.PhotoSlug
	if slug == "" {
		slug = r.PostForm.Get("book")
	}
	return l, domain.IsValidSlug(slug) && validProductID(string(l.Product))
}

// cartAdd adds a print from the photo page, or a book from its page, then goes back to it: the visitor carries on browsing.
func (s *server) cartAdd(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	w.Header().Set("Cache-Control", "no-store")
	l, ok := cartForm(w, r)
	if !ok {
		http.Error(w, s.tr(p).T("The form could not be read."), http.StatusBadRequest)
		return
	}
	back := func(param string) {
		s.redirect(w, r, itemPage(r.PostForm)+"?"+param+"#purchase", http.StatusSeeOther)
	}
	if l.Quantity < 1 || l.Quantity > domain.MaxOrderQuantity {
		back("purchase=" + badChoice(l.PhotoSlug))
		return
	}
	// The print must be orderable: published photo, format sold online for it.
	v, err := s.opts.Cart.Execute(r.Context(), p.ID, []app.CartLine{l})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(v.Items) == 0 {
		// Photo hidden in the meantime: the page will answer “not found”.
		back("purchase=" + badChoice(l.PhotoSlug))
		return
	}
	lines := app.MergeCartLines(append(readCart(r), l))
	capped, limited := false, false
	for i := range lines {
		if v.Items[0].Edition != nil && lines[i].PhotoSlug == l.PhotoSlug && lines[i].Product == l.Product && lines[i].Quantity > 1 {
			lines[i].Quantity, limited = 1, true
		}
		if lines[i].Quantity > domain.MaxOrderQuantity {
			lines[i].Quantity, capped = domain.MaxOrderQuantity, true
		}
	}
	if len(lines) > domain.MaxCartLines {
		back("purchase=cart-full")
		return
	}
	s.writeCart(w, lines)
	switch book := v.Items[0].Book != nil; {
	case book && capped:
		back("cart=book-capped")
		return
	case book:
		back("cart=book")
		return
	}
	if capped {
		back("cart=capped")
		return
	}
	if limited {
		back("cart=limited")
		return
	}
	back("cart=added")
}

// orderWithCart handles "Order" on the page of a photo or a book when the cart already holds items:
// the item joins them and the visitor checks the whole order on the "Cart" page, so that nothing is
// left behind. It returns false if there is nothing to group: the direct purchase goes on, and
// explains what is wrong with an item that cannot be ordered.
func (s *server) orderWithCart(w http.ResponseWriter, r *http.Request, p domain.Portfolio, l app.CartLine) bool {
	lines := app.MergeCartLines(readCart(r))
	if s.opts.Cart == nil || len(lines) == 0 || l.Quantity < 1 || l.Quantity > domain.MaxOrderQuantity {
		return false
	}
	item, err := s.opts.Cart.Execute(r.Context(), p.ID, []app.CartLine{l})
	if err == nil && (len(item.Items) == 0 || item.Items[0].Edition != nil && l.Quantity > 1) {
		return false
	}
	var cart app.CartView
	if err == nil {
		cart, err = s.opts.Cart.Execute(r.Context(), p.ID, lines)
	}
	if err != nil {
		s.serverError(w, r, err)
		return true
	}
	if len(cart.Items) == 0 {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	// "Add to cart" then "Order" on the same page is a single wish: the quantities are not added up.
	known := false
	for i := range lines {
		if lines[i].PhotoSlug == l.PhotoSlug && lines[i].Product == l.Product {
			lines[i].Quantity, known = max(lines[i].Quantity, l.Quantity), true
		}
	}
	if !known {
		lines = append(lines, l)
	}
	if len(lines) > domain.MaxCartLines {
		s.redirect(w, r, itemPage(r.PostForm)+"?purchase=cart-full#purchase", http.StatusSeeOther)
		return true
	}
	s.writeCart(w, lines)
	s.redirect(w, r, "/cart?cart=together", http.StatusSeeOther)
	return true
}

// cartUpdate changes the quantity of a cart item; 0 removes it.
func (s *server) cartUpdate(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	w.Header().Set("Cache-Control", "no-store")
	l, ok := cartForm(w, r)
	if !ok || l.Quantity < 0 || l.Quantity > domain.MaxOrderQuantity {
		http.Error(w, s.tr(p).T("The form could not be read."), http.StatusBadRequest)
		return
	}
	var lines []app.CartLine
	for _, c := range app.MergeCartLines(readCart(r)) {
		if c.PhotoSlug == l.PhotoSlug && c.Product == l.Product {
			if l.Quantity == 0 {
				continue
			}
			c.Quantity = l.Quantity
		}
		lines = append(lines, c)
	}
	s.writeCart(w, lines)
	next := "/cart"
	if l.Quantity == 0 {
		next += "?cart=removed"
	}
	s.redirect(w, r, next, http.StatusSeeOther)
}

// cartCount returns the number of orderable prints and books in the cart, for the menu link: public pages are
// the same for everyone (cacheable), so the counter is filled by JavaScript. The cart read again
// replaces the cookie, as on the “Cart” page.
func (s *server) cartCount(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	lines := readCart(r)
	v, err := s.opts.Cart.Execute(r.Context(), p.ID, lines)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if !sameLines(v.Lines, lines) {
		s.writeCart(w, v.Lines)
	}
	count := 0
	for _, it := range v.Items {
		count += it.Quantity
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"prints":%d}`, count)
}
