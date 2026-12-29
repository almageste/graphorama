package web

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Online sales (F-40): the form of the photo page opens the payment page.

// purchaseError is the message shown on the photo page for the "purchase" parameter of the return
// address: a visitor can only bring up one of these texts.
func purchaseError(tr *translator, key string) string {
	switch key {
	case "format":
		return tr.T("Choose one of the sizes on offer and a quantity from 1 to %d.", domain.MaxOrderQuantity)
	case "quantity":
		return tr.T("Choose a quantity from 1 to %d.", domain.MaxOrderQuantity)
	case "unavailable":
		return tr.T("Payment is unavailable at the moment. Try again in a few minutes.")
	case "too-many":
		return tr.T("Too many payments opened from your connection. Try again in a few minutes.")
	case "cart-full":
		return tr.T("Your cart already holds %d items, the maximum: order them, then carry on.", domain.MaxCartLines)
	case "cart":
		return tr.T("An item in your cart is no longer available, or its quantity is above %d: check the cart, then try again.", domain.MaxOrderQuantity)
	case "one":
		return tr.T("An order holds one print of a limited edition at most.")
	case "reserved":
		return tr.T("Someone is buying the last print of this limited edition. Try again in %d minutes: if they give up, it will be back on sale.", int(app.ReservationTime.Minutes()))
	case "sold-out":
		return tr.T("This limited edition is no longer for sale.")
	case "empty":
		return tr.T("Your cart is empty.")
	}
	return ""
}

// Limit on opening payments per client (IP address, /64 for IPv6).
const (
	checkoutRateLimit  = 20
	checkoutRateWindow = 10 * time.Minute
	// reservationLimit bounds the prints of an edition held at the same time by one client. Several
	// buyers can share an address, at an exhibition for example.
	reservationLimit = 5
)

// PaymentWebhook describes the endpoint for the notifications of the payment provider.
type PaymentWebhook struct {
	// Path is the path of the webhook (“/webhooks/stripe”).
	Path string
	// SignatureHeader is the header carrying the signature (“Stripe-Signature”).
	SignatureHeader string
	Record          app.RecordPayment
}

// maxWebhookBody bounds a notification (Stripe: a few kilobytes).
const maxWebhookBody = 256 << 10

func (s *server) registerCheckout(mux *http.ServeMux) {
	if wh := s.opts.PaymentWebhook; wh != nil {
		// Neither address depends on the host name: the account of the server has a single one for
		// the whole instance, and that of a portfolio names it (F-47).
		mux.HandleFunc("POST "+wh.Path, s.paymentWebhook)
		mux.HandleFunc("POST "+wh.Path+"/{portfolio}/{account}", s.paymentWebhook)
	}
	if s.opts.Checkout == nil {
		return
	}
	// An order can only be opened from the site itself (Sec-Fetch-Site and Origin headers).
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, s.visitorTr(r).T("Request refused: it does not come from this site."), http.StatusForbidden)
	}))
	mux.Handle("POST /checkout", csrf.Handler(s.withPortfolio(s.checkout)))
	mux.HandleFunc("GET /thanks", s.withPortfolio(s.thanks))
	// Return address of the payments opened before the addresses were in English.
	mux.HandleFunc("GET /merci", func(w http.ResponseWriter, r *http.Request) {
		q := url.Values{"order": {r.URL.Query().Get("commande")}}
		if r.URL.Query().Get("panier") != "" {
			q.Set("cart", "empty")
		}
		s.redirect(w, r, "/thanks?"+q.Encode(), http.StatusSeeOther)
	})
	if s.opts.Cart != nil {
		mux.HandleFunc("GET /cart", s.withSales(s.cart))
		mux.HandleFunc("GET /cart/count", s.withSales(s.cartCount))
		mux.Handle("POST /cart/add", csrf.Handler(s.withSales(s.cartAdd)))
		mux.Handle("POST /cart/update", csrf.Handler(s.withSales(s.cartUpdate)))
	}
}

