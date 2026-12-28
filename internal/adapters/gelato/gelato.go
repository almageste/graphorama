// Package gelato prints and ships orders with Gelato (F-43, S-06), through its HTTP API and the
// standard library. API: https://dashboard.gelato.com/docs/
package gelato

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

const (
	DefaultOrderBase   = "https://order.gelatoapis.com"
	DefaultProductBase = "https://product.gelatoapis.com"
	// SignatureHeader carries the signature of the notifications.
	SignatureHeader = "X-Gelato-Signature"
)

// Options configures the adapter.
type Options struct {
	APIKey string
	// WebhookSecret is the signing secret typed in the webhook at Gelato (HMAC-SHA256); empty: every
	// notification is refused.
	WebhookSecret string
	// APIBase replaces both APIs (fake Gelato); empty: Gelato.
	APIBase    string
	HTTPClient *http.Client
}

// Provider is the Gelato print provider.
type Provider struct {
	key, secret          string
	orderAPI, productAPI string
	client               *http.Client
}

var _ app.PrintProvider = (*Provider)(nil)

// New checks the configuration.
func New(o Options) (*Provider, error) {
	key := strings.TrimSpace(o.APIKey)
	if key == "" || len(key) > 500 || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, fmt.Errorf("%w: malformed", app.ErrPrintKey)
	}
	p := &Provider{key: key, secret: o.WebhookSecret, orderAPI: DefaultOrderBase, productAPI: DefaultProductBase}
	if o.APIBase != "" {
		u, err := url.Parse(strings.TrimRight(o.APIBase, "/"))
		if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
			return nil, fmt.Errorf("invalid Gelato API address %q (https required outside localhost)", o.APIBase)
		}
		p.orderAPI, p.productAPI = u.String(), u.String()
	}
	client := http.Client{Timeout: 30 * time.Second}
	if o.HTTPClient != nil {
		client = *o.HTTPClient
	}
	// The key travels in a header of its own, which a redirection would hand to another host.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	p.client = &client
	return p, nil
}

func isLocal(host string) bool { return host == "localhost" || host == "127.0.0.1" || host == "::1" }

func (p *Provider) Name() string { return "gelato" }

// call sends a request and decodes its reply.
func (p *Provider) call(ctx context.Context, method, to string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, to, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-KEY", p.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", app.ErrPrintUnavailable, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", app.ErrPrintUnavailable, err)
	}
	if resp.StatusCode/100 != 2 {
		return replyError(resp, b)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%w: unreadable reply from Gelato", app.ErrPrintUnavailable)
	}
	return nil
}

func replyError(resp *http.Response, body []byte) error {
	kind := app.ErrPrintUnavailable
	switch s := resp.StatusCode; {
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		kind = app.ErrPrintKey
	case s == http.StatusNotFound:
		kind = app.ErrPrintJobNotFound
	case s == http.StatusConflict:
		kind = app.ErrPrintTooLate
	case s == http.StatusTooManyRequests || s == http.StatusRequestTimeout:
	case s/100 == 4:
		kind = app.ErrPrintRefused
	}
	// Only the codes and the field names: a message can repeat the address of the buyer, and the
	// error goes to the log.
	var e struct {
		Code    string
		Details []struct{ Reference, Code string }
	}
	_ = json.Unmarshal(body, &e)
	text := e.Code
	for i, d := range e.Details {
		if i == 5 {
			break
		}
		text += fmt.Sprintf(" [%s %s]", d.Reference, d.Code)
	}
	if r := []rune(text); len(r) > 300 {
		text = string(r[:300])
	}
	return fmt.Errorf("%w: Gelato replied %s %s", kind, resp.Status, text)
}

type file struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type item struct {
	ID         string `json:"id,omitempty"`
	Reference  string `json:"itemReferenceId,omitempty"`
	ProductUID string `json:"productUid,omitempty"`
	Files      []file `json:"files,omitempty"`
	Quantity   int    `json:"quantity,omitempty"`
	PageCount  int    `json:"pageCount,omitempty"`
}

type address struct {
	FirstName    string `json:"firstName"`
	LastName     string `json:"lastName"`
	AddressLine1 string `json:"addressLine1"`
	AddressLine2 string `json:"addressLine2,omitempty"`
	City         string `json:"city"`
	PostCode     string `json:"postCode"`
	Country      string `json:"country"`
	Email        string `json:"email"`
}

type createOrder struct {
	OrderType           string  `json:"orderType"`
	OrderReferenceID    string  `json:"orderReferenceId"`
	CustomerReferenceID string  `json:"customerReferenceId"`
	Currency            string  `json:"currency"`
	Items               []item  `json:"items"`
	ShippingAddress     address `json:"shippingAddress"`
}

