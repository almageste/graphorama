package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // time zone of the admin, even on an image without a time zone database

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Order tracking (F-35).

// adminZone is the time zone of the times shown in the admin. A per-portfolio setting may replace
// it; Paris suits the current portfolios.
var adminZone = func() *time.Location {
	if l, err := time.LoadLocation("Europe/Paris"); err == nil {
		return l
	}
	return time.UTC
}()

// orderStatusLabels are message keys.
var orderStatusLabels = map[domain.OrderStatus]string{
	domain.OrderPaid: msg("Paid"), domain.OrderSentToLab: msg("Sent to the lab"), domain.OrderShipped: msg("Shipped"), domain.OrderCancelled: msg("Cancelled"),
}

// orderChips maps a status to a chip of the theme (to do, in progress, done, off).
var orderChips = map[domain.OrderStatus]string{
	domain.OrderPaid: "pending", domain.OrderSentToLab: "hidden", domain.OrderShipped: "published", domain.OrderCancelled: "draft",
}

// AdminOrderRow is an order of the list.
type AdminOrderRow struct {
	ID, Ref, PhotoTitle, Thumb, Product, Amount, Customer, Date string
	Quantity                                                    int
	Status, StatusLabel, Chip                                   string
}

// AdminOrderItem is an item of an order page.
type AdminOrderItem struct {
	Index                                     int
	PhotoID, PhotoTitle, Thumb, Product, Unit string
	// BookID replaces PhotoID for a book.
	BookID       string
	Quantity     int
	HasPrintFile bool
	// Edition is the number of a limited print; Refund: its edition was sold out, there is no print.
	Edition string
	Refund  bool
}

type AdminOrdersView struct {
	Orders    []AdminOrderRow
	Filters   []StatusFilter
	ToProcess int
}

// OrderStep is a tracking step: paid, sent to the lab, shipped (or cancelled).
type OrderStep struct {
	Label, When string
	Done        bool
}

// OrderAction is an offered status change.
type OrderAction struct {
	To, Label string
	Danger    bool
}

type AdminOrderView struct {
	// TrackingURL is the page of the buyer (F-46).
	TrackingURL string
	AdminOrderRow
	Email, PaymentProvider, PaymentRef string
	Shipping                           []string
	// ShippingCost is the part of the amount paid for shipping (F-80); empty: none.
	ShippingCost string
	Steps        []OrderStep
	Actions      []OrderAction
	Items        []AdminOrderItem
	// Prints is the automatic printing (F-43), one per recipient; empty: the order is printed by hand.
	Prints []OrderPrint
	// PrintByHand: other items are printed by hand. PrintNoAuthor: a limited print has nobody to go to.
	PrintByHand, PrintNoAuthor bool
	// Emails describes the emails of the order (F-41, F-42); empty when email is not configured.
	Emails []OrderEmail
	// CanResend offers to send the emails that have not gone out.
	CanResend bool
}

// OrderEmail is the state of an email of the order.
type OrderEmail struct {
	// Skipped: this email is not needed.
	Skipped     bool
	Label, When string
	Sent        bool
}

func (s *server) registerAdminOrders(admin *http.ServeMux) {
	if s.opts.Admin.Orders == nil {
		return
	}
	admin.HandleFunc("GET /admin/orders", s.withAdmin(s.adminOrders))
	admin.HandleFunc("GET /admin/orders/{id}", s.withAdmin(s.adminOrder))
	admin.HandleFunc("POST /admin/orders/{id}/status", s.withAdmin(s.adminOrderMove))
	admin.HandleFunc("POST /admin/orders/{id}/file", s.withAdmin(s.adminOrderPrintFile))
	if s.opts.PrintOrder != nil {
		admin.HandleFunc("POST /admin/orders/{id}/print", s.withAdmin(s.adminOrderPrint))
	}
	if s.opts.NotifyOrder != nil {
		admin.HandleFunc("POST /admin/orders/{id}/emails", s.withAdmin(s.adminOrderEmails))
	}
}

