package app

import (
	"context"
	"errors"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Register of a limited edition (F-73): what became of each print.

// ErrCopyOrdered: the number belongs to the buyer as long as their order is not cancelled.
var ErrCopyOrdered = errors.New("this print belongs to an order that is not cancelled")

// RegisterView is a register with the orders of its prints.
type RegisterView struct {
	domain.EditionRegister
	Orders map[domain.OrderID]domain.Order
}

func (uc Editions) Register(ctx context.Context, pid domain.PortfolioID, id domain.EditionID) (RegisterView, error) {
	e, err := uc.Editions.Find(ctx, pid, id)
	if err != nil {
		return RegisterView{}, err
	}
	v := RegisterView{EditionRegister: e, Orders: map[domain.OrderID]domain.Order{}}
	for _, c := range e.Copies {
		if _, known := v.Orders[c.OrderID]; known || c.OrderID == "" {
			continue
		}
		o, err := uc.Orders.FindByID(ctx, pid, c.OrderID)
		if err != nil {
			return RegisterView{}, err
		}
		v.Orders[c.OrderID] = o
	}
	return v, nil
}

// CopyInput is a print entered by hand: sold elsewhere, given or kept.
type CopyInput struct {
	// Number 0 takes the lowest free one; a proof always gets the next one.
	Number       int
	Proof        bool
	Holder, Note string
}

func (uc Editions) Record(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, in CopyInput) (domain.EditionCopy, error) {
	copyID, now := domain.CopyID(uc.IDs.NewID()), uc.Clock.Now()
	var c domain.EditionCopy
	_, err := uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) (err error) {
		if in.Proof {
			c, err = r.RecordProof(copyID, in.Holder, in.Note, now)
		} else {
			c, err = r.Record(copyID, in.Number, in.Holder, in.Note, now)
		}
		return err
	})
	return c, err
}

// Sign dates the signature of a print; nil erases a signature entered by mistake.
func (uc Editions) Sign(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, copyID domain.CopyID, at *time.Time) error {
	_, err := uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error { return r.Sign(copyID, at) })
	return err
}

// Release puts a number back on sale: the print was never made. ErrCopyOrdered if a buyer waits for it.
func (uc Editions) Release(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, copyID domain.CopyID) error {
	e, err := uc.Register(ctx, pid, id)
	if err != nil {
		return err
	}
	for _, c := range e.Copies {
		if o, ok := e.Orders[c.OrderID]; ok && c.ID == copyID && o.Status != domain.OrderCancelled {
			return ErrCopyOrdered
		}
	}
	_, err = uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error { return r.Release(copyID, uc.Clock.Now()) })
	return err
}

// Destroy withdraws a print and its number.
func (uc Editions) Destroy(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, copyID domain.CopyID) error {
	_, err := uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error { return r.Destroy(copyID, uc.Clock.Now()) })
	return err
}

// Replace withdraws a print; a new one, still to be signed, carries its number.
func (uc Editions) Replace(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, copyID domain.CopyID) error {
	newID := domain.CopyID(uc.IDs.NewID())
	_, err := uc.Editions.Change(ctx, pid, id, func(r *domain.EditionRegister) error {
		_, err := r.Replace(copyID, newID, uc.Clock.Now())
		return err
	})
	return err
}

// releaseOrder gives back the numbers of an order cancelled before its prints were made.
func releaseOrder(ctx context.Context, repo EditionRepository, o domain.Order, at time.Time) error {
	if repo == nil {
		return nil
	}
	var errs []error
	for _, it := range o.Items {
		if it.Edition == nil || it.Edition.Number == 0 {
			continue
		}
		_, err := repo.Change(ctx, o.PortfolioID, it.Edition.ID, func(r *domain.EditionRegister) error {
			for _, c := range r.Copies {
				// A signed or withdrawn print exists, or existed: its line stays as it is.
				if c.OrderID == o.ID && c.Status == domain.CopyHeld && c.SignedAt == nil {
					return r.Release(c.ID, at)
				}
			}
			return nil
		})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
