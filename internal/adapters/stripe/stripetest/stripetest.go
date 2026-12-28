// Package stripetest is a fake Stripe, for tests and for trying out sales without a Stripe account:
// it opens Checkout sessions (POST /v1/checkout/sessions), displays a dummy payment page, then
// sends the signed notification to the webhooks as Stripe would. It holds several accounts, whose
// webhooks are created through the API (/v1/webhook_endpoints). It holds no Graphorama logic.
package stripetest

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Buyer is the buyer of a payment page.
type Buyer struct {
	Name, Email                             string
	Line1, Line2, PostalCode, City, Country string
}

// Session is an open Checkout session.
type Session struct {
	ID          string
	Form        url.Values
	AmountTotal int
	Paid        bool
	// Account is the name of the account that collects the payment (Server.Accounts).
	Account string
	// Buyer is the buyer of the payment, once paid.
	Buyer Buyer
}

// Server is the fake Stripe. Base is its address; WebhookURL receives the payment notifications,
// signed with WebhookSecret.
type Server struct {
	// Live presents the payments as real ones, to try what test payments never do.
	Live                     bool
	SecretKey, WebhookSecret string
	Base                     string
	WebhookURL               string
	// Accounts gives other accounts: the name of the account of each key. Two keys can share an
	// account. SecretKey belongs to the account without a name.
	Accounts map[string]string
	// LimitedKey is a key without the permission to manage webhooks.
	LimitedKey string
	// HTTPClient sends the notifications; nil: default client.
	HTTPClient *http.Client

	mu       sync.Mutex
	sessions map[string]*Session
	order    []string
	down     bool
	webhooks []*Webhook
}

// Webhook is a webhook endpoint created through the API.
type Webhook struct {
	ID, URL, Secret, Account string
	Events                   []string
}

// Webhooks returns the endpoints created through the API.
func (s *Server) Webhooks() []Webhook {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Webhook
	for _, h := range s.webhooks {
		out = append(out, *h)
	}
	return out
}

// authorize returns the account of the key of a request; otherwise it replies with the error.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) (account string, ok bool) {
	s.mu.Lock()
	down := s.down
	s.mu.Unlock()
	if down {
		stripeError(w, http.StatusServiceUnavailable, "Stripe is unavailable (fake Stripe).")
		return "", false
	}
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	account, ok = s.Accounts[key]
	if !ok && (key == "" || key != s.SecretKey && key != s.LimitedKey) {
		stripeError(w, http.StatusUnauthorized, "Invalid API Key provided.")
		return "", false
	}
	if key == s.LimitedKey && strings.HasPrefix(r.URL.Path, "/v1/webhook_endpoints") {
		stripeError(w, http.StatusForbidden, "The provided key does not have the required permissions for this endpoint.")
		return "", false
	}
	return account, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// webhookEndpoints serves /v1/webhook_endpoints: creation, reading and deletion.
func (s *Server) webhookEndpoints(w http.ResponseWriter, r *http.Request) {
	account, ok := s.authorize(w, r)
	if !ok {
		return
	}
	reply := func(h *Webhook, secret string) {
		v := map[string]any{"id": h.ID, "object": "webhook_endpoint", "url": h.URL, "status": "enabled", "enabled_events": h.Events, "livemode": false}
		if secret != "" {
			v["secret"] = secret // only shown at the creation
		}
		writeJSON(w, v)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/v1/webhook_endpoints"), "/")
	if id == "" && r.Method == http.MethodPost {
		_ = r.ParseForm()
		u, err := url.Parse(r.PostForm.Get("url"))
		if err != nil || u.Host == "" || len(r.PostForm["enabled_events[]"]) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "Invalid URL", "param": "url", "type": "invalid_request_error"}})
			return
		}
		h := &Webhook{ID: "we_" + strings.ToLower(rand.Text()), URL: u.String(), Secret: "whsec_" + rand.Text(), Account: account, Events: r.PostForm["enabled_events[]"]}
		s.webhooks = append(s.webhooks, h)
		reply(h, h.Secret)
		return
	}
	i := slices.IndexFunc(s.webhooks, func(h *Webhook) bool { return h.ID == id && h.Account == account })
	switch {
	case i < 0:
		stripeError(w, http.StatusNotFound, "No such webhook endpoint")
	case r.Method == http.MethodDelete:
		s.webhooks = slices.Delete(s.webhooks, i, i+1)
		writeJSON(w, map[string]any{"id": id, "object": "webhook_endpoint", "deleted": true})
	default:
		reply(s.webhooks[i], "")
	}
}

// SetDown makes the API unreachable (503 reply) or restores it.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// Session returns an open session.
func (s *Server) Session(id string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x, ok := s.sessions[id]; ok {
		return *x, true
	}
	return Session{}, false
}

// Sessions returns the sessions, from the oldest to the most recent.
func (s *Server) Sessions() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Session, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, *s.sessions[id])
	}
	return out
}