func (s *server) orderRow(tr *translator, v app.OrderView) AdminOrderRow {
	o := v.Order
	r := AdminOrderRow{ID: string(o.ID), Ref: o.Reference(), Quantity: o.Pieces(),
		Amount: tr.Price(o.AmountCents, o.Currency), Customer: o.CustomerName, Date: tr.Date(o.CreatedAt.In(adminZone)),
		Status: string(o.Status), StatusLabel: tr.T(orderStatusLabels[o.Status]), Chip: orderChips[o.Status]}
	if len(v.Items) > 0 {
		first := s.orderItem(tr, 0, v.Items[0])
		r.PhotoTitle, r.Product, r.Thumb = first.PhotoTitle, first.Product, first.Thumb
		if n := len(v.Items) - 1; n > 0 {
			// Cart: the first item, then the number of others.
			if n == 1 {
				r.PhotoTitle = tr.T("%s and one more", r.PhotoTitle)
			} else {
				r.PhotoTitle = tr.T("%s and %d more", r.PhotoTitle, n)
			}
			r.Product = tr.N("%d item|%d items", len(v.Items))
		}
	}
	return r
}

// orderItem prepares an item: title and label at the time of purchase, current thumbnail and file.
func (s *server) orderItem(tr *translator, i int, it app.OrderItemView) AdminOrderItem {
	out := AdminOrderItem{Index: i, PhotoTitle: it.PhotoTitle, Product: it.ProductLabel, Quantity: it.Quantity,
		Unit: tr.Price(it.UnitAmountCents, "EUR"), PhotoID: string(it.Photo.ID), HasPrintFile: it.PrintKey() != ""}
	if it.Book != nil {
		if s.canManageBooks() {
			out.BookID = string(it.Book.ID)
		}
		if out.PhotoTitle == "" {
			out.PhotoTitle = it.Book.Title
		}
	}
	if e := it.Edition; e != nil {
		if out.Refund = e.Number == 0; !out.Refund {
			out.Edition = tr.T("Limited edition, no. %d of %d", e.Number, e.Size)
		}
	}
	if p := it.Picture(); p.WebKeyPrefix != "" {
		out.Thumb = s.thumb(p.WebKeyPrefix, domain.WebWidths[0])
	}
	if out.PhotoTitle == "" {
		out.PhotoTitle = it.Photo.Title
	}
	if out.Product == "" {
		out.Product = it.Product.Label
	}
	return out
}

