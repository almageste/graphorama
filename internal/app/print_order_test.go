package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

type printFixture struct {
	notifyFixture
	lab     *memory.PrintProvider
	other   *memory.PrintProvider // account of the key “key-9999”
	manage  app.ManagePrintAccount
	print   app.PrintOrder
	records *memory.PrintRecordRepository
	clock   *memory.Clock
}

func newPrintFixture(t *testing.T) printFixture {
	t.Helper()
	ctx := context.Background()
	f := printFixture{notifyFixture: newNotifyFixture(t, ""), lab: &memory.PrintProvider{}, other: &memory.PrintProvider{}}
	f.clock = f.notify.Clock.(*memory.Clock)
	photo, err := f.mem.Photos.FindByID(ctx, f.pid, "p01")
	if err != nil {
		t.Fatal(err)
	}
	photo.PrintKey = "print/lac.jpg"
	if err := f.mem.Photos.Save(ctx, photo); err != nil {
		t.Fatal(err)
	}
	f.product(t, "a3", "gelato", "poster_a3")
	// The order of the notifications is a test payment: here is a real one.
	real := f.order
	real.ID, real.PaymentRef, real.Test = "real", "pay-real", false
	if f.order, err = f.mem.Orders.Create(ctx, real); err != nil {
		t.Fatal(err)
	}
	printing := app.SitePrinting{Accounts: &memory.PrintAccountRepository{Portfolios: f.portfolios}, Box: &memory.SecretBox{}, Lab: "gelato",
		Open: func(key, _ string) (app.PrintProvider, error) {
			if key == "bad" {
				return nil, app.ErrPrintKey
			}
			if key == "key-9999" {
				return f.other, nil
			}
			return f.lab, nil
		}}
	f.records = &memory.PrintRecordRepository{Orders: f.mem.Orders}
	f.manage = app.ManagePrintAccount{Printing: printing, Clock: f.clock}
	f.print = app.PrintOrder{Printing: printing, Records: f.records, Orders: f.mem.Orders, Portfolios: f.portfolios, Photos: f.mem.Photos,
		Products: f.mem.Products, PrintFiles: &memory.PrivateFileStore{}, Clock: f.clock}
	return f
}

