package web

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// seedGallery publishes a small gallery: a series of three photos, a photo outside any series, a
// draft, a tag and a product.
func seedGallery(t *testing.T, f fixture) {
	t.Helper()
	ctx := context.Background()
	pid := domain.PortfolioID("p1")
	alpes := domain.Series{ID: "s1", PortfolioID: pid, Slug: "alpes", Title: "Alpes", DescriptionMD: "Des *crêtes*.", Position: 0}
	if err := f.gallery.Series.Save(ctx, alpes); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 7, 14, 9, 0, 0, 0, time.UTC)
	add := func(id, slug, title string, mutate func(*domain.Photo)) {
		p := domain.Photo{
			ID: domain.PhotoID(id), PortfolioID: pid, SourceHash: slug, Slug: slug, Title: title,
			Width: 3000, Height: 2000, WebKeyPrefix: "p1/" + id, Status: domain.PhotoPublished, CreatedAt: base,
		}
		if mutate != nil {
			mutate(&p)
		}
		if err := f.gallery.Photos.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	taken := time.Date(2025, 7, 14, 6, 0, 0, 0, time.UTC)
	add("a", "aube", "Aube", func(p *domain.Photo) {
		p.Series, p.Featured = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 1}}, true
		p.CaptionMD = "Juste <b>avant</b> le lever."
		p.TakenAt = &taken
		p.Technical = domain.TechnicalData{Camera: "Lumix G9", Lens: "12-60", FocalMM: 12.5, Aperture: 5.6, Shutter: "1/250", ISO: 200}
	})
	add("b", "lac", "Lac", func(p *domain.Photo) { p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 2}} })
	add("c", "refuge", "Refuge", func(p *domain.Photo) {
		p.Series = []domain.SeriesMembership{{SeriesID: alpes.ID, Position: 3}}
		p.Width, p.Height = 1000, 1500
	})
	add("d", "dune", "Dune", nil)
	add("e", "draft", "Brouillon", func(p *domain.Photo) { p.Status = domain.PhotoDraft })
	tag, _ := domain.NewTag("t1", pid, "Montagne")
	_ = f.gallery.Tags.Save(ctx, tag)
	_ = f.gallery.Photos.SetTags(ctx, pid, "b", []domain.TagID{tag.ID})
	prod := domain.Product{ID: "pr1", PortfolioID: pid, Kind: domain.ProductPrint, Label: "A3 print", PriceCents: 125000, Currency: "EUR", Active: true}
	_ = f.gallery.Products.Save(ctx, prod)
	_ = f.gallery.Photos.SetProducts(ctx, pid, "b", []domain.ProductID{prod.ID})
}

func galleryFixture(t *testing.T) fixture {
	f := newFixture(t, portfolio(t, "p1", "alex", "Photos d'Alex"))
	seedGallery(t, f)
	return f
}

func TestHomePage(t *testing.T) {
	f := galleryFixture(t)
	w := get(f.handler, "localhost", "/")
	body := w.Body.String()
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("code %d, cache %q", w.Code, w.Header().Get("Cache-Control"))
	}
	// Featured: only the featured photo, without controls; series: Alpes with 3 photos.
	if n := strings.Count(body, `class="carousel__slide`); n != 1 || !strings.Contains(body, `class="carousel__slide tile is-active" href="/photos/aube"`) || strings.Contains(body, "data-carousel") {
		t.Errorf("unexpected carousel (%d slides) :\n%s", n, body)
	}
	// Latest additions: three photos, with their series or year.
	if !strings.Contains(body, "Derniers ajouts") || !strings.Contains(body, `<span class="cap__meta">Alpes</span>`) {
		t.Errorf("missing latest additions:\n%s", body)
	}
	if !strings.Contains(body, `href="/series/alpes"`) || !strings.Contains(body, "3 photographies") || !strings.Contains(body, `<span class="series-row__number">I</span>`) {
		t.Errorf("missing series:\n%s", body)
	}
	if strings.Contains(body, "draft") {
		t.Error("a draft is visible")
	}
}

