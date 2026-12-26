package app_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"slices"
	"testing"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/app/memory"
	"github.com/almageste/graphorama/internal/domain"
)

func TestEditAppearance(t *testing.T) {
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	alex, _ := domain.NewPortfolio("p1", "alex", "Alex", nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	alex.Settings.Tagline = "Landscapes"
	_ = repo.Create(ctx, alex)
	clock := memory.NewClock(time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC))
	uc := app.EditAppearance{Portfolios: repo, Versions: &memory.AppearanceRepository{Portfolios: repo},
		Logos: &memory.LogoRepository{Portfolios: repo}, IDs: &memory.IDGenerator{}, Clock: clock}
	site := func() domain.PortfolioSettings {
		p, err := repo.FindByID(ctx, "p1")
		if err != nil {
			t.Fatal(err)
		}
		return p.Settings
	}
	initial := site()

	if err := uc.Publish(ctx, "p1"); !errors.Is(err, app.ErrNothingToPublish) {
		t.Errorf("publishing without a draft: %v", err)
	}
	if err := uc.Rollback(ctx, "p1"); !errors.Is(err, app.ErrNoPreviousAppearance) {
		t.Errorf("going back without a previous version: %v", err)
	}

	draft := domain.Appearance{Name: "Alex", Tagline: "Coasts", GalleryLayout: domain.LayoutMasonry, PhotoLayout: domain.PhotoStandard,
		Tokens: map[string]string{"--color-text": "#111111"}, CustomCSS: "@import 'x'; .a { color: red }"}
	st, removed, err := uc.SaveDraft(ctx, "p1", draft)
	if err != nil || !st.Changed || len(removed) != 1 || st.Draft.Settings.Tagline != "Coasts" || site().Tagline != "Landscapes" {
		t.Fatalf("draft: %+v, removed %v, %v", st, removed, err)
	}
	if got := site(); got.GalleryLayout != initial.GalleryLayout || got.CustomCSS != "" {
		t.Errorf("the draft changed the site: %+v", got)
	}
	if err := uc.Publish(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if got := site(); got.GalleryLayout != domain.LayoutMasonry || got.Tokens["--color-text"] != "#111111" || got.Tagline != "Coasts" {
		t.Errorf("published: %+v", got)
	}
	if st, _ := uc.State(ctx, "p1"); st.Changed || !st.HasPrevious {
		t.Errorf("after the publication: %+v", st)
	}

	// Going back twice returns to the same version.
	for i, want := range []domain.GalleryLayout{initial.GalleryLayout, domain.LayoutMasonry} {
		if err := uc.Rollback(ctx, "p1"); err != nil {
			t.Fatal(err)
		}
		if got := site().GalleryLayout; got != want {
			t.Errorf("rollback %d: %q, want %q", i+1, got, want)
		}
	}

	// Going back keeps the changes that were not published.
	unpublished := draft
	unpublished.Tagline = "Unpublished"
	if _, _, err := uc.SaveDraft(ctx, "p1", unpublished); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := uc.Rollback(ctx, "p1"); err != nil {
			t.Fatal(err)
		}
		if st, _ := uc.State(ctx, "p1"); !st.Changed || st.Draft.Settings.Tagline != "Unpublished" || site().Tagline == "Unpublished" {
			t.Errorf("draft after going back: %+v", st)
		}
	}
	if err := uc.Discard(ctx, "p1"); err != nil {
		t.Fatal(err)
	}

	// A draft identical to the site is no change; a refused one keeps the previous draft.
	p, _ := repo.FindByID(ctx, "p1")
	if st, _, err := uc.SaveDraft(ctx, "p1", p.Appearance()); err != nil || st.Changed {
		t.Errorf("draft identical to the site: %+v, %v", st, err)
	}
	if _, _, err := uc.SaveDraft(ctx, "p1", domain.Appearance{Name: "Alex", GalleryLayout: "carousel"}); !errors.Is(err, domain.ErrInvalidLayout) {
		t.Errorf("unknown layout: %v", err)
	}
	if _, _, err := uc.SaveDraft(ctx, "p1", domain.Appearance{Name: " "}); !errors.Is(err, domain.ErrEmptyName) {
		t.Errorf("empty name: %v", err)
	}
	if _, _, err := uc.SaveDraft(ctx, "p1", domain.Appearance{Name: "Alex", Header: domain.HeaderLogo}); !errors.Is(err, domain.ErrInvalidLogo) {
		t.Errorf("logo without a file: %v", err)
	}
	if _, _, err := uc.SaveDraft(ctx, "p1", draft); err != nil {
		t.Fatal(err)
	}
	draft.GalleryLayout = domain.LayoutGrid
	if _, _, err := uc.SaveDraft(ctx, "p1", draft); err != nil {
		t.Fatal(err)
	}
	if err := uc.Discard(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if st, _ := uc.State(ctx, "p1"); st.Changed {
		t.Error("changes kept after being discarded")
	}
}

func picture(w, h int, c color.Color) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPrepareLogo(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, picture(400, 100, color.White), nil); err != nil {
		t.Fatal(err)
	}
	half := color.NRGBA{R: 200, G: 40, B: 20, A: 128}
	cases := []struct {
		name string
		data []byte
		w, h int
		want error
	}{
		{"small PNG", pngOf(t, picture(120, 40, half)), 120, 40, nil},
		{"wide PNG", pngOf(t, picture(1600, 100, half)), 800, 50, nil},
		{"tall PNG", pngOf(t, picture(500, 960, half)), 125, 240, nil},
		{"one line", pngOf(t, picture(1900, 1, half)), 800, 1, nil},
		{"JPEG", jpg.Bytes(), 400, 100, nil},
		{"too many pixels", pngOf(t, image.NewGray(image.Rect(0, 0, 4000, 1001))), 0, 0, app.ErrLogoTooLarge},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0, 0, app.ErrUnreadableLogo},
		{"truncated", pngOf(t, picture(120, 40, half))[:60], 0, 0, app.ErrUnreadableLogo},
		{"empty", nil, 0, 0, app.ErrUnreadableLogo},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, w, h, err := app.PrepareLogo(c.data)
			if !errors.Is(err, c.want) || w != c.w || h != c.h {
				t.Fatalf("%d × %d, %v", w, h, err)
			}
			if err != nil {
				return
			}
			img, err := png.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatal(err)
			}
			// Colors and transparency survive the reduction.
			if got := color.NRGBAModel.Convert(img.At(w/2, h/2)).(color.NRGBA); c.name != "JPEG" && (got.A != 128 || got.R < 198 || got.R > 202) {
				t.Errorf("color %+v", got)
			}
		})
	}
	// Nothing but pixels: a text chunk of the source is dropped.
	src := pngOf(t, picture(10, 10, half))
	chunk := []byte{0, 0, 0, 10, 't', 'E', 'X', 't', 'G', 'P', 'S', 0, 's', 'e', 'c', 'r', 'e', 't', 0xde, 0xad, 0xbe, 0xef}
	crc := crc32.ChecksumIEEE(chunk[4:18])
	binary.BigEndian.PutUint32(chunk[18:], crc)
	withText := slices.Concat(src[:33], chunk, src[33:])
	out, _, _, err := app.PrepareLogo(withText)
	if err != nil || bytes.Contains(out, []byte("secret")) {
		t.Errorf("metadata kept: %v", err)
	}
}

