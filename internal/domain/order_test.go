package domain

import (
	"errors"
	"testing"
	"time"
)

func TestOrderMoveTo(t *testing.T) {
	at := time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC)
	o := Order{Number: 42, Status: OrderPaid, CreatedAt: at}
	if o.Reference() != "2026-0042" {
		t.Errorf("reference: %s", o.Reference())
	}
	o, err := o.MoveTo(OrderSentToLab, at)
	if err != nil || o.SentToLabAt == nil || o.Status != OrderSentToLab {
		t.Fatalf("%+v, %v", o, err)
	}
	if _, err := o.MoveTo(OrderPaid, at); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("back to paid: %v", err)
	}
	shipped, err := o.MoveTo(OrderShipped, at)
	if err != nil || shipped.ShippedAt == nil {
		t.Fatal(err)
	}
	for _, s := range []OrderStatus{OrderCancelled, OrderPaid, OrderSentToLab, "lost"} {
		if _, err := shipped.MoveTo(s, at); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("shipped → %s: %v", s, err)
		}
	}
	cancelled, err := Order{Status: OrderPaid}.MoveTo(OrderCancelled, at)
	if err != nil || cancelled.CancelledAt == nil || len(cancelled.NextStatuses()) != 0 {
		t.Errorf("cancellation: %+v, %v", cancelled, err)
	}
}
