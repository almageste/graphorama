package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

// Defects found by the quality session of J6: an order is printed only if it must be.

func (f printFixture) orders() app.ManageOrders {
	return app.ManageOrders{Orders: f.mem.Orders, Photos: f.mem.Photos, Products: f.mem.Products, Clock: f.clock, Printing: &f.print}
}

func (f printFixture) cancel() error {
	o, err := f.mem.Orders.FindByID(context.Background(), f.pid, f.order.ID)
	if err != nil {
		return err
	}
	_, err = f.orders().Move(context.Background(), f.pid, f.order.ID, o.Status, domain.OrderCancelled)
	return err
}

func (f printFixture) send(t *testing.T) {
	t.Helper()
	if _, _, err := f.print.Execute(context.Background(), f.pid, f.order.ID, base); err != nil {
		t.Fatal(err)
	}
}

// loseReply sends the order: it exists at the lab, but the reply is lost.
func (f printFixture) loseReply(t *testing.T) {
	t.Helper()
	f.lab.LoseReplies = true
	if _, _, err := f.print.Execute(context.Background(), f.pid, f.order.ID, base); !errors.Is(err, app.ErrPrintUnavailable) {
		t.Fatal(err)
	}
	f.lab.LoseReplies = false
}

// H1: a test card must not make anyone print.
func TestTestPaymentStaysADraft(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	o := f.order
	o.ID, o.PaymentRef, o.Test = "test", "pay-test", true
	if _, err := f.mem.Orders.Create(ctx, o); err != nil {
		t.Fatal(err)
	}
	rec, _, err := f.print.Execute(ctx, f.pid, "test", base)
	if err != nil || rec.State != domain.PrintDraft || !f.lab.Requests()[0].Draft {
		t.Errorf("test payment: %+v, %v", rec, err)
	}
}

// raceLab runs something in the middle of a call to the lab.
type raceLab struct {
	*memory.PrintProvider
	onCancel, onFind, onConfirm, afterGet func()
}

func once(f *func()) {
	if g := *f; g != nil {
		*f = nil
		g()
	}
}

func (l *raceLab) Cancel(ctx context.Context, ref string) error {
	once(&l.onCancel)
	return l.PrintProvider.Cancel(ctx, ref)
}

func (l *raceLab) FindByReference(ctx context.Context, ref string) (app.PrintJob, error) {
	j, err := l.PrintProvider.FindByReference(ctx, ref)
	once(&l.onFind)
	return j, err
}

func (l *raceLab) Confirm(ctx context.Context, ref string, files map[string]string) (app.PrintJob, error) {
	j, err := l.PrintProvider.Confirm(ctx, ref, files)
	once(&l.onConfirm)
	return j, err
}

func (l *raceLab) Get(ctx context.Context, ref string) (app.PrintJob, error) {
	j, err := l.PrintProvider.Get(ctx, ref)
	once(&l.afterGet)
	return j, err
}

func (f *printFixture) race() *raceLab {
	l := &raceLab{PrintProvider: f.lab}
	f.print.Printing.Open = func(string, string) (app.PrintProvider, error) { return l, nil }
	return l
}

// M1: no sending starts during a cancellation, nor after it.
func TestCancelBlocksSending(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	// First sending without anything at the lab, but whose outcome is unknown.
	f.lab.Down = true
	_, _, _ = f.print.Execute(ctx, f.pid, f.order.ID, base)
	f.lab.Down = false
	lab, tried := f.race(), false
	lab.onFind = func() {
		tried = true
		if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); rec != nil || err != nil {
			t.Errorf("sent during the cancellation: %+v, %v", rec, err)
		}
	}
	if err := f.print.Cancel(ctx, f.pid, f.order.ID); err != nil || !tried {
		t.Fatal(err, tried)
	}
	// Between the lab and the change of status.
	if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); rec != nil || err != nil {
		t.Errorf("sent after the cancellation: %+v, %v", rec, err)
	}
	if n := len(f.lab.Requests()); n != 0 {
		t.Errorf("%d orders at the lab", n)
	}
	// Never sent at all: the first sending is blocked too.
	g := newPrintFixture(t)
	g.connect(t, false)
	if err := g.print.Cancel(ctx, g.pid, g.order.ID); err != nil {
		t.Fatal(err)
	}
	if rec, _, err := g.print.Execute(ctx, g.pid, g.order.ID, base); rec != nil || err != nil || len(g.lab.Requests()) != 0 {
		t.Errorf("first sending after the cancellation: %+v, %v", rec, err)
	}
}

