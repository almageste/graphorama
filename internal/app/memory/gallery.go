package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// galleryData is the state shared by the in-memory gallery repositories.
type galleryData struct {
	mu            sync.Mutex
	photos        map[domain.PhotoID]domain.Photo
	series        map[domain.SeriesID]domain.Series
	tags          map[domain.TagID]domain.Tag
	products      map[domain.ProductID]domain.Product
	photoTags     map[domain.PhotoID][]domain.TagID
	photoProducts map[domain.PhotoID][]domain.ProductID
	// orders: orders (OrderRepository); an ordered product or photo stays.
	orders []domain.Order
	// notifyClaims: claims for sending order emails (“id/recipient”).
	notifyClaims map[string]time.Time
	// holds: open payments, which prevent their photo and product from being deleted.
	holds []checkoutHold
	// editions: registers of the limited editions, oldest first.
	editions []domain.EditionRegister
	artists  map[domain.ArtistID]domain.Artist
	masters  map[masterKey]domain.MasterFolder
	sources  map[domain.PhotoID]domain.PhotoSource
	// books: without their product, which is in products.
	books    map[domain.BookID]domain.Book
	shipping map[domain.ShippingGroupID]domain.ShippingGroup
}

// Gallery groups the in-memory gallery repositories, which share their data.
type Gallery struct {
	Photos   *PhotoRepository
	Series   *SeriesRepository
	Tags     *TagRepository
	Products *ProductRepository
	Orders   *OrderRepository
	Editions *EditionRepository
	Artists  *ArtistRepository
	Sources  *SourceRepository
	Books    *BookRepository
	Shipping *ShippingGroupRepository
}

func NewGallery() Gallery {
	d := &galleryData{
		photos:        map[domain.PhotoID]domain.Photo{},
		series:        map[domain.SeriesID]domain.Series{},
		tags:          map[domain.TagID]domain.Tag{},
		products:      map[domain.ProductID]domain.Product{},
		photoTags:     map[domain.PhotoID][]domain.TagID{},
		photoProducts: map[domain.PhotoID][]domain.ProductID{},
		artists:       map[domain.ArtistID]domain.Artist{},
		masters:       map[masterKey]domain.MasterFolder{},
		sources:       map[domain.PhotoID]domain.PhotoSource{},
		books:         map[domain.BookID]domain.Book{},
		shipping:      map[domain.ShippingGroupID]domain.ShippingGroup{},
	}
	return Gallery{&PhotoRepository{d}, &SeriesRepository{d}, &TagRepository{d}, &ProductRepository{d}, &OrderRepository{d}, &EditionRepository{d}, &ArtistRepository{d}, &SourceRepository{d}, &BookRepository{d}, &ShippingGroupRepository{d}}
}

// ---- Photos -----------------------------------------------------------------------------

type PhotoRepository struct{ d *galleryData }

var _ app.PhotoRepository = (*PhotoRepository)(nil)

