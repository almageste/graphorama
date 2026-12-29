package web

import (
	"errors"
	"net/http"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Page where the buyer follows their order (F-46): whoever has the link reads it. It shows no name, no
// address and gives access to no file.

// TrackingView is the model of the page.
type TrackingView struct {
	Reference string
	Cancelled bool
	Steps     []TrackingStep
	Items     []ThanksItem
	Shipments []ShipmentView
	// Signed: a limited print goes through its author before it is shipped (F-74).
	Signed bool
}

// TrackingStep is a step of the order.
type TrackingStep struct {
	Label, When string
	Done        bool
}

// trackingSteps are message keys.
var trackingSteps = map[string]string{
	app.StepPaid: msg("Order paid"), app.StepLab: msg("At the lab"), app.StepShipped: msg("Shipped"),
	app.StepDelivered: msg("Delivered"), app.StepCancelled: msg("Cancelled"),
}

func (s *server) registerTracking(mux *http.ServeMux) {
	if s.opts.Track != nil {
		mux.HandleFunc("GET /orders/{token}", s.withPortfolio(s.tracking))
	}
}

func (s *server) tracking(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	// The address of the page is its key: neither search engines nor the site of the carrier get it.
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	v, err := s.opts.Track.Execute(r.Context(), p.ID, r.PathValue("token"))
	if errors.Is(err, app.ErrOrderNotFound) {
		s.notFound(w, r, p)
		return
	}
	if err != nil {
		r = r.Clone(r.Context())
		r.URL.Path = "/orders/…" // not in the log either
		s.serverError(w, r, err)
		return
	}
	tr := s.tr(p)
	data := s.newPage(p, tr.T("Order no. %s", v.Reference), "")
	data.NoStore = true
	view := TrackingView{Reference: v.Reference, Cancelled: v.Status == domain.OrderCancelled}
	for _, x := range v.Steps {
		step := TrackingStep{Label: tr.T(trackingSteps[x.Kind]), Done: x.Done}
		if x.At != nil {
			step.When = tr.Date(x.At.In(adminZone))
		} else if !x.Done {
			step.When = tr.T("Upcoming")
		}
		view.Steps = append(view.Steps, step)
	}
	for _, it := range v.Items {
		item := ThanksItem{Title: it.Title, Product: it.Product, Quantity: copies(tr, it.Quantity), Edition: soldEdition(tr, it.Edition)}
		view.Signed = view.Signed || (item.Edition != "" && v.Status != domain.OrderCancelled && v.Status != domain.OrderShipped)
		if it.Photo != nil {
			item.PhotoURL = s.path(photoURL(it.Photo.Slug))
			if img, err := s.image(*it.Photo, "10rem", 480, true); err == nil {
				item.Image = &img
			}
		}
		if it.Book != nil {
			cover, _ := it.Book.Cover()
			item.PhotoURL = s.path(bookURL(it.Book.Slug))
			if img, err := s.image(asPhoto(cover, it.Title), "10rem", 480, true); err == nil {
				item.Image = &img
			}
		}
		view.Items = append(view.Items, item)
	}
	for _, x := range v.Shipments {
		view.Shipments = append(view.Shipments, shipmentView(tr, x))
	}
	data.Body = view
	s.render(w, r, http.StatusOK, "tracking", data)
}

func shipmentView(tr *translator, x domain.Shipment) ShipmentView {
	v := ShipmentView{Carrier: x.Carrier, Code: x.TrackingCode, URL: x.TrackingURL}
	if v.Code == "" {
		v.Code = tr.T("Track the parcel")
	}
	return v
}
