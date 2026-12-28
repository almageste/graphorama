package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/almageste/graphorama/internal/domain"
)

// Order tracking from the admin (F-35).

// ErrNoPrintFile: the ordered photo or book has no (or no longer a) print file.
var ErrNoPrintFile = errors.New("no print file for this photo")

// OrderView is an order with, for each item, its current photo or book and product (empty if they are gone;
// the title and label of the purchase stay in the item).
type OrderView struct {
	Order domain.Order
	Items []OrderItemView
}

// OrderItemView is an item with its photo, or its book, and its product.
type OrderItemView struct {
	domain.OrderItem
	Photo domain.Photo
	// Book is nil for a photo.
	Book    *domain.Book
	Product domain.Product
}

// Picture is the photo, or the cover of the book.
func (it OrderItemView) Picture() domain.Photo {
	if it.Book == nil {
		return it.Photo
	}
	cover, _ := it.Book.Cover()
	return cover.Photo()
}

// PublicPath is the path of the page of the photo or of the book, empty if visitors do not see it.
func (it OrderItemView) PublicPath() string {
	switch {
	case it.Book != nil && it.Book.Published:
		return "/books/" + it.Book.Slug
	case it.Photo.Status == domain.PhotoPublished:
		return "/photos/" + it.Photo.Slug
	}
	return ""
}

// PrintKey is the private file to print, empty if there is none (S-01).
func (it OrderItemView) PrintKey() string {
	if it.Book != nil {
		return it.Book.File.Key
	}
	return it.Photo.PrintKey
}

// orderReader completes the items of the orders. It remembers what it read, from one order to the next.
type orderReader struct {
	Photos   PhotoRepository
	Products ProductRepository
	Books    BookRepository

	photos   map[domain.PhotoID]domain.Photo
	products map[domain.ProductID]domain.Product
	books    map[domain.ProductID]*domain.Book
}

func newOrderReader(photos PhotoRepository, products ProductRepository, books BookRepository) orderReader {
	return orderReader{Photos: photos, Products: products, Books: books, photos: map[domain.PhotoID]domain.Photo{},
		products: map[domain.ProductID]domain.Product{}, books: map[domain.ProductID]*domain.Book{}}
}

func (r orderReader) view(ctx context.Context, o domain.Order) OrderView {
	v := OrderView{Order: o, Items: make([]OrderItemView, len(o.Items))}
	for i, it := range o.Items {
		v.Items[i] = OrderItemView{OrderItem: it, Photo: r.photo(ctx, o.PortfolioID, it.PhotoID), Product: r.product(ctx, o.PortfolioID, it.ProductID)}
		if it.PhotoID == "" {
			v.Items[i].Book = r.book(ctx, o.PortfolioID, it.ProductID)
		}
	}
	return v
}

func (r orderReader) photo(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID) domain.Photo {
	ph, ok := r.photos[id]
	if !ok && id != "" {
		ph, _ = r.Photos.FindByID(ctx, pid, id)
		r.photos[id] = ph
	}
	return ph
}

func (r orderReader) product(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) domain.Product {
	p, ok := r.products[id]
	if !ok {
		p, _ = r.Products.FindByID(ctx, pid, id)
		r.products[id] = p
	}
	return p
}

func (r orderReader) book(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) *domain.Book {
	b, ok := r.books[id]
	if !ok && r.Books != nil {
		if found, err := r.Books.FindByProduct(ctx, pid, id); err == nil {
			b = &found
		}
		r.books[id] = b
	}
	return b
}

// ManageOrders groups the use cases of orders.
type ManageOrders struct {
	Orders     OrderRepository
	Photos     PhotoRepository
	Products   ProductRepository
	Books      BookRepository // nil: no book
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
	reader := newOrderReader(uc.Photos, uc.Products, uc.Books)
	for _, p := range products {
		reader.products[p.ID] = p
	}
	out := make([]OrderView, len(orders))
	for i, o := range orders {
		out[i] = reader.view(ctx, o)
	}
	return out, nil
}

func (uc ManageOrders) Find(ctx context.Context, pid domain.PortfolioID, id domain.OrderID) (OrderView, error) {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return OrderView{}, err
	}
	return newOrderReader(uc.Photos, uc.Products, uc.Books).view(ctx, o), nil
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
	key := newOrderReader(uc.Photos, uc.Products, uc.Books).view(ctx, o).Items[item].PrintKey()
	if key == "" || uc.PrintFiles == nil {
		return "", ErrNoPrintFile
	}
	return uc.PrintFiles.SignedGetURL(ctx, key, MaxSignedURLTTL)
}
