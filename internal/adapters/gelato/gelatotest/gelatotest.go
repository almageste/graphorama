// Package gelatotest is a fake Gelato, for tests and for trying out automatic printing without a
// Gelato account. It keeps the orders, downloads their files as Gelato would and signs its
// notifications. It holds no Graphorama logic.
package gelatotest

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// File is a file to print. Bytes is its size once downloaded, 0 if the download failed.
type File struct {
	Type  string `json:"type"`
	URL   string `json:"url"`
	Bytes int    `json:"-"`
}

// Item is an item of an order.
type Item struct {
	ID                string `json:"id"`
	ItemReferenceID   string `json:"itemReferenceId"`
	ProductUID        string `json:"productUid"`
	Quantity          int    `json:"quantity"`
	PageCount         int    `json:"pageCount,omitempty"`
	Files             []File `json:"files,omitempty"`
	FulfillmentStatus string `json:"fulfillmentStatus"`
}

// Package is a parcel.
type Package struct {
	ID           string `json:"id"`
	TrackingCode string `json:"trackingCode"`
	TrackingURL  string `json:"trackingUrl"`
}

// Shipment is the shipment of an order.
type Shipment struct {
	ShipmentMethodName string    `json:"shipmentMethodName"`
	Packages           []Package `json:"packages"`
}

// Order is an order.
type Order struct {
	ID                string            `json:"id"`
	OrderType         string            `json:"orderType"`
	OrderReferenceID  string            `json:"orderReferenceId"`
	Currency          string            `json:"currency"`
	FulfillmentStatus string            `json:"fulfillmentStatus"`
	CreatedAt         time.Time         `json:"createdAt"`
	Items             []Item            `json:"items"`
	Shipment          *Shipment         `json:"shipment,omitempty"`
	ShippingAddress   map[string]string `json:"shippingAddress"`
}

// Server is the fake Gelato.
type Server struct {
	APIKey string
	// Products are the known products; nil: any product whose name does not start with “unknown”.
	Products []string
	// WebhookURL receives the notifications, signed with WebhookSecret; empty: none is sent.
	WebhookURL, WebhookSecret string
	// PrintsIn gives the country where a product is printed; nil: France, or Germany for a product whose
	// name holds “hardcover”.
	PrintsIn func(product string) string
	// Download fetches the files of the orders, to check that their links work.
	Download bool
	// LoseReplies: an order is created, but its reply is lost (503).
	LoseReplies bool
	HTTPClient  *http.Client

	mu     sync.Mutex
	orders []*Order
	down   bool
}

// SetDown makes the API unreachable (503 reply) or restores it.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// Orders returns the orders, from the oldest to the most recent.
func (s *Server) Orders() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Order, len(s.orders))
	for i, o := range s.orders {
		out[i] = *o
		out[i].Items = append([]Item(nil), o.Items...)
	}
	return out
}

func (s *Server) find(id string) *Order {
	for _, o := range s.orders {
		if o.ID == id {
			return o
		}
	}
	return nil
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, field, message string) {
	details := []map[string]string{}
	if field != "" {
		details = append(details, map[string]string{"reference": field, "code": code, "message": message})
	}
	reply(w, status, map[string]any{"code": code, "message": message, "requestId": rand.Text(), "details": details})
}

