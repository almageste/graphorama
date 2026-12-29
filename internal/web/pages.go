package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// eagerImages is the number of images of a grid loaded without waiting (top of the page).
const eagerImages = 3

func (s *server) home(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	tr := s.tr(p)
	page, err := app.ShowHome{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	titles := map[domain.SeriesID]string{}
	for _, ss := range page.Series {
		titles[ss.Series.ID] = ss.Series.Title
	}
	seriesOf := func(ph domain.Photo) string {
		if t := titles[firstSeries(ph)]; t != "" {
			return t
		}
		return photoYear(ph)
	}
	view := HomeView{SeriesCount: tr.N("%d series|%d series", len(page.Series)), DefaultIntro: defaultIntro(tr, len(page.Series))}
	if len(page.Series) > 0 {
		view.SeriesURL = s.path(seriesURL(page.Series[0].Series.Slug))
	}
	for i, ph := range page.Featured {
		img, err := s.image(ph, "(min-width: 85rem) 80rem, 100vw", 2000, i == 0)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		meta := photoYear(ph)
		if t := titles[firstSeries(ph)]; t != "" {
			meta = t + ", " + meta
		}
		view.Slides = append(view.Slides, SlideView{URL: s.path(photoURL(ph.Slug)), Title: ph.Title, Meta: meta, Image: img})
	}
	if view.Recent, err = s.cards(page.Recent, 0, seriesOf, ""); err == nil {
		view.Series, err = s.seriesCards(tr, page.Series)
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.newPage(p, "", p.Settings.Tagline)
	data.Body = view
	var cover *domain.Photo
	if len(page.Featured) > 0 {
		cover = &page.Featured[0]
	}
	s.withOpenGraph(r, &data, p, cover)
	if data.OG != nil {
		data.OG.Type = "website"
	}
	s.render(w, r, http.StatusOK, "home", data)
}

// firstSeries serves /series: the “Series” menu leads to the first published series.
func (s *server) firstSeries(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	first, err := app.FirstSeries{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID)
	if errors.Is(err, app.ErrSeriesNotFound) {
		s.notFound(w, r, p)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.redirect(w, r, seriesURL(first.Slug), http.StatusFound)
}

// layoutParam translates the visitor's layout choice (?view=grid|masonry).
var layoutParam = map[string]domain.GalleryLayout{"grid": domain.LayoutGrid, "masonry": domain.LayoutMasonry}

func (s *server) series(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	page, err := app.ShowSeries{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID, r.PathValue("slug"))
	if errors.Is(err, app.ErrSeriesNotFound) {
		s.notFound(w, r, p)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	layout := p.Settings.GalleryLayout
	if v := r.URL.Query().Get("view"); v != "" {
		l, ok := layoutParam[v]
		if !ok {
			s.notFound(w, r, p)
			return
		}
		layout = l
	}
	base := seriesURL(page.Series.Slug)
	view := SeriesView{
		Title: page.Series.Title, Number: roman(page.Number), Years: yearRange(page.Photos),
		Count: photoCount(s.tr(p), len(page.Photos)), Layout: string(layout),
		GridURL: s.path(base + "?view=grid"), MasonryURL: s.path(base + "?view=masonry"),
	}
	if page.Prev != nil {
		view.Prev = &Link{URL: s.path(seriesURL(page.Prev.Slug)), Label: page.Prev.Title}
	}
	if page.Next != nil {
		view.Next = &Link{URL: s.path(seriesURL(page.Next.Slug)), Label: page.Next.Title}
	}
	if view.Description, err = s.markdown(page.Series.DescriptionMD); err == nil {
		view.Photos, err = s.cards(page.Photos, eagerImages, photoYear, page.Series.Slug)
	}
	if err == nil {
		view.Books, view.BookLink, err = s.seriesBooks(r.Context(), p, page.Books)
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.newPage(p, page.Series.Title, page.Series.DescriptionMD)
	data.Body = view
	data.Nav = "series"
	data.BodyClass = "layout-" + string(layout)
	s.withOpenGraph(r, &data, p, &page.Photos[0])
	data.OG.Type = "website"
	data.OG.URL = s.baseURL(p) + base
	data.Canonical = data.OG.URL
	s.render(w, r, http.StatusOK, "series", data)
}

func (s *server) photo(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	page, err := app.ShowPhoto{Gallery: s.opts.Gallery}.Execute(r.Context(), p.ID, r.PathValue("slug"), r.URL.Query().Get("series"))
	if errors.Is(err, app.ErrPhotoNotFound) {
		s.notFound(w, r, p)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ph, tr := page.Photo, s.tr(p)
	view := PhotoView{
		Title:         ph.Title,
		Date:          tr.Date(ph.DisplayDate()),
		DateISO:       ph.DisplayDate().Format("2006-01-02"),
		Year:          photoYear(ph),
		Tech:          techItems(tr, ph.Technical),
		Slug:          ph.Slug,
		PurchaseError: purchaseError(tr, r.URL.Query().Get("purchase")),
		CartNotice:    cartNotice(tr, r.URL.Query().Get("cart")),
		PaymentBy:     s.opts.PaymentBy,
		MaxQuantity:   domain.MaxOrderQuantity,
	}
	if view.Image, err = s.image(ph, photoSizes, 1200, true); err != nil {
		s.serverError(w, r, err)
		return
	}
	sizes := ph.WebSizes()
	if view.Full, err = s.opts.Images.PublicURL(domain.WebKey(ph.WebKeyPrefix, sizes[len(sizes)-1])); err != nil {
		s.serverError(w, r, err)
		return
	}
	if view.Caption, err = s.markdown(ph.CaptionMD); err != nil {
		s.serverError(w, r, err)
		return
	}
	if page.Author != nil {
		view.Author = page.Author.Name
	}
	inSeries := ""
	if page.Series != nil {
		inSeries = page.Series.Slug
		view.Series = &Link{URL: s.path(seriesURL(page.Series.Slug)), Label: page.Series.Title}
		view.Position = tr.T("%d / %d in %s", page.Position, page.Total, page.Series.Title)
	}
	for _, ss := range page.AllSeries {
		view.AllSeries = append(view.AllSeries, Link{URL: s.path(seriesURL(ss.Slug)), Label: ss.Title})
	}
	for _, t := range page.Tags {
		view.Tags = append(view.Tags, Link{URL: s.path(tagURL(t.Slug)), Label: t.Label})
	}
	online := len(page.Products) > 0 && s.canSell(r.Context(), p.ID)
	stock := func(e domain.EditionRegister) app.Stock {
		return app.Stock{Left: e.Left(false), Available: e.Left(false)}
	}
	if len(page.Editions) > 0 && online {
		stock = s.opts.Checkout.Stock(r.Context(), p.ID)
	}
	var shipping app.Shipping
	if online {
		if shipping, err = s.opts.Checkout.ShippingRates(r.Context(), p.ID); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	for _, pr := range page.Products {
		view.Products = append(view.Products, ProductView{ID: string(pr.ID), Label: pr.Label, Price: tr.Price(pr.PriceCents, pr.Currency),
			PriceCents: pr.PriceCents, Online: online && pr.SoldOnline()})
		if last := &view.Products[len(view.Products)-1]; last.Online {
			last.Shipping, last.ShippingExtra = shippingOfOne(tr, shipping, pr)
		}
		if e, ok := page.Editions[pr.ID]; ok {
			last := &view.Products[len(view.Products)-1]
			st := stock(e)
			last.Edition, last.Limited = editionText(tr, e, st), true
			if e.ClosedAt != nil || st.Left == 0 {
				last.Online, view.SoldOut = false, online
			}
		}
		if last := &view.Products[len(view.Products)-1]; last.Online && !view.CanSell {
			last.Checked, view.CanSell = true, true
		}
	}
	if page.Prev != nil {
		view.Prev = &Link{URL: s.path(photoURLIn(*page.Prev, inSeries)), Label: page.Prev.Title}
	}
	if page.Next != nil {
		view.Next = &Link{URL: s.path(photoURLIn(*page.Next, inSeries)), Label: page.Next.Title}
	}
	if view.Related, err = s.cards(page.Related, 0, nil, inSeries); err != nil {
		s.serverError(w, r, err)
		return
	}
	data := s.newPage(p, ph.Title, ph.CaptionMD)
	data.Body = view
	if page.Series != nil {
		data.Nav = "series"
	}
	s.withOpenGraph(r, &data, p, &ph)
	data.BodyClass = "page-photo photo-" + string(p.Settings.PhotoLayout)
	s.render(w, r, http.StatusOK, "photo", data)
}

// editionText describes a limited size to the visitors (F-71).
func editionText(tr *translator, e domain.EditionRegister, st app.Stock) string {
	parts := []string{tr.N("Limited edition of %d print|Limited edition of %d prints", e.Size)}
	if e.Signed {
		parts = append(parts, tr.N("signed|signed", e.Size))
	}
	switch {
	case st.Left == 0:
		parts = append(parts, tr.T("sold out"))
	case e.ClosedAt != nil:
		parts = append(parts, tr.T("sale ended"))
	case st.Available == 0:
		parts = append(parts, tr.N("last print being purchased|last prints being purchased", st.Left))
	default:
		parts = append(parts, tr.N("%d left|%d left", st.Available))
	}
	return strings.Join(parts, " · ")
}

// soldEdition tells the buyer which print of a limited edition they bought (F-72); empty for a free
// size.
func soldEdition(tr *translator, e *domain.OrderEdition) string {
	switch {
	case e == nil:
		return ""
	case e.Number == 0:
		return tr.T("This limited edition sold out before your payment was confirmed: the photographer will contact you to refund this print.")
	}
	return tr.T("Limited edition, no. %d of %d", e.Number, e.Size)
}

func (s *server) notFound(w http.ResponseWriter, r *http.Request, p domain.Portfolio) {
	s.message(w, r, http.StatusNotFound, &p, "Page not found", "This page does not exist or is no longer published.")
}

// defaultIntro is the presentation of a site that has not written its own.
func defaultIntro(tr *translator, series int) string {
	return tr.N("%d series, growing with each outing.|%d series, growing with each outing.", series)
}

// shippingOfOne announces the shipping costs of one copy next to its price; empty: none. extra: they
// come on top of the price (F-80).
func shippingOfOne(tr *translator, shipping app.Shipping, p domain.Product) (text string, extra bool) {
	cost := shipping(domain.ShippedItem{Product: p, Quantity: 1})
	switch {
	case cost.Cents > 0:
		return tr.T("+ %s shipping", tr.Price(cost.Cents, p.Currency)), true
	case cost.Charged:
		return tr.T("Free shipping"), false
	}
	return "", false
}