// order is what is read of an order of Gelato.
type order struct {
	ID                string `json:"id"`
	OrderType         string `json:"orderType"`
	OrderReferenceID  string `json:"orderReferenceId"`
	FulfillmentStatus string `json:"fulfillmentStatus"`
	Items             []item `json:"items"`
	Shipment          *struct {
		MethodName string `json:"shipmentMethodName"`
		Packages   []struct {
			TrackingCode string `json:"trackingCode"`
			TrackingURL  string `json:"trackingUrl"`
		} `json:"packages"`
	} `json:"shipment"`
}

// states translates the statuses of Gelato; an unknown one is taken as received.
var states = map[string]domain.PrintState{
	"draft":            domain.PrintDraft,
	"created":          domain.PrintReceived,
	"uploading":        domain.PrintReceived,
	"passed":           domain.PrintReceived,
	"digitizing":       domain.PrintReceived,
	"on_hold":          domain.PrintOnHold,
	"pending_approval": domain.PrintOnHold, "pending_personalization": domain.PrintOnHold, "not_connected": domain.PrintOnHold,
	"in_production": domain.PrintInProduction, "printed": domain.PrintInProduction,
	"shipped": domain.PrintShipped, "in_transit": domain.PrintShipped,
	"delivered": domain.PrintDelivered,
	"returned":  domain.PrintReturned,
	"canceled":  domain.PrintCancelled, "cancelled": domain.PrintCancelled,
	"failed": domain.PrintFailed,
}

func (o order) job() (app.PrintJob, error) {
	if o.ID == "" {
		return app.PrintJob{}, fmt.Errorf("%w: order without an identifier", app.ErrPrintUnavailable)
	}
	j := app.PrintJob{Ref: o.ID, Reference: o.OrderReferenceID, ProviderState: o.FulfillmentStatus,
		State: cmp.Or(states[o.FulfillmentStatus], domain.PrintReceived)}
	if o.OrderType == "draft" && j.State != domain.PrintCancelled {
		j.State = domain.PrintDraft
	}
	if o.Shipment != nil {
		for _, k := range o.Shipment.Packages {
			if k.TrackingCode == "" && k.TrackingURL == "" {
				continue // announced at the creation, before the parcel exists
			}
			s := domain.Shipment{Carrier: o.Shipment.MethodName, TrackingCode: k.TrackingCode}
			// The link goes on the page of the buyer: a web address only.
			if u, err := url.Parse(k.TrackingURL); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
				s.TrackingURL = u.String()
			}
			j.Shipments = append(j.Shipments, s)
		}
	}
	return j, nil
}

func (p *Provider) orderURL(ref string) string {
	return p.orderAPI + "/v4/orders/" + url.PathEscape(ref)
}

// search looks for orders by reference.
func (p *Provider) search(ctx context.Context, reference string, limit int) ([]order, error) {
	in := map[string]any{"limit": limit, "orderTypes": []string{"order", "draft"}}
	if reference != "" {
		in["orderReferenceId"] = reference
	}
	var out struct{ Orders []order }
	err := p.call(ctx, http.MethodPost, p.orderAPI+"/v4/orders:search", in, &out)
	return out.Orders, err
}

func (p *Provider) Check(ctx context.Context) error {
	_, err := p.search(ctx, "", 1)
	return err
}

func (p *Provider) CheckProduct(ctx context.Context, product string) error {
	if product == "" {
		return app.ErrPrintProduct
	}
	var out struct {
		IsPrintable *bool `json:"isPrintable"`
	}
	err := p.call(ctx, http.MethodGet, p.productAPI+"/v3/products/"+url.PathEscape(product), nil, &out)
	if errors.Is(err, app.ErrPrintJobNotFound) || errors.Is(err, app.ErrPrintRefused) {
		return fmt.Errorf("%w: %q", app.ErrPrintProduct, product)
	}
	if err == nil && out.IsPrintable != nil && !*out.IsPrintable {
		return fmt.Errorf("%w: %q prints no file", app.ErrPrintProduct, product)
	}
	return err
}

// newItem describes an item to print.
func newItem(it app.PrintItem) item {
	out := item{Reference: it.Reference, ProductUID: it.Product, Quantity: it.Quantity, Files: []file{{"default", it.FileURL}}}
	if it.Pages > 0 {
		// Gelato counts the front and the back of the cover apart, whereas they share the first page of
		// the PDF of a book: 30 inner pages make a PDF of 33 pages and a pageCount of 34.
		out.PageCount = it.Pages + 1
	}
	return out
}

