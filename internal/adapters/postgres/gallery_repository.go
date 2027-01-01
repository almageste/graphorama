package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Gallery repositories. Every query filters by portfolio_id (F-51); on top of that, the composite
// foreign keys of the database refuse any reference to another portfolio.

// ---- Photos -----------------------------------------------------------------------------

type PhotoRepository struct{ Pool *pgxpool.Pool }

var _ app.PhotoRepository = PhotoRepository{}

const photoColumns = `p.id, p.portfolio_id, p.source_hash, p.source_digest, p.slug, p.title, p.caption_md, p.taken_at, p.taken_at_offset,
	p.camera, p.lens, p.focal_mm, p.aperture, p.shutter, p.iso, p.width, p.height,
	p.web_key_prefix, p.print_key, p.clean_key, p.status, p.featured, p.position, p.created_at, p.updated_at, p.revision, p.push_revision, coalesce(p.artist_id::text, ''),
	ARRAY(SELECT ps.series_id::text FROM photo_series ps JOIN series s ON s.id = ps.series_id
		WHERE ps.portfolio_id = p.portfolio_id AND ps.photo_id = p.id ORDER BY s.position, s.title, s.id),
	ARRAY(SELECT ps.position FROM photo_series ps JOIN series s ON s.id = ps.series_id
		WHERE ps.portfolio_id = p.portfolio_id AND ps.photo_id = p.id ORDER BY s.position, s.title, s.id)`

func scanPhoto(row pgx.Row) (domain.Photo, error) {
	var p domain.Photo
	var caption, camera, lens, shutter, printKey, cleanKey, digest *string
	var focal, aperture *float32
	var iso, takenOffset *int
	var seriesIDs []string
	var seriesPositions []int32
	err := row.Scan(&p.ID, &p.PortfolioID, &p.SourceHash, &digest, &p.Slug, &p.Title, &caption, &p.TakenAt, &takenOffset,
		&camera, &lens, &focal, &aperture, &shutter, &iso, &p.Width, &p.Height,
		&p.WebKeyPrefix, &printKey, &cleanKey, &p.Status, &p.Featured, &p.Position, &p.CreatedAt, &p.UpdatedAt, &p.Revision, &p.PushRevision, &p.ArtistID,
		&seriesIDs, &seriesPositions)
	if err != nil {
		return domain.Photo{}, err
	}
	p.CaptionMD, p.PrintKey, p.CleanKey, p.SourceDigest = deref(caption), deref(printKey), deref(cleanKey), deref(digest)
	p.Technical = domain.TechnicalData{Camera: deref(camera), Lens: deref(lens), Shutter: deref(shutter)}
	p.Technical.FocalMM, p.Technical.Aperture = fromReal(focal), fromReal(aperture)
	if iso != nil {
		p.Technical.ISO = *iso
	}
	for i, id := range seriesIDs {
		p.Series = append(p.Series, domain.SeriesMembership{SeriesID: domain.SeriesID(id), Position: int(seriesPositions[i])})
	}
	if p.TakenAt != nil {
		t := inZone(*p.TakenAt, takenOffset)
		p.TakenAt = &t
	}
	p.CreatedAt, p.UpdatedAt = p.CreatedAt.UTC(), p.UpdatedAt.UTC()
	return p, nil
}

// inZone puts the instant read back into the time zone of the shot (F-04): the wall-clock time,
// hence the day and year displayed, stay those of the camera.
func inZone(t time.Time, offset *int) time.Time {
	if offset == nil || *offset == 0 {
		return t.UTC()
	}
	return t.In(time.FixedZone(zoneName(*offset), *offset))
}

// zoneName writes an offset in seconds in the form “+02:00”.
func zoneName(offset int) string {
	sign := '+'
	if offset < 0 {
		sign, offset = '-', -offset
	}
	return fmt.Sprintf("%c%02d:%02d", sign, offset/3600, offset%3600/60)
}

