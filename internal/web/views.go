package web

import (
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// View models (F-64): templates only receive these structures, ready to display.

type LogoView struct {
	URL           string
	Width, Height int
	// Size is small, medium or large.
	Size string
}

type PortfolioView struct {
	// Locale is the language of the interface (F-55).
	Locale domain.Locale
	Name   string
	// Owner and Kind split the name shown in the header: “Lou Martin · Photographs”.
	Owner string
	Kind  string
	// HasSeries: at least one series has a published photo, so the “Series” menu leads somewhere.
	HasSeries bool
	// HasBooks: at least one book is shown (F-44).
	HasBooks   bool
	HasAbout   bool
	HasContact bool
	// HasFriends: the list of friendly sites is not empty (F-92).
	HasFriends bool
	Tagline    string
	// Intro is the presentation of the home page; empty: a sentence made from the series.
	Intro string
	// Logo replaces the name at the top of the site (F-67); nil: the name is written.
	Logo *LogoView
	// Icon is the picture of the browser tab and of the home screen of a phone (F-67); nil: the
	// icon of the theme.
	Icon          *LogoView
	GalleryLayout string
	PhotoLayout   string
	Year          int
	// ThemeName is the theme of the portfolio; StyleURL its stylesheet (overridden tokens and
	// custom CSS), empty if it has none (F-62).
	ThemeName string
	StyleURL  string
	// Fonts are the font files to load early.
	Fonts []string
	// HasCart shows the “Cart” link of the menu (online sales open, Q-03).
	HasCart bool
}

type Link struct {
	URL   string
	Label string
}

// With returns the URL of the link with an extra query parameter without a value (“fullscreen”).
func (l Link) With(param string) string {
	if strings.Contains(l.URL, "?") {
		return l.URL + "&" + param
	}
	return l.URL + "?" + param
}

// ImageView describes a responsive image (F-06).
type ImageView struct {
	Src    string
	Srcset string
	Sizes  string
	Width  int
	Height int
	Alt    string
	// Eager disables lazy loading for the first visible images.
	Eager bool
}

type PhotoCard struct {
	URL   string
	Title string
	// Meta is shown to the right of the title: series, or year of the shot.
	Meta  string
	Image ImageView
}

type SeriesCard struct {
	URL    string
	Title  string
	Number string // roman numeral: I, II…
	Intro  string
	Count  string
	Cover  *ImageView
}

// SlideView is a photo of the home page carousel.
type SlideView struct {
	URL   string
	Title string
	Meta  string
	Image ImageView
}

type TechItem struct {
	Label string
	Value string
}

type ProductView struct {
	ID    string
	Label string
	Price string
	// PriceCents serves the total shown next to the button (optional JavaScript).
	PriceCents int
	// Online reports whether this format can be ordered online (price of at least €0.50).
	Online bool
	// Edition describes a limited size (F-71): “Limited edition of 30 prints · signed · 12 left”;
	// empty for a free size.
	Edition string
	// Shipping gives the shipping costs of one copy; empty: none. ShippingExtra: they come on top of
	// the price (F-80).
	Shipping      string
	ShippingExtra bool
	// Limited: an order holds one copy.
	Limited bool
	// Checked is the format chosen by default: the first orderable one.
	Checked bool
}

type HomeView struct {
	Slides      []SlideView
	Recent      []PhotoCard
	Series      []SeriesCard
	SeriesCount string
	// DefaultIntro replaces a presentation that was not written.
	DefaultIntro string
	// SeriesURL leads to the first series (“Browse the series”).
	SeriesURL string
}

type SeriesView struct {
	Title       string
	Number      string
	Years       string
	Description template.HTML
	Count       string
	// Layout is “grid” or “masonry”: portfolio setting, or visitor's choice.
	Layout     string
	GridURL    string
	MasonryURL string
	Photos     []PhotoCard
	Prev       *Link
	Next       *Link
	// Books are the books of the series (F-79). BookLink announces them at the top of the page; nil: none.
	Books    []SeriesBook
	BookLink *Link
}

// SeriesBook is a book offered on the page of its series.
type SeriesBook struct {
	URL, Title, Format string
	// Price is empty for a book that is only shown.
	Price string
	// CanBuy: the book can be ordered online.
	CanBuy bool
	Image  ImageView
}

type PhotoView struct {
	Title   string
	Caption template.HTML
	Date    string
	DateISO string
	Year    string
	Image   ImageView
	// Full is the largest web size, for full screen.
	Full string
	// Author is the name of the artist (F-76); empty if the portfolio has none.
	Author string
	// Series is the series being browsed; AllSeries all the series of the photo (F-10).
	Series    *Link
	AllSeries []Link
	Position  string // “2 / 4 in Winter coast”
	Tags      []Link
	Tech      []TechItem
	Products  []ProductView
	Prev      *Link
	Next      *Link
	Related   []PhotoCard
	// CanSell is true when a payment method is configured and at least one format can be ordered
	// online (capability, SPEC §6).
	CanSell bool
	// SoldOut: the sales are open, but no print of the photo is left.
	SoldOut bool
	// Slug identifies the photo in the order form.
	Slug string
	// PaymentBy names the payment provider (“Stripe”).
	PaymentBy string
	// MaxQuantity is the maximum quantity of an order.
	MaxQuantity int
	// PurchaseError explains why the order could not be opened.
	PurchaseError string
	// CartNotice confirms the addition to the cart.
	CartNotice string
}

// ---- Conversion -------------------------------------------------------------------------

const (
	gridSizes  = "(min-width: 72rem) 22rem, (min-width: 40rem) 45vw, 100vw"
	photoSizes = "(min-width: 80rem) 72rem, 100vw"
)

func (s *server) image(p domain.Photo, sizes string, preferred int, eager bool) (ImageView, error) {
	widths := p.WebSizes()
	var srcset []string
	src := ""
	for _, w := range widths {
		u, err := s.opts.Images.PublicURL(domain.WebKey(p.WebKeyPrefix, w))
		if err != nil {
			return ImageView{}, err
		}
		srcset = append(srcset, fmt.Sprintf("%s %dw", u, w))
		if src == "" || w <= preferred {
			src = u
		}
	}
	main := widths[0]
	for _, w := range widths {
		if w <= preferred {
			main = w
		}
	}
	return ImageView{
		Src: src, Srcset: strings.Join(srcset, ", "), Sizes: sizes,
		Width: p.DisplayWidth(main), Height: p.HeightFor(main), Alt: p.AltText(), Eager: eager,
	}, nil
}

// cards converts a list of photos; the first eager images are not deferred. meta returns the text
// shown to the right of a thumbnail's title. inSeries is the series being browsed (slug), or "":
// the links pass it on to photos in several series (F-10).
func (s *server) cards(photos []domain.Photo, eager int, meta func(domain.Photo) string, inSeries string) ([]PhotoCard, error) {
	out := make([]PhotoCard, 0, len(photos))
	for i, p := range photos {
		img, err := s.image(p, gridSizes, 480, i < eager)
		if err != nil {
			return nil, err
		}
		card := PhotoCard{URL: s.path(photoURLIn(p, inSeries)), Title: p.Title, Image: img}
		if meta != nil {
			card.Meta = meta(p)
		}
		out = append(out, card)
	}
	return out, nil
}

// photoYear returns the year a photo was taken (or published).
func photoYear(p domain.Photo) string { return strconv.Itoa(p.DisplayDate().Year()) }

// yearRange returns “2025” or “2025–2026” for a list of photos.
func yearRange(photos []domain.Photo) string {
	if len(photos) == 0 {
		return ""
	}
	lo, hi := photos[0].DisplayDate().Year(), photos[0].DisplayDate().Year()
	for _, p := range photos[1:] {
		y := p.DisplayDate().Year()
		lo, hi = min(lo, y), max(hi, y)
	}
	if lo == hi {
		return strconv.Itoa(lo)
	}
	return strconv.Itoa(lo) + "\u2013" + strconv.Itoa(hi)
}

// roman writes a series rank in roman numerals (1 → I, 4 → IV).
func roman(n int) string {
	if n <= 0 || n >= 4000 {
		return strconv.Itoa(n)
	}
	values := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	symbols := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range values {
		for n >= v {
			b.WriteString(symbols[i])
			n -= v
		}
	}
	return b.String()
}

func (s *server) seriesCards(tr *translator, series []app.SeriesSummary) ([]SeriesCard, error) {
	out := make([]SeriesCard, 0, len(series))
	for i, ss := range series {
		card := SeriesCard{
			URL: s.path(seriesURL(ss.Series.Slug)), Title: ss.Series.Title, Number: roman(i + 1),
			Intro: s.summary(ss.Series.DescriptionMD), Count: photoCount(tr, ss.Count),
		}
		if ss.Cover != nil {
			img, err := s.image(*ss.Cover, gridSizes, 480, false)
			if err != nil {
				return nil, err
			}
			img.Alt = "" // decorative: the series title follows
			card.Cover = &img
		}
		out = append(out, card)
	}
	return out, nil
}

func (s *server) markdown(source string) (template.HTML, error) {
	if strings.TrimSpace(source) == "" || s.opts.Markdown == nil {
		return "", nil
	}
	html, err := s.opts.Markdown.ToHTML(source)
	// The Markdown rendering escapes raw HTML and removes dangerous links (markdown adapter).
	return template.HTML(html), err //nolint:gosec // HTML produced by the safe Markdown adapter
}

func photoURL(slug string) string { return "/photos/" + slug }

// photoURLIn returns the URL of a photo browsed in the series seriesSlug. The “series” parameter is
// only added if the photo is in several series: the other URLs do not change, and the page knows
// which series to follow for its arrows (F-10).
func photoURLIn(p domain.Photo, seriesSlug string) string {
	if seriesSlug == "" || len(p.Series) < 2 {
		return photoURL(p.Slug)
	}
	return photoURL(p.Slug) + "?" + url.Values{"series": {seriesSlug}}.Encode()
}

// firstSeries returns the first series of the photo, or "".
func firstSeries(p domain.Photo) domain.SeriesID {
	if len(p.Series) == 0 {
		return ""
	}
	return p.Series[0].SeriesID
}
func seriesURL(slug string) string { return "/series/" + slug }

func photoCount(tr *translator, n int) string { return tr.N("%d photograph|%d photographs", n) }

func techItems(tr *translator, t domain.TechnicalData) []TechItem {
	var out []TechItem
	add := func(label, value string) {
		if value != "" {
			out = append(out, TechItem{label, value})
		}
	}
	add(tr.T("Camera"), t.Camera)
	add(tr.T("Lens"), t.Lens)
	if t.FocalMM > 0 {
		add(tr.T("Focal length"), tr.Number(t.FocalMM)+" mm")
	}
	if t.Aperture > 0 {
		add(tr.T("Aperture"), "f/"+tr.Number(t.Aperture))
	}
	if t.Shutter != "" {
		add(tr.T("Shutter speed"), t.Shutter+" s")
	}
	if t.ISO > 0 {
		add(tr.T("Sensitivity"), "ISO "+strconv.Itoa(t.ISO))
	}
	return out
}