// canSell tells whether the portfolio sells online (F-47). A failure only hides the buttons: it never
// breaks the page.
func (s *server) canSell(ctx context.Context, pid domain.PortfolioID) bool {
	if s.opts.Checkout == nil {
		return false
	}
	ok, err := s.opts.Checkout.Payments.Available(ctx, pid)
	if err != nil {
		s.opts.Logger.ErrorContext(ctx, "payment account", "portfolio", pid, "err", err)
	}
	return ok && err == nil
}

// withSales answers “not found” for a portfolio that does not sell online.
func (s *server) withSales(h func(http.ResponseWriter, *http.Request, domain.Portfolio)) http.HandlerFunc {
	return s.withPortfolio(func(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
		if !s.canSell(r.Context(), p.ID) {
			s.notFound(w, r, p)
			return
		}
		h(w, r, p)
	})
}

// buyerCookie recognizes the browser that opened a payment page holding limited prints: if it comes
// back and starts again, it does not find its own reservation in the way (F-72). It lives as long as
// the reservation, and only exists for these purchases.
const buyerCookie = "graphorama_buyer"

func readBuyer(r *http.Request) string {
	if c, err := r.Cookie(buyerCookie); err == nil && len(c.Value) == len(rand.Text()) && validProductID(c.Value) {
		return c.Value
	}
	return rand.Text()
}

func (s *server) writeBuyer(w http.ResponseWriter, buyer string) {
	http.SetCookie(w, &http.Cookie{Name: buyerCookie, Value: buyer, Path: s.cookiePath("/"), Secure: s.opts.HTTPS, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(app.ReservationTime.Seconds())})
}

func (s *server) checkout(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.tr(p).T("The form could not be read."), http.StatusBadRequest)
		return
	}
	// Two origins: the cart (“cart” field) or the page of a photo or a book, which only leads
	// straight to the payment if the cart is empty.
	fromCart := r.PostForm.Get("cart") != "" && s.opts.Cart != nil
	slug, page := r.PostForm.Get("photo"), itemPage(r.PostForm)
	backTo := page + "?purchase="
	in := app.CheckoutInput{BaseURL: s.baseURL(p), CancelPath: page + "#purchase", Locale: p.Settings.Locale, ShippingLabel: s.tr(p).T("Shipping")}
	if fromCart {
		backTo = "/cart?purchase="
		in.Lines, in.CancelPath, in.FromCart = readCart(r), "/cart", true
	} else {
		qty := 1
		if v := strings.TrimSpace(r.PostForm.Get("quantity")); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				n = 0
			}
			qty = n
		}
		line := app.CartLine{PhotoSlug: slug, Product: domain.ProductID(r.PostForm.Get("product")), Quantity: qty}
		if s.orderWithCart(w, r, p, line) {
			return
		}
		in.Lines = []app.CartLine{line}
	}
	back := func(reason string) {
		suffix := ""
		if !fromCart {
			suffix = "#purchase"
		}
		s.redirect(w, r, backTo+reason+suffix, http.StatusSeeOther)
	}
	w.Header().Set("Cache-Control", "no-store")
	if !s.checkoutLimiter.allow(rateKey(s.clientAddr(r))) {
		s.opts.Logger.WarnContext(r.Context(), "payment opening limited", "client", rateKey(s.clientAddr(r)))
		back("too-many")
		return
	}
	in.Buyer = readBuyer(r)
	in.MayReserve = func(id domain.EditionID) bool {
		return s.reservationLimiter.allow(rateKey(s.clientAddr(r)) + " " + string(id))
	}
	session, err := s.opts.Checkout.Execute(r.Context(), p.ID, in)
	switch {
	case err == nil:
		if session.Reserved {
			s.writeBuyer(w, in.Buyer)
		}
		s.redirect(w, r, session.URL, http.StatusSeeOther)
	case errors.Is(err, app.ErrSalesClosed):
		s.notFound(w, r, p)
	case errors.Is(err, app.ErrTooManyReservations):
		back("too-many")
	case errors.Is(err, app.ErrOneCopy):
		back("one")
	case errors.Is(err, domain.ErrEditionReserved):
		back("reserved")
	case errors.Is(err, domain.ErrEditionSoldOut), errors.Is(err, domain.ErrEditionClosed):
		back("sold-out")
	case errors.Is(err, app.ErrEmptyCart):
		back("empty")
	case errors.Is(err, app.ErrCartTooLarge):
		back("cart-full")
	case fromCart && (errors.Is(err, app.ErrPhotoNotFound) || errors.Is(err, app.ErrBookNotFound) || errors.Is(err, app.ErrProductNotOffered) || errors.Is(err, domain.ErrInvalidQuantity)):
		back("cart")
	case errors.Is(err, app.ErrPhotoNotFound), errors.Is(err, app.ErrBookNotFound):
		s.notFound(w, r, p)
	case errors.Is(err, app.ErrProductNotOffered), errors.Is(err, domain.ErrInvalidQuantity):
		back(badChoice(slug))
	case errors.Is(err, app.ErrPaymentUnavailable):
		s.opts.Logger.ErrorContext(r.Context(), "payment opening", "err", err)
		back("unavailable")
	default:
		s.serverError(w, r, err)
	}
}

