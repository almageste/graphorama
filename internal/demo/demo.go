// Package demo fills an empty portfolio with 20 demo photos (synthetic landscapes), series, tags
// and products, to try Graphorama without publishing anything (J1). It only uses the ports of the
// application.
package demo

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

type Deps struct {
	Portfolios app.PortfolioRepository
	Photos     app.PhotoRepository
	Series     app.SeriesRepository
	Tags       app.TagRepository
	Products   app.ProductRepository
	Files      app.PublicFileStore
	IDs        app.IDGenerator
	Clock      app.Clock
	// PrintFiles, if set, receives a dummy print file for each photo for sale: the admin can then
	// change its products (F-33).
	PrintFiles app.PrivateFileStore
	// Orders, if set, receives a few made-up orders to show order tracking (F-35) before sales
	// open.
	Orders app.OrderRepository
}

// PhotoCount is the number of demo photos.
const PhotoCount = 20

type photoSpec struct {
	slug, title, caption string
	series               string
	tags                 []string
	featured             bool
	w, h                 int // proportions
	scene                scene
	tech                 domain.TechnicalData
	daysAgo              int
}

var (
	dawnTop, dawnBottom   = color.RGBA{58, 72, 128, 255}, color.RGBA{247, 176, 128, 255}
	dayTop, dayBottom     = color.RGBA{70, 130, 200, 255}, color.RGBA{200, 225, 240, 255}
	duskTop, duskBottom   = color.RGBA{40, 30, 80, 255}, color.RGBA{236, 110, 80, 255}
	nightTop, nightBottom = color.RGBA{8, 12, 35, 255}, color.RGBA{40, 55, 100, 255}
	fogTop, fogBottom     = color.RGBA{180, 186, 190, 255}, color.RGBA{225, 228, 228, 255}
	sunWarm, sunPale      = color.RGBA{255, 226, 160, 255}, color.RGBA{250, 250, 240, 255}
)

// lighten lightens a color without going over 255 (an overflowing uint8 starts again from zero).
func lighten(c color.RGBA, by uint8) color.RGBA {
	add := func(v uint8) uint8 { return uint8(min(int(v)+int(by), 255)) }
	return color.RGBA{add(c.R), add(c.G), add(c.B), 255}
}

func ridges(dark color.RGBA, base float64, seed float64, n int) []ridge {
	out := make([]ridge, n)
	for i := range n {
		f := float64(i) / float64(n)
		out[i] = ridge{
			color:     mix(lighten(dark, 70), dark, f),
			base:      base + 0.12*f,
			amplitude: 0.10 - 0.03*f,
			freq:      1.2 + seed*0.3 + f,
			phase:     seed*1.9 + f*2.3,
		}
	}
	return out
}