// ServeHTTP serves the API and the payment pages.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
		s.createSession(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/checkout/sessions":
		if _, ok := s.authorize(w, r); ok {
			writeJSON(w, map[string]any{"object": "list", "data": []any{}, "has_more": false})
		}
	case strings.HasPrefix(r.URL.Path, "/v1/webhook_endpoints"):
		s.webhookEndpoints(w, r)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/c/pay/") && strings.HasSuffix(r.URL.Path, "/resend"):
		s.resend(w, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/c/pay/"), "/resend"))
	case strings.HasPrefix(r.URL.Path, "/c/pay/"):
		s.payPage(w, r, strings.TrimPrefix(r.URL.Path, "/c/pay/"))
	default:
		http.NotFound(w, r)
	}
}

func stripeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": "invalid_request_error"}})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	account, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		stripeError(w, http.StatusBadRequest, err.Error())
		return
	}
	f := r.PostForm
	// The parameter that restricts the payment methods changed its name with version 2026-09-30;
	// without a version, a recent account applies the latest one.
	refused := "payment_method_types[0]"
	if v := r.Header.Get("Stripe-Version"); v != "" && v < "2026-09-30" {
		refused = "allowed_payment_method_types[0]"
	}
	if f.Has(refused) {
		stripeError(w, http.StatusBadRequest, "The "+strings.TrimSuffix(refused, "[0]")+" parameter is not supported by this version of the API.")
		return
	}
	total, lines := 0, 0
	for ; f.Has(fmt.Sprintf("line_items[%d][quantity]", lines)); lines++ {
		qty, err1 := strconv.Atoi(f.Get(fmt.Sprintf("line_items[%d][quantity]", lines)))
		unit, err2 := strconv.Atoi(f.Get(fmt.Sprintf("line_items[%d][price_data][unit_amount]", lines)))
		if err1 != nil || err2 != nil || qty < 1 || unit < 0 {
			stripeError(w, http.StatusBadRequest, "line_items")
			return
		}
		total += qty * unit
	}
	switch {
	case f.Get("mode") != "payment":
		stripeError(w, http.StatusBadRequest, "mode")
		return
	case lines == 0:
		stripeError(w, http.StatusBadRequest, "line_items")
		return
	case f.Get("success_url") == "" || f.Get("cancel_url") == "":
		stripeError(w, http.StatusBadRequest, "success_url")
		return
	}
	id := "cs_test_" + strings.ToLower(rand.Text())
	s.mu.Lock()
	if s.sessions == nil {
		s.sessions = map[string]*Session{}
	}
	s.sessions[id] = &Session{ID: id, Form: f, AmountTotal: total, Account: account}
	s.order = append(s.order, id)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "object": "checkout.session", "url": s.Base + "/c/pay/" + id})
}

