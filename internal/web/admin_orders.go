package web

import (
	"errors"
	"net/http"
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
	AdminOrderRow
	Email, PaymentProvider, PaymentRef string
	Shipping                           []string
	Steps                              []OrderStep
	Actions                            []OrderAction
	HasPrintFile                       bool
	PhotoID                            string
}

func (s *server) registerAdminOrders(admin *http.ServeMux) {
	if s.opts.Admin.Orders == nil {
		return
	}
	admin.HandleFunc("GET /admin/orders", s.withAdmin(s.adminOrders))
	admin.HandleFunc("GET /admin/orders/{id}", s.withAdmin(s.adminOrder))
	admin.HandleFunc("POST /admin/orders/{id}/status", s.withAdmin(s.adminOrderMove))
	admin.HandleFunc("POST /admin/orders/{id}/file", s.withAdmin(s.adminOrderPrintFile))
}

func (s *server) orderRow(tr *translator, v app.OrderView) AdminOrderRow {
	o := v.Order
	r := AdminOrderRow{ID: string(o.ID), Ref: o.Reference(), PhotoTitle: v.Photo.Title, Product: v.Product.Label, Quantity: o.Quantity,
		Amount: tr.Price(o.AmountCents, o.Currency), Customer: o.CustomerName, Date: tr.Date(o.CreatedAt.In(adminZone)),
		Status: string(o.Status), StatusLabel: tr.T(orderStatusLabels[o.Status]), Chip: orderChips[o.Status]}
	if v.Photo.WebKeyPrefix != "" {
		r.Thumb = s.thumb(v.Photo.WebKeyPrefix, domain.WebWidths[0])
	}
	if r.PhotoTitle == "" {
		r.PhotoTitle = tr.T("Deleted photo")
	}
	if r.Product == "" {
		r.Product = tr.T("Deleted product")
	}
	return r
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

func (s *server) orderView(tr *translator, v app.OrderView) AdminOrderView {
	o := v.Order
	out := AdminOrderView{AdminOrderRow: s.orderRow(tr, v), Email: o.CustomerEmail, PaymentProvider: o.PaymentProvider, PaymentRef: o.PaymentRef,
		HasPrintFile: v.Photo.PrintKey != "", PhotoID: string(v.Photo.ID)}
	out.Date = tr.Time(o.CreatedAt)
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
	data := s.adminPage(a, a.T("Order %s", v.Order.Reference()), "orders", s.orderView(a.translator, v))
	switch r.URL.Query().Get("ok") {
	case "status":
		data.Notice = a.T("Status updated.")
	}
	switch r.URL.Query().Get("error") {
	case "changed":
		data.Error = a.T("The order changed in the meantime (another tab?): here is its current state.")
	case "file":
		data.Error = a.T("This photo no longer has a print file.")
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
	default:
		s.orderError(w, r, a, err)
	}
}

// adminOrderPrintFile creates the signed link on click (POST: never in the history nor in a shared
// link) and redirects to it.
func (s *server) adminOrderPrintFile(w http.ResponseWriter, r *http.Request, a adminRequest) {
	id := r.PathValue("id")
	url, err := s.opts.Admin.Orders.PrintFileURL(r.Context(), a.Portfolio.ID, domain.OrderID(id))
	switch {
	case err == nil:
		s.redirect(w, r, url, http.StatusSeeOther)
	case errors.Is(err, app.ErrNoPrintFile):
		s.redirect(w, r, "/admin/orders/"+id+"?error=file", http.StatusSeeOther)
	default:
		s.orderError(w, r, a, err)
	}
}
