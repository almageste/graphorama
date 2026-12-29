package memory

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PaymentProvider is an in-memory payment provider: it keeps the open pages and itself produces the
// signed notifications of their payments (Notify), as the provider would. It is used by the use
// case and webhook tests.
type PaymentProvider struct {
	mu       sync.Mutex
	sessions map[string]app.CheckoutRequest
	// Down makes the provider unreachable.
	Down bool
	// Live makes the payments count as real ones.
	Live bool
}

var _ app.PaymentProvider = (*PaymentProvider)(nil)

// paymentSecret signs the notifications of the in-memory provider.
var paymentSecret = []byte("secret-of-the-in-memory-provider")

func (p *PaymentProvider) Name() string { return "memory" }

func (p *PaymentProvider) TestMode() bool { return !p.Live }

func (p *PaymentProvider) CreateCheckout(_ context.Context, req app.CheckoutRequest) (app.CheckoutSession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Down {
		return app.CheckoutSession{}, app.ErrPaymentUnavailable
	}
	if p.sessions == nil {
		p.sessions = map[string]app.CheckoutRequest{}
	}
	ref := fmt.Sprintf("pay_%d", len(p.sessions)+1)
	p.sessions[ref] = req
	return app.CheckoutSession{Ref: ref, URL: "https://paiement.exemple/" + ref}, nil
}

// Session returns the request of an open page (for tests).
func (p *PaymentProvider) Session(ref string) (app.CheckoutRequest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.sessions[ref]
	return r, ok
}

// memoryEvent is the format of the in-memory provider's notifications.
type memoryEvent struct {
	Type    string               `json:"type"`
	Ref     string               `json:"ref,omitempty"`
	Request *app.CheckoutRequest `json:"request,omitempty"`
	Name    string               `json:"name,omitempty"`
	Email   string               `json:"email,omitempty"`
	Address domain.Address       `json:"address"`
}

// Notify returns the signed notification of the payment of page ref: “paid” (confirmed), “pending”
// or any other type (unrelated event).
func (p *PaymentProvider) Notify(kind, ref, name, email string, addr domain.Address) (payload []byte, signature string) {
	ev := memoryEvent{Type: kind, Ref: ref, Name: name, Email: email, Address: addr}
	if req, ok := p.Session(ref); ok {
		ev.Request = &req
	}
	payload, _ = json.Marshal(ev)
	return payload, Sign(payload)
}

// Sign signs a notification as the in-memory provider does.
func Sign(payload []byte) string {
	m := hmac.New(sha256.New, paymentSecret)
	m.Write(payload)
	return hex.EncodeToString(m.Sum(nil))
}

func (p *PaymentProvider) ParseWebhook(payload []byte, signature string) (app.Payment, bool, error) {
	want, err := hex.DecodeString(signature)
	if err != nil || !hmac.Equal(want, mustDecode(Sign(payload))) {
		return app.Payment{}, false, app.ErrInvalidWebhook
	}
	var ev memoryEvent
	if err := json.Unmarshal(payload, &ev); err != nil {
		return app.Payment{}, false, fmt.Errorf("%w: %v", app.ErrUnexpectedPayment, err)
	}
	if ev.Type != "paid" || ev.Request == nil {
		return app.Payment{}, false, nil
	}
	r := ev.Request
	pay := app.Payment{Provider: p.Name(), Ref: ev.Ref, Test: !p.Live, Portfolio: r.Portfolio, Reservation: r.Reservation, Currency: r.Currency,
		AmountCents: r.ShippingCents, ShippingCents: r.ShippingCents,
		CustomerName: ev.Name, CustomerEmail: ev.Email, Shipping: ev.Address}
	for _, it := range r.Items {
		pay.Items = append(pay.Items, app.PaymentItem{Photo: it.Photo, Product: it.Product, Quantity: it.Quantity, UnitAmountCents: it.UnitAmountCents, Limited: it.Limited})
		pay.AmountCents += it.Quantity * it.UnitAmountCents
	}
	return pay, true, nil
}

func mustDecode(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}
