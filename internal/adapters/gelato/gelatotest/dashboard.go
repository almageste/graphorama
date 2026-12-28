package gelatotest

import (
	"fmt"
	"html/template"
	"net/http"
	"sync/atomic"
)

var dashboardTemplate = template.Must(template.New("orders").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Orders (fake Gelato)</title>
<style>
body{font:16px/1.5 system-ui,sans-serif;background:#f6f8fa;color:#1a1f36;margin:0}main{max-width:60rem;margin:2rem auto;padding:0 1rem}
.banner{background:#ffde92;color:#5c3b00;font-size:.85rem;padding:.4rem .8rem;border-radius:6px;display:inline-block}
article{background:#fff;border-radius:12px;box-shadow:0 2px 12px #0001;padding:1rem 1.5rem;margin:1rem 0}
h2{font-size:1rem;margin:0}.status{font-weight:600;color:#0b7a4b}form{display:flex;gap:.5rem;flex-wrap:wrap;margin-top:.8rem}
button,input{font:inherit;padding:.4rem .8rem;border-radius:6px;border:1px solid #ccd}button{background:#0b7a4b;color:#fff;border:0}
</style></head><body><main>
<span class="banner">TEST · fake Gelato, nothing is printed</span>
<article><h2>Webhook</h2><form method="post" action="/webhook">
<input name="url" aria-label="URL" placeholder="URL" size="50" value="{{.URL}}" required><input name="secret" aria-label="Signing secret" placeholder="Signing secret" type="password" value="{{.Secret}}" required>
<button>Save</button></form>{{with .Last}}<p>Last notification: {{.}}</p>{{end}}</article>
<h1>Orders</h1>
{{range .Orders}}<article>
<h2>{{.ID}} · {{.OrderType}} · <span class="status">{{.FulfillmentStatus}}</span></h2>
<p>{{index .ShippingAddress "firstName"}} {{index .ShippingAddress "lastName"}}, {{index .ShippingAddress "addressLine1"}} {{index .ShippingAddress "addressLine2"}}, {{index .ShippingAddress "postCode"}} {{index .ShippingAddress "city"}}</p>
<ul>{{range .Items}}<li>{{.Quantity}} × {{.ProductUID}}{{with .PageCount}} ({{.}} pages){{end}}{{range .Files}}, file {{if .Bytes}}downloaded ({{.Bytes}} bytes){{else}}not downloaded{{end}}{{end}}</li>{{end}}</ul>
<form method="post" action="/advance"><input type="hidden" name="id" value="{{.ID}}">
<button name="status" value="in_production">Print</button><button name="status" value="shipped">Ship</button><button name="status" value="on_hold">Hold</button><button name="status" value="delivered">Deliver</button><button name="status" value="failed">Fail</button>
</form></article>{{else}}<p>No order yet.</p>{{end}}
</main></body></html>`))

// WithDashboard adds to the API a home page that lists the orders and moves them forward.
func (s *Server) WithDashboard() http.Handler {
	var last atomic.Value
	last.Store("")
	mux := http.NewServeMux()
	mux.Handle("/", s)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		to, secret := s.webhook()
		_ = dashboardTemplate.Execute(w, map[string]any{"Orders": s.Orders(), "URL": to, "Secret": secret, "Last": last.Load()})
	})
	mux.HandleFunc("POST /webhook", func(w http.ResponseWriter, r *http.Request) {
		s.SetWebhook(r.PostFormValue("url"), r.PostFormValue("secret"))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /advance", func(w http.ResponseWriter, r *http.Request) {
		id, status, code := r.PostFormValue("id"), r.PostFormValue("status"), ""
		if status == "shipped" {
			code = "6A12345678901"
		}
		if s.Advance(id, status, code, "https://www.laposte.fr/outils/suivre-vos-envois?code="+code) {
			if to, _ := s.webhook(); to != "" {
				if code, err := s.Notify(id); err != nil {
					last.Store("not delivered")
				} else {
					last.Store(fmt.Sprintf("%s, reply %d", status, code))
				}
			}
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	return mux
}
