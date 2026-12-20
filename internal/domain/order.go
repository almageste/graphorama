package domain

import (
	"errors"
	"fmt"
	"time"
)

// Order tracking (F-35): paid → sent to the lab → shipped; can be cancelled until it is shipped.

// ErrInvalidTransition: impossible status change (shipped → paid…).
var ErrInvalidTransition = errors.New("impossible status change")

// NextStatuses returns the statuses the order can take next.
func (o Order) NextStatuses() []OrderStatus {
	switch o.Status {
	case OrderPaid:
		return []OrderStatus{OrderSentToLab, OrderCancelled}
	case OrderSentToLab:
		return []OrderStatus{OrderShipped, OrderCancelled}
	}
	return nil
}

// MoveTo changes the status and dates the step.
func (o Order) MoveTo(s OrderStatus, at time.Time) (Order, error) {
	ok := false
	for _, n := range o.NextStatuses() {
		ok = ok || n == s
	}
	if !ok {
		return o, fmt.Errorf("%s → %s: %w", o.Status, s, ErrInvalidTransition)
	}
	at = at.UTC()
	switch s {
	case OrderSentToLab:
		o.SentToLabAt = &at
	case OrderShipped:
		o.ShippedAt = &at
	case OrderCancelled:
		o.CancelledAt = &at
	}
	o.Status = s
	return o, nil
}

// Reference is the displayed number: year of the order and four-digit number (“2026-0042”).
func (o Order) Reference() string {
	return fmt.Sprintf("%d-%04d", o.CreatedAt.Year(), o.Number)
}