func specs() []photoSpec {
	g9 := domain.TechnicalData{Camera: "Panasonic Lumix G9", Lens: "Leica DG 12-60 mm f/2.8-4", FocalMM: 25, Aperture: 8, Shutter: "1/250", ISO: 200}
	tele := domain.TechnicalData{Camera: "Panasonic Lumix G9", Lens: "Lumix G Vario 100-300 mm", FocalMM: 200, Aperture: 5.6, Shutter: "1/500", ISO: 400}
	night := domain.TechnicalData{Camera: "Panasonic Lumix G9", Lens: "Leica DG 12-60 mm f/2.8-4", FocalMM: 12, Aperture: 2.8, Shutter: "15", ISO: 1600}
	mountain := color.RGBA{30, 40, 60, 255}
	forest := color.RGBA{20, 50, 35, 255}
	rock := color.RGBA{60, 45, 50, 255}
	return []photoSpec{
		{"dawn-on-the-ridges", "Dawn on the ridges", "The first light touches the peaks, *just before* sunrise.", "alps", []string{"Mountain", "Dawn"}, true, 3, 2, scene{dawnTop, dawnBottom, sunWarm, 0.7, 0.55, 0.05, ridges(mountain, 0.55, 1, 3), false}, g9, 2},
		{"mirror-lake", "Mirror lake", "Not a breath of wind: the lake mirrors the whole mountain.", "alps", []string{"Mountain", "Lake"}, true, 3, 2, scene{dayTop, dayBottom, sunPale, 0.25, 0.2, 0.04, ridges(mountain, 0.4, 2, 2), true}, g9, 5},
		{"morning-mist", "Morning mist", "The valley disappears under the mist.", "alps", []string{"Mountain", "Mist"}, false, 2, 3, scene{fogTop, fogBottom, sunPale, 0.5, 0.3, 0.06, ridges(color.RGBA{110, 115, 120, 255}, 0.5, 3, 4), false}, tele, 9},
		{"mountain-hut", "The hut", "Last stop before the pass.", "alps", []string{"Mountain", "Summer"}, false, 3, 2, scene{dayTop, dayBottom, sunPale, 0.8, 0.15, 0.035, ridges(rock, 0.5, 4, 3), false}, g9, 12},
		{"winter-pass", "Winter pass", "", "alps", []string{"Mountain", "Winter"}, true, 16, 9, scene{fogTop, color.RGBA{240, 244, 248, 255}, sunPale, 0.3, 0.25, 0.03, ridges(color.RGBA{150, 160, 175, 255}, 0.55, 5, 3), false}, tele, 20},
		{"stars-over-the-glacier", "Stars over the glacier", "15-second exposure, moonless night.", "alps", []string{"Mountain", "Night"}, false, 2, 3, scene{nightTop, nightBottom, sunPale, 0.3, 0.2, 0.012, ridges(color.RGBA{10, 15, 30, 255}, 0.6, 6, 2), false}, night, 25},
		{"low-tide", "Low tide", "The wet sand keeps the color of the sky.", "coast", []string{"Sea", "Dusk"}, true, 3, 2, scene{duskTop, duskBottom, sunWarm, 0.5, 0.5, 0.07, nil, true}, g9, 3},
		{"lighthouse", "The lighthouse", "", "coast", []string{"Sea", "Night"}, false, 2, 3, scene{nightTop, duskBottom, sunWarm, 0.6, 0.35, 0.02, ridges(rock, 0.7, 7, 1), true}, night, 7},
		{"cliffs", "Cliffs", "The chalk cliffs at sunset.", "coast", []string{"Sea", "Dusk"}, false, 3, 2, scene{duskTop, duskBottom, sunWarm, 0.2, 0.45, 0.05, ridges(color.RGBA{200, 190, 170, 255}, 0.5, 8, 2), true}, g9, 15},
		{"horizon", "Horizon", "", "coast", []string{"Sea", "Minimalism"}, false, 16, 9, scene{dayTop, dayBottom, sunPale, 0.5, 0.3, 0.025, nil, true}, tele, 18},
		{"surf", "Surf", "", "coast", []string{"Sea", "Winter"}, false, 1, 1, scene{fogTop, color.RGBA{120, 140, 160, 255}, sunPale, 0.5, 0.2, 0.05, nil, true}, tele, 30},
		{"sea-spray", "Sea spray", "February storm on the pier.", "coast", []string{"Sea", "Mist"}, false, 3, 2, scene{color.RGBA{90, 100, 110, 255}, fogBottom, sunPale, 0.4, 0.25, 0.03, ridges(rock, 0.72, 9, 1), true}, tele, 33},
		{"undergrowth", "Undergrowth", "", "forests", []string{"Forest", "Autumn"}, true, 2, 3, scene{color.RGBA{90, 120, 60, 255}, color.RGBA{230, 200, 120, 255}, sunWarm, 0.5, 0.15, 0.05, ridges(forest, 0.45, 10, 4), false}, g9, 4},
		{"clearing", "Clearing", "A ray of light through the beeches.", "forests", []string{"Forest", "Summer"}, false, 3, 2, scene{dayTop, color.RGBA{220, 240, 200, 255}, sunWarm, 0.45, 0.3, 0.06, ridges(forest, 0.5, 11, 3), false}, g9, 11},
		{"forest-in-the-mist", "Forest in the mist", "", "forests", []string{"Forest", "Mist"}, false, 3, 2, scene{fogTop, fogBottom, sunPale, 0.6, 0.2, 0.05, ridges(color.RGBA{80, 100, 90, 255}, 0.45, 12, 4), false}, tele, 22},
		{"first-frost", "First frost", "", "forests", []string{"Forest", "Winter"}, false, 1, 1, scene{color.RGBA{150, 170, 200, 255}, color.RGBA{235, 240, 248, 255}, sunPale, 0.3, 0.3, 0.04, ridges(color.RGBA{60, 80, 90, 255}, 0.55, 13, 3), false}, g9, 40},
		{"autumn-lake", "Autumn lake", "The larches turn yellow around the lake.", "forests,alps", []string{"Forest", "Lake", "Autumn"}, false, 3, 2, scene{dayTop, color.RGBA{240, 210, 150, 255}, sunWarm, 0.7, 0.2, 0.04, ridges(color.RGBA{120, 80, 30, 255}, 0.42, 14, 2), true}, g9, 45},
		{"city-at-dusk", "City at dusk", "The rooftops of the city at blue hour.", "", []string{"City", "Dusk"}, true, 3, 2, scene{color.RGBA{30, 40, 90, 255}, color.RGBA{230, 130, 100, 255}, sunWarm, 0.3, 0.6, 0.04, []ridge{{color.RGBA{25, 25, 35, 255}, 0.7, 0.05, 9, 0}}, false}, g9, 6},
		{"bridge-at-night", "Bridge at night", "", "", []string{"City", "Night"}, false, 16, 9, scene{nightTop, color.RGBA{70, 50, 90, 255}, sunWarm, 0.8, 0.25, 0.015, []ridge{{color.RGBA{15, 15, 25, 255}, 0.6, 0.02, 3, 1}}, true}, night, 14},
		{"dune", "Dune", "A single line, sand and sky.", "", []string{"Minimalism", "Summer"}, false, 2, 3, scene{dayTop, color.RGBA{250, 230, 200, 255}, sunPale, 0.7, 0.15, 0.03, []ridge{{color.RGBA{220, 170, 110, 255}, 0.6, 0.12, 0.7, 2}}, false}, g9, 50},
	}
}