// takenOffset returns the time offset of the shot, or nil for a UTC time.
func takenOffset(t *time.Time) *int {
	if t == nil {
		return nil
	}
	_, off := t.Zone()
	if off == 0 {
		return nil
	}
	return &off
}

// fromReal converts a real column (float32) into a float64 without artifacts: 5.6 stays 5.6.
func fromReal(v *float32) float64 {
	if v == nil {
		return 0
	}
	f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(*v), 'g', -1, 32), 64)
	return f
}

func deref[T any](v *T) T {
	var zero T
	if v == nil {
		return zero
	}
	return *v
}

func nullIfZero[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func (r PhotoRepository) ReplaceWebFiles(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID, expected, prefix string) (bool, error) {
	tag, err := r.Pool.Exec(ctx, `UPDATE photos SET web_key_prefix = $4 WHERE portfolio_id = $1 AND id = $2 AND web_key_prefix = $3`,
		pid, id, expected, prefix)
	return tag.RowsAffected() == 1, err
}

// Save stores the photo and replaces its series, in a single transaction (F-10).
func (r PhotoRepository) Save(ctx context.Context, p domain.Photo) error {
	if p.ArtistID != "" && !isUUID(string(p.ArtistID)) {
		return fmt.Errorf("photo %s: %w", p.Slug, app.ErrArtistNotFound)
	}
	t := p.Technical
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO photos (id, portfolio_id, source_hash, slug, title, caption_md, taken_at,
				camera, lens, focal_mm, aperture, shutter, iso, width, height,
				web_key_prefix, print_key, status, featured, position, created_at, updated_at, taken_at_offset, source_digest, revision, push_revision, artist_id, clean_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28)
			ON CONFLICT (id) DO UPDATE SET
				source_hash = EXCLUDED.source_hash, slug = EXCLUDED.slug, title = EXCLUDED.title,
				caption_md = EXCLUDED.caption_md, taken_at = EXCLUDED.taken_at, taken_at_offset = EXCLUDED.taken_at_offset, source_digest = EXCLUDED.source_digest, camera = EXCLUDED.camera,
				lens = EXCLUDED.lens, focal_mm = EXCLUDED.focal_mm, aperture = EXCLUDED.aperture,
				shutter = EXCLUDED.shutter, iso = EXCLUDED.iso, width = EXCLUDED.width, height = EXCLUDED.height,
				web_key_prefix = EXCLUDED.web_key_prefix, print_key = EXCLUDED.print_key, clean_key = EXCLUDED.clean_key, status = EXCLUDED.status,
				featured = EXCLUDED.featured, position = EXCLUDED.position, updated_at = EXCLUDED.updated_at,
				revision = EXCLUDED.revision, push_revision = EXCLUDED.push_revision, artist_id = EXCLUDED.artist_id
			WHERE photos.portfolio_id = EXCLUDED.portfolio_id`,
			p.ID, p.PortfolioID, p.SourceHash, p.Slug, p.Title, nullIfZero(p.CaptionMD), p.TakenAt,
			nullIfZero(t.Camera), nullIfZero(t.Lens), nullIfZero(t.FocalMM), nullIfZero(t.Aperture), nullIfZero(t.Shutter), nullIfZero(t.ISO),
			p.Width, p.Height, p.WebKeyPrefix, nullIfZero(p.PrintKey), p.Status, p.Featured, p.Position, p.CreatedAt, p.UpdatedAt, takenOffset(p.TakenAt), nullIfZero(p.SourceDigest), p.Revision, p.PushRevision, nullIfZero(string(p.ArtistID)), nullIfZero(p.CleanKey))
		constraint, unique := uniqueConstraint(err)
		switch {
		case unique && (constraint == "photos_web_key_prefix_key" || constraint == "photos_print_key_key" || constraint == "photos_clean_key_key"):
			return fmt.Errorf("photo %s: %w", p.Slug, app.ErrFileKeyInUse)
		case unique:
			return fmt.Errorf("photo %s: %w", p.Slug, app.ErrDuplicateSlug)
		case foreignKeyConstraint(err) == "photos_artist_fkey":
			return fmt.Errorf("photo %s: %w", p.Slug, app.ErrArtistNotFound)
		case err != nil:
			return err
		case tag.RowsAffected() == 0:
			// The identifier already exists in another portfolio.
			return fmt.Errorf("photo %s: %w", p.ID, app.ErrPhotoNotFound)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM photo_series WHERE portfolio_id = $1 AND photo_id = $2`, p.PortfolioID, p.ID); err != nil {
			return err
		}
		for _, m := range p.Series {
			_, err := tx.Exec(ctx, `INSERT INTO photo_series (portfolio_id, photo_id, series_id, position) VALUES ($1, $2, $3, $4)`,
				p.PortfolioID, p.ID, m.SeriesID, m.Position)
			switch {
			case isForeignKeyViolation(err):
				return fmt.Errorf("photo %s, series %s: %w", p.Slug, m.SeriesID, app.ErrSeriesNotFound)
			case isUniqueViolation(err):
				return fmt.Errorf("photo %s, series %s: %w", p.Slug, m.SeriesID, domain.ErrDuplicateSeries)
			case err != nil:
				return err
			}
		}
		return nil
	})
}

