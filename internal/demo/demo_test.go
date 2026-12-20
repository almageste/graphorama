package demo

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"testing/fstest"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestSeed(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	portfolios := &memory.PortfolioRepository{}
	files := &memory.PublicFileStore{}
	p, _ := domain.NewPortfolio("pf", "demo", "Demo", nil, time.Now())
	_ = portfolios.Create(ctx, p)
	prints := &memory.PrivateFileStore{}
	deps := Deps{portfolios, g.Photos, g.Series, g.Tags, g.Products, files, &memory.IDGenerator{}, memory.NewClock(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)), prints, g.Orders}

	seeded, err := Seed(ctx, deps, p)
	if err != nil || !seeded {
		t.Fatalf("Seed: %v, %v", seeded, err)
	}
	// A photo for sale has a (private) print file, the others do not.
	all, _ := g.Photos.ListAll(ctx, p.ID)
	var sale, notSale int
	for _, ph := range all {
		ids, _ := g.Photos.ProductIDsOf(ctx, p.ID, ph.ID)
		switch {
		case len(ids) > 0 && ph.PrintKey != "":
			if ok, _ := prints.Exists(ctx, ph.PrintKey); !ok {
				t.Errorf("%s: missing print file", ph.Slug)
			}
			sale++
		case len(ids) == 0 && ph.PrintKey == "":
			notSale++
		default:
			t.Errorf("%s: products %v, print file %q", ph.Slug, ids, ph.PrintKey)
		}
	}
	if sale == 0 || notSale == 0 {
		t.Errorf("for sale: %d, not for sale: %d", sale, notSale)
	}
	// Made-up orders: at least one per status, numbered.
	orders, _ := g.Orders.List(ctx, p.ID)
	seen := map[domain.OrderStatus]bool{}
	for _, o := range orders {
		seen[o.Status] = true
		if o.Number == 0 || o.AmountCents == 0 || o.Shipping.City == "" {
			t.Errorf("incomplete order: %+v", o)
		}
	}
	if len(orders) != 5 || len(seen) != 4 {
		t.Errorf("demo orders: %d, statuses %v", len(orders), seen)
	}
	photos, _ := g.Photos.ListPublished(ctx, p.ID, app.PhotoFilter{})
	if len(photos) != PhotoCount {
		t.Fatalf("%d photos", len(photos))
	}
	for _, ph := range photos {
		for _, w := range ph.WebSizes() {
			body, err := files.Get(ctx, domain.WebKey(ph.WebKeyPrefix, w))
			if err != nil {
				t.Fatalf("%s %d: %v", ph.Slug, w, err)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
			if err != nil || cfg.Width != w || cfg.Height != ph.HeightFor(w) {
				t.Errorf("%s %d: %dx%d, %v", ph.Slug, w, cfg.Width, cfg.Height, err)
			}
			// S-02: no EXIF segment (APP1) in web files.
			if bytes.Contains(body, []byte("Exif\x00")) {
				t.Errorf("%s %d: EXIF present", ph.Slug, w)
			}
		}
	}
	if tags, _ := g.Tags.ListUsed(ctx, p.ID); len(tags) < 8 {
		t.Errorf("only %d tags", len(tags))
	}
	if got, _ := portfolios.FindByID(ctx, p.ID); got.Settings.AboutMD == "" {
		t.Error("missing “About” text")
	}

	// A second call changes nothing.
	if seeded, err := Seed(ctx, deps, p); err != nil || seeded {
		t.Fatalf("second Seed: %v, %v", seeded, err)
	}
}

func TestLighten(t *testing.T) {
	if got := lighten(color.RGBA{200, 190, 20, 255}, 70); got != (color.RGBA{255, 255, 90, 255}) {
		t.Errorf("lighten = %v", got)
	}
}

