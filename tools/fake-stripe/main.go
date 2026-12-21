// Command fake-stripe: a local fake Stripe, to try online sales without a Stripe account (demos,
// end-to-end tests, quality session). See docs/sales.md.
//
//	go run ./tools/fake-stripe -webhook http://localhost:3000/webhooks/stripe
//
// then start the server with STRIPE_SECRET_KEY=sk_test_fake, STRIPE_WEBHOOK_SECRET=whsec_fake and
// STRIPE_API_URL=http://localhost:12111.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/almageste/graphorama/internal/adapters/stripe/stripetest"
)

func main() {
	addr := flag.String("addr", "localhost:12111", "listening address")
	key := flag.String("key", "sk_test_fake", "expected secret key (STRIPE_SECRET_KEY of the server)")
	secret := flag.String("webhook-secret", "whsec_fake", "signing secret of the notifications (STRIPE_WEBHOOK_SECRET)")
	webhook := flag.String("webhook", "http://localhost:3000/webhooks/stripe", "webhook address of the gallery")
	flag.Parse()
	fake := &stripetest.Server{SecretKey: *key, WebhookSecret: *secret, Base: "http://" + *addr, WebhookURL: *webhook,
		HTTPClient: &http.Client{Timeout: 30 * time.Second}}
	log.Printf("fake Stripe on http://%s, notifications to %s", *addr, *webhook)
	srv := &http.Server{Addr: *addr, Handler: fake, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