// A cancellation that fails gives the sending back.
func TestFailedCancellationReleasesTheOrder(t *testing.T) {
	f := newPrintFixture(t)
	f.connect(t, false)
	f.loseReply(t)
	f.lab.Down = true
	if err := f.cancel(); !errors.Is(err, app.ErrPrintUnavailable) || f.status(t) != domain.OrderPaid {
		t.Fatalf("during an outage: %v, %s", err, f.status(t))
	}
	f.lab.Down = false
	f.send(t)
	if f.status(t) != domain.OrderSentToLab || len(f.lab.Requests()) != 1 {
		t.Errorf("%s, %d orders", f.status(t), len(f.lab.Requests()))
	}
}

// M2: unknown to another account does not mean cancelled.
func TestOtherPrintAccount(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.send(t)
	if err := f.manage.Connect(ctx, f.pid, "key-9999"); err != nil {
		t.Fatal(err)
	}
	if res, err := f.print.Refresh(ctx, f.pid, f.order.ID, ""); !errors.Is(err, app.ErrPrintOtherAccount) || rec0(f).State != domain.PrintReceived {
		t.Errorf("read with another account: %+v, %v", res, err)
	}
	if err := f.cancel(); !errors.Is(err, app.ErrPrintNotStopped) || f.status(t) != domain.OrderCancelled || rec0(f).Problem != "unstopped" {
		t.Errorf("cancelled with another account: %v, %s, %+v", err, f.status(t), rec0(f))
	}
	// Without an account (B4).
	g := newPrintFixture(t)
	g.connect(t, false)
	g.send(t)
	if err := g.manage.Disconnect(ctx, g.pid); err != nil {
		t.Fatal(err)
	}
	if err := g.cancel(); !errors.Is(err, app.ErrPrintNotStopped) || g.status(t) != domain.OrderCancelled {
		t.Errorf("cancelled without an account: %v, %s", err, g.status(t))
	}
	// A lost reply is not looked for in the wrong account: a second order could be printed.
	h := newPrintFixture(t)
	h.connect(t, false)
	h.loseReply(t)
	if err := h.manage.Connect(ctx, h.pid, "key-9999"); err != nil {
		t.Fatal(err)
	}
	if rec, _, err := h.print.Execute(ctx, h.pid, h.order.ID, base); err == nil || rec.Problem != "account" || len(h.other.Requests()) != 0 {
		t.Errorf("sent to the second account: %+v, %v", rec, err)
	}
}

// M3: a waiting draft is neither forgotten nor blocked.
func TestDraftIsNotForgotten(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, true)
	f.send(t)
	if _, err := f.orders().Move(ctx, f.pid, f.order.ID, domain.OrderPaid, domain.OrderSentToLab); !errors.Is(err, app.ErrPrintDraftWaiting) || f.status(t) != domain.OrderPaid {
		t.Errorf("marked with a draft: %v, %s", err, f.status(t))
	}
	// Marked during the sending: the draft can still be confirmed.
	o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID)
	moved, _ := o.MoveTo(domain.OrderSentToLab, f.clock.Now())
	if err := f.mem.Orders.UpdateStatus(ctx, moved, domain.OrderPaid); err != nil {
		t.Fatal(err)
	}
	if err := f.print.Confirm(ctx, f.pid, f.order.ID, "", base); err != nil || rec0(f).State != domain.PrintReceived {
		t.Errorf("confirmed: %v, %+v", err, rec0(f))
	}
}

// M4: a slow reading never erases a more recent state.
func TestSlowReadingDoesNotGoBack(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.send(t)
	lab := f.race()
	f.lab.Advance(rec0(f).Ref, domain.PrintInProduction)
	fast := f.print
	fast.Printing.Open = func(string, string) (app.PrintProvider, error) { return f.lab, nil }
	parcel := domain.Shipment{Carrier: "Colissimo", TrackingCode: "6A1"}
	lab.afterGet = func() {
		// First reading of the notification, then the one that counts.
		lab.afterGet = func() {
			f.lab.Advance(rec0(f).Ref, domain.PrintShipped, parcel)
			if _, err := fast.Refresh(ctx, f.pid, f.order.ID, ""); err != nil {
				t.Error(err)
			}
		}
	}
	payload, sig := f.lab.Notify(rec0(f).Ref)
	if _, err := f.print.Notified(ctx, f.pid, payload, sig); err != nil {
		t.Fatal(err)
	}
	if r := rec0(f); r.State != domain.PrintShipped || len(r.Shipments) != 1 || f.status(t) != domain.OrderShipped {
		t.Errorf("went back: %+v, %s", r, f.status(t))
	}
}

