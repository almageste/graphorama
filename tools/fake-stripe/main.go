// Command fake-stripe: a local fake Stripe, to try online sales without a Stripe account (demos,
// end-to-end tests, quality session). See docs/sales.md.
//
//	go run ./tools/fake-stripe -webhook http://localhost:3000/webhooks/stripe
//
// then start the server with STRIPE_SECRET_KEY=sk_test_fake, STRIPE_WEBHOOK_SECRET=whsec_fake and
// STRIPE_API_URL=http://localhost:12111. The accounts of -accounts are connected in the “Payment” page
// of the admin, with their key.
package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/adapters/stripe/stripetest"
)

func main() {
	addr := flag.String("addr", "localhost:12111", "listening address")
	key := flag.String("key", "sk_test_fake", "expected secret key (STRIPE_SECRET_KEY of the server)")
	secret := flag.String("webhook-secret", "whsec_fake", "signing secret of the notifications (STRIPE_WEBHOOK_SECRET)")
	webhook := flag.String("webhook", "http://localhost:3000/webhooks/stripe", "webhook address of the gallery")
	accounts := flag.String("accounts", "sk_test_alpha=Alpha,sk_test_beta=Beta", "other accounts, to connect in the admin: key=name, separated by commas")
	live := flag.Bool("live", false, "present the payments as real ones: a test payment is never printed without a confirmation")
	flag.Parse()
	others := map[string]string{}
	for _, a := range strings.Split(*accounts, ",") {
		if key, name, ok := strings.Cut(a, "="); ok {
			others[key] = name
		}
	}
	fake := &stripetest.Server{SecretKey: *key, WebhookSecret: *secret, Base: "http://" + *addr, WebhookURL: *webhook, Live: *live, Accounts: others,
		HTTPClient: &http.Client{Timeout: 30 * time.Second}}
	log.Printf("fake Stripe on http://%s, notifications to %s", *addr, *webhook)
	srv := &http.Server{Addr: *addr, Handler: fake, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
