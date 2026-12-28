package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almageste/graphorama/internal/domain"
)

// Follow-up of the orders at the print provider (F-43): notifications, and reading on request.

// PrintFollowed is what a notification changed.
type PrintFollowed struct {
	OrderID domain.OrderID
	State   domain.PrintState
	// Changed: the state or the parcels are new. Problem: the new state needs the photographer.
	Changed bool
	Problem PrintProblem
}

// Notified handles a notification of the provider of a portfolio. The notification only says which
// order to read (S-06): repeated, late or out of order, it changes nothing by itself. The zero value
// means that there is nothing to follow: event of no interest, or order of another shop on the same
// account.
//
// ErrNoPrintAccount: no account to check the signature with. ErrInvalidWebhook: wrong signature.
func (uc PrintOrder) Notified(ctx context.Context, pid domain.PortfolioID, payload []byte, signature string) (PrintFollowed, error) {
	provider, _, err := uc.Printing.For(ctx, pid)
	if err != nil {
		return PrintFollowed{}, err
	}
	ref, err := provider.ParseWebhook(payload, signature)
	if err != nil || ref == "" {
		return PrintFollowed{}, err
	}
	job, err := provider.Get(ctx, ref)
	if errors.Is(err, ErrPrintJobNotFound) {
		return PrintFollowed{}, nil
	}
	if err != nil {
		return PrintFollowed{}, err
	}
	// The order of an author has their mark after ours (printReference).
	id, _, _ := strings.Cut(job.Reference, ".")
	records, err := uc.Records.List(ctx, pid, domain.OrderID(id), uc.Printing.Lab)
	if err != nil {
		return PrintFollowed{}, err
	}
	i := slices.IndexFunc(records, func(r PrintRecord) bool { return printReference(r.OrderID, r.ArtistID) == job.Reference })
	if i < 0 {
		return PrintFollowed{}, nil
	}
	return uc.follow(ctx, pid, records[i].OrderID, records[i].ArtistID, func() (PrintJob, error) { return provider.Get(ctx, ref) })
}

// Refresh reads the state of the order of a recipient at the provider: useful when the notifications are not set up.
func (uc PrintOrder) Refresh(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, artist domain.ArtistID) (PrintFollowed, error) {
	r, err := uc.Records.Find(ctx, pid, id, artist, uc.Printing.Lab)
	if err != nil {
		return PrintFollowed{}, err
	}
	if r.Ref == "" {
		return PrintFollowed{}, ErrNoPrintRecord
	}
	provider, account, err := uc.Printing.For(ctx, pid)
	if err != nil {
		return PrintFollowed{}, err
	}
	return uc.follow(ctx, pid, id, artist, func() (PrintJob, error) {
		job, err := provider.Get(ctx, r.Ref)
		if !errors.Is(err, ErrPrintJobNotFound) {
			return job, err
		}
		if r.State == domain.PrintDraft && r.KeyHint == account.KeyHint {
			return PrintJob{Ref: r.Ref, State: domain.PrintCancelled}, nil // draft deleted at the provider
		}
		return job, ErrPrintOtherAccount
	})
}

// follow reads the state and records it. The record is read before the provider: if another notification
// changes it during that time, however slow the provider, the order is read again. The state recorded
// last is thus always the one read last.
func (uc PrintOrder) follow(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, artist domain.ArtistID, read func() (PrintJob, error)) (PrintFollowed, error) {
	for range 4 {
		seen, err := uc.Records.Find(ctx, pid, id, artist, uc.Printing.Lab)
		if errors.Is(err, ErrNoPrintRecord) {
			return PrintFollowed{}, nil
		}
		if err != nil {
			return PrintFollowed{}, err
		}
		job, err := read()
		if err != nil {
			return PrintFollowed{}, err
		}
		out := PrintFollowed{OrderID: id, State: job.State}
		switch {
		case seen.Ref == "" && job.State == domain.PrintCancelled, seen.Ref != "" && seen.Ref != job.Ref:
			return PrintFollowed{}, nil
		case seen.Ref == "" && seen.ClaimedAt != nil && uc.Clock.Now().Sub(*seen.ClaimedAt) < printClaimTTL:
			// The notification came before the reply to the sending: the provider will repeat it.
			return PrintFollowed{}, fmt.Errorf("%w: sending in progress", ErrPrintUnavailable)
		}
		next := seen // a sending whose reply was lost is recovered here
		next.follow(job)
		out.Changed = !samePrint(seen, next)
		if out.Changed {
			next.UpdatedAt = uc.Clock.Now().UTC()
			if seen.State != domain.PrintDraft || next.State != domain.PrintDraft {
				next.Problem = "" // a draft still waits for the decision it was waiting for
			}
			done, err := uc.Records.Follow(ctx, next, seen)
			if err != nil {
				return PrintFollowed{}, err
			}
			if !done {
				continue
			}
			if next.State != seen.State {
				out.Problem = StateProblem(next.State)
			}
		}
		o, err := uc.Orders.FindByID(ctx, pid, id)
		if err != nil {
			return PrintFollowed{}, err
		}
		if o.Status == domain.OrderCancelled {
			out.Problem = "" // its cancellation is not news, its printing is
			if out.Changed && next.State != seen.State && next.State.Underway() {
				out.Problem = "unstopped"
			}
		}
		// Even without a change: the previous notification may have stopped half-way.
		return out, uc.advance(ctx, o, next)
	}
	return PrintFollowed{}, fmt.Errorf("%w: the order keeps changing", ErrPrintUnavailable)
}

func samePrint(a, b PrintRecord) bool {
	if a.Ref != b.Ref || a.State != b.State || a.ProviderState != b.ProviderState || len(a.Shipments) != len(b.Shipments) {
		return false
	}
	for i := range a.Shipments {
		if a.Shipments[i] != b.Shipments[i] {
			return false
		}
	}
	return true
}

// WebhookSecret returns the secret that signs the notifications, to be copied at the provider.
func (uc ManagePrintAccount) WebhookSecret(ctx context.Context, pid domain.PortfolioID) (string, error) {
	a, err := uc.Printing.Accounts.Find(ctx, pid, uc.Printing.Lab)
	if err != nil {
		return "", err
	}
	secret, err := uc.Printing.Box.Open(a.WebhookSecret, printWebhookContext(a))
	if err != nil {
		return "", errors.Join(ErrPrintKey, err)
	}
	return secret, nil
}