// Seed fills the portfolio if it has no published photo yet. Otherwise it returns false and does
// nothing: real content is never overwritten.
func Seed(ctx context.Context, d Deps, p domain.Portfolio) (bool, error) {
	now := d.Clock.Now()
	c := content{
		// The texts are in English, so the interface is too (F-55).
		settings: domain.PortfolioSettings{
			Locale:    domain.LocaleEnglish,
			Tagline:   "Ridges, coasts and forests: landscapes drawn by the program for the demo.",
			AboutMD:   "# A demo gallery\n\nThis portfolio shows what Graphorama can do. The images are landscapes drawn by the program: no real photo is published.\n\n## Prints\n\nEvery print is made to order, from the original file, never from the online version.\n\n## This site\n\nIt runs on free software. No trackers, no ads. Online images are reduced; the originals stay offline.",
			ContactMD: "# Write to me.\n\nA question about a print, a format that is not listed, an exhibition: write to the address given by the photographer.\n\nTo follow new series without a social network, subscribe to the [RSS feed](/feed.xml).",
		},
		series: []seriesInput{
			{"alps", "Alps", "Ridges, lakes and huts, from dawn to night."},
			{"coast", "Coast", "The sea at low tide, in all weathers."},
			{"forests", "Forests", "Undergrowth and clearings through the seasons."},
		},
		products: []productInput{
			{domain.ProductPrint, "A4 print, matte paper", 4000},
			{domain.ProductPrint, "A3 print, matte paper", 6500},
			{domain.ProductObject, "Mug", 1800},
		},
	}
	for i, s := range specs() {
		width, height := 2400, 2400*s.h/s.w
		if s.h > s.w {
			height, width = 2400, 2400*s.w/s.h
		}
		taken := now.AddDate(0, 0, -s.daysAgo).Truncate(time.Hour)
		// “forests,alps”: the photo is in two series (F-10).
		first, others, _ := strings.Cut(s.series, ",")
		var rest []string
		if others != "" {
			rest = strings.Split(others, ",")
		}
		c.photos = append(c.photos, photoInput{
			slug: s.slug, title: s.title, caption: s.caption, series: seriesList(first, rest), tags: s.tags, featured: s.featured,
			tech: s.tech, takenAt: &taken, width: width, height: height,
			forSale: i%3 != 2, // two photos out of three are for sale
			render:  func(w, h int) ([]byte, error) { return encode(s.scene.render(w, h)) },
		})
	}
	return seedContent(ctx, d, p, c)
}

// content describes a complete demo set, wherever the images come from.
type content struct {
	settings domain.PortfolioSettings // only fills the empty fields of the portfolio
	series   []seriesInput
	products []productInput
	photos   []photoInput
}

