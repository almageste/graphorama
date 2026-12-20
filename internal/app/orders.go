package app

import (
	"context"
	"errors"

	"github.com/almageste/graphorama/internal/domain"
)

// Order tracking from the admin (F-35).

// ErrNoPrintFile: the ordered photo has no (or no longer a) print file.
var ErrNoPrintFile = errors.New("no print file for this photo")

// OrderView is an order with its photo and its product (empty if they are gone).
type OrderView struct {
	Order   domain.Order
	Photo   domain.Photo
	Product domain.Product
}

// ManageOrders groups the use cases of orders.
type ManageOrders struct {
	Orders     OrderRepository
	Photos     PhotoRepository
	Products   ProductRepository
	PrintFiles PrivateFileStore
	Clock      Clock
}

func (uc ManageOrders) List(ctx context.Context, pid domain.PortfolioID) ([]OrderView, error) {
	orders, err := uc.Orders.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	products, err := uc.Products.List(ctx, pid)
	if err != nil {
		return nil, err
	}
	byID := map[domain.ProductID]domain.Product{}
	for _, p := range products {
		byID[p.ID] = p
	}
	photos := map[domain.PhotoID]domain.Photo{}
	out := make([]OrderView, len(orders))
	for i, o := range orders {
		ph, ok := photos[o.PhotoID]
		if !ok {
			ph, _ = uc.Photos.FindByID(ctx, pid, o.PhotoID)
			photos[o.PhotoID] = ph
		}
		out[i] = OrderView{Order: o, Photo: ph, Product: byID[o.ProductID]}
	}
	return out, nil
}

func (uc ManageOrders) Find(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (OrderView, error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return OrderView{}, err
	}
	v := OrderView{Order: o}
	v.Photo, _ = uc.Photos.FindByID(ctx, pid, o.PhotoID)
	v.Product, _ = uc.Products.FindByID(ctx, pid, o.ProductID)
	return v, nil
}

// ToProcess counts the paid orders not yet sent to the lab (menu badge).
func (uc ManageOrders) ToProcess(ctx context.Context, pid domain.PortfolioID) (int, error) {
	orders, err := uc.Orders.List(ctx, pid)
	n := 0
	for _, o := range orders {
		if o.Status == domain.OrderPaid {
			n++
		}
	}
	return n, err
}

// Move takes the order to its next status (sent to the lab, shipped) or cancels it. from is the
// status the admin had on screen: if the order has changed in the meantime, ErrOrderChanged.
func (uc ManageOrders) Move(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, from, to domain.OrderStatus) (domain.Order, error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return o, err
	}
	if o.Status != from {
		return o, ErrOrderChanged
	}
	moved, err := o.MoveTo(to, uc.Clock.Now())
	if err != nil {
		return o, err
	}
	return moved, uc.Orders.UpdateStatus(ctx, moved, from)
}

// PrintFileURL creates, at click time, a signed link of MaxSignedURLTTL to the print file
// of the ordered photo (S-01): the link is never stored nor displayed in advance.
func (uc ManageOrders) PrintFileURL(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (string, error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return "", err
	}
	p, err := uc.Photos.FindByID(ctx, pid, o.PhotoID)
	if err != nil || p.PrintKey == "" || uc.PrintFiles == nil {
		return "", ErrNoPrintFile
	}
	return uc.PrintFiles.SignedGetURL(ctx, p.PrintKey, MaxSignedURLTTL)
}
