package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/almageste/graphorama/internal/domain"
)

// Order tracking from the admin (F-35).

// ErrNoPrintFile: the ordered photo has no (or no longer a) print file.
var ErrNoPrintFile = errors.New("no print file for this photo")

// OrderView is an order with, for each item, its current photo and product (empty if they are gone;
// the title and label of the purchase stay in the item).
type OrderView struct {
	Order domain.Order
	Items []OrderItemView
}

// OrderItemView is an item with its photo and its product.
type OrderItemView struct {
	domain.OrderItem
	Photo   domain.Photo
	Product domain.Product
}

// orderView completes the items; photos and products serve as a cache between orders.
func orderView(ctx context.Context, photosRepo PhotoRepository, productsRepo ProductRepository, pid domain.PortfolioID, o domain.Order,
	photos map[domain.PhotoID]domain.Photo, products map[domain.ProductID]domain.Product) OrderView {
	v := OrderView{Order: o, Items: make([]OrderItemView, len(o.Items))}
	for i, it := range o.Items {
		ph, ok := photos[it.PhotoID]
		if !ok {
			ph, _ = photosRepo.FindByID(ctx, pid, it.PhotoID)
			photos[it.PhotoID] = ph
		}
		pr, ok := products[it.ProductID]
		if !ok {
			pr, _ = productsRepo.FindByID(ctx, pid, it.ProductID)
			products[it.ProductID] = pr
		}
		v.Items[i] = OrderItemView{OrderItem: it, Photo: ph, Product: pr}
	}
	return v
}

// ManageOrders groups the use cases of orders.
type ManageOrders struct {
	Orders     OrderRepository
	Photos     PhotoRepository
	Products   ProductRepository
	PrintFiles PrivateFileStore
	Clock      Clock
	// Printing stops the automatic printing of a cancelled order; nil: every order is printed by hand.
	Printing *PrintOrder
	// Editions takes back the numbers of the cancelled orders (F-73); nil: no limited edition.
	Editions EditionRepository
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
		out[i] = orderView(ctx, uc.Photos, uc.Products, pid, o, photos, byID)
	}
	return out, nil
}

func (uc ManageOrders) Find(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (OrderView, error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return OrderView{}, err
	}
	return orderView(ctx, uc.Photos, uc.Products, pid, o, map[domain.PhotoID]domain.Photo{}, map[domain.ProductID]domain.Product{}), nil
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
// ErrPrintDraftWaiting: a draft must be printed or cancelled first. ErrPrintNotStopped is a
// warning: the order is cancelled here, but the print provider may still print it.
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
	// Stopped at the print provider first: if it is too late or impossible, the order stays as it is.
	var notStopped error
	if uc.Printing != nil {
		switch to {
		case domain.OrderCancelled:
			if err := uc.Printing.Cancel(ctx, pid, id); errors.Is(err, ErrPrintNotStopped) {
				notStopped = err
			} else if err != nil {
				return o, err
			}
		case domain.OrderSentToLab:
			if err := uc.Printing.DraftWaiting(ctx, pid, id); err != nil {
				return o, err
			}
		}
	}
	if err := uc.Orders.UpdateStatus(ctx, moved, from); err != nil {
		return moved, err
	}
	// Sent to the lab, or perhaps still printed there: the prints may exist, the photographer decides in
	// the register.
	if to == domain.OrderCancelled && from == domain.OrderPaid && notStopped == nil {
		if err := releaseOrder(ctx, uc.Editions, moved, uc.Clock.Now()); err != nil {
			return moved, fmt.Errorf("order cancelled, but its numbers are not free: %w", err)
		}
	}
	return moved, notStopped
}

// PrintFileURL creates, at click time, a signed link of MaxSignedURLTTL to the print file of item
// number item (0, 1…) of the order (S-01): the link is never stored nor displayed in advance.
func (uc ManageOrders) PrintFileURL(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, item int) (string, error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return "", err
	}
	if item < 0 || item >= len(o.Items) {
		return "", ErrNoPrintFile
	}
	p, err := uc.Photos.FindByID(ctx, pid, o.Items[item].PhotoID)
	if err != nil || p.PrintKey == "" || uc.PrintFiles == nil {
		return "", ErrNoPrintFile
	}
	return uc.PrintFiles.SignedGetURL(ctx, p.PrintKey, MaxSignedURLTTL)
}