// Event returns the notification of a session in Stripe's format (API 2025-03-31 and later: address
// in collected_information). paymentStatus is “paid” or “unpaid”.
func (s *Server) Event(eventType, sessionID string, b Buyer, paymentStatus string) []byte {
	sess, _ := s.Session(sessionID)
	meta := map[string]string{}
	for k, v := range sess.Form {
		if strings.HasPrefix(k, "metadata[") {
			meta[strings.TrimSuffix(strings.TrimPrefix(k, "metadata["), "]")] = v[0]
		}
	}
	addr := map[string]any{"line1": b.Line1, "line2": nilIfEmpty(b.Line2), "postal_code": b.PostalCode, "city": b.City,
		"country": b.Country, "state": nil}
	obj := map[string]any{
		"id": sessionID, "object": "checkout.session", "mode": "payment", "status": "complete",
		"payment_status": paymentStatus, "amount_total": sess.AmountTotal, "currency": sess.Form.Get("line_items[0][price_data][currency]"),
		"client_reference_id": sess.Form.Get("client_reference_id"), "metadata": meta, "livemode": s.Live,
		"customer_details":      map[string]any{"name": b.Name, "email": b.Email, "address": addr},
		"collected_information": map[string]any{"shipping_details": map[string]any{"name": b.Name, "address": addr}},
	}
	ev := map[string]any{"id": "evt_" + strings.ToLower(rand.Text()), "object": "event", "type": eventType,
		"api_version": "2025-03-31.basil", "created": time.Now().Unix(), "data": map[string]any{"object": obj}}
	payload, _ := json.Marshal(ev)
	return payload
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Sign returns the Stripe-Signature header of a notification sent at time at.
func Sign(secret string, payload []byte, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(payload)
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}

// Deliver sends a signed notification to the webhook and returns the HTTP code received.
func (s *Server) Deliver(payload []byte) (int, error) {
	return s.deliver(s.WebhookURL, s.WebhookSecret, payload)
}

// notify sends the notification of a paid session to every webhook of its account; it returns the
// first code other than 200.
func (s *Server) notify(sess Session) (int, error) {
	payload := s.Event("checkout.session.completed", sess.ID, sess.Buyer, "paid")
	hooks := s.Webhooks()
	if s.WebhookURL != "" {
		hooks = append(hooks, Webhook{URL: s.WebhookURL, Secret: s.WebhookSecret})
	}
	for _, h := range hooks {
		if h.Account != sess.Account {
			continue
		}
		if code, err := s.deliver(h.URL, h.Secret, payload); err != nil || code != http.StatusOK {
			return code, err
		}
	}
	return http.StatusOK, nil
}

func (s *Server) deliver(to, secret string, payload []byte) (int, error) {
	req, err := http.NewRequest(http.MethodPost, to, strings.NewReader(string(payload)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Stripe-Signature", Sign(secret, payload, time.Now()))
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

// resend sends the notification of a paid session again, like the “Resend” button of Stripe's
// dashboard (POST /c/pay/<id>/resend); replies with the HTTP code of the webhook.
func (s *Server) resend(w http.ResponseWriter, id string) {
	sess, ok := s.Session(id)
	if !ok || !sess.Paid {
		http.Error(w, "unknown or unpaid session", http.StatusNotFound)
		return
	}
	code, err := s.notify(sess)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"webhook_status": code})
}

var payTemplate = template.Must(template.New("pay").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Payment (fake Stripe)</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;background:#f6f8fa;color:#1a1f36;margin:0}
main{max-width:30rem;margin:2rem auto;background:#fff;padding:2rem;border-radius:12px;box-shadow:0 2px 12px #0001}
.banner{background:#ffde92;color:#5c3b00;font-size:.85rem;padding:.4rem .8rem;border-radius:6px;display:inline-block}
h1{font-size:1.1rem;margin:.8rem 0 .2rem}.total{font-size:2rem;font-weight:600;margin:0 0 1rem}
.lines{list-style:none;padding:0;margin:1rem 0}.lines li{display:flex;gap:.8rem;align-items:center;margin:.5rem 0;font-weight:600}
.lines img{width:4.5rem;height:3rem;object-fit:cover;border-radius:6px}label{display:block;font-size:.85rem;margin-top:.7rem;color:#555}
input{width:100%;box-sizing:border-box;padding:.55rem;border:1px solid #ccd;border-radius:6px;font:inherit}
button{margin-top:1.2rem;width:100%;padding:.8rem;background:#635bff;color:#fff;border:0;border-radius:6px;font:600 1rem system-ui}
a{color:#635bff}
</style></head><body><main>
<span class="banner">TEST MODE · fake Stripe, no real payment</span>
{{with .Account}}<p>Paid to the account <strong>{{.}}</strong></p>{{end}}
<ul class="lines">{{range .Lines}}<li>{{with .Image}}<img src="{{.}}" alt="">{{end}}<span>{{.Label}} × {{.Quantity}}</span></li>{{end}}</ul>
<p class="total">{{.Total}}</p>
<form method="post">
<label>Email<input name="email" value="camille@example.com"></label>
<label>Name<input name="name" value="Camille Rivière"></label>
<label>Address<input name="line1" value="12 rue des Lilas"></label>
<label>Postcode<input name="postal_code" value="35000"></label>
<label>City<input name="city" value="Rennes"></label>
<label>Country<input name="country" value="FR"></label>
<label>Card<input value="4242 4242 4242 4242" readonly></label>
<button type="submit">Pay {{.Total}}</button>
</form>
<p><a href="{{.Cancel}}">← Back to the gallery</a></p>
</main></body></html>`))

func (s *Server) payPage(w http.ResponseWriter, r *http.Request, id string) {
	sess, ok := s.Session(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		b := Buyer{Name: r.PostForm.Get("name"), Email: r.PostForm.Get("email"), Line1: r.PostForm.Get("line1"),
			PostalCode: r.PostForm.Get("postal_code"), City: r.PostForm.Get("city"), Country: r.PostForm.Get("country")}
		s.mu.Lock()
		s.sessions[id].Paid, s.sessions[id].Buyer = true, b
		s.mu.Unlock()
		sess.Paid, sess.Buyer = true, b
		if code, err := s.notify(sess); err != nil || code != http.StatusOK {
			http.Error(w, fmt.Sprintf("webhook: %d, %v", code, err), http.StatusBadGateway)
			return
		}
		// Like Stripe: {CHECKOUT_SESSION_ID} is replaced with the reference of the session.
		http.Redirect(w, r, strings.ReplaceAll(sess.Form.Get("success_url"), "{CHECKOUT_SESSION_ID}", id), http.StatusSeeOther)
		return
	}
	cur := strings.ToUpper(sess.Form.Get("line_items[0][price_data][currency]"))
	total := fmt.Sprintf("%d,%02d %s", sess.AmountTotal/100, sess.AmountTotal%100, map[string]string{"EUR": "€"}[cur])
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	type line struct{ Label, Quantity, Image string }
	var lines []line
	for i := 0; sess.Form.Has(fmt.Sprintf("line_items[%d][quantity]", i)); i++ {
		li := fmt.Sprintf("line_items[%d]", i)
		lines = append(lines, line{Label: sess.Form.Get(li + "[price_data][product_data][name]"), Quantity: sess.Form.Get(li + "[quantity]"),
			Image: sess.Form.Get(li + "[price_data][product_data][images][0]")})
	}
	_ = payTemplate.Execute(w, map[string]any{"Lines": lines, "Total": total, "Cancel": sess.Form.Get("cancel_url"), "Account": sess.Account})
}