func (s *server) adminOrders(w http.ResponseWriter, r *http.Request, a adminRequest) {
	list, err := s.opts.Admin.Orders.List(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	filter := domain.OrderStatus(r.URL.Query().Get("status"))
	if _, ok := orderStatusLabels[filter]; !ok {
		filter = ""
	}
	v := AdminOrdersView{}
	counts := map[domain.OrderStatus]int{}
	for _, o := range list {
		counts[o.Order.Status]++
		if filter == "" || o.Order.Status == filter {
			v.Orders = append(v.Orders, s.orderRow(a.translator, o))
		}
	}
	v.ToProcess = counts[domain.OrderPaid]
	v.Filters = append(v.Filters, StatusFilter{Label: a.T("All"), Count: len(list), Active: filter == ""})
	for _, st := range []domain.OrderStatus{domain.OrderPaid, domain.OrderSentToLab, domain.OrderShipped, domain.OrderCancelled} {
		v.Filters = append(v.Filters, StatusFilter{Key: string(st), Label: a.T(orderStatusLabels[st]), Count: counts[st], Active: filter == st})
	}
	s.renderAdmin(w, r, http.StatusOK, "orders", s.adminPage(a, a.T("Orders"), "orders", v))
}

func (s *server) orderView(tr *translator, p domain.Portfolio, v app.OrderView) AdminOrderView {
	o := v.Order
	out := AdminOrderView{AdminOrderRow: s.orderRow(tr, v), Email: o.CustomerEmail, PaymentProvider: o.PaymentProvider, PaymentRef: o.PaymentRef}
	for i, it := range v.Items {
		item := s.orderItem(tr, i, it)
		item.Unit = tr.Price(it.UnitAmountCents, o.Currency)
		out.Items = append(out.Items, item)
	}
	out.Date = tr.Time(o.CreatedAt)
	if o.ShippingCents > 0 {
		out.ShippingCost = tr.Price(o.ShippingCents, o.Currency)
	}
	if s.opts.Track != nil {
		out.TrackingURL = s.path(app.TrackingPath(o))
	}
	a := o.Shipping
	for _, line := range []string{a.Name, a.Line1, a.Line2, strings.TrimSpace(a.PostalCode + " " + a.City), a.Country} {
		if line = strings.TrimSpace(line); line != "" {
			out.Shipping = append(out.Shipping, line)
		}
	}
	step := func(label string, at *time.Time) OrderStep {
		if at == nil {
			return OrderStep{Label: label, When: tr.T("Upcoming")}
		}
		return OrderStep{Label: label, When: tr.Time(*at), Done: true}
	}
	out.Steps = []OrderStep{{Label: tr.T("Paid"), When: tr.Time(o.CreatedAt), Done: true}, step(tr.T("Sent to the lab"), o.SentToLabAt)}
	if o.CancelledAt != nil {
		out.Steps = append(out.Steps, step(tr.T("Cancelled"), o.CancelledAt))
	} else {
		out.Steps = append(out.Steps, step(tr.T("Shipped"), o.ShippedAt))
	}
	if s.opts.NotifyOrder != nil {
		for _, e := range []struct {
			to    domain.OrderRecipient
			label string
		}{{domain.RecipientAdmin, tr.T("Notification to the administration")}, {domain.RecipientCustomer, tr.T("Confirmation to the buyer")}} {
			m := OrderEmail{Label: e.label, When: tr.T("Not sent")}
			if at := o.NotifiedAt(e.to); at != nil {
				m.Sent, m.When = true, tr.T("Sent on %s", tr.Time(*at))
			} else if e.to == domain.RecipientAdmin && !app.AdminMailNeeded(p, o) {
				m.Skipped, m.When = true, tr.T("The order is at the lab")
			} else {
				out.CanResend = true
				if !s.opts.NotifyOrder.Mailer.Delivers() {
					m.When = tr.T("Not sent: no email server is configured")
				}
			}
			out.Emails = append(out.Emails, m)
		}
		out.CanResend = out.CanResend && s.opts.NotifyOrder.Mailer.Delivers()
	}
	for _, next := range o.NextStatuses() {
		switch next {
		case domain.OrderSentToLab:
			out.Actions = append(out.Actions, OrderAction{To: string(next), Label: tr.T("Mark as sent to the lab")})
		case domain.OrderShipped:
			out.Actions = append(out.Actions, OrderAction{To: string(next), Label: tr.T("Mark as shipped")})
		case domain.OrderCancelled:
			out.Actions = append(out.Actions, OrderAction{To: string(next), Label: tr.T("Cancel the order"), Danger: true})
		}
	}
	return out
}

func (s *server) adminOrder(w http.ResponseWriter, r *http.Request, a adminRequest) {
	v, err := s.opts.Admin.Orders.Find(r.Context(), a.Portfolio.ID, domain.OrderID(r.PathValue("id")))
	if err != nil {
		s.orderError(w, r, a, err)
		return
	}
	view := s.orderView(a.translator, a.Portfolio, v)
	if s.opts.PrintOrder != nil {
		pv, err := s.opts.PrintOrder.View(r.Context(), v)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		view.Prints = orderPrints(a.translator, v.Order, pv)
		view.PrintByHand = len(view.Prints) > 0 && pv.ByHand > 0
		view.PrintNoAuthor = pv.Connected && pv.NoAuthor > 0 && v.Order.Status == domain.OrderPaid
	}
	data := s.adminPage(a, a.T("Order %s", v.Order.Reference()), "orders", view)
	switch r.URL.Query().Get("ok") {
	case "status":
		data.Notice = a.T("Status updated.")
	case "emails":
		data.Notice = a.T("Emails sent.")
	case "print":
		data.Notice = a.T("Order sent to Gelato.")
	case "print-state":
		data.Notice = a.T("State read at Gelato.")
	case "none":
		data.Notice = a.T("No email went out: one is already being sent, or no email server is configured (emails are only written to the log).")
	}
	switch r.URL.Query().Get("error") {
	case "changed":
		data.Error = a.T("The order changed in the meantime (another tab?): here is its current state.")
	case "print":
		data.Error = a.T("The order was not sent. The reason is given below.")
	case "print-late":
		data.Error = a.T("Gelato has already printed this order: it can no longer be cancelled.")
	case "print-draft":
		data.Error = a.T("A draft of this order waits at Gelato: print it first, or delete it in your Gelato account, then read its state.")
	case "print-account":
		data.Error = a.T("The connected Gelato account does not know this order: it was sent with another key. Look at it in the account of that key.")
	case "print-running":
		data.Error = a.T("The order is cancelled here only.")
	case "address":
		data.Error = a.T("This address is incomplete: a name, an address, a city and a country of two letters are needed. Nothing has changed.")
	case "print-unavailable":
		data.Error = a.T("Gelato does not answer: nothing has changed. Try again in a few minutes.")
	case "file":
		data.Error = a.T("There is no print file left for this item.")
	case "emails":
		data.Error = a.T("The email server refused the message or does not respond. Try again later.")
	case "emails-admin":
		data.Error = a.T("Your email could not be sent: check the notification address (Settings), then try again.")
	case "emails-customer":
		data.Error = a.T("The email to the buyer cannot be sent: their address is refused. Write to them from your own mailbox.")
	}
	s.renderAdmin(w, r, http.StatusOK, "order", data)
}

func (s *server) orderError(w http.ResponseWriter, r *http.Request, a adminRequest, err error) {
	if errors.Is(err, app.ErrOrderNotFound) {
		s.adminMessage(w, r, http.StatusNotFound, a, "Order not found", "This order does not exist.")
		return
	}
	s.serverError(w, r, err)
}

func (s *server) adminOrderMove(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	_, err := s.opts.Admin.Orders.Move(r.Context(), a.Portfolio.ID, domain.OrderID(id),
		domain.OrderStatus(r.PostFormValue("from")), domain.OrderStatus(r.PostFormValue("to")))
	switch {
	case err == nil:
		s.redirect(w, r, "/admin/orders/"+id+"?ok=status", http.StatusSeeOther)
	case errors.Is(err, app.ErrOrderChanged), errors.Is(err, domain.ErrInvalidTransition):
		s.redirect(w, r, "/admin/orders/"+id+"?error=changed", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintNotStopped):
		s.opts.Logger.WarnContext(r.Context(), "order cancelled here only", "order", id, "err", err)
		s.redirect(w, r, "/admin/orders/"+id+"?error=print-running", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintDraftWaiting):
		s.redirect(w, r, "/admin/orders/"+id+"?error=print-draft", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintTooLate):
		s.redirect(w, r, "/admin/orders/"+id+"?error=print-late", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintUnavailable), errors.Is(err, app.ErrPrintKey), errors.Is(err, app.ErrPrintRefused):
		s.opts.Logger.ErrorContext(r.Context(), "print order not cancelled", "order", id, "err", err)
		s.redirect(w, r, "/admin/orders/"+id+"?error=print-unavailable", http.StatusSeeOther)
	default:
		s.orderError(w, r, a, err)
	}
}

// adminOrderPrintFile creates the signed link on click (POST: never in the history nor in a shared
// link) and redirects to it.
func (s *server) adminOrderPrintFile(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	// An unreadable number means an item that does not exist: never the first one by default.
	item, err := strconv.Atoi(r.PostFormValue("item"))
	if err != nil {
		item = -1
	}
	url, err := s.opts.Admin.Orders.PrintFileURL(r.Context(), a.Portfolio.ID, domain.OrderID(id), item)
	switch {
	case err == nil:
		// The signed URL already carries the subfolder.
		http.Redirect(w, r, url, http.StatusSeeOther)
	case errors.Is(err, app.ErrNoPrintFile):
		s.redirect(w, r, "/admin/orders/"+id+"?error=file", http.StatusSeeOther)
	default:
		s.orderError(w, r, a, err)
	}
}

// adminOrderEmails sends the emails of the order that have not gone out.
func (s *server) adminOrderEmails(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	res, err := s.opts.NotifyOrder.Execute(r.Context(), a.Portfolio.ID, domain.OrderID(id), s.baseURL)
	back := "/admin/orders/" + id
	if errors.Is(err, app.ErrOrderNotFound) {
		s.orderError(w, r, a, err)
		return
	}
	if err != nil {
		s.opts.Logger.ErrorContext(r.Context(), "order emails", "order", id, "err", err)
	}
	// One message per cause, to know what to fix.
	badAddress := func(e error) bool { return errors.Is(e, app.ErrNoRecipient) || errors.Is(e, app.ErrInvalidEmail) }
	switch {
	case badAddress(res.Failed[domain.RecipientAdmin]):
		s.redirect(w, r, back+"?error=emails-admin", http.StatusSeeOther)
	case badAddress(res.Failed[domain.RecipientCustomer]):
		s.redirect(w, r, back+"?error=emails-customer", http.StatusSeeOther)
	case err != nil:
		s.redirect(w, r, back+"?error=emails", http.StatusSeeOther)
	case len(res.Sent) == 0:
		s.redirect(w, r, back+"?ok=none", http.StatusSeeOther)
	default:
		s.redirect(w, r, back+"?ok=emails", http.StatusSeeOther)
	}
}
