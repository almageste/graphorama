package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

func (f printFixture) notified(t *testing.T, state domain.PrintState, parcels ...domain.Shipment) app.PrintFollowed {
	t.Helper()
	ref := rec0(f).Ref
	f.lab.Advance(ref, state, parcels...)
	payload, sig := f.lab.Notify(ref)
	res, err := f.print.Notified(context.Background(), f.pid, payload, sig)
	if err != nil {
		t.Fatalf("%s: %v", state, err)
	}
	return res
}

func TestPrintNotifications(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	if _, err := f.print.Notified(ctx, f.pid, nil, ""); !errors.Is(err, app.ErrNoPrintAccount) {
		t.Errorf("without an account: %v", err)
	}
	f.connect(t, true)
	if _, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
	payload, sig := f.lab.Notify(rec0(f).Ref)
	if _, err := f.print.Notified(ctx, f.pid, payload, "x"+sig); !errors.Is(err, app.ErrInvalidWebhook) {
		t.Errorf("wrong signature: %v", err)
	}
	if res, err := f.print.Notified(ctx, f.pid, payload, sig); err != nil || res.Changed || f.status(t) != domain.OrderPaid {
		t.Errorf("same state: %+v, %v", res, err)
	}
	// Confirmed in the account of the provider, not here.
	if res := f.notified(t, domain.PrintInProduction); !res.Changed || res.Problem != "" || f.status(t) != domain.OrderSentToLab {
		t.Errorf("in production: %+v, %s", res, f.status(t))
	}
	if res := f.notified(t, domain.PrintOnHold); res.Problem != "state:on_hold" {
		t.Errorf("on hold: %+v", res)
	}
	if res := f.notified(t, domain.PrintOnHold); res.Changed || res.Problem != "" {
		t.Errorf("repeated: a single email: %+v", res)
	}
	parcel := domain.Shipment{Carrier: "Colissimo", TrackingCode: "6A1", TrackingURL: "https://track.example.com/6A1"}
	if res := f.notified(t, domain.PrintShipped, parcel); !res.Changed || f.status(t) != domain.OrderShipped {
		t.Errorf("shipped: %+v, %s", res, f.status(t))
	}
	if r := rec0(f); len(r.Shipments) != 1 || r.Shipments[0] != parcel {
		t.Errorf("parcels: %+v", r)
	}
	f.lab.Down = true
	payload, sig = f.lab.Notify(rec0(f).Ref)
	if _, err := f.print.Notified(ctx, f.pid, payload, sig); !errors.Is(err, app.ErrPrintUnavailable) {
		t.Errorf("outage: %v", err)
	}
	f.lab.Down = false
	if res, err := f.print.Refresh(ctx, f.pid, f.order.ID, ""); err != nil || res.Changed {
		t.Errorf("read on request: %+v, %v", res, err)
	}
	// Order of another shop on the same account.
	other, err := f.lab.Create(ctx, app.PrintRequest{Reference: "elsewhere", Currency: "EUR", Shipping: camille, Email: "c@example.com",
		Items: []app.PrintItem{{Reference: "1", Product: "poster_a3", Quantity: 1, FileURL: "https://example.com/f"}}})
	if err != nil {
		t.Fatal(err)
	}
	payload, sig = f.lab.Notify(other.Ref)
	if res, err := f.print.Notified(ctx, f.pid, payload, sig); err != nil || res != (app.PrintFollowed{}) {
		t.Errorf("other shop: %+v, %v", res, err)
	}
}

// The notification can come before the reply to the sending, or replace a lost one.
func TestPrintNotificationBeforeReply(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.lab.LoseReplies = true
	_, _, _ = f.print.Execute(ctx, f.pid, f.order.ID, base)
	f.lab.LoseReplies = false
	job, err := f.lab.FindByReference(ctx, string(f.order.ID))
	if err != nil {
		t.Fatal(err)
	}
	payload, sig := f.lab.Notify(job.Ref)
	now := f.clock.Now()
	if _, ok, err := f.records.Claim(ctx, f.pid, f.order.ID, "", "gelato", now, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := f.print.Notified(ctx, f.pid, payload, sig); !errors.Is(err, app.ErrPrintUnavailable) {
		t.Errorf("during a sending: %v", err)
	}
	r := rec0(f)
	r.Problem = "unavailable"
	_ = f.records.Save(ctx, r)
	if res, err := f.print.Notified(ctx, f.pid, payload, sig); err != nil || !res.Changed || rec0(f).Ref != job.Ref || rec0(f).Problem != "" || f.status(t) != domain.OrderSentToLab {
		t.Errorf("lost reply recovered: %+v, %v, %+v", res, err, rec0(f))
	}
}

// staleRecords lets another notification record a state between the reading and the writing.
type staleRecords struct {
	app.PrintRecordRepository
	between func()
}

func (r *staleRecords) Follow(ctx context.Context, x, seen app.PrintRecord) (bool, error) {
	if f := r.between; f != nil {
		r.between = nil
		f()
	}
	return r.PrintRecordRepository.Follow(ctx, x, seen)
}

func TestSimultaneousPrintNotifications(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	if _, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
	ref := rec0(f).Ref
	f.lab.Advance(ref, domain.PrintInProduction)
	slow := f.print
	slow.Records = &staleRecords{f.records, func() { f.notified(t, domain.PrintShipped) }}
	payload, sig := f.lab.Notify(ref)
	if _, err := slow.Notified(ctx, f.pid, payload, sig); err != nil || rec0(f).State != domain.PrintShipped || f.status(t) != domain.OrderShipped {
		t.Errorf("the late one won: %v, %+v", err, rec0(f))
	}
}

func TestPrintStoppedAtTheLab(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, true)
	if _, err := f.print.Refresh(ctx, f.pid, f.order.ID, ""); !errors.Is(err, app.ErrNoPrintRecord) {
		t.Errorf("never sent: %v", err)
	}
	if _, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
	// Draft deleted in the account of the provider.
	if err := f.lab.Cancel(ctx, rec0(f).Ref); err != nil {
		t.Fatal(err)
	}
	if res, err := f.print.Refresh(ctx, f.pid, f.order.ID, ""); err != nil || res.Problem != "state:cancelled" || f.status(t) != domain.OrderPaid {
		t.Errorf("deleted draft: %+v, %v", res, err)
	}
	if secret, err := f.manage.WebhookSecret(ctx, f.pid); err != nil || len(secret) < 20 || app.IsSealed(secret) {
		t.Errorf("signing secret: %q, %v", secret, err)
	}
}