func (r PhotoRepository) FindPublishedBySlug(ctx context.Context, pid domain.PortfolioID, slug string) (domain.Photo, error) {
	p, err := scanPhoto(r.Pool.QueryRow(ctx,
		`SELECT `+photoColumns+` FROM photos p WHERE p.portfolio_id = $1 AND p.slug = $2 AND p.status = 'published'`, pid, slug))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Photo{}, app.ErrPhotoNotFound
	}
	return p, err
}

func (r PhotoRepository) ListPublished(ctx context.Context, pid domain.PortfolioID, f app.PhotoFilter) ([]domain.Photo, error) {
	var q strings.Builder
	args := []any{pid}
	q.WriteString(`SELECT ` + photoColumns + ` FROM photos p`)
	order := `p.position`
	if f.SeriesID != nil {
		// Within a series, the manual order is that of the series (F-10).
		args = append(args, *f.SeriesID)
		fmt.Fprintf(&q, ` JOIN photo_series fs ON fs.portfolio_id = p.portfolio_id AND fs.photo_id = p.id AND fs.series_id = $%d`, len(args))
		order = `fs.position`
	}
	q.WriteString(` WHERE p.portfolio_id = $1 AND p.status = 'published'`)
	if f.FeaturedOnly {
		q.WriteString(` AND p.featured`)
	}
	if len(f.TagIDs) > 0 {
		args = append(args, f.TagIDs)
		fmt.Fprintf(&q, ` AND (SELECT count(DISTINCT pt.tag_id) FROM photo_tags pt
			WHERE pt.portfolio_id = $1 AND pt.photo_id = p.id AND pt.tag_id = ANY($%d::uuid[]))
			= (SELECT count(DISTINCT x) FROM unnest($%d::uuid[]) x)`, len(args), len(args))
	}
	if f.Sort == app.SortManual {
		q.WriteString(` ORDER BY ` + order + `, p.created_at, p.id`)
	} else {
		q.WriteString(` ORDER BY p.created_at DESC, p.id`)
	}
	if f.Limit > 0 {
		args = append(args, f.Limit)
		fmt.Fprintf(&q, ` LIMIT $%d`, len(args))
	}
	rows, err := r.Pool.Query(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Photo{}
	for rows.Next() {
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// checkPhoto checks within the transaction that the photo belongs to the portfolio.
func checkPhoto(ctx context.Context, tx pgx.Tx, pid domain.PortfolioID, id domain.PhotoID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM photos WHERE id = $1 AND portfolio_id = $2)`, id, pid).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("photo %s: %w", id, app.ErrPhotoNotFound)
	}
	return nil
}

func (r PhotoRepository) SetTags(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID, tags []domain.TagID) error {
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if err := checkPhoto(ctx, tx, pid, photo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM photo_tags WHERE portfolio_id = $1 AND photo_id = $2`, pid, photo); err != nil {
			return err
		}
		if len(tags) == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO photo_tags (portfolio_id, photo_id, tag_id)
			SELECT $1, $2, x FROM (SELECT DISTINCT unnest($3::uuid[]) AS x) t`, pid, photo, tags)
		if isForeignKeyViolation(err) {
			return fmt.Errorf("photo %s: %w", photo, app.ErrTagNotFound)
		}
		return err
	})
}

func (r PhotoRepository) TagsOf(ctx context.Context, pid domain.PortfolioID, photos []domain.PhotoID) (map[domain.PhotoID][]domain.Tag, error) {
	out := map[domain.PhotoID][]domain.Tag{}
	if len(photos) == 0 {
		return out, nil
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT pt.photo_id, t.id, t.portfolio_id, t.slug, t.label
		FROM photo_tags pt JOIN tags t ON t.id = pt.tag_id AND t.portfolio_id = pt.portfolio_id
		WHERE pt.portfolio_id = $1 AND pt.photo_id = ANY($2::uuid[])
		ORDER BY t.slug, t.id`, pid, photos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var photo domain.PhotoID
		var t domain.Tag
		if err := rows.Scan(&photo, &t.ID, &t.PortfolioID, &t.Slug, &t.Label); err != nil {
			return nil, err
		}
		out[photo] = append(out[photo], t)
	}
	return out, rows.Err()
}