func TestPrepareIcon(t *testing.T) {
	red := color.NRGBA{R: 200, G: 40, B: 20, A: 255}
	for _, c := range []struct {
		name       string
		w, h, side int
	}{{"large square", 1000, 1000, 192}, {"small square", 32, 32, 32}, {"wide", 400, 100, 192}, {"tall", 20, 50, 50}} {
		out, side, err := app.PrepareIcon(pngOf(t, picture(c.w, c.h, red)))
		if err != nil || side != c.side {
			t.Errorf("%s: side %d, %v", c.name, side, err)
			continue
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil || img.Bounds() != image.Rect(0, 0, side, side) {
			t.Fatalf("%s: %v, %v", c.name, img, err)
		}
		if got := color.NRGBAModel.Convert(img.At(side/2, side/2)); got != red {
			t.Errorf("%s: center %v", c.name, got)
		}
		// The margins of a picture that is not square are transparent.
		if _, _, _, a := img.At(0, 0).RGBA(); (a == 0) != (c.w != c.h) {
			t.Errorf("%s: corner opacity %d", c.name, a)
		}
	}
	if _, _, err := app.PrepareIcon([]byte("<svg/>")); !errors.Is(err, app.ErrUnreadableLogo) {
		t.Errorf("SVG: %v", err)
	}
}

// A logo and an icon live side by side: adding one never erases the other.
func TestUploadIcon(t *testing.T) {
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	p, _ := domain.NewPortfolio("p1", "alex", "Alex", nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	_ = repo.Create(ctx, p)
	clock := memory.NewClock(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	logos := &memory.LogoRepository{Portfolios: repo}
	uc := app.EditAppearance{Portfolios: repo, Versions: &memory.AppearanceRepository{Portfolios: repo}, Logos: logos, IDs: &memory.IDGenerator{}, Clock: clock}
	pic := pngOf(t, picture(100, 100, color.Black))
	st, err := uc.UploadIcon(ctx, "p1", pic)
	if err != nil {
		t.Fatal(err)
	}
	icon := st.Draft.Settings.Icon
	if icon.ID == "" || icon.Width != 100 || st.Draft.Settings.Header != domain.HeaderName || st.Published.Settings.Icon.ID != "" {
		t.Fatalf("draft: %+v", st.Draft.Settings)
	}
	clock.Advance(48 * time.Hour)
	if st, err = uc.UploadLogo(ctx, "p1", pic); err != nil || st.Draft.Settings.Icon != icon {
		t.Fatalf("icon after the logo: %+v, %v", st.Draft.Settings.Icon, err)
	}
	if _, err := logos.Find(ctx, "p1", icon.ID); err != nil {
		t.Errorf("icon of the draft erased: %v", err)
	}
	a := st.Draft.Appearance()
	a.Icon = domain.Logo{ID: "unknown"}
	if _, _, err := uc.SaveDraft(ctx, "p1", a); !errors.Is(err, app.ErrLogoNotFound) {
		t.Errorf("unknown icon: %v", err)
	}
}

func TestUploadLogo(t *testing.T) {
	ctx := context.Background()
	repo := &memory.PortfolioRepository{}
	p, _ := domain.NewPortfolio("p1", "alex", "Alex", nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	_ = repo.Create(ctx, p)
	other, _ := domain.NewPortfolio("p2", "sam", "Sam", nil, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	_ = repo.Create(ctx, other)
	clock := memory.NewClock(time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC))
	logos := &memory.LogoRepository{Portfolios: repo}
	uc := app.EditAppearance{Portfolios: repo, Versions: &memory.AppearanceRepository{Portfolios: repo}, Logos: logos, IDs: &memory.IDGenerator{}, Clock: clock}
	upload := func() domain.LogoID {
		t.Helper()
		st, err := uc.UploadLogo(ctx, "p1", pngOf(t, picture(100, 40, color.Black)))
		if err != nil {
			t.Fatal(err)
		}
		if l := st.Draft.Settings.Logo; st.Draft.Settings.Header != domain.HeaderLogo || l.Width != 100 || l.Height != 40 || st.Published.Settings.Logo.ID == l.ID {
			t.Errorf("draft: %+v", st.Draft.Settings)
		}
		return st.Draft.Settings.Logo.ID
	}
	first := upload()
	if err := uc.Publish(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	second := upload()
	clock.Advance(48 * time.Hour)
	third := upload()
	// The logo online and the new one stay; the one never published goes after a while.
	for id, want := range map[domain.LogoID]error{first: nil, second: app.ErrLogoNotFound, third: nil} {
		if _, err := logos.Find(ctx, "p1", id); !errors.Is(err, want) {
			t.Errorf("logo %s: %v, want %v", id, err, want)
		}
	}
	// The logo of another portfolio cannot be used.
	if _, _, err := uc.SaveDraft(ctx, "p2", domain.Appearance{Name: "Sam", Header: domain.HeaderLogo, Logo: domain.Logo{ID: first}}); !errors.Is(err, app.ErrLogoNotFound) {
		t.Errorf("logo of another portfolio: %v", err)
	}
}