// paymentWebhook records the order of a confirmed payment (F-41, S-06). Responses: 200 (order
// created, already known or event with nothing to do), 400 (signature refused: the provider does
// not retry in vain), 500 (the provider will retry, and the failure stays visible in its
// dashboard).
func (s *server) paymentWebhook(w http.ResponseWriter, r *http.Request) {
	wh := s.opts.PaymentWebhook
	w.Header().Set("Cache-Control", "no-store")
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		http.Error(w, "notification too long or unreadable", http.StatusBadRequest)
		return
	}
	res, err := wh.Record.Execute(r.Context(), app.PaymentEndpoint{Portfolio: domain.PortfolioID(r.PathValue("portfolio")),
		Account: domain.PaymentAccountID(r.PathValue("account"))}, payload, r.Header.Get(wh.SignatureHeader))
	switch {
	case errors.Is(err, app.ErrNoPaymentAccount):
		s.opts.Logger.WarnContext(r.Context(), "payment notification for an unknown account", "path", r.URL.Path)
		http.Error(w, "unknown payment account", http.StatusNotFound)
		return
	case errors.Is(err, app.ErrInvalidWebhook):
		s.opts.Logger.WarnContext(r.Context(), "payment notification refused", "err", err)
		http.Error(w, "signature refused", http.StatusBadRequest)
		return
	case errors.Is(err, app.ErrUnexpectedPayment):
		// Authentic but unexpected: retrying would change nothing, but it needs a look.
		s.opts.Logger.ErrorContext(r.Context(), "unexpected payment notification", "err", err)
		http.Error(w, "unexpected content", http.StatusBadRequest)
		return
	case err != nil:
		s.opts.Logger.ErrorContext(r.Context(), "order not recorded", "err", err)
		http.Error(w, "order not recorded", http.StatusInternalServerError)
		return
	case res.Created:
		s.opts.Logger.InfoContext(r.Context(), "order recorded", "portfolio", res.Order.PortfolioID,
			"order", res.Order.Reference(), "payment", res.Order.PaymentRef)
	}
	// Emails: sent once the order is recorded, and retried if a notification sent again finds a
	// failed email. Their failure does not fail the webhook: the order is recorded, and the admin
	// offers to send them again. They go out after the response: the provider expects a quick
	// answer and otherwise sends the notification again. Claiming the send avoids duplicates
	// (S-06).
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"received":true}`)
	o := res.Order
	toPrint := s.opts.PrintOrder != nil && o.Status == domain.OrderPaid
	toNotify := s.opts.NotifyOrder != nil && (o.AdminNotifiedAt == nil || o.CustomerNotifiedAt == nil)
	if o.ID != "" && (toPrint || toNotify) {
		ctx := context.WithoutCancel(r.Context())
		s.background(func() {
			// Printing first: the email to the photographer tells whether something is left to do.
			if toPrint {
				s.printOrder(ctx, o)
			}
			if !toNotify {
				return
			}
			ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			if _, err := s.opts.NotifyOrder.Execute(ctx, o.PortfolioID, o.ID, s.baseURL); err != nil {
				s.opts.Logger.ErrorContext(ctx, "order emails", "order", o.Reference(), "err", err)
			}
		})
	}
}

// printOrder sends an order to the print provider (F-43) and warns the photographer of a failure.
func (s *server) printOrder(ctx context.Context, o domain.Order) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	rec, failed, err := s.opts.PrintOrder.Execute(ctx, o.PortfolioID, o.ID, s.baseURL)
	switch {
	case err != nil:
		s.opts.Logger.ErrorContext(ctx, "order not sent to the print provider", "portfolio", o.PortfolioID, "order", o.Reference(), "err", err)
	case rec != nil:
		s.opts.Logger.InfoContext(ctx, "order sent to the print provider", "portfolio", o.PortfolioID, "order", o.Reference(), "ref", rec.Ref, "state", string(rec.State))
	}
	if failed && s.opts.NotifyOrder != nil {
		if err := s.opts.NotifyOrder.PrintFailed(ctx, o.PortfolioID, o.ID, rec.Problem, s.baseURL); err != nil {
			s.opts.Logger.ErrorContext(ctx, "print failure email", "order", o.Reference(), "err", err)
		}
	}
}

// background runs a task after the response, or right away without Options.Background.
func (s *server) background(task func()) {
	if s.opts.Background == nil {
		task()
		return
	}
	s.opts.Background(task)
}

// ThanksView is the summary of the “Thank you” page.
type ThanksView struct {
	// Confirmed is false until the payment notification has arrived.
	Confirmed bool
	Items     []ThanksItem
	// PhotoURL: “View the photo again”, for an order with a single published photo or book.
	PhotoURL string
	// HasBook: the order holds a book.
	HasBook bool
	Total   string
	// Shipping is the part of Total paid for shipping; empty: none.
	Shipping  string
	Reference string
	// TrackingURL is the page that follows the order (F-46).
	TrackingURL string
	// SendsEmail: a confirmation email really goes out (email server configured).
	SendsEmail bool
}

// ThanksItem is an item of the “Thank you” page.
type ThanksItem struct {
	Title    string
	Image    *ImageView
	PhotoURL string
	Product  string
	Quantity string
	// Edition is the number of a limited print, or why it has none.
	Edition string
}

// thanks is the return page after payment. It shows the order if the provider's notification has
// already arrived (most often); otherwise it announces its confirmation. It shows neither the name
// nor the address of the buyer: the payment reference is in the address of the page, which can be
// shared.
func (s *server) thanks(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	tr := s.tr(p)
	data := s.newPage(p, tr.T("Thank you"), "")
	data.NoStore = true
	view := ThanksView{}
	if s.opts.Thanks != nil {
		v, err := s.opts.Thanks.Execute(r.Context(), p.ID, r.URL.Query().Get("order"))
		switch {
		case err == nil:
			o := v.Order
			view = ThanksView{Confirmed: true, Total: tr.Price(o.AmountCents, o.Currency), Reference: o.Reference()}
			if o.ShippingCents > 0 {
				view.Shipping = tr.Price(o.ShippingCents, o.Currency)
			}
			if s.opts.Track != nil {
				view.TrackingURL = s.path(app.TrackingPath(o))
			}
			for _, it := range v.Items {
				item := ThanksItem{Title: it.PhotoTitle, Product: it.ProductLabel, Quantity: copies(tr, it.Quantity), Edition: soldEdition(tr, it.Edition)}
				view.HasBook = view.HasBook || it.PhotoID == ""
				if path := it.PublicPath(); path != "" {
					item.PhotoURL = s.path(path)
					if img, err := s.image(it.Picture(), "10rem", 480, true); err == nil {
						item.Image = &img
					}
				}
				view.Items = append(view.Items, item)
			}
			if len(view.Items) == 1 {
				view.PhotoURL = view.Items[0].PhotoURL
			}
		case !errors.Is(err, app.ErrOrderNotFound):
			s.opts.Logger.ErrorContext(r.Context(), "thank-you page", "err", err)
		}
	}
	// Return from a cart payment: the cart is ordered, so it is emptied.
	if r.URL.Query().Get("cart") == "empty" {
		s.writeCart(w, nil)
	}
	view.SendsEmail = s.opts.NotifyOrder != nil && s.opts.NotifyOrder.Mailer != nil && s.opts.NotifyOrder.Mailer.Delivers()
	data.Body = view
	s.render(w, r, http.StatusOK, "thanks", data)
}

func copies(tr *translator, n int) string { return tr.N("%d copy|%d copies", n) }
