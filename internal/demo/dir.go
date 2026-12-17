package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io/fs"
	"slices"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// ManifestName is the file that describes a demo folder (DEMO_DIR).
const ManifestName = "manifest.json"

// Manifest describes a demo set: portfolio texts, series, products and photos. The images are JPEGs
// of the same folder; they are decoded then encoded again, so no metadata of the source file is
// published (S-02).
type Manifest struct {
	// Locale is the language of the texts (F-55): "fr" or "en". Empty, the portfolio keeps its own.
	Locale    domain.Locale     `json:"locale"`
	Tagline   string            `json:"tagline"`
	AboutMD   string            `json:"about_md"`
	ContactMD string            `json:"contact_md"`
	Series    []ManifestSeries  `json:"series"`
	Products  []ManifestProduct `json:"products"`
	Photos    []ManifestPhoto   `json:"photos"`
}

type ManifestSeries struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type ManifestProduct struct {
	Kind       domain.ProductKind `json:"kind"`
	Label      string             `json:"label"`
	PriceCents int                `json:"price_cents"`
}

type ManifestPhoto struct {
	File    string `json:"file"`
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Caption string `json:"caption"`
	Series  string `json:"series"`
	// AlsoIn lists other series the photo is also in (F-10).
	AlsoIn    []string          `json:"also_in"`
	Tags      []string          `json:"tags"`
	Featured  bool              `json:"featured"`
	ForSale   bool              `json:"for_sale"`
	TakenAt   string            `json:"taken_at"` // YYYY-MM-DD
	Technical ManifestTechnical `json:"technical"`
}

type ManifestTechnical struct {
	Camera   string  `json:"camera"`
	Lens     string  `json:"lens"`
	FocalMM  float64 `json:"focal_mm"`
	Aperture float64 `json:"aperture"`
	Shutter  string  `json:"shutter"`
	ISO      int     `json:"iso"`
}

// SeedFromDir fills the portfolio with the content described by manifest.json in dir, if it has no
// published photo yet (like Seed). It returns the number of photos created.
func SeedFromDir(ctx context.Context, d Deps, p domain.Portfolio, dir fs.FS) (int, error) {
	raw, err := fs.ReadFile(dir, ManifestName)
	if err != nil {
		return 0, fmt.Errorf("demo: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return 0, fmt.Errorf("demo: %s: %w", ManifestName, err)
	}
	if m.Locale != "" && !slices.Contains(domain.Locales, m.Locale) {
		return 0, fmt.Errorf("demo: %s: unknown language %q", ManifestName, m.Locale)
	}
	c := content{settings: domain.PortfolioSettings{Locale: m.Locale, Tagline: m.Tagline, AboutMD: m.AboutMD, ContactMD: m.ContactMD}}
	for _, s := range m.Series {
		c.series = append(c.series, seriesInput{s.Slug, s.Title, s.Description})
	}
	for _, pr := range m.Products {
		c.products = append(c.products, productInput{pr.Kind, pr.Label, pr.PriceCents})
	}
	for _, mp := range m.Photos {
		data, err := fs.ReadFile(dir, mp.File)
		if err != nil {
			return 0, fmt.Errorf("demo: %w", err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return 0, fmt.Errorf("demo: %s: %w", mp.File, err)
		}
		in := photoInput{
			slug: mp.Slug, title: mp.Title, caption: mp.Caption, series: seriesList(mp.Series, mp.AlsoIn), tags: mp.Tags,
			featured: mp.Featured, forSale: mp.ForSale,
			tech:  domain.TechnicalData(mp.Technical),
			width: cfg.Width, height: cfg.Height,
			// The image is decoded for each size rather than kept in memory: a small container
			// could not hold the whole decoded set at once.
			render: func(w, h int) ([]byte, error) {
				src, err := jpeg.Decode(bytes.NewReader(data))
				if err != nil {
					return nil, fmt.Errorf("%s: %w", mp.File, err)
				}
				return encode(downscale(src, w, h))
			},
		}
		if mp.TakenAt != "" {
			t, err := time.Parse(time.DateOnly, mp.TakenAt)
			if err != nil {
				return 0, fmt.Errorf("demo: %s: date %q: %w", mp.File, mp.TakenAt, err)
			}
			in.takenAt = &t
		}
		c.photos = append(c.photos, in)
	}
	seeded, err := seedContent(ctx, d, p, c)
	if err != nil || !seeded {
		return 0, err
	}
	return len(c.photos), nil
}

// downscale reduces src to w×h by averaging the covered pixels (no enlargement).
func downscale(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	if w >= b.Dx() && h >= b.Dy() {
		return rgba
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := b.Dx(), b.Dy()
	for y := range h {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, n int
			for sy := y0; sy < y1; sy++ {
				row := rgba.Pix[sy*rgba.Stride:]
				for sx := x0; sx < x1; sx++ {
					i := sx * 4
					r += int(row[i])
					g += int(row[i+1])
					bl += int(row[i+2])
					n++
				}
			}
			o := y*dst.Stride + x*4
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return dst
}

// seriesList returns the main series followed by the others, without the empty ones.
func seriesList(main string, others []string) []string {
	var out []string
	for _, s := range append([]string{main}, others...) {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