type seriesInput struct{ slug, title, desc string }

type productInput struct {
	kind  domain.ProductKind
	label string
	price int // in cents
}

type photoInput struct {
	slug, title, caption string
	series               []string // first series, then the others (F-10)
	tags                 []string
	featured, forSale    bool
	tech                 domain.TechnicalData
	takenAt              *time.Time
	width, height        int
	// render produces the web JPEG of the requested size, without metadata.
	render func(w, h int) ([]byte, error)
}

func seedContent(ctx context.Context, d Deps, p domain.Portfolio, c content) (bool, error) {
	existing, err := d.Photos.ListPublished(ctx, p.ID, app.PhotoFilter{Limit: 1})
	if err != nil {
		return false, err
	}
	if len(existing) > 0 {
		return false, nil
	}
	now := d.Clock.Now()

	settings := p.Settings
	if c.settings.Locale != "" {
		settings.Locale = c.settings.Locale
	}
	if settings.Tagline == "" {
		settings.Tagline = c.settings.Tagline
	}
	if settings.AboutMD == "" {
		settings.AboutMD = c.settings.AboutMD
	}
	if settings.ContactMD == "" {
		settings.ContactMD = c.settings.ContactMD
	}
	if err := d.Portfolios.SaveSettings(ctx, p.ID, settings); err != nil {
		return false, err
	}

	seriesIDs := map[string]domain.SeriesID{}
	for i, s := range c.series {
		id := domain.SeriesID(d.IDs.NewID())
		series, err := domain.NewSeries(domain.Series{ID: id, PortfolioID: p.ID, Slug: s.slug, Title: s.title, DescriptionMD: s.desc, Position: i})
		if err != nil {
			return false, err
		}
		if err := d.Series.Save(ctx, series); err != nil {
			return false, err
		}
		seriesIDs[s.slug] = id
	}

	var productIDs []domain.ProductID
	var prices []int
	var forSale []domain.PhotoID
	for _, pr := range c.products {
		prod := domain.Product{ID: domain.ProductID(d.IDs.NewID()), PortfolioID: p.ID, Kind: pr.kind, Label: pr.label, Provider: "manual", PriceCents: pr.price, Currency: "EUR", Active: true}
		if err := d.Products.Save(ctx, prod); err != nil {
			return false, err
		}
		productIDs = append(productIDs, prod.ID)
		prices = append(prices, prod.PriceCents)
	}

	tagIDs := map[string]domain.TagID{}
	position := map[string]int{}
	for i, s := range c.photos {
		id := domain.PhotoID(d.IDs.NewID())
		prefix := fmt.Sprintf("%s/demo/%s", p.ID, id)
		photo := domain.Photo{
			ID: id, PortfolioID: p.ID, SourceHash: "demo-" + s.slug, Slug: s.slug, Title: s.title, CaptionMD: s.caption,
			Technical: s.tech, TakenAt: s.takenAt, Width: s.width, Height: s.height, WebKeyPrefix: prefix, Status: domain.PhotoPublished,
			Featured: s.featured, CreatedAt: now.Add(-time.Duration(i) * time.Minute), UpdatedAt: now,
		}
		for _, slug := range s.series {
			sid, ok := seriesIDs[slug]
			if !ok {
				return false, fmt.Errorf("photo %s: unknown series %q", s.slug, slug)
			}
			photo.Series = append(photo.Series, domain.SeriesMembership{SeriesID: sid, Position: position[slug]})
			position[slug]++
		}
		if photo, err = domain.NewPhoto(photo); err != nil {
			return false, fmt.Errorf("photo %s: %w", s.slug, err)
		}
		var largest []byte
		for _, w := range photo.WebSizes() {
			body, err := s.render(w, photo.HeightFor(w))
			if err != nil {
				return false, fmt.Errorf("photo %s: %w", s.slug, err)
			}
			if err := d.Files.Put(ctx, domain.WebKey(prefix, w), body, app.PutOptions{ContentType: "image/jpeg", CacheControl: "public, max-age=31536000, immutable"}); err != nil {
				return false, err
			}
			largest = body
		}
		if s.forSale && d.PrintFiles != nil && len(productIDs) > 0 {
			// Demo: the largest web size stands in for the print file.
			photo.PrintKey = fmt.Sprintf("%s/%s/print.jpg", p.ID, id)
			if err := d.PrintFiles.Put(ctx, photo.PrintKey, largest, app.PutOptions{ContentType: "image/jpeg"}); err != nil {
				return false, err
			}
		}
		if err := d.Photos.Save(ctx, photo); err != nil {
			return false, err
		}
		var tags []domain.TagID
		for _, label := range s.tags {
			tid, ok := tagIDs[label]
			if !ok {
				tag, err := domain.NewTag(domain.TagID(d.IDs.NewID()), p.ID, label)
				if err != nil {
					return false, err
				}
				if err := d.Tags.Save(ctx, tag); err != nil {
					return false, err
				}
				tid, tagIDs[label] = tag.ID, tag.ID
			}
			tags = append(tags, tid)
		}
		if err := d.Photos.SetTags(ctx, p.ID, id, tags); err != nil {
			return false, err
		}
		if s.forSale && len(productIDs) > 0 {
			if err := d.Photos.SetProducts(ctx, p.ID, id, productIDs); err != nil {
				return false, err
			}
			forSale = append(forSale, id)
		}
	}
	if d.Orders != nil {
		if err := d.seedOrders(ctx, p, forSale, productIDs, prices); err != nil {
			return false, err
		}
	}
	return true, nil
}

