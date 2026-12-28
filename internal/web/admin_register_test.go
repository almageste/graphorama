package web

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/domain"
)

func TestAdminRegister(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	ctx, now := context.Background(), f.clock.Now()
	if err := f.gallery.Products.Save(ctx, domain.Product{ID: "pr", PortfolioID: f.alpha.ID, Kind: domain.ProductNumbered, Label: "20 × 30", PriceCents: 4000, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.gallery.Editions.Create(ctx, domain.Edition{ID: "ed", PortfolioID: f.alpha.ID, PhotoID: "ph-lac", ProductID: "pr", Size: 3, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	order := func(id, name string) {
		t.Helper()
		if _, err := f.gallery.Orders.Create(ctx, domain.Order{ID: domain.OrderID(id), PortfolioID: f.alpha.ID, AmountCents: 4000, Currency: "EUR", Status: domain.OrderPaid,
			Items: []domain.OrderItem{{PhotoID: "ph-lac", ProductID: "pr", Quantity: 1, UnitAmountCents: 4000,
				Edition: &domain.OrderEdition{ID: "ed", CopyID: domain.CopyID("c-" + id), Size: 3}}},
			PaymentProvider: "x", PaymentRef: id, CustomerName: name, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	order("o1", "=HYPERLINK(1)")
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	const page = "/admin/editions/ed"
	body := func() string { return b.do("GET", page, nil).Body.String() }
	post := func(path string, form url.Values) string {
		t.Helper()
		form.Set("csrf", csrf)
		rec := b.do("POST", path, form)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		return rec.Header().Get("Location")
	}
	status := func(id domain.CopyID) domain.EditionCopy {
		t.Helper()
		e, err := f.gallery.Editions.Find(ctx, f.alpha.ID, "ed")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range e.Copies {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("copy %s missing", id)
		return domain.EditionCopy{}
	}

	// By hand: number 3, then a proof, then a taken number.
	if loc := post(page+"/copies", url.Values{"kind": {"print"}, "number": {"3"}, "holder": {"Galerie <Nord>"}, "note": {"salon"}}); !strings.HasSuffix(loc, "ok=register") {
		t.Errorf("print by hand: %s", loc)
	}
	post(page+"/copies", url.Values{"kind": {"proof"}, "number": {"3"}})
	for want, form := range map[string]url.Values{
		"edition=number": {"kind": {"print"}, "number": {"3"}},
		"edition=text":   {"kind": {"print"}, "holder": {strings.Repeat("x", 201)}},
	} {
		if loc := post(page+"/copies", form); !strings.HasSuffix(loc, want) {
			t.Errorf("%s: %s", want, loc)
		}
	}
	if loc := post(page+"/copies", url.Values{"kind": {"print"}, "number": {"-1"}}); !strings.HasSuffix(loc, "edition=number") {
		t.Errorf("negative number: %s", loc)
	}
	for _, want := range []string{"Galerie &lt;Nord&gt;", "salon", "EA 1", "=HYPERLINK(1)", `href="/admin/orders/o1"`} {
		if !strings.Contains(body(), want) {
			t.Errorf("register: missing %q", want)
		}
	}

	// The number of a buyer is not freed while the order holds.
	line := page + "/copies/c-o1"
	if loc := post(line, url.Values{"do": {"release"}}); !strings.HasSuffix(loc, "edition=ordered") {
		t.Errorf("release of an ordered print: %s", loc)
	}
	for _, date := range []string{"", "2026-13-01", "0001-01-01", "2027-01-01"} {
		if loc := post(line, url.Values{"do": {"sign"}, "date": {date}}); !strings.HasSuffix(loc, "edition=date") {
			t.Errorf("signature on %q: %s", date, loc)
		}
	}
	post(line, url.Values{"do": {"sign"}, "date": {"2026-12-18"}})
	if c := status("c-o1"); c.SignedAt == nil || c.SignedAt.In(adminZone).Day() != 18 {
		t.Errorf("signature: %+v", c)
	}
	post(line, url.Values{"do": {"unsign"}})
	post(line, url.Values{"do": {"replace"}})
	if c := status("c-o1"); c.Status != domain.CopyReplaced {
		t.Errorf("replaced print: %+v", c)
	}
	if loc := post(line, url.Values{"do": {"destroy"}}); !strings.HasSuffix(loc, "edition=copy") {
		t.Errorf("print already replaced: %s", loc)
	}
	if rec := b.do("POST", line, url.Values{"csrf": {csrf}, "do": {"erase"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", rec.Code)
	}

	// Cancelling before the lab frees the number; after it, the photographer decides.
	order("o2", "Lou")
	post("/admin/orders/o2/status", url.Values{"from": {"paid"}, "to": {"cancelled"}})
	if c := status("c-o2"); c.Number != 2 || c.Status != domain.CopyReleased {
		t.Errorf("order cancelled before the lab: %+v", c)
	}
	order("o3", "Max")
	post("/admin/orders/o3/status", url.Values{"from": {"paid"}, "to": {"sent_to_lab"}})
	post("/admin/orders/o3/status", url.Values{"from": {"sent_to_lab"}, "to": {"cancelled"}})
	if c := status("c-o3"); c.Number != 2 || c.Status != domain.CopyHeld {
		t.Errorf("order cancelled at the lab: %+v", c)
	}
	if loc := post(page+"/copies/c-o3", url.Values{"do": {"release"}}); !strings.HasSuffix(loc, "ok=register") {
		t.Errorf("release after a cancellation: %s", loc)
	}

	// Certificates (F-75): only for a real print that still has an owner, without its name.
	if err := f.gallery.Artists.Save(ctx, domain.Artist{ID: "ar", PortfolioID: f.alpha.ID, Name: "Lou Martin", Default: true}); err != nil {
		t.Fatal(err)
	}
	e, err := f.gallery.Editions.Find(ctx, f.alpha.ID, "ed")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range e.Copies {
		rec := b.do("GET", page+"/copies/"+string(c.ID)+"/certificate", nil)
		got := rec.Body.String()
		if held := c.Status == domain.CopyHeld; held != (rec.Code == http.StatusOK) {
			t.Errorf("certificate of %+v: %d", c, rec.Code)
		} else if want := map[bool]string{true: "Épreuve d&#39;artiste n° 1", false: "sur 3"}[c.Proof]; held &&
			(!strings.Contains(got, want) || !strings.Contains(got, "Lou Martin") || !strings.Contains(got, `id="certificate-print"`) || !strings.Contains(got, "/admin-certificate.js") || strings.Contains(got, "Galerie") || strings.Contains(got, "HYPERLINK")) {
			t.Errorf("certificate of %+v", c)
		}
	}

	rec := b.do("GET", page+"/register.csv", nil)
	lines, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\ufeff"))).ReadAll()
	if err != nil || len(lines) != 7 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Header().Get("Content-Disposition"), "lac-d-automne-3.csv") {
		t.Fatalf("CSV: %d lines, %v, %v", len(lines), rec.Header(), err)
	}
	if l := lines[1]; l[3] != "1" || l[6] != "'=HYPERLINK(1)" || l[9] != "Remplacé par un nouveau tirage" {
		t.Errorf("first line of the CSV: %q", l)
	}

	// Another portfolio (F-51).
	beta := f.browser(t, "beta.test")
	if rec := beta.do("GET", page+"/register.csv", nil); rec.Code == http.StatusOK {
		t.Error("register read from another site")
	}
	_ = f.gallery.Products.Save(ctx, domain.Product{ID: "pr-beta", PortfolioID: "p-beta", Kind: domain.ProductNumbered, Label: "B", PriceCents: 4000, Currency: "EUR", Active: true})
	if err := f.gallery.Editions.Create(ctx, domain.Edition{ID: "ed-beta", PortfolioID: "p-beta", PhotoID: "ph-beta", ProductID: "pr-beta", Size: 3, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path string }{{"GET", "/admin/editions/ed-beta/register.csv"}, {"GET", "/admin/editions/ed-beta/copies/c/certificate"}, {"POST", "/admin/editions/ed-beta/copies"}, {"POST", "/admin/editions/ed-beta/copies/c"}} {
		var form url.Values
		if c.method == "POST" {
			form = url.Values{"csrf": {csrf}, "do": {"destroy"}}
		}
		if rec := b.do(c.method, c.path, form); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", c.method, c.path, rec.Code)
		}
	}
}

// The number of a purchase with a test card stays free for a real print: the register tells them
// apart, and never shows the same number twice (F-73).
func TestAdminRegisterTestPurchase(t *testing.T) {
	f := newAdminFixture(t)
	f.seedPhotos(t)
	ctx, now := context.Background(), f.clock.Now()
	if err := f.gallery.Products.Save(ctx, domain.Product{ID: "pr", PortfolioID: f.alpha.ID, Kind: domain.ProductNumbered, Label: "20 × 30", Provider: "manual", PriceCents: 4000, Currency: "EUR", Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.gallery.Editions.Create(ctx, domain.Edition{ID: "ed", PortfolioID: f.alpha.ID, PhotoID: "ph-lac", ProductID: "pr", Size: 3, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	const page, help = "/admin/editions/ed", "carte de test"
	add := func() string {
		return b.do("POST", page+"/copies", url.Values{"csrf": {csrf}, "kind": {"print"}, "number": {"1"}}).Header().Get("Location")
	}
	if got := b.do("GET", page, nil).Body.String(); strings.Contains(got, help) {
		t.Error("test purchases explained without any")
	}
	if _, err := f.gallery.Orders.Create(ctx, domain.Order{ID: "o1", PortfolioID: f.alpha.ID, AmountCents: 4000, Currency: "EUR", Status: domain.OrderPaid, Test: true,
		Items: []domain.OrderItem{{PhotoID: "ph-lac", ProductID: "pr", Quantity: 1, UnitAmountCents: 4000,
			Edition: &domain.OrderEdition{ID: "ed", CopyID: "c-o1", Size: 3}}},
		PaymentProvider: "x", PaymentRef: "o1", CustomerName: "Lou", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if loc := add(); !strings.HasSuffix(loc, "ok=register") {
		t.Fatalf("first print: %s", loc)
	}
	got := b.do("GET", page, nil).Body.String()
	if strings.Count(got, `<td class="admin-num">1</td>`) != 1 || strings.Count(got, `<td class="admin-num">Test 1</td>`) != 1 || !strings.Contains(got, help) {
		t.Error("the test purchase is not told apart from the real print")
	}
	// Two real prints never share a number.
	if loc := add(); !strings.HasSuffix(loc, "edition=number") {
		t.Errorf("number given twice: %s", loc)
	}
}