type failingProducts struct {
	app.ProductRepository
	bad domain.ProductID
}

func (r failingProducts) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) (domain.Product, error) {
	if id == r.bad {
		return domain.Product{}, errors.New("database down")
	}
	return r.ProductRepository.FindByID(ctx, pid, id)
}

// M5: an order is never sent in part.
func TestUnreadableItemStopsTheSending(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.product(t, "a2", "gelato", "poster_a2")
	two := f.order
	two.ID, two.PaymentRef = "two", "pay-two"
	two.Items = append([]domain.OrderItem{{PhotoID: "p01", ProductID: "a2", Quantity: 1}}, two.Items...)
	if _, err := f.mem.Orders.Create(ctx, two); err != nil {
		t.Fatal(err)
	}
	broken := f.print
	broken.Products = failingProducts{f.mem.Products, "a2"}
	if _, _, err := broken.Execute(ctx, f.pid, "two", base); err == nil || len(f.lab.Requests()) != 0 {
		t.Errorf("sent in part: %v, %+v", err, f.lab.Requests())
	}
	if _, _, err := f.print.Execute(ctx, f.pid, "two", base); err != nil || len(f.lab.Requests()[0].Items) != 2 {
		t.Errorf("afterwards: %v", err)
	}
}

// B1: after a lost reply, a refused key does not prove that nothing exists at the lab.
func TestCancelAfterLostReplyThenRefusedKey(t *testing.T) {
	f := newPrintFixture(t)
	f.connect(t, false)
	f.loseReply(t)
	f.lab.KeyRefused = true
	_, _, _ = f.print.Execute(context.Background(), f.pid, f.order.ID, base)
	if err := f.cancel(); !errors.Is(err, app.ErrPrintKey) || f.status(t) != domain.OrderPaid {
		t.Errorf("without asking the lab: %v, %s", err, f.status(t))
	}
	f.lab.KeyRefused = false
	if err := f.cancel(); err != nil || f.status(t) != domain.OrderCancelled {
		t.Errorf("cancellation: %v, %s", err, f.status(t))
	}
	if _, err := f.lab.FindByReference(context.Background(), string(f.order.ID)); !errors.Is(err, app.ErrPrintJobNotFound) {
		t.Errorf("still at the lab: %v", err)
	}
}

// B2: confirmation and cancellation at the same time.
func TestConfirmAndCancelTogether(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, true)
	f.send(t)
	lab := f.race()
	lab.onConfirm = func() {
		if err := f.cancel(); err != nil {
			t.Error(err)
		}
	}
	if err := f.print.Confirm(ctx, f.pid, f.order.ID, "", base); err != nil {
		t.Error(err)
	}
	if rec0(f).State != domain.PrintCancelled || f.status(t) != domain.OrderCancelled {
		t.Errorf("record %s, order %s", rec0(f).State, f.status(t))
	}
}

// B3: a refused correction keeps the address of the buyer.
func TestRefusedCorrectionKeepsTheAddress(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	for _, change := range []func(*domain.Address){func(a *domain.Address) { *a = domain.Address{} }, func(a *domain.Address) { a.Country = "France" }, func(a *domain.Address) { a.Country = "1!" }} {
		a := camille
		change(&a)
		if err := f.print.CorrectAddress(ctx, f.pid, f.order.ID, a); !errors.Is(err, app.ErrPrintAddress) {
			t.Errorf("%+v: %v", a, err)
		}
	}
	if o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID); o.Shipping != camille {
		t.Errorf("address lost: %+v", o.Shipping)
	}
}

// An order cancelled here that moves forward at the lab is news for the photographer.
func TestCancelledOrderPrintedAtTheLab(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.send(t)
	o, _ := f.mem.Orders.FindByID(ctx, f.pid, f.order.ID)
	moved, _ := o.MoveTo(domain.OrderCancelled, f.clock.Now())
	if err := f.mem.Orders.UpdateStatus(ctx, moved, o.Status); err != nil {
		t.Fatal(err)
	}
	if res := f.notified(t, domain.PrintShipped); res.Problem != "unstopped" || f.status(t) != domain.OrderCancelled {
		t.Errorf("%+v, %s", res, f.status(t))
	}
}