// demoOrders are made-up orders: customer, status, age in days.
var demoOrders = []struct {
	name, city, postal string
	status             domain.OrderStatus
	daysAgo            int
}{
	{"Lou P.", "Nantes", "44000", domain.OrderCancelled, 30},
	{"Sami K.", "Lyon", "69003", domain.OrderShipped, 25},
	{"Association Cap Nord", "Brest", "29200", domain.OrderShipped, 17},
	{"Jules M.", "Lille", "59000", domain.OrderSentToLab, 10},
	{"Camille R.", "Rennes", "35000", domain.OrderPaid, 7},
}

func (d Deps) seedOrders(ctx context.Context, p domain.Portfolio, photos []domain.PhotoID, products []domain.ProductID, prices []int) error {
	if len(photos) == 0 || len(products) == 0 {
		return nil
	}
	now := d.Clock.Now().UTC()
	for i, c := range demoOrders {
		created := now.Add(-time.Duration(c.daysAgo) * 24 * time.Hour)
		ph, pr := photos[i%len(photos)], products[i%len(products)]
		photo, _ := d.Photos.FindByID(ctx, p.ID, ph)
		product, _ := d.Products.FindByID(ctx, p.ID, pr)
		item := domain.OrderItem{PhotoID: ph, ProductID: pr, Quantity: 1 + i%2, UnitAmountCents: prices[i%len(prices)],
			PhotoTitle: photo.Title, ProductLabel: product.Label}
		o := domain.Order{ID: domain.OrderID(d.IDs.NewID()), PortfolioID: p.ID, Items: []domain.OrderItem{item}, Currency: "EUR", Status: domain.OrderPaid, PaymentProvider: "demo", PaymentRef: fmt.Sprintf("demo-%s-%d", p.ID, i),
			CustomerName: c.name, CustomerEmail: "client@example.com", CreatedAt: created,
			Shipping: domain.Address{Name: c.name, Line1: "1 Example Street", PostalCode: c.postal, City: c.city, Country: "France"}}
		o.AmountCents = item.UnitAmountCents * item.Quantity
		// Made-up orders: no email to send.
		o.AdminNotifiedAt, o.CustomerNotifiedAt = &created, &created
		var err error
		switch c.status {
		case domain.OrderSentToLab:
			o, err = o.MoveTo(domain.OrderSentToLab, created.Add(20*time.Hour))
		case domain.OrderShipped:
			if o, err = o.MoveTo(domain.OrderSentToLab, created.Add(20*time.Hour)); err == nil {
				o, err = o.MoveTo(domain.OrderShipped, created.Add(5*24*time.Hour))
			}
		case domain.OrderCancelled:
			o, err = o.MoveTo(domain.OrderCancelled, created.Add(2*time.Hour))
		}
		if err != nil {
			return err
		}
		if _, err := d.Orders.Create(ctx, o); err != nil {
			return fmt.Errorf("demo order: %w", err)
		}
	}
	return nil
}