func (p *Provider) Countries(ctx context.Context, req app.PrintRequest) (map[string]string, error) {
	to, err := shippingAddress(req.Shipping, req.Email)
	if err != nil {
		return nil, err
	}
	in := struct {
		OrderReferenceID    string  `json:"orderReferenceId"`
		CustomerReferenceID string  `json:"customerReferenceId"`
		Currency            string  `json:"currency"`
		AllowMultipleQuotes bool    `json:"allowMultipleQuotes"` // one per country, not only the first
		Recipient           address `json:"recipient"`
		Products            []item  `json:"products"`
	}{req.Reference, req.Reference, req.Currency, true, to, nil}
	for _, it := range req.Items {
		in.Products = append(in.Products, newItem(it))
	}
	var out struct {
		Quotes []struct {
			ItemReferenceIDs   []string                           `json:"itemReferenceIds"`
			FulfillmentCountry string                             `json:"fulfillmentCountry"`
			ShipmentMethods    []struct{ Type string }            `json:"shipmentMethods"`
			Products           []struct{ ItemReferenceID string } `json:"products"`
		} `json:"quotes"`
	}
	err = p.call(ctx, http.MethodPost, p.orderAPI+"/v4/orders:quote", in, &out)
	if errors.Is(err, app.ErrPrintJobNotFound) || errors.Is(err, app.ErrPrintTooLate) {
		return nil, fmt.Errorf("%w: %v", app.ErrPrintRefused, err)
	}
	if err != nil {
		return nil, err
	}
	countries := map[string]string{}
	for _, q := range out.Quotes {
		// Some books have a price, but no carrier for the country of the buyer.
		if len(q.FulfillmentCountry) != 2 || !slices.ContainsFunc(q.ShipmentMethods, func(m struct{ Type string }) bool { return m.Type != "pick_up" }) {
			continue
		}
		for _, ref := range q.ItemReferenceIDs {
			countries[ref] = strings.ToUpper(q.FulfillmentCountry)
		}
		for _, x := range q.Products {
			countries[x.ItemReferenceID] = strings.ToUpper(q.FulfillmentCountry)
		}
	}
	for _, it := range req.Items {
		if countries[it.Reference] == "" {
			return nil, fmt.Errorf("%w: Gelato does not deliver %q there", app.ErrPrintRefused, it.Product)
		}
	}
	return countries, nil
}

func (p *Provider) Create(ctx context.Context, req app.PrintRequest) (app.PrintJob, error) {
	to, err := shippingAddress(req.Shipping, req.Email)
	if err != nil {
		return app.PrintJob{}, err
	}
	in := createOrder{OrderType: "order", OrderReferenceID: req.Reference, CustomerReferenceID: req.Reference,
		Currency: req.Currency, ShippingAddress: to}
	if req.Draft {
		in.OrderType = "draft"
	}
	for _, it := range req.Items {
		in.Items = append(in.Items, newItem(it))
	}
	var out order
	err = p.call(ctx, http.MethodPost, p.orderAPI+"/v4/orders", in, &out)
	if errors.Is(err, app.ErrPrintJobNotFound) || errors.Is(err, app.ErrPrintTooLate) {
		// Nothing to find or to cancel here: the order itself is refused.
		return app.PrintJob{}, fmt.Errorf("%w: %v", app.ErrPrintRefused, err)
	}
	if err != nil {
		return app.PrintJob{}, err
	}
	return out.job()
}

func (p *Provider) FindByReference(ctx context.Context, reference string) (app.PrintJob, error) {
	if reference == "" {
		return app.PrintJob{}, app.ErrPrintJobNotFound
	}
	found, err := p.search(ctx, reference, 100)
	if err != nil {
		return app.PrintJob{}, err
	}
	for _, o := range found {
		if o.OrderReferenceID == reference && states[o.FulfillmentStatus] != domain.PrintCancelled {
			return p.Get(ctx, o.ID) // the list holds no parcel
		}
	}
	return app.PrintJob{}, app.ErrPrintJobNotFound
}

func (p *Provider) read(ctx context.Context, ref string) (order, error) {
	if ref == "" {
		return order{}, app.ErrPrintJobNotFound
	}
	var o order
	err := p.call(ctx, http.MethodGet, p.orderURL(ref), nil, &o)
	return o, err
}

func (p *Provider) Get(ctx context.Context, ref string) (app.PrintJob, error) {
	o, err := p.read(ctx, ref)
	if err != nil {
		return app.PrintJob{}, err
	}
	return o.job()
}

