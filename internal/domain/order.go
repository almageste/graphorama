package domain

import (
	"errors"
	"fmt"
	"time"
)

// Order tracking (F-35): paid → sent to the lab → shipped; can be cancelled until it is shipped.

// ErrInvalidTransition: impossible status change (shipped → paid…).
var ErrInvalidTransition = errors.New("impossible status change")

// ErrEmptyOrder: an order holds at least one item.
var ErrEmptyOrder = errors.New("order without items")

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

// OrderRecipient is who an order email is for.
type OrderRecipient string

const (
	// RecipientAdmin: the photographer (notification address of the portfolio, F-41).
	RecipientAdmin OrderRecipient = "admin"
	// RecipientCustomer: the buyer (confirmation, F-42).
	RecipientCustomer OrderRecipient = "customer"
)

// NotifiedAt returns when the email to the recipient was sent, nil if it was not.
func (o Order) NotifiedAt(to OrderRecipient) *time.Time {
	if to == RecipientAdmin {
		return o.AdminNotifiedAt
	}
	return o.CustomerNotifiedAt
}

// Pieces is the total number of copies in the order.
func (o Order) Pieces() int {
	n := 0
	for _, it := range o.Items {
		n += it.Quantity
	}
	return n
}

// HasPhoto tells whether the order contains the photo.
func (o Order) HasPhoto(id PhotoID) bool {
	for _, it := range o.Items {
		if it.PhotoID == id {
			return true
		}
	}
	return false
}

// HasProduct tells whether the order contains the product.
func (o Order) HasProduct(id ProductID) bool {
	for _, it := range o.Items {
		if it.ProductID == id {
			return true
		}
	}
	return false
}

// Reference is the displayed number: year of the order and four-digit number (“2026-0042”).
func (o Order) Reference() string {
	return fmt.Sprintf("%d-%04d", o.CreatedAt.Year(), o.Number)
}