func TestSeriesPage(t *testing.T) {
	f := galleryFixture(t)
	w := get(f.handler, "localhost", "/series/alpes")
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `<h1 class="display">Alpes</h1>`) || !strings.Contains(body, "Série I · 2025–2026") || !strings.Contains(body, "<title>Alpes · Photos d&#39;Alex</title>") {
		t.Fatalf("code %d :\n%s", w.Code, body)
	}
	order := regexp.MustCompile(`href="/photos/([a-z]+)"`).FindAllStringSubmatch(body, -1)
	var got []string
	for _, m := range order {
		got = append(got, m[1])
	}
	if strings.Join(got, ",") != "aube,lac,refuge" {
		t.Errorf("manual order expected, got %v", got)
	}
	// F-06: srcset, declared dimensions, lazy loading after the first images.
	if !strings.Contains(body, `srcset="https://cdn.test/p1/a/480.jpg 480w, https://cdn.test/p1/a/1200.jpg 1200w, https://cdn.test/p1/a/2000.jpg 2000w"`) {
		t.Errorf("missing srcset:\n%s", body)
	}
	if !strings.Contains(body, `width="480" height="320"`) || !strings.Contains(body, `fetchpriority="high"`) {
		t.Errorf("missing dimensions or priority")
	}
	if !strings.Contains(body, `srcset="https://cdn.test/p1/c/480.jpg 480w"`) {
		t.Errorf("a 1000 px image must only offer 480 px:\n%s", body)
	}
	for _, slug := range []string{"unknown", "Alpes"} {
		if w := get(f.handler, "localhost", "/series/"+slug); w.Code != http.StatusNotFound {
			t.Errorf("%s: code %d", slug, w.Code)
		}
	}
}