func (f printFixture) product(t *testing.T, id domain.ProductID, lab, ref string) {
	t.Helper()
	if err := f.mem.Products.Save(context.Background(), domain.Product{ID: id, PortfolioID: f.pid, Kind: domain.ProductPrint, Label: "Tirage A3",
		Provider: lab, ProviderRef: ref, PriceCents: 6500, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
}

func (f printFixture) connect(t *testing.T, draft bool) {
	t.Helper()
	if err := f.manage.Connect(context.Background(), f.pid, " key-1234 "); err != nil {
		t.Fatal(err)
	}
	if err := f.manage.SetDraft(context.Background(), f.pid, draft); err != nil {
		t.Fatal(err)
	}
}

func (f printFixture) status(t *testing.T) domain.OrderStatus {
	t.Helper()
	o, err := f.mem.Orders.FindByID(context.Background(), f.pid, f.order.ID)
	if err != nil {
		t.Fatal(err)
	}
	return o.Status
}

func TestPrintAccount(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	if st, err := f.manage.State(ctx, f.pid); err != nil || st.Account != nil || !st.CanStore {
		t.Errorf("without an account: %+v, %v", st, err)
	}
	if err := f.manage.Connect(ctx, f.pid, "bad"); !errors.Is(err, app.ErrPrintKey) {
		t.Errorf("refused key: %v", err)
	}
	if err := f.manage.Connect(ctx, f.pid, "key-1234"); err != nil {
		t.Fatal(err)
	}
	st, err := f.manage.State(ctx, f.pid)
	if err != nil || st.Account == nil || !st.Account.Draft || st.Account.KeyHint != "1234" || !app.IsSealed(st.Account.APIKey) || !app.IsSealed(st.Account.WebhookSecret) {
		t.Fatalf("a new account starts with drafts: %+v, %v", st, err)
	}
	secret := st.Account.WebhookSecret
	if err := f.manage.SetDraft(ctx, f.pid, false); err != nil {
		t.Fatal(err)
	}
	if err := f.manage.Connect(ctx, f.pid, "key-5678"); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.manage.State(ctx, f.pid); st.Account.Draft || st.Account.KeyHint != "5678" || st.Account.WebhookSecret != secret {
		t.Errorf("a new key keeps the settings: %+v", st.Account)
	}
	off := f.manage
	off.Printing.Box = &memory.SecretBox{Off: true}
	if err := off.Connect(ctx, f.pid, "key"); !errors.Is(err, app.ErrNoSecretsKey) {
		t.Errorf("without SECRETS_KEY: %v", err)
	}
	if st, err := off.State(ctx, f.pid); err != nil || !st.Unreadable {
		t.Errorf("unreadable: %+v, %v", st, err)
	}

	// Catalog: only a product for sale of this lab is checked.
	catalog := app.Catalog{Products: f.mem.Products, IDs: &memory.IDGenerator{}, CheckLab: f.manage.Printing.CheckProduct}
	in := app.ProductInput{Kind: domain.ProductPrint, Label: "X", PriceCents: 100, Provider: "gelato", ProviderRef: "unknown_x", Active: true}
	if _, err := catalog.Create(ctx, f.pid, in); !errors.Is(err, app.ErrPrintProduct) {
		t.Errorf("unknown product: %v", err)
	}
	in.Active = false
	if _, err := catalog.Create(ctx, f.pid, in); err != nil {
		t.Errorf("product not for sale: %v", err)
	}
	in.Active, f.lab.Down = true, true
	if _, err := catalog.Create(ctx, f.pid, in); err != nil {
		t.Errorf("during an outage: %v", err)
	}
	if err := f.manage.Disconnect(ctx, f.pid); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.manage.State(ctx, f.pid); st.Account != nil {
		t.Error("account still there")
	}
}

func TestPrintOrder(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	// Without an account: by hand.
	if rec, failed, err := f.print.Execute(ctx, f.pid, f.order.ID, base); rec != nil || failed || err != nil {
		t.Fatalf("without an account: %+v, %v, %v", rec, failed, err)
	}
	f.connect(t, false)
	rec, failed, err := f.print.Execute(ctx, f.pid, f.order.ID, base)
	if err != nil || failed || rec.State != domain.PrintReceived || rec.Ref == "" {
		t.Fatalf("sent: %+v, %v, %v", rec, failed, err)
	}
	req := f.lab.Requests()[0]
	if req.Reference != string(f.order.ID) || req.Draft || req.Email == "" || req.Shipping != camille || len(req.Items) != 1 ||
		req.Items[0].Product != "poster_a3" || req.Items[0].Quantity != 1 || !strings.Contains(req.Items[0].FileURL, "print/lac.jpg") {
		t.Errorf("request: %+v", req)
	}
	if f.status(t) != domain.OrderSentToLab {
		t.Errorf("status: %s", f.status(t))
	}
	if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); rec != nil || err != nil || len(f.lab.Requests()) != 1 {
		t.Errorf("sent twice: %+v, %v", rec, err)
	}
	// F-41: the order is at the lab, only the buyer gets an email.
	res, err := f.notify.Execute(ctx, f.pid, f.order.ID, base)
	if err != nil || res.Sent[domain.RecipientAdmin] || !res.Sent[domain.RecipientCustomer] {
		t.Errorf("emails: %+v, %v", res, err)
	}
	// Cancelled while it is still possible, then too late.
	orders := app.ManageOrders{Orders: f.mem.Orders, Photos: f.mem.Photos, Products: f.mem.Products, Clock: f.clock, Printing: &f.print}
	f.lab.Advance(rec0(f).Ref, domain.PrintInProduction)
	if _, err := orders.Move(ctx, f.pid, f.order.ID, domain.OrderSentToLab, domain.OrderCancelled); !errors.Is(err, app.ErrPrintTooLate) || f.status(t) != domain.OrderSentToLab {
		t.Errorf("cancelled once printed: %v, %s", err, f.status(t))
	}
	f.lab.Advance(rec0(f).Ref, domain.PrintReceived)
	if _, err := orders.Move(ctx, f.pid, f.order.ID, domain.OrderSentToLab, domain.OrderCancelled); err != nil || f.status(t) != domain.OrderCancelled {
		t.Errorf("cancellation: %v, %s", err, f.status(t))
	}
	if job, _ := f.lab.Get(ctx, rec0(f).Ref); job.State != domain.PrintCancelled || rec0(f).State != domain.PrintCancelled {
		t.Errorf("at the lab: %+v, record %+v", job, rec0(f))
	}
}

func rec0(f printFixture) app.PrintRecord {
	r, _ := f.records.Find(context.Background(), f.pid, f.order.ID, "", "gelato")
	return r
}

func TestPrintDraft(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, true)
	if err := f.print.Confirm(ctx, f.pid, f.order.ID, "", base); !errors.Is(err, app.ErrNoPrintRecord) {
		t.Errorf("confirmation before the draft: %v", err)
	}
	if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil || rec.State != domain.PrintDraft || f.status(t) != domain.OrderPaid {
		t.Fatalf("draft: %+v, %v, %s", rec, err, f.status(t))
	}
	if err := f.print.CorrectAddress(ctx, f.pid, f.order.ID, camille); !errors.Is(err, app.ErrOrderChanged) {
		t.Errorf("address changed behind the draft: %v", err)
	}
	if err := f.print.Confirm(ctx, f.pid, f.order.ID, "", base); err != nil || f.status(t) != domain.OrderSentToLab || rec0(f).State != domain.PrintReceived {
		t.Errorf("confirmed: %v, %s", err, f.status(t))
	}
	if err := f.print.Confirm(ctx, f.pid, f.order.ID, "", base); !errors.Is(err, app.ErrOrderChanged) {
		t.Errorf("second confirmation: %v", err)
	}
}