func (p *Provider) Confirm(ctx context.Context, ref string, files map[string]string) (app.PrintJob, error) {
	o, err := p.read(ctx, ref)
	if err != nil {
		return app.PrintJob{}, err
	}
	if o.OrderType != "draft" {
		return app.PrintJob{}, app.ErrPrintTooLate
	}
	// An item left out of the request would be removed from the order.
	in := struct {
		OrderType string `json:"orderType"`
		Items     []item `json:"items"`
	}{OrderType: "order"}
	for _, it := range o.Items {
		x := item{ID: it.ID}
		if u := files[it.Reference]; u != "" {
			x.Files = []file{{"default", u}}
		}
		in.Items = append(in.Items, x)
	}
	var out order
	if err := p.call(ctx, http.MethodPatch, p.orderURL(ref), in, &out); err != nil {
		return app.PrintJob{}, err
	}
	return out.job()
}

func (p *Provider) Cancel(ctx context.Context, ref string) error {
	o, err := p.read(ctx, ref)
	if err != nil {
		return err
	}
	if o.OrderType == "draft" {
		return p.call(ctx, http.MethodDelete, p.orderURL(ref), nil, nil)
	}
	if states[o.FulfillmentStatus] == domain.PrintCancelled {
		return nil
	}
	return p.call(ctx, http.MethodPost, p.orderURL(ref)+":cancel", nil, nil)
}

func (p *Provider) ParseWebhook(payload []byte, signature string) (string, error) {
	got, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	m := hmac.New(sha256.New, []byte(p.secret))
	m.Write(payload)
	if p.secret == "" || err != nil || !strings.HasPrefix(signature, "sha256=") || !hmac.Equal(got, m.Sum(nil)) {
		return "", app.ErrInvalidWebhook
	}
	var ev struct {
		Event   string `json:"event"`
		OrderID string `json:"orderId"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil {
		return "", fmt.Errorf("%w: unreadable", app.ErrUnexpectedPrint)
	}
	switch ev.Event {
	case "order_status_updated", "order_item_status_updated", "order_item_tracking_code_updated":
		if ev.OrderID == "" {
			return "", fmt.Errorf("%w: %s without an order", app.ErrUnexpectedPrint, ev.Event)
		}
		return ev.OrderID, nil
	}
	return "", nil
}

// Limits of Gelato, in characters. What does not fit is never cut: a parcel would get lost.
const (
	maxName, maxLine, maxCity, maxPostCode = 25, 35, 30, 15
)

func shippingAddress(a domain.Address, email string) (address, error) {
	clean := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	fits := func(s string, limit int) bool { return s != "" && utf8.RuneCountInString(s) <= limit }
	out := address{AddressLine1: clean(a.Line1), AddressLine2: clean(a.Line2), City: clean(a.City), PostCode: clean(a.PostalCode),
		Country: strings.ToUpper(clean(a.Country)), Email: clean(email)}
	var bad []string
	refuse := func(ok bool, field string) {
		if !ok {
			bad = append(bad, field)
		}
	}
	var ok bool
	out.FirstName, out.LastName, ok = split(clean(a.Name), maxName)
	refuse(ok, "name")
	if out.AddressLine2 == "" && !fits(out.AddressLine1, maxLine) {
		// A long line continues on the second one, when it is free.
		if first, second, ok := splitLast(out.AddressLine1, maxLine); ok {
			out.AddressLine1, out.AddressLine2 = first, second
		}
	}
	refuse(fits(out.AddressLine1, maxLine), "line1")
	refuse(out.AddressLine2 == "" || fits(out.AddressLine2, maxLine), "line2")
	refuse(out.PostCode == "" || fits(out.PostCode, maxPostCode), "postal_code")
	refuse(fits(out.City, maxCity), "city")
	refuse(len(out.Country) == 2, "country")
	refuse(strings.Contains(out.Email, "@"), "email")
	if len(bad) > 0 {
		return address{}, &app.PrintAddressError{Fields: bad}
	}
	return out, nil
}

// split cuts a text in two at the first space that leaves both parts within the limit.
func split(s string, limit int) (first, second string, ok bool) {
	for i, r := range s {
		if r == ' ' && utf8.RuneCountInString(s[:i]) <= limit && utf8.RuneCountInString(s[i+1:]) <= limit {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

// splitLast does the same at the last such space: the first line is as full as possible.
func splitLast(s string, limit int) (first, second string, ok bool) {
	for i, r := range s {
		if r == ' ' && utf8.RuneCountInString(s[:i]) <= limit && utf8.RuneCountInString(s[i+1:]) <= limit {
			first, second, ok = s[:i], s[i+1:], true
		}
	}
	return first, second, ok
}