// R1: a refused key does not make the server forget that an order may exist in the
// first account.
func TestLostReplyIsNotForgotten(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.loseReply(t)
	f.lab.KeyRefused = true
	if rec, _, _ := f.print.Execute(ctx, f.pid, f.order.ID, base); rec.Problem != "key" {
		t.Fatalf("%+v", rec)
	}
	f.lab.KeyRefused = false
	if err := f.manage.Connect(ctx, f.pid, "key-9999"); err != nil {
		t.Fatal(err)
	}
	if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err == nil || rec.Problem != "account" || len(f.other.Requests()) != 0 {
		t.Fatalf("sent to the second account: %+v, %v", rec, err)
	}
	// Back to the first account: the order is found, not created again.
	f.connect(t, false)
	f.send(t)
	if f.status(t) != domain.OrderSentToLab || len(f.lab.Requests()) != 1 {
		t.Errorf("%s, %d orders", f.status(t), len(f.lab.Requests()))
	}
	// Once told to look in the first account, the photographer may try again.
	w := newPrintFixture(t)
	w.connect(t, false)
	w.loseReply(t)
	if err := w.manage.Connect(ctx, w.pid, "key-9999"); err != nil {
		t.Fatal(err)
	}
	_, _, _ = w.print.Execute(ctx, w.pid, w.order.ID, base)
	w.send(t)
	if len(w.other.Requests()) != 1 {
		t.Errorf("after the warning: %d orders", len(w.other.Requests()))
	}
	// A new key of the same account finds it too.
	g := newPrintFixture(t)
	g.connect(t, false)
	g.loseReply(t)
	g.print.Printing.Open = func(string, string) (app.PrintProvider, error) { return g.lab, nil }
	if err := g.manage.Connect(ctx, g.pid, "key-9999"); err != nil {
		t.Fatal(err)
	}
	g.send(t)
	if len(g.lab.Requests()) != 1 || rec0(g).KeyHint != "9999" {
		t.Errorf("new key: %d orders, %+v", len(g.lab.Requests()), rec0(g))
	}
	// The first account refused the order: nothing exists there, the second one may print it.
	h := newPrintFixture(t)
	h.connect(t, false)
	h.lab.KeyRefused = true
	_, _, _ = h.print.Execute(ctx, h.pid, h.order.ID, base)
	if err := h.manage.Connect(ctx, h.pid, "key-9999"); err != nil {
		t.Fatal(err)
	}
	h.send(t)
	if len(h.other.Requests()) != 1 {
		t.Errorf("%d orders in the second account", len(h.other.Requests()))
	}
}

// killedLab stands for a server killed after the order was created: nothing is saved afterwards.
type killedLab struct{ *memory.PrintProvider }

func (l killedLab) Create(ctx context.Context, req app.PrintRequest) (app.PrintJob, error) {
	_, _ = l.PrintProvider.Create(ctx, req)
	panic("killed")
}

// R2: the server is killed while sending, then another account is connected.
func TestKilledWhileSending(t *testing.T) {
	ctx := context.Background()
	for _, cancel := range []bool{false, true} {
		f := newPrintFixture(t)
		f.connect(t, false)
		killed := f.print
		killed.Printing.Open = func(string, string) (app.PrintProvider, error) { return killedLab{f.lab}, nil }
		func() {
			defer func() { _ = recover() }()
			_, _, _ = killed.Execute(ctx, f.pid, f.order.ID, base)
		}()
		if err := f.manage.Connect(ctx, f.pid, "key-9999"); err != nil {
			t.Fatal(err)
		}
		f.clock.Advance(10 * time.Minute)
		if cancel {
			if err := f.cancel(); !errors.Is(err, app.ErrPrintNotStopped) || rec0(f).Problem != "unstopped" {
				t.Errorf("cancelled without a warning: %v, %+v", err, rec0(f))
			}
			continue
		}
		if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err == nil || rec.Problem != "account" || len(f.other.Requests()) != 0 {
			t.Errorf("sent to the second account: %+v, %v", rec, err)
		}
	}
}