func TestPhotoPage(t *testing.T) {
	f := galleryFixture(t)
	w := get(f.handler, "localhost", "/photos/aube")
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("code %d", w.Code)
	}
	for _, want := range []string{
		`<h1 class="display display--photo">Aube</h1>`,
		`<time datetime="2025-07-14">14 juillet 2025</time>`,
		`<a class="link" href="/series/alpes">Alpes</a>`,
		"1 / 3 dans Alpes",
		`data-src="https://cdn.test/p1/a/2000.jpg"`,
		"&lt;b>avant&lt;/b>", // the HTML of the caption is escaped by the Markdown rendering
		"<dd>Lumix G9</dd>", "<dd>12,5 mm</dd>", "<dd>f/5,6</dd>", "<dd>1/250 s</dd>", "<dd>ISO 200</dd>",
		`rel="next" href="/photos/lac"`,
		`src="https://cdn.test/p1/a/1200.jpg"`, `width="1200" height="800"`,
		`alt="Aube"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing: %s", want)
		}
	}
	if strings.Contains(body, `rel="prev"`) || strings.Contains(body, "Commander") {
		t.Error("no previous photo for the first one, no button without payment")
	}

	body = get(f.handler, "localhost", "/photos/lac").Body.String()
	for _, want := range []string{`rel="prev" href="/photos/aube"`, `rel="next" href="/photos/refuge"`, "Dans la même série", "Montagne", "A3 print", "1 250 €"} {
		if !strings.Contains(body, want) {
			t.Errorf("lac, missing: %s", want)
		}
	}
	for _, slug := range []string{"draft", "unknown"} {
		if w := get(f.handler, "localhost", "/photos/"+slug); w.Code != http.StatusNotFound {
			t.Errorf("%s: code %d", slug, w.Code)
		}
	}
}

func TestPagesAreIsolatedByPortfolio(t *testing.T) {
	f := newFixture(t,
		portfolio(t, "p1", "alex", "Photos d'Alex", "alex.fr"),
		portfolio(t, "p2", "club", "Photo club", "club.org"),
	)
	seedGallery(t, f)
	for _, target := range []string{"/photos/aube", "/series/alpes"} {
		if w := get(f.handler, "club.org", target); w.Code != http.StatusNotFound {
			t.Errorf("%s visible from the other portfolio: code %d", target, w.Code)
		}
		if w := get(f.handler, "alex.fr", target); w.Code != http.StatusOK {
			t.Errorf("%s: code %d", target, w.Code)
		}
	}
}

func TestFormatting(t *testing.T) {
	if got := french.Price(4000, "EUR"); got != "40 €" {
		t.Errorf("formatPrice = %q", got)
	}
	if got := french.Price(4550, "EUR"); got != "45,50 €" {
		t.Errorf("formatPrice = %q", got)
	}
	if got := french.Price(123456789, "USD"); got != "1 234 567,89 USD" {
		t.Errorf("formatPrice = %q", got)
	}
	if got := french.Date(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)); got != "1 février 2026" {
		t.Errorf("frenchDate = %q", got)
	}
	s := &server{opts: Options{Markdown: fixedHTML("<h2>Titre</h2>\n<p>Un <em>texte</em> où a &gt; b, snake_case</p>")}}
	if got := s.summary("# Titre\n\nUn *texte* où a > b, snake_case"); got != "Titre Un texte où a > b, snake_case" {
		t.Errorf("summary = %q", got)
	}
}

// fixedHTML simulates a Markdown rendering that always returns the same HTML.
type fixedHTML string

func (f fixedHTML) ToHTML(string) (string, error) { return string(f), nil }

// A photo narrower than the smallest web size keeps its real dimensions (F-06).
func TestSmallPhotoKeepsItsSize(t *testing.T) {
	s := &server{opts: Options{Images: cdn{}}}
	img, err := s.image(domain.Photo{Width: 300, Height: 200, WebKeyPrefix: "p1/x"}, gridSizes, 480, false)
	if err != nil {
		t.Fatal(err)
	}
	if img.Width != 300 || img.Height != 200 {
		t.Errorf("dimensions = %d×%d, want 300×200", img.Width, img.Height)
	}
}

func TestLayoutsFromSettings(t *testing.T) {
	f := galleryFixture(t)
	ctx := context.Background()
	if body := get(f.handler, "localhost", "/").Body.String(); !strings.Contains(body, `<body class="layout-grid">`) {
		t.Error("grid expected by default")
	}
	if body := get(f.handler, "localhost", "/photos/aube").Body.String(); !strings.Contains(body, `class="page-photo photo-standard"`) {
		t.Error("standard page expected by default")
	}
	_ = f.portfolios.SaveSettings(ctx, "p1", domain.PortfolioSettings{GalleryLayout: domain.LayoutMasonry, PhotoLayout: domain.PhotoFullscreen})
	if body := get(f.handler, "localhost", "/series/alpes").Body.String(); !strings.Contains(body, `<body class="layout-masonry">`) {
		t.Error("masonry expected")
	}
	if body := get(f.handler, "localhost", "/photos/aube").Body.String(); !strings.Contains(body, `class="page-photo photo-fullscreen"`) {
		t.Error("full-screen page expected")
	}
}

func TestThemeFilesServed(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"tokens.css", "style.css", "gallery.js"} {
		w := get(f.handler, "localhost", "/theme/"+name)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "public, max-age=3600" {
			t.Errorf("%s: code %d, cache %q", name, w.Code, w.Header().Get("Cache-Control"))
		}
	}
	if body := get(f.handler, "localhost", "/").Body.String(); strings.Index(body, "tokens.css") > strings.Index(body, "style.css") {
		t.Error("tokens.css must be loaded before style.css")
	}
}

// Mockup: “Series” menu, visitor's layout choice, carousel, text pages.
func TestMockupBehaviors(t *testing.T) {
	f := galleryFixture(t)
	ctx := context.Background()

	if w := get(f.handler, "localhost", "/series"); w.Code != http.StatusFound || w.Header().Get("Location") != "/series/alpes" {
		t.Errorf("/series: code %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	body := get(f.handler, "localhost", "/series/alpes?view=masonry").Body.String()
	if !strings.Contains(body, `<body class="layout-masonry">`) || !strings.Contains(body, `class="segmented__item is-selected" href="/series/alpes?view=masonry" aria-current="true"`) ||
		!strings.Contains(body, `<link rel="canonical" href="https://photos.alex.fr/series/alpes">`) {
		t.Errorf("masonry chosen by the visitor:\n%s", body)
	}
	if w := get(f.handler, "localhost", "/series/alpes?view=autre"); w.Code != http.StatusNotFound {
		t.Errorf("unknown view: code %d", w.Code)
	}
	if body := get(f.handler, "localhost", "/series/alpes").Body.String(); !strings.Contains(body, `aria-current="page">Séries</a>`) || !strings.Contains(body, `<details class="site-menu">`) {
		t.Error("missing active “Series” menu or mobile menu")
	}

	// Several featured photos: carousel with controls.
	for _, slug := range []string{"lac", "dune"} {
		p, _ := f.gallery.Photos.FindPublishedBySlug(ctx, "p1", slug)
		p.Featured = true
		_ = f.gallery.Photos.Save(ctx, p)
	}
	body = get(f.handler, "localhost", "/").Body.String()
	if strings.Count(body, `class="carousel__slide`) != 3 || !strings.Contains(body, "data-carousel") || !strings.Contains(body, "Mettre le défilement en pause") {
		t.Errorf("carousel with three photos expected:\n%s", body)
	}

	// A text page that starts with “# ” takes this line as its title.
	_ = f.portfolios.SaveSettings(ctx, "p1", domain.PortfolioSettings{AboutMD: "# Photographier le silence\n\nJe photographie la montagne."})
	body = get(f.handler, "localhost", "/about").Body.String()
	if !strings.Contains(body, `<p class="eyebrow">À propos</p>`) || !strings.Contains(body, `<h1 class="display display--text">Photographier le silence</h1>`) || strings.Count(body, "<h1") != 1 {
		t.Errorf("About page:\n%s", body)
	}
}