func TestPrintFailures(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	fails := func(name, problem string, isNew bool) {
		t.Helper()
		rec, failed, err := f.print.Execute(ctx, f.pid, f.order.ID, base)
		if err == nil || rec == nil || string(rec.Problem) != problem || failed != isNew || f.status(t) != domain.OrderPaid {
			t.Errorf("%s: %+v, new %v, %v", name, rec, failed, err)
		}
	}
	f.product(t, "a3", "gelato", "")
	fails("without a lab reference", "product", true)
	fails("again: no second email", "product", false)
	f.product(t, "a3", "gelato", "unknown_a3")
	fails("refused product", "refused", true)
	f.product(t, "a3", "gelato", "poster_a3")
	f.lab.KeyRefused = true
	fails("key", "key", true)
	f.lab.KeyRefused = false
	bad := camille
	bad.City = ""
	if err := f.mem.Orders.UpdateShipping(ctx, f.pid, f.order.ID, bad); err != nil {
		t.Fatal(err)
	}
	fails("address", "address:city", true)
	if err := f.print.CorrectAddress(ctx, f.pid, f.order.ID, camille); err != nil {
		t.Fatal(err)
	}
	// The order is created but the reply is lost: the next try finds it, nothing is printed twice.
	f.lab.LoseReplies = true
	fails("lost reply", "unavailable", true)
	f.lab.LoseReplies = false
	if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); err != nil || rec.Problem != "" || len(f.lab.Requests()) != 1 || f.status(t) != domain.OrderSentToLab {
		t.Errorf("after a lost reply: %+v, %v, %d orders", rec, err, len(f.lab.Requests()))
	}
	if err := f.notify.PrintFailed(ctx, f.pid, f.order.ID, "key", base); err != nil {
		t.Fatal(err)
	}
	if m := f.mailer.Sent()[0]; m.To[0] != "alex@example.com" || !strings.Contains(m.Text, "key https://photos.example.com/admin/orders/") {
		t.Errorf("email: %+v", m)
	}
}

// Cancelled after a lost reply: the order that may exist at the lab is cancelled too.
func TestCancelAfterLostReply(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	f.lab.LoseReplies = true
	_, _, _ = f.print.Execute(ctx, f.pid, f.order.ID, base)
	f.lab.LoseReplies = false
	if err := f.print.Cancel(ctx, f.pid, f.order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.lab.FindByReference(ctx, string(f.order.ID)); !errors.Is(err, app.ErrPrintJobNotFound) {
		t.Errorf("still at the lab: %v", err)
	}
}

// Without a print file, nothing is sent; with another item printed by hand, the order stays to process.
func TestPrintFileAndMixedOrder(t *testing.T) {
	ctx := context.Background()
	f := newPrintFixture(t)
	f.connect(t, false)
	photo, _ := f.mem.Photos.FindByID(ctx, f.pid, "p01")
	photo.PrintKey = ""
	_ = f.mem.Photos.Save(ctx, photo)
	if rec, _, err := f.print.Execute(ctx, f.pid, f.order.ID, base); !errors.Is(err, app.ErrNoPrintFile) || rec.Problem != "file" {
		t.Errorf("without a file: %+v, %v", rec, err)
	}
	photo.PrintKey = "print/lac.jpg"
	_ = f.mem.Photos.Save(ctx, photo)
	f.product(t, "hand", "manual", "")
	mixed := f.order
	mixed.ID, mixed.PaymentRef = "mixed", "pay-mixed"
	mixed.Items = append([]domain.OrderItem{{PhotoID: "p01", ProductID: "hand", Quantity: 1}}, mixed.Items...)
	if _, err := f.mem.Orders.Create(ctx, mixed); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.print.Execute(ctx, f.pid, "mixed", base); err != nil {
		t.Fatal(err)
	}
	req := f.lab.Requests()[0]
	if o, _ := f.mem.Orders.FindByID(ctx, f.pid, "mixed"); o.Status != domain.OrderPaid || len(req.Items) != 1 || req.Items[0].Reference != "2" {
		t.Errorf("mixed order: %s, %+v", o.Status, req.Items)
	}
}