func (r *PhotoRepository) Save(_ context.Context, p domain.Photo) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.photos[p.ID]; ok && old.PortfolioID != p.PortfolioID {
		return fmt.Errorf("photo %s: %w", p.ID, app.ErrPhotoNotFound)
	}
	for _, other := range r.d.photos {
		if other.ID != p.ID && other.PortfolioID == p.PortfolioID && (other.Slug == p.Slug || other.SourceHash == p.SourceHash) {
			return fmt.Errorf("photo %s: %w", p.Slug, app.ErrDuplicateSlug)
		}
	}
	// Like the unique indexes of PostgreSQL (migration 0005): one file, one photo (S-01).
	for _, other := range r.d.photos {
		if other.ID != p.ID && other.PortfolioID == p.PortfolioID &&
			(other.WebKeyPrefix == p.WebKeyPrefix || (p.PrintKey != "" && other.PrintKey == p.PrintKey) ||
				(p.CleanKey != "" && other.CleanKey == p.CleanKey)) {
			return fmt.Errorf("photo %s: %w", p.Slug, app.ErrFileKeyInUse)
		}
	}
	if a, ok := r.d.artists[p.ArtistID]; p.ArtistID != "" && (!ok || a.PortfolioID != p.PortfolioID) {
		return fmt.Errorf("photo %s: %w", p.Slug, app.ErrArtistNotFound)
	}
	seen := map[domain.SeriesID]bool{}
	for _, m := range p.Series {
		if s, ok := r.d.series[m.SeriesID]; !ok || s.PortfolioID != p.PortfolioID {
			return fmt.Errorf("series %s: %w", m.SeriesID, app.ErrSeriesNotFound)
		}
		if seen[m.SeriesID] {
			return fmt.Errorf("series %s: %w", m.SeriesID, domain.ErrDuplicateSeries)
		}
		seen[m.SeriesID] = true
	}
	p.Series = slices.Clone(p.Series)
	r.d.photos[p.ID] = p
	return nil
}

func (r *PhotoRepository) ReplaceWebFiles(_ context.Context, pid domain.PortfolioID, id domain.PhotoID, expected, prefix string) (bool, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	p, ok := r.d.photos[id]
	if !ok || p.PortfolioID != pid || p.WebKeyPrefix != expected {
		return false, nil
	}
	p.WebKeyPrefix = prefix
	r.d.photos[id] = p
	return true, nil
}

// read returns a copy of the photo, its series in the order of the series (like PostgreSQL).
func (d *galleryData) read(p domain.Photo) domain.Photo {
	p.Series = slices.Clone(p.Series)
	slices.SortFunc(p.Series, func(a, b domain.SeriesMembership) int {
		sa, sb := d.series[a.SeriesID], d.series[b.SeriesID]
		return cmp.Or(cmp.Compare(sa.Position, sb.Position), cmp.Compare(sa.Title, sb.Title), cmp.Compare(sa.ID, sb.ID))
	})
	if len(p.Series) == 0 {
		p.Series = nil
	}
	return p
}

// rank returns the manual rank of the photo, in the requested series or outside series.
func rank(p domain.Photo, series *domain.SeriesID) int {
	if series != nil {
		for _, m := range p.Series {
			if m.SeriesID == *series {
				return m.Position
			}
		}
	}
	return p.Position
}

func (r *PhotoRepository) FindPublishedBySlug(_ context.Context, pid domain.PortfolioID, slug string) (domain.Photo, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, p := range r.d.photos {
		if p.PortfolioID == pid && p.Slug == slug && p.IsPublic() {
			return r.d.read(p), nil
		}
	}
	return domain.Photo{}, app.ErrPhotoNotFound
}