func TestSeedFromDir(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	portfolios := &memory.PortfolioRepository{}
	files := &memory.PublicFileStore{}
	p, _ := domain.NewPortfolio("pf", "demo", "Demo", nil, time.Now())
	_ = portfolios.Create(ctx, p)
	deps := Deps{portfolios, g.Photos, g.Series, g.Tags, g.Products, files, &memory.IDGenerator{}, memory.NewClock(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)), nil, nil}

	// A 1300 × 900 image with a fake EXIF segment: it must never be published.
	img := image.NewRGBA(image.Rect(0, 0, 1300, 900))
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 251)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := append([]byte{0xFF, 0xE1, 0x00, 0x10}, []byte("Exif\x00\x00GPSDATA!")...)
	withExif := append(append(append([]byte{}, buf.Bytes()[:2]...), exif...), buf.Bytes()[2:]...)

	dir := fstest.MapFS{
		"a.jpg": {Data: withExif},
		ManifestName: {Data: []byte(`{
			"tagline": "Paysages",
			"about_md": "# À propos",
			"series": [{"slug": "brumes", "title": "Brumes", "description": "Intro"}],
			"products": [{"kind": "print", "label": "Tirage 40 × 60 cm", "price_cents": 14000}],
			"photos": [
				{"file": "a.jpg", "slug": "jetee", "title": "La jetée", "caption": "Deux minutes", "series": "brumes",
				 "tags": ["mer", "pose longue"], "featured": true, "for_sale": true, "taken_at": "2026-01-14",
				 "technical": {"camera": "Fujifilm X-T5", "focal_mm": 23, "aperture": 11, "shutter": "120", "iso": 125}},
				{"file": "a.jpg", "slug": "ondes", "title": "Ondes", "tags": ["mer"]}
			]}`)},
	}
	n, err := SeedFromDir(ctx, deps, p, dir)
	if err != nil || n != 2 {
		t.Fatalf("SeedFromDir: %d, %v", n, err)
	}
	ph, err := g.Photos.FindPublishedBySlug(ctx, p.ID, "jetee")
	if err != nil {
		t.Fatal(err)
	}
	if ph.Width != 1300 || ph.Height != 900 || !ph.Featured || len(ph.Series) != 1 || ph.TakenAt == nil || ph.Technical.ISO != 125 {
		t.Errorf("photo badly imported: %+v", ph)
	}
	if sizes := ph.WebSizes(); len(sizes) != 2 { // 480 and 1200, never enlarged
		t.Errorf("web sizes: %v", sizes)
	}
	for _, w := range ph.WebSizes() {
		body, err := files.Get(ctx, domain.WebKey(ph.WebKeyPrefix, w))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
		if err != nil || cfg.Width != w || cfg.Height != ph.HeightFor(w) {
			t.Errorf("%d: %dx%d, %v", w, cfg.Width, cfg.Height, err)
		}
		if bytes.Contains(body, []byte("Exif")) || bytes.Contains(body, []byte("GPSDATA")) {
			t.Errorf("%d: metadata copied (S-02)", w)
		}
	}
	if products, _ := g.Photos.ActiveProductsOf(ctx, p.ID, ph.ID); len(products) != 1 {
		t.Errorf("%d products on the photo for sale", len(products))
	}
	if got, _ := portfolios.FindByID(ctx, p.ID); got.Settings.Tagline != "Paysages" {
		t.Errorf("tagline: %q", got.Settings.Tagline)
	}
	if n, err := SeedFromDir(ctx, deps, p, dir); err != nil || n != 0 {
		t.Fatalf("second call: %d, %v", n, err)
	}
}

func TestSeedFromDirErrors(t *testing.T) {
	ctx := context.Background()
	g := memory.NewGallery()
	p, _ := domain.NewPortfolio("pf", "demo", "Demo", nil, time.Now())
	deps := Deps{&memory.PortfolioRepository{}, g.Photos, g.Series, g.Tags, g.Products, &memory.PublicFileStore{}, &memory.IDGenerator{}, memory.NewClock(time.Now()), nil, nil}
	for name, dir := range map[string]fstest.MapFS{
		"without manifest": {},
		"invalid JSON":     {ManifestName: {Data: []byte("{")}},
		"missing file":     {ManifestName: {Data: []byte(`{"photos":[{"file":"x.jpg","slug":"x","title":"X"}]}`)}},
		"not a JPEG":       {ManifestName: {Data: []byte(`{"photos":[{"file":"x.jpg","slug":"x","title":"X"}]}`)}, "x.jpg": {Data: []byte("png")}},
	} {
		if _, err := SeedFromDir(ctx, deps, p, dir); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestDownscale(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for i := range src.Pix {
		src.Pix[i] = 200
	}
	src.Pix[0], src.Pix[1], src.Pix[2] = 0, 0, 0 // one black pixel out of four in the first cell
	out := downscale(src, 2, 1).(*image.RGBA)
	if out.Bounds().Dx() != 2 || out.Pix[0] != 150 || out.Pix[4] != 200 {
		t.Errorf("downscale: %v", out.Pix)
	}
}