func (r PhotoRepository) SetProducts(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID, products []domain.ProductID) error {
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if err := checkPhoto(ctx, tx, pid, photo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM photo_products WHERE portfolio_id = $1 AND photo_id = $2`, pid, photo); err != nil {
			return err
		}
		if len(products) == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO photo_products (portfolio_id, photo_id, product_id)
			SELECT $1, $2, x FROM (SELECT DISTINCT unnest($3::uuid[]) AS x) t`, pid, photo, products)
		if isForeignKeyViolation(err) {
			return fmt.Errorf("photo %s: %w", photo, app.ErrProductNotFound)
		}
		return err
	})
}

func (r PhotoRepository) ActiveProductsOf(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.Product, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT `+productColumns+`
		FROM photo_products pp JOIN products pr ON pr.id = pp.product_id AND pr.portfolio_id = pp.portfolio_id
		WHERE pp.portfolio_id = $1 AND pp.photo_id = $2 AND pr.active
		ORDER BY pr.price_cents, pr.label`, pid, photo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r PhotoRepository) ProductIDsOf(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.ProductID, error) {
	if !isUUID(string(photo)) {
		return nil, nil
	}
	rows, err := r.Pool.Query(ctx, `SELECT product_id FROM photo_products WHERE portfolio_id = $1 AND photo_id = $2 ORDER BY product_id`, pid, photo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ProductID
	for rows.Next() {
		var id domain.ProductID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ---- Series ----

type SeriesRepository struct{ Pool *pgxpool.Pool }

var _ app.SeriesRepository = SeriesRepository{}

const selectSeries = `SELECT id, portfolio_id, slug, title, coalesce(description_md, ''), position FROM series `

func scanSeries(row pgx.Row) (domain.Series, error) {
	var s domain.Series
	err := row.Scan(&s.ID, &s.PortfolioID, &s.Slug, &s.Title, &s.DescriptionMD, &s.Position)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Series{}, app.ErrSeriesNotFound
	}
	return s, err
}

func (r SeriesRepository) Save(ctx context.Context, s domain.Series) error {
	tag, err := r.Pool.Exec(ctx, `
		INSERT INTO series (id, portfolio_id, slug, title, description_md, position)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO UPDATE SET slug = EXCLUDED.slug, title = EXCLUDED.title,
			description_md = EXCLUDED.description_md, position = EXCLUDED.position
		WHERE series.portfolio_id = EXCLUDED.portfolio_id`,
		s.ID, s.PortfolioID, s.Slug, s.Title, nullIfZero(s.DescriptionMD), s.Position)
	switch {
	case isUniqueViolation(err):
		return fmt.Errorf("series %s: %w", s.Slug, app.ErrDuplicateSlug)
	case err != nil:
		return err
	case tag.RowsAffected() == 0:
		return fmt.Errorf("series %s: %w", s.ID, app.ErrSeriesNotFound)
	}
	return nil
}

func (r SeriesRepository) FindBySlug(ctx context.Context, pid domain.PortfolioID, slug string) (domain.Series, error) {
	return scanSeries(r.Pool.QueryRow(ctx, selectSeries+`WHERE portfolio_id = $1 AND slug = $2`, pid, slug))
}

func (r SeriesRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID) (domain.Series, error) {
	return scanSeries(r.Pool.QueryRow(ctx, selectSeries+`WHERE portfolio_id = $1 AND id = $2`, pid, id))
}

func (r SeriesRepository) List(ctx context.Context, pid domain.PortfolioID) ([]domain.Series, error) {
	rows, err := r.Pool.Query(ctx, selectSeries+`WHERE portfolio_id = $1 ORDER BY position, title, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Series{}
	for rows.Next() {
		s, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---- Tags -------------------------------------------------------------------------------

type TagRepository struct{ Pool *pgxpool.Pool }

var _ app.TagRepository = TagRepository{}

func (r TagRepository) Save(ctx context.Context, t domain.Tag) error {
	tag, err := r.Pool.Exec(ctx, `
		INSERT INTO tags (id, portfolio_id, slug, label) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET slug = EXCLUDED.slug, label = EXCLUDED.label
		WHERE tags.portfolio_id = EXCLUDED.portfolio_id`,
		t.ID, t.PortfolioID, t.Slug, t.Label)
	switch {
	case isUniqueViolation(err):
		return fmt.Errorf("tag %s: %w", t.Slug, app.ErrDuplicateSlug)
	case err != nil:
		return err
	case tag.RowsAffected() == 0:
		return fmt.Errorf("tag %s: %w", t.ID, app.ErrTagNotFound)
	}
	return nil
}

func (r TagRepository) FindBySlugs(ctx context.Context, pid domain.PortfolioID, slugs []string) ([]domain.Tag, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, portfolio_id, slug, label FROM tags WHERE portfolio_id = $1 AND slug = ANY($2)`, pid, slugs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Tag{}
	for rows.Next() {
		var t domain.Tag
		if err := rows.Scan(&t.ID, &t.PortfolioID, &t.Slug, &t.Label); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r TagRepository) ListUsed(ctx context.Context, pid domain.PortfolioID) ([]app.TagUsage, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT t.id, t.portfolio_id, t.slug, t.label, count(*)
		FROM tags t
		JOIN photo_tags pt ON pt.tag_id = t.id AND pt.portfolio_id = t.portfolio_id
		JOIN photos p ON p.id = pt.photo_id AND p.portfolio_id = pt.portfolio_id
		WHERE t.portfolio_id = $1 AND p.status = 'published'
		GROUP BY t.id
		ORDER BY t.slug, t.id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.TagUsage{}
	for rows.Next() {
		var u app.TagUsage
		if err := rows.Scan(&u.Tag.ID, &u.Tag.PortfolioID, &u.Tag.Slug, &u.Tag.Label, &u.Count); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ---- Products ----

type ProductRepository struct{ Pool *pgxpool.Pool }

var _ app.ProductRepository = ProductRepository{}

// execer is a pool or a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// productColumns reads a product of the table named pr.
const productColumns = `pr.id, pr.portfolio_id, pr.kind, pr.label, pr.provider, coalesce(pr.provider_ref, ''), pr.price_cents, pr.currency, pr.active,
	coalesce(pr.shipping_group_id::text, ''), pr.shipping_first_cents IS NOT NULL, coalesce(pr.shipping_first_cents, 0), coalesce(pr.shipping_extra_cents, 0)`

func scanProduct(row pgx.Row) (domain.Product, error) {
	var p domain.Product
	err := row.Scan(productFields(&p)...)
	return p, err
}

// productFields receives productColumns.
func productFields(p *domain.Product) []any {
	return []any{&p.ID, &p.PortfolioID, &p.Kind, &p.Label, &p.Provider, &p.ProviderRef, &p.PriceCents, &p.Currency, &p.Active,
		&p.ShippingGroup, &p.OwnShipping, &p.Shipping.FirstCents, &p.Shipping.ExtraCents}
}

func (r ProductRepository) Save(ctx context.Context, p domain.Product) error {
	return saveProduct(ctx, r.Pool, p)
}

func saveProduct(ctx context.Context, db execer, p domain.Product) error {
	if p.ShippingGroup != "" && !isUUID(string(p.ShippingGroup)) {
		return fmt.Errorf("product %s: %w", p.ID, app.ErrShippingGroupNotFound)
	}
	var first, extra any
	if p.OwnShipping {
		first, extra = p.Shipping.FirstCents, p.Shipping.ExtraCents
	}
	tag, err := db.Exec(ctx, `
		INSERT INTO products (id, portfolio_id, kind, label, provider, provider_ref, price_cents, currency, active,
			shipping_group_id, shipping_first_cents, shipping_extra_cents)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (id) DO UPDATE SET kind = EXCLUDED.kind, label = EXCLUDED.label, provider = EXCLUDED.provider,
			provider_ref = EXCLUDED.provider_ref, price_cents = EXCLUDED.price_cents, currency = EXCLUDED.currency,
			active = EXCLUDED.active, shipping_group_id = EXCLUDED.shipping_group_id,
			shipping_first_cents = EXCLUDED.shipping_first_cents, shipping_extra_cents = EXCLUDED.shipping_extra_cents
		WHERE products.portfolio_id = EXCLUDED.portfolio_id`,
		p.ID, p.PortfolioID, p.Kind, p.Label, p.Provider, nullIfZero(p.ProviderRef), p.PriceCents, p.Currency, p.Active,
		nullIfZero(p.ShippingGroup), first, extra)
	if isForeignKeyViolation(err) && foreignKeyConstraint(err) == "products_shipping_group_fkey" {
		return fmt.Errorf("product %s: %w", p.ID, app.ErrShippingGroupNotFound)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("product %s: %w", p.ID, app.ErrProductNotFound)
	}
	return nil
}

func (r ProductRepository) List(ctx context.Context, pid domain.PortfolioID) ([]domain.Product, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT `+productColumns+`
		FROM products pr WHERE portfolio_id = $1
			AND NOT EXISTS (SELECT 1 FROM books b WHERE b.portfolio_id = pr.portfolio_id AND b.product_id = pr.id)
		ORDER BY price_cents, label, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r ProductRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) (domain.Product, error) {
	if !isUUID(string(id)) {
		return domain.Product{}, app.ErrProductNotFound
	}
	p, err := scanProduct(r.Pool.QueryRow(ctx, `
		SELECT `+productColumns+`
		FROM products pr WHERE portfolio_id = $1 AND id = $2`, pid, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Product{}, app.ErrProductNotFound
	}
	return p, err
}

func (r ProductRepository) PhotoCounts(ctx context.Context, pid domain.PortfolioID) (map[domain.ProductID]int, error) {
	rows, err := r.Pool.Query(ctx, `SELECT product_id, count(*) FROM photo_products WHERE portfolio_id = $1 GROUP BY product_id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.ProductID]int{}
	for rows.Next() {
		var id domain.ProductID
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// Delete relies on the foreign key of the orders (ON DELETE RESTRICT): an ordered product cannot
// disappear.
func (r ProductRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) error {
	if !isUUID(string(id)) {
		return app.ErrProductNotFound
	}
	if err := purgeExpiredHolds(ctx, r.Pool, pid); err != nil {
		return err
	}
	ct, err := r.Pool.Exec(ctx, `DELETE FROM products WHERE portfolio_id = $1 AND id = $2`, pid, id)
	switch {
	case heldByCheckout(err):
		return app.ErrCheckoutOpen
	case isForeignKeyViolation(err):
		return app.ErrProductHasOrders
	case err != nil:
		return err
	case ct.RowsAffected() == 0:
		return app.ErrProductNotFound
	}
	return nil
}

// ---- Photo administration ----

func (r PhotoRepository) findOne(ctx context.Context, where string, args ...any) (domain.Photo, error) {
	p, err := scanPhoto(r.Pool.QueryRow(ctx, `SELECT `+photoColumns+` FROM photos p WHERE p.portfolio_id = $1 AND `+where, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Photo{}, app.ErrPhotoNotFound
	}
	return p, err
}

func (r PhotoRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID) (domain.Photo, error) {
	if !isUUID(string(id)) {
		return domain.Photo{}, app.ErrPhotoNotFound
	}
	return r.findOne(ctx, `p.id = $2`, pid, id)
}

func (r PhotoRepository) FindBySlug(ctx context.Context, pid domain.PortfolioID, slug string) (domain.Photo, error) {
	return r.findOne(ctx, `p.slug = $2`, pid, slug)
}

func (r PhotoRepository) FindBySourceHash(ctx context.Context, pid domain.PortfolioID, hash string) (domain.Photo, error) {
	return r.findOne(ctx, `p.source_hash = $2`, pid, hash)
}

func (r PhotoRepository) ListAll(ctx context.Context, pid domain.PortfolioID) ([]domain.Photo, error) {
	rows, err := r.Pool.Query(ctx, `SELECT `+photoColumns+` FROM photos p WHERE p.portfolio_id = $1 ORDER BY p.created_at DESC, p.id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Photo{}
	for rows.Next() {
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r PhotoRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.PhotoID) error {
	if !isUUID(string(id)) {
		return fmt.Errorf("photo %s: %w", id, app.ErrPhotoNotFound)
	}
	if err := purgeExpiredHolds(ctx, r.Pool, pid); err != nil {
		return err
	}
	tag, err := r.Pool.Exec(ctx, `DELETE FROM photos WHERE portfolio_id = $1 AND id = $2`, pid, id)
	switch {
	case heldByCheckout(err):
		return fmt.Errorf("photo %s: %w", id, app.ErrCheckoutOpen)
	case isForeignKeyViolation(err):
		return fmt.Errorf("photo %s: %w", id, app.ErrPhotoHasOrders)
	case err != nil:
		return err
	case tag.RowsAffected() == 0:
		return fmt.Errorf("photo %s: %w", id, app.ErrPhotoNotFound)
	}
	return nil
}

func (r PhotoRepository) NextSeriesPosition(ctx context.Context, pid domain.PortfolioID, series domain.SeriesID) (int, error) {
	var next int
	err := r.Pool.QueryRow(ctx, `SELECT coalesce(max(position) + 1, 0) FROM photo_series WHERE portfolio_id = $1 AND series_id = $2`,
		pid, series).Scan(&next)
	return next, err
}

func (r TagRepository) List(ctx context.Context, pid domain.PortfolioID) ([]domain.Tag, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, portfolio_id, slug, label FROM tags WHERE portfolio_id = $1 ORDER BY slug, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Tag{}
	for rows.Next() {
		var t domain.Tag
		if err := rows.Scan(&t.ID, &t.PortfolioID, &t.Slug, &t.Label); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// isUUID avoids a PostgreSQL syntax error on a malformed identifier coming from a URL.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if r != '-' {
				return false
			}
		case !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'):
			return false
		}
	}
	return true
}

// purgeExpiredHolds removes the expired payments, which no longer prevent deletion.
func purgeExpiredHolds(ctx context.Context, pool *pgxpool.Pool, pid domain.PortfolioID) error {
	_, err := pool.Exec(ctx, `DELETE FROM checkout_holds WHERE portfolio_id = $1 AND expires_at <= now()`, pid)
	return err
}