func TestMockupHelpers(t *testing.T) {
	for n, want := range map[int]string{1: "I", 4: "IV", 9: "IX", 14: "XIV", 0: "0"} {
		if got := roman(n); got != want {
			t.Errorf("roman(%d) = %q", n, got)
		}
	}
	for _, c := range []struct{ count, lo, hi, want int }{{1, 1, 9, 1}, {9, 1, 9, 5}, {5, 1, 9, 3}, {2, 2, 2, 3}} {
		if got := tagWeight(c.count, c.lo, c.hi); got != c.want {
			t.Errorf("tagWeight(%d, %d, %d) = %d", c.count, c.lo, c.hi, got)
		}
	}
	if h, rest := splitHeading("\n# Titre\nTexte"); h != "Titre" || rest != "Texte" {
		t.Errorf("splitHeading = %q, %q", h, rest)
	}
	if h, _ := splitHeading("Texte\n# Titre"); h != "" {
		t.Errorf("title outside the first line: %q", h)
	}
}

// F-10: a photo in two series shows both; the links carry the series being browsed, and the arrows
// follow its order.
func TestPhotoInSeveralSeries(t *testing.T) {
	f := galleryFixture(t)
	ctx := context.Background()
	pid := domain.PortfolioID("p1")
	lacs := domain.Series{ID: "s2", PortfolioID: pid, Slug: "lacs", Title: "Lacs", Position: 1}
	if err := f.gallery.Series.Save(ctx, lacs); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 7, 14, 9, 0, 0, 0, time.UTC)
	etang := domain.Photo{ID: "f", PortfolioID: pid, SourceHash: "etang", Slug: "etang", Title: "Étang", Width: 3000, Height: 2000,
		WebKeyPrefix: "p1/f", Status: domain.PhotoPublished, CreatedAt: base,
		Series: []domain.SeriesMembership{{SeriesID: lacs.ID, Position: 1}}}
	if err := f.gallery.Photos.Save(ctx, etang); err != nil {
		t.Fatal(err)
	}
	lac := domain.Photo{ID: "b", PortfolioID: pid, SourceHash: "lac", Slug: "lac", Title: "Lac", Width: 3000, Height: 2000,
		WebKeyPrefix: "p1/b", Status: domain.PhotoPublished, CreatedAt: base,
		Series: []domain.SeriesMembership{{SeriesID: "s1", Position: 2}, {SeriesID: lacs.ID, Position: 2}}}
	if err := f.gallery.Photos.Save(ctx, lac); err != nil {
		t.Fatal(err)
	}

	// Page of the Lacs series: the link to the shared photo keeps the series.
	body := get(f.handler, "localhost", "/series/lacs").Body.String()
	if !strings.Contains(body, `href="/photos/lac?series=lacs"`) || !strings.Contains(body, `href="/photos/etang"`) {
		t.Errorf("links of the Lacs series:\n%s", body)
	}
	// Page seen from Lacs: both series, the position and the neighbor in Lacs.
	w := get(f.handler, "localhost", "/photos/lac?series=lacs")
	body = w.Body.String()
	for _, want := range []string{
		`<a class="link" href="/series/alpes">Alpes</a> · <a class="link" href="/series/lacs">Lacs</a>`,
		"2 / 2 dans Lacs", `rel="prev" href="/photos/etang"`,
		`<link rel="canonical" href="https://photos.alex.fr/photos/lac">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page from Lacs: missing %q\n%s", want, body)
		}
	}
	if strings.Contains(body, `rel="next"`) {
		t.Error("page from Lacs: no next photo expected")
	}
	// Without context, the page follows the first series (Alpes); its neighbors have a single
	// series.
	body = get(f.handler, "localhost", "/photos/lac").Body.String()
	if !strings.Contains(body, "2 / 3 dans Alpes") || !strings.Contains(body, `rel="prev" href="/photos/aube"`) || !strings.Contains(body, `rel="next" href="/photos/refuge"`) {
		t.Errorf("page without context:\n%s", body)
	}
}

// The date and year shown are those of the place of the shot, not UTC (F-04).
func TestPhotoDateUsesShotTimeZone(t *testing.T) {
	f := galleryFixture(t)
	taken := time.Date(2026, 12, 31, 23, 30, 0, 0, time.FixedZone("-05:00", -5*3600))
	p := domain.Photo{
		ID: "z", PortfolioID: "p1", SourceHash: "z", Slug: "reveillon", Title: "Réveillon", TakenAt: &taken,
		Width: 3000, Height: 2000, WebKeyPrefix: "p1/z", Status: domain.PhotoPublished, CreatedAt: taken,
	}
	if err := f.gallery.Photos.Save(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	body := get(f.handler, "localhost", "/photos/reveillon").Body.String()
	if !strings.Contains(body, "31 décembre 2026") || !strings.Contains(body, `datetime="2026-12-31"`) || strings.Contains(body, "2027") {
		t.Errorf("wrong date:\n%s", body)
	}
}
