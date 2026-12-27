// Command fake-gelato: a local fake Gelato, to try automatic printing without a Gelato account. It
// downloads the print files, lists the orders on its home page and moves them forward on click. See
// docs/sales.md.
//
//	go run ./tools/fake-gelato
//
// then start the server with GELATO_API_URL=http://localhost:12112 and connect the key
// “fake-gelato-key” in the “Printing” page of the admin.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/almageste/graphorama/internal/adapters/gelato/gelatotest"
)

func main() {
	addr := flag.String("addr", "localhost:12112", "listening address")
	key := flag.String("key", "fake-gelato-key", "expected API key")
	webhook := flag.String("webhook", "", "webhook address of the gallery")
	secret := flag.String("webhook-secret", "", "signing secret of the notifications")
	flag.Parse()
	fake := &gelatotest.Server{APIKey: *key, WebhookURL: *webhook, WebhookSecret: *secret, Download: true,
		HTTPClient: &http.Client{Timeout: 30 * time.Second}}
	log.Printf("fake Gelato on http://%s", *addr)
	srv := &http.Server{Addr: *addr, Handler: fake.WithDashboard(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
