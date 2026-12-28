package contracttest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PrintSimulator plays the print provider during the test.
type PrintSimulator interface {
	// Produce and Ship move an order forward.
	Produce(ref string)
	Ship(ref string, s domain.Shipment)
	// Notification returns the signed notification of an order, or of an unrelated event if empty.
	Notification(ref string) (payload []byte, signature string)
	// Signed signs any content.
	Signed(payload []byte) string
	SetDown(down bool)
	// SetLoseReplies: orders are created, but the reply never arrives.
	SetLoseReplies(lose bool)
	// Files returns the links of an order, by item reference.
	Files(reference string) map[string]string
	// PrintIn changes the country where everything is printed, France at first.
	PrintIn(country string)
}

// PrintProvider checks the contract of app.PrintProvider (F-43, F-45, S-06).
func PrintProvider(t *testing.T, newProvider func(t *testing.T) (app.PrintProvider, PrintSimulator)) {
	ctx := context.Background()
	p, sim := newProvider(t)
	is := func(what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	request := func(reference string, draft bool) app.PrintRequest {
		return app.PrintRequest{Reference: reference, Draft: draft, Currency: "EUR", Email: "camille@example.com",
			Items: []app.PrintItem{{Reference: "1", Product: "poster_a3", Quantity: 2, FileURL: "https://files.example.com/a?sig=1"},
				{Reference: "2", Product: "canvas_a2", Quantity: 1, FileURL: "https://files.example.com/b?sig=1"}},
			Shipping: domain.Address{Name: "Camille Rivière", Line1: "12 rue des Lilas", PostalCode: "35000", City: "Rennes", Country: "FR"}}
	}
	if !contains(domain.PrintLabs, p.Name()) {
		t.Errorf("unknown provider %q", p.Name())
	}
	if err := p.Check(ctx); err != nil {
		t.Errorf("key: %v", err)
	}
	if err := p.CheckProduct(ctx, "poster_a3"); err != nil {
		t.Errorf("product: %v", err)
	}
	is("unknown product", p.CheckProduct(ctx, "unknown_product"), app.ErrPrintProduct)
	is("empty product", p.CheckProduct(ctx, ""), app.ErrPrintProduct)

	// Country of printing (F-77): asked without creating anything.
	quote := request("order-0", false)
	quote.Items[1].Pages = 33
	for _, country := range []string{"FR", "DE"} {
		sim.PrintIn(country)
		if got, err := p.Countries(ctx, quote); err != nil || !reflect.DeepEqual(got, map[string]string{"1": country, "2": country}) {
			t.Errorf("printed in %s: %v, %v", country, got, err)
		}
	}
	sim.PrintIn("FR")
	quote.Items[1].Product = "unknown_product"
	_, err := p.Countries(ctx, quote)
	is("country of an unknown product", err, app.ErrPrintRefused)
	sim.SetDown(true)
	_, err = p.Countries(ctx, request("order-0", false))
	is("country during an outage", err, app.ErrPrintUnavailable)
	sim.SetDown(false)

	// Order, then production, shipping.
	job, err := p.Create(ctx, request("order-1", false))
	if err != nil || job.Ref == "" || job.Reference != "order-1" || job.State != domain.PrintReceived || len(job.Shipments) != 0 {
		t.Fatalf("created: %+v, %v", job, err)
	}
	if got, err := p.FindByReference(ctx, "order-1"); err != nil || got.Ref != job.Ref {
		t.Errorf("by reference: %+v, %v", got, err)
	}
	_, err = p.FindByReference(ctx, "order-0")
	is("unknown reference", err, app.ErrPrintJobNotFound)
	_, err = p.Get(ctx, "nothing")
	is("unknown order", err, app.ErrPrintJobNotFound)
	_, err = p.Confirm(ctx, job.Ref, nil)
	is("confirmation of an order", err, app.ErrPrintTooLate)
	sim.Produce(job.Ref)
	if got, err := p.Get(ctx, job.Ref); err != nil || got.State != domain.PrintInProduction {
		t.Errorf("in production: %+v, %v", got, err)
	}
	is("cancellation once printed", p.Cancel(ctx, job.Ref), app.ErrPrintTooLate)
	parcel := domain.Shipment{Carrier: "Colissimo", TrackingCode: "6A123", TrackingURL: "https://track.example.com/6A123"}
	sim.Ship(job.Ref, parcel)
	if got, err := p.Get(ctx, job.Ref); err != nil || got.State != domain.PrintShipped || !reflect.DeepEqual(got.Shipments, []domain.Shipment{parcel}) {
		t.Errorf("shipped: %+v, %v", got, err)
	}

	// Cancellation: the reference is free again.
	job, err = p.Create(ctx, request("order-2", false))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := p.Cancel(ctx, job.Ref); err != nil {
			t.Errorf("cancellation: %v", err)
		}
	}
	if got, err := p.Get(ctx, job.Ref); err != nil || got.State != domain.PrintCancelled {
		t.Errorf("cancelled: %+v, %v", got, err)
	}
	_, err = p.FindByReference(ctx, "order-2")
	is("reference of a cancelled order", err, app.ErrPrintJobNotFound)

	// Draft: confirmed with fresh links, or deleted.
	draft, err := p.Create(ctx, request("order-3", true))
	if err != nil || draft.State != domain.PrintDraft {
		t.Fatalf("draft: %+v, %v", draft, err)
	}
	fresh := map[string]string{"1": "https://files.example.com/a?sig=2", "2": "https://files.example.com/b?sig=2"}
	if got, err := p.Confirm(ctx, draft.Ref, fresh); err != nil || got.Ref != draft.Ref || got.State != domain.PrintReceived {
		t.Errorf("confirmed: %+v, %v", got, err)
	}
	if got := sim.Files("order-3"); !reflect.DeepEqual(got, fresh) {
		t.Errorf("files of the confirmed order: %v", got)
	}
	draft, err = p.Create(ctx, request("order-4", true))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Cancel(ctx, draft.Ref); err != nil {
		t.Errorf("deleted draft: %v", err)
	}
	_, err = p.Get(ctx, draft.Ref)
	is("deleted draft", err, app.ErrPrintJobNotFound)

	// Refusals create nothing.
	bad := request("order-5", false)
	bad.Shipping.City = ""
	_, err = p.Create(ctx, bad)
	is("address without a city", err, app.ErrPrintAddress)
	var fields *app.PrintAddressError
	if !errors.As(err, &fields) || !reflect.DeepEqual(fields.Fields, []string{"city"}) {
		t.Errorf("fields refused: %+v", fields)
	}
	bad = request("order-5", false)
	bad.Items[0].Product = "unknown_product"
	_, err = p.Create(ctx, bad)
	is("order of an unknown product", err, app.ErrPrintRefused)
	sim.SetDown(true)
	_, err = p.Create(ctx, request("order-5", false))
	is("outage", err, app.ErrPrintUnavailable)
	is("check during an outage", p.Check(ctx), app.ErrPrintUnavailable)
	_, err = p.FindByReference(ctx, "order-5")
	is("search during an outage", err, app.ErrPrintUnavailable)
	sim.SetDown(false)
	_, err = p.FindByReference(ctx, "order-5")
	is("after the refusals", err, app.ErrPrintJobNotFound)

	// Lost reply: the order is found again by its reference.
	sim.SetLoseReplies(true)
	_, err = p.Create(ctx, request("order-6", false))
	is("lost reply", err, app.ErrPrintUnavailable)
	sim.SetLoseReplies(false)
	if got, err := p.FindByReference(ctx, "order-6"); err != nil || got.Reference != "order-6" {
		t.Errorf("after a lost reply: %+v, %v", got, err)
	}

	// Notifications (S-06).
	payload, sig := sim.Notification(job.Ref)
	if ref, err := p.ParseWebhook(payload, sig); err != nil || ref != job.Ref {
		t.Errorf("notification: %q, %v", ref, err)
	}
	for name, s := range map[string]string{"none": "", "of another content": sim.Signed([]byte("{}")), "malformed": "sha256=zz"} {
		_, err := p.ParseWebhook(payload, s)
		is("signature "+name, err, app.ErrInvalidWebhook)
	}
	payload, sig = sim.Notification("")
	if ref, err := p.ParseWebhook(payload, sig); err != nil || ref != "" {
		t.Errorf("unrelated event: %q, %v", ref, err)
	}
	_, err = p.ParseWebhook([]byte("<html>"), sim.Signed([]byte("<html>")))
	is("unreadable content", err, app.ErrUnexpectedPrint)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