func (r *PhotoRepository) ListPublished(_ context.Context, pid domain.PortfolioID, f app.PhotoFilter) ([]domain.Photo, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Photo{}
	for _, p := range r.d.photos {
		if p.PortfolioID != pid || !p.IsPublic() || (f.FeaturedOnly && !p.Featured) {
			continue
		}
		if f.SeriesID != nil && !p.InSeries(*f.SeriesID) {
			continue
		}
		if !containsAll(r.d.photoTags[p.ID], f.TagIDs) {
			continue
		}
		out = append(out, r.d.read(p))
	}
	slices.SortFunc(out, func(a, b domain.Photo) int {
		if f.Sort == app.SortManual {
			if c := cmp.Compare(rank(a, f.SeriesID), rank(b, f.SeriesID)); c != 0 {
				return c
			}
			return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
		}
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func containsAll(have, want []domain.TagID) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

func (r *PhotoRepository) photoOf(pid domain.PortfolioID, id domain.PhotoID) error {
	if p, ok := r.d.photos[id]; !ok || p.PortfolioID != pid {
		return fmt.Errorf("photo %s: %w", id, app.ErrPhotoNotFound)
	}
	return nil
}

func (r *PhotoRepository) SetTags(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID, tags []domain.TagID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if err := r.photoOf(pid, photo); err != nil {
		return err
	}
	for _, id := range tags {
		if t, ok := r.d.tags[id]; !ok || t.PortfolioID != pid {
			return fmt.Errorf("tag %s: %w", id, app.ErrTagNotFound)
		}
	}
	r.d.photoTags[photo] = slices.Compact(slices.Sorted(slices.Values(tags)))
	return nil
}

func (r *PhotoRepository) TagsOf(_ context.Context, pid domain.PortfolioID, photos []domain.PhotoID) (map[domain.PhotoID][]domain.Tag, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := map[domain.PhotoID][]domain.Tag{}
	for _, id := range photos {
		if r.photoOf(pid, id) != nil {
			continue
		}
		var tags []domain.Tag
		for _, tid := range r.d.photoTags[id] {
			tags = append(tags, r.d.tags[tid])
		}
		slices.SortFunc(tags, func(a, b domain.Tag) int { return cmp.Or(cmp.Compare(a.Slug, b.Slug), cmp.Compare(a.ID, b.ID)) })
		if len(tags) > 0 {
			out[id] = tags
		}
	}
	return out, nil
}

func (r *PhotoRepository) SetProducts(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID, products []domain.ProductID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if err := r.photoOf(pid, photo); err != nil {
		return err
	}
	for _, id := range products {
		if p, ok := r.d.products[id]; !ok || p.PortfolioID != pid {
			return fmt.Errorf("product %s: %w", id, app.ErrProductNotFound)
		}
	}
	r.d.photoProducts[photo] = slices.Compact(slices.Sorted(slices.Values(products)))
	return nil
}

func (r *PhotoRepository) ActiveProductsOf(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.Product, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Product{}
	if r.photoOf(pid, photo) != nil {
		return out, nil
	}
	for _, id := range r.d.photoProducts[photo] {
		if p := r.d.products[id]; p.Active {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b domain.Product) int {
		return cmp.Or(cmp.Compare(a.PriceCents, b.PriceCents), cmp.Compare(a.Label, b.Label))
	})
	return out, nil
}

func (r *PhotoRepository) ProductIDsOf(_ context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.ProductID, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if r.photoOf(pid, photo) != nil {
		return nil, nil
	}
	return slices.Clone(r.d.photoProducts[photo]), nil
}

// ---- Series ----

type SeriesRepository struct{ d *galleryData }

var _ app.SeriesRepository = (*SeriesRepository)(nil)

func (r *SeriesRepository) Save(_ context.Context, s domain.Series) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.series[s.ID]; ok && old.PortfolioID != s.PortfolioID {
		return fmt.Errorf("series %s: %w", s.ID, app.ErrSeriesNotFound)
	}
	for _, other := range r.d.series {
		if other.ID != s.ID && other.PortfolioID == s.PortfolioID && other.Slug == s.Slug {
			return fmt.Errorf("series %s: %w", s.Slug, app.ErrDuplicateSlug)
		}
	}
	r.d.series[s.ID] = s
	return nil
}

func (r *SeriesRepository) FindBySlug(_ context.Context, pid domain.PortfolioID, slug string) (domain.Series, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, s := range r.d.series {
		if s.PortfolioID == pid && s.Slug == slug {
			return s, nil
		}
	}
	return domain.Series{}, app.ErrSeriesNotFound
}

func (r *SeriesRepository) FindByID(_ context.Context, pid domain.PortfolioID, id domain.SeriesID) (domain.Series, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if s, ok := r.d.series[id]; ok && s.PortfolioID == pid {
		return s, nil
	}
	return domain.Series{}, app.ErrSeriesNotFound
}

func (r *SeriesRepository) List(_ context.Context, pid domain.PortfolioID) ([]domain.Series, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Series{}
	for _, s := range r.d.series {
		if s.PortfolioID == pid {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b domain.Series) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.Title, b.Title))
	})
	return out, nil
}