// ServeHTTP serves both APIs (orders and products).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		fail(w, http.StatusServiceUnavailable, "unavailable", "", "Service unavailable")
		return
	}
	if r.Header.Get("X-API-KEY") != s.APIKey {
		fail(w, http.StatusUnauthorized, "unauthorized", "", "Unauthorized")
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	path := r.URL.Path
	switch {
	case path == "/v4/orders" && r.Method == http.MethodPost:
		s.create(w, body)
	case path == "/v4/orders:quote" && r.Method == http.MethodPost:
		s.quote(w, body)
	case path == "/v4/orders:search" && r.Method == http.MethodPost:
		s.search(w, body)
	case strings.HasPrefix(path, "/v3/products/") && r.Method == http.MethodGet:
		s.product(w, strings.TrimPrefix(path, "/v3/products/"))
	case strings.HasPrefix(path, "/v4/orders/"):
		id, cancel := strings.CutSuffix(strings.TrimPrefix(path, "/v4/orders/"), ":cancel")
		o := s.find(id)
		switch {
		case o == nil:
			fail(w, http.StatusNotFound, "not_found", "orderId", "Order not found")
		case cancel && r.Method == http.MethodPost:
			switch o.FulfillmentStatus {
			case "printed", "shipped", "in_transit", "delivered":
				fail(w, http.StatusConflict, "conflict", "", "The order is already printed")
			default:
				s.setStatus(o, "canceled")
				reply(w, http.StatusOK, map[string]any{})
			}
		case r.Method == http.MethodGet:
			reply(w, http.StatusOK, o)
		case r.Method == http.MethodDelete:
			if o.OrderType != "draft" {
				fail(w, http.StatusConflict, "conflict", "", "Not a draft")
				return
			}
			for i := range s.orders {
				if s.orders[i] == o {
					s.orders = append(s.orders[:i], s.orders[i+1:]...)
					break
				}
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch:
			s.patch(w, o, body)
		default:
			http.Error(w, "method", http.StatusMethodNotAllowed)
		}
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) known(uid string) bool {
	if s.Products == nil {
		return uid != "" && !strings.HasPrefix(uid, "unknown")
	}
	for _, p := range s.Products {
		if p == uid {
			return true
		}
	}
	return false
}

func (s *Server) product(w http.ResponseWriter, uid string) {
	if !s.known(uid) {
		fail(w, http.StatusNotFound, "not_found", "productUid", "Product not found")
		return
	}
	reply(w, http.StatusOK, map[string]any{"productUid": uid, "isPrintable": true, "supportedCountries": []string{"FR"}})
}

var addressLimits = map[string]int{"firstName": 25, "lastName": 25, "addressLine1": 35, "addressLine2": 35, "city": 30, "postCode": 15}

func (s *Server) create(w http.ResponseWriter, body []byte) {
	var o Order
	if err := json.Unmarshal(body, &o); err != nil {
		fail(w, http.StatusBadRequest, "invalid_json", "", err.Error())
		return
	}
	for _, f := range []string{"firstName", "lastName", "addressLine1", "city", "country", "email"} {
		if o.ShippingAddress[f] == "" {
			fail(w, http.StatusBadRequest, "missing", "shippingAddress."+f, "Required")
			return
		}
	}
	for f, limit := range addressLimits {
		if utf8.RuneCountInString(o.ShippingAddress[f]) > limit {
			fail(w, http.StatusBadRequest, "too_long", "shippingAddress."+f, "Too long")
			return
		}
	}
	if o.OrderReferenceID == "" || o.Currency == "" || len(o.Items) == 0 {
		fail(w, http.StatusBadRequest, "missing", "orderReferenceId", "Required")
		return
	}
	for i, it := range o.Items {
		if !s.known(it.ProductUID) || it.Quantity < 1 || len(it.Files) == 0 {
			fail(w, http.StatusBadRequest, "invalid", fmt.Sprintf("items[%d]", i), "Invalid item")
			return
		}
	}
	o.ID, o.CreatedAt = rand.Text(), time.Now().UTC()
	for i := range o.Items {
		o.Items[i].ID = rand.Text()
	}
	status := "created"
	if o.OrderType == "draft" {
		status = "draft"
	} else {
		o.OrderType = "order"
	}
	s.orders = append(s.orders, &o)
	s.setStatus(&o, status)
	s.download(&o)
	if s.LoseReplies {
		fail(w, http.StatusServiceUnavailable, "unavailable", "", "Service unavailable")
		return
	}
	reply(w, http.StatusOK, o)
}

// country is where a product is printed.
func (s *Server) country(product string) string {
	switch {
	case s.PrintsIn != nil:
		return s.PrintsIn(product)
	case strings.Contains(product, "hardcover"):
		return "DE"
	}
	return "FR"
}

// quote answers with one quote per country. A product whose name holds “undelivered” has no carrier.
func (s *Server) quote(w http.ResponseWriter, body []byte) {
	var in struct {
		OrderReferenceID string            `json:"orderReferenceId"`
		Recipient        map[string]string `json:"recipient"`
		Products         []Item            `json:"products"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.OrderReferenceID == "" || in.Recipient["country"] == "" || len(in.Products) == 0 {
		fail(w, http.StatusBadRequest, "invalid", "", "Invalid quote")
		return
	}
	quotes, at := []map[string]any{}, map[string]int{}
	for i, it := range in.Products {
		if !s.known(it.ProductUID) {
			fail(w, http.StatusBadRequest, "invalid", fmt.Sprintf("products[%d]", i), "Invalid item")
			return
		}
		country, methods := s.country(it.ProductUID), []map[string]any{{"name": "Colissimo", "type": "normal", "price": 5.82, "currency": "EUR"}}
		if strings.Contains(it.ProductUID, "undelivered") {
			methods = methods[:0]
		}
		key := fmt.Sprint(country, len(methods))
		n, ok := at[key]
		if !ok {
			n = len(quotes)
			at[key] = n
			quotes = append(quotes, map[string]any{"id": rand.Text(), "itemReferenceIds": []string{}, "fulfillmentCountry": country, "shipmentMethods": methods})
		}
		quotes[n]["itemReferenceIds"] = append(quotes[n]["itemReferenceIds"].([]string), it.ItemReferenceID)
	}
	reply(w, http.StatusOK, map[string]any{"orderReferenceId": in.OrderReferenceID, "quotes": quotes})
}

// download fetches the files; an order whose file cannot be read fails.
func (s *Server) download(o *Order) {
	if !s.Download {
		return
	}
	c := http.Client{Timeout: 20 * time.Second}
	for i := range o.Items {
		for j := range o.Items[i].Files {
			f := &o.Items[i].Files[j]
			resp, err := c.Get(f.URL)
			if err == nil {
				n, _ := io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					f.Bytes = int(n)
				}
			}
			if f.Bytes == 0 && o.OrderType != "draft" {
				s.setStatus(o, "failed")
			}
		}
	}
}

func (s *Server) search(w http.ResponseWriter, body []byte) {
	var in struct {
		OrderReferenceID string   `json:"orderReferenceId"`
		OrderTypes       []string `json:"orderTypes"`
	}
	_ = json.Unmarshal(body, &in)
	out := []map[string]any{}
	for _, o := range s.orders {
		if (in.OrderReferenceID == "" || in.OrderReferenceID == o.OrderReferenceID) &&
			(len(in.OrderTypes) == 0 || strings.Contains(strings.Join(in.OrderTypes, " "), o.OrderType)) {
			// Like Gelato, the list does not hold the items nor the parcels.
			out = append(out, map[string]any{"id": o.ID, "orderReferenceId": o.OrderReferenceID, "orderType": o.OrderType, "fulfillmentStatus": o.FulfillmentStatus})
		}
	}
	reply(w, http.StatusOK, map[string]any{"orders": out})
}

func (s *Server) patch(w http.ResponseWriter, o *Order, body []byte) {
	var in struct {
		OrderType string `json:"orderType"`
		Items     []Item `json:"items"`
	}
	if json.Unmarshal(body, &in) != nil || in.OrderType != "order" || o.OrderType != "draft" {
		fail(w, http.StatusBadRequest, "invalid", "orderType", "Only a draft becomes an order")
		return
	}
	if in.Items != nil {
		var kept []Item
		for _, it := range o.Items {
			for _, x := range in.Items {
				if x.ID == it.ID {
					if len(x.Files) > 0 {
						it.Files = x.Files
					}
					kept = append(kept, it)
				}
			}
		}
		o.Items = kept
	}
	o.OrderType = "order"
	s.setStatus(o, "created")
	s.download(o)
	reply(w, http.StatusOK, o)
}

func (s *Server) setStatus(o *Order, status string) {
	o.FulfillmentStatus = status
	for i := range o.Items {
		o.Items[i].FulfillmentStatus = status
	}
}

// Advance changes the status of an order; a tracking code adds the parcel.
func (s *Server) Advance(id, status, trackingCode, trackingURL string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.find(id)
	if o == nil {
		return false
	}
	s.setStatus(o, status)
	if trackingCode != "" {
		o.Shipment = &Shipment{ShipmentMethodName: "Colissimo", Packages: []Package{{ID: rand.Text(), TrackingCode: trackingCode, TrackingURL: trackingURL}}}
	}
	return true
}

// Event returns the notification of the current status of an order.
func (s *Server) Event(id string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev := map[string]any{"id": "os_" + strings.ToLower(rand.Text()), "event": "order_status_updated", "orderId": id, "storeId": nil}
	if o := s.find(id); o != nil {
		ev["orderReferenceId"], ev["fulfillmentStatus"] = o.OrderReferenceID, o.FulfillmentStatus
	}
	b, _ := json.Marshal(ev)
	return b
}

// Sign returns the signature header of a notification.
func Sign(secret string, payload []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(payload)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// SetWebhook changes the webhook, as in the account of the photographer.
func (s *Server) SetWebhook(to, secret string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.WebhookURL, s.WebhookSecret = to, secret
}

func (s *Server) webhook() (to, secret string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.WebhookURL, s.WebhookSecret
}

// Notify sends the notification of the current status of an order; it returns the HTTP code.
func (s *Server) Notify(id string) (int, error) {
	payload := s.Event(id)
	to, secret := s.webhook()
	req, err := http.NewRequest(http.MethodPost, to, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gelato-Signature", Sign(secret, payload))
	c := s.HTTPClient
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