// ---- Tags -------------------------------------------------------------------------------

type TagRepository struct{ d *galleryData }

var _ app.TagRepository = (*TagRepository)(nil)

func (r *TagRepository) Save(_ context.Context, t domain.Tag) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.tags[t.ID]; ok && old.PortfolioID != t.PortfolioID {
		return fmt.Errorf("tag %s: %w", t.ID, app.ErrTagNotFound)
	}
	for _, other := range r.d.tags {
		if other.ID != t.ID && other.PortfolioID == t.PortfolioID && other.Slug == t.Slug {
			return fmt.Errorf("tag %s: %w", t.Slug, app.ErrDuplicateSlug)
		}
	}
	r.d.tags[t.ID] = t
	return nil
}

func (r *TagRepository) FindBySlugs(_ context.Context, pid domain.PortfolioID, slugs []string) ([]domain.Tag, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Tag{}
	for _, t := range r.d.tags {
		if t.PortfolioID == pid && slices.Contains(slugs, t.Slug) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (r *TagRepository) ListUsed(_ context.Context, pid domain.PortfolioID) ([]app.TagUsage, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	counts := map[domain.TagID]int{}
	for photoID, tags := range r.d.photoTags {
		if p := r.d.photos[photoID]; p.PortfolioID == pid && p.IsPublic() {
			for _, id := range tags {
				counts[id]++
			}
		}
	}
	out := []app.TagUsage{}
	for id, n := range counts {
		out = append(out, app.TagUsage{Tag: r.d.tags[id], Count: n})
	}
	slices.SortFunc(out, func(a, b app.TagUsage) int {
		return cmp.Or(cmp.Compare(a.Tag.Slug, b.Tag.Slug), cmp.Compare(a.Tag.ID, b.Tag.ID))
	})
	return out, nil
}

// ---- Products ----

type ProductRepository struct{ d *galleryData }

var _ app.ProductRepository = (*ProductRepository)(nil)

func (r *ProductRepository) Save(_ context.Context, p domain.Product) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if old, ok := r.d.products[p.ID]; ok && old.PortfolioID != p.PortfolioID {
		return fmt.Errorf("product %s: %w", p.ID, app.ErrProductNotFound)
	}
	if err := r.d.checkShipping(p); err != nil {
		return err
	}
	r.d.products[p.ID] = p
	return nil
}

func (r *ProductRepository) List(_ context.Context, pid domain.PortfolioID) ([]domain.Product, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Product{}
	for _, p := range r.d.products {
		if p.PortfolioID == pid && !r.d.isBook(p.ID) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b domain.Product) int {
		return cmp.Or(cmp.Compare(a.PriceCents, b.PriceCents), cmp.Compare(a.Label, b.Label), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (r *ProductRepository) FindByID(_ context.Context, pid domain.PortfolioID, id domain.ProductID) (domain.Product, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if p, ok := r.d.products[id]; ok && p.PortfolioID == pid {
		return p, nil
	}
	return domain.Product{}, app.ErrProductNotFound
}

func (r *ProductRepository) PhotoCounts(_ context.Context, pid domain.PortfolioID) (map[domain.ProductID]int, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := map[domain.ProductID]int{}
	for photo, ids := range r.d.photoProducts {
		if p, ok := r.d.photos[photo]; !ok || p.PortfolioID != pid {
			continue
		}
		for _, id := range ids {
			out[id]++
		}
	}
	return out, nil
}

func (r *ProductRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.ProductID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if p, ok := r.d.products[id]; !ok || p.PortfolioID != pid {
		return app.ErrProductNotFound
	}
	if slices.ContainsFunc(r.d.orders, func(o domain.Order) bool { return o.HasProduct(id) }) ||
		r.d.registered(func(e domain.Edition) bool { return e.ProductID == id }) {
		return app.ErrProductHasOrders
	}
	if r.d.held(func(h checkoutHold) bool { return h.product == id }) {
		return app.ErrCheckoutOpen
	}
	delete(r.d.products, id)
	r.d.dropEditions(func(e domain.Edition) bool { return e.ProductID == id })
	for photo, ids := range r.d.photoProducts {
		r.d.photoProducts[photo] = slices.DeleteFunc(ids, func(x domain.ProductID) bool { return x == id })
	}
	return nil
}

// ---- Photo administration ----

func (r *PhotoRepository) find(pid domain.PortfolioID, match func(domain.Photo) bool) (domain.Photo, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	for _, p := range r.d.photos {
		if p.PortfolioID == pid && match(p) {
			return r.d.read(p), nil
		}
	}
	return domain.Photo{}, app.ErrPhotoNotFound
}

func (r *PhotoRepository) FindByID(_ context.Context, pid domain.PortfolioID, id domain.PhotoID) (domain.Photo, error) {
	return r.find(pid, func(p domain.Photo) bool { return p.ID == id })
}

func (r *PhotoRepository) FindBySlug(_ context.Context, pid domain.PortfolioID, slug string) (domain.Photo, error) {
	return r.find(pid, func(p domain.Photo) bool { return p.Slug == slug })
}

func (r *PhotoRepository) FindBySourceHash(_ context.Context, pid domain.PortfolioID, hash string) (domain.Photo, error) {
	return r.find(pid, func(p domain.Photo) bool { return p.SourceHash == hash })
}

func (r *PhotoRepository) ListAll(_ context.Context, pid domain.PortfolioID) ([]domain.Photo, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Photo{}
	for _, p := range r.d.photos {
		if p.PortfolioID == pid {
			out = append(out, r.d.read(p))
		}
	}
	slices.SortFunc(out, func(a, b domain.Photo) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (r *PhotoRepository) Delete(_ context.Context, pid domain.PortfolioID, id domain.PhotoID) error {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if err := r.photoOf(pid, id); err != nil {
		return err
	}
	if slices.ContainsFunc(r.d.orders, func(o domain.Order) bool { return o.HasPhoto(id) }) ||
		r.d.registered(func(e domain.Edition) bool { return e.PhotoID == id }) {
		return app.ErrPhotoHasOrders
	}
	if r.d.held(func(h checkoutHold) bool { return h.photo == id }) {
		return app.ErrCheckoutOpen
	}
	delete(r.d.photos, id)
	r.d.dropEditions(func(e domain.Edition) bool { return e.PhotoID == id })
	delete(r.d.photoTags, id)
	delete(r.d.photoProducts, id)
	delete(r.d.sources, id)
	return nil
}

func (r *PhotoRepository) NextSeriesPosition(_ context.Context, pid domain.PortfolioID, series domain.SeriesID) (int, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	next := 0
	for _, p := range r.d.photos {
		if p.PortfolioID != pid {
			continue
		}
		for _, m := range p.Series {
			if m.SeriesID == series {
				next = max(next, m.Position+1)
			}
		}
	}
	return next, nil
}

// ---- Tags: vocabulary ----

func (r *TagRepository) List(_ context.Context, pid domain.PortfolioID) ([]domain.Tag, error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	out := []domain.Tag{}
	for _, t := range r.d.tags {
		if t.PortfolioID == pid {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b domain.Tag) int { return cmp.Or(cmp.Compare(a.Slug, b.Slug), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}

// checkoutHold: open payment for a photo and a product until until.
type checkoutHold struct {
	photo   domain.PhotoID
	product domain.ProductID
	until   time.Time
}

// held tells whether a payment still open matches (call with the lock held).
func (d *galleryData) held(match func(checkoutHold) bool) bool {
	now := time.Now()
	return slices.ContainsFunc(d.holds, func(h checkoutHold) bool { return h.until.After(now) && match(h) })
}
