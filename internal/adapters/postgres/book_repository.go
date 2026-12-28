package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// BookRepository stores the photo books (books table, F-44).
type BookRepository struct{ Pool *pgxpool.Pool }

var _ app.BookRepository = BookRepository{}

func (r BookRepository) Save(ctx context.Context, b domain.Book) error {
	pictures := b.Pictures
	if pictures == nil {
		pictures = []domain.BookPicture{}
	}
	if b.SeriesID != "" && !isUUID(string(b.SeriesID)) {
		return fmt.Errorf("book %s: %w", b.Slug, app.ErrSeriesNotFound)
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		if err := saveProduct(ctx, tx, b.Product); err != nil {
			return err
		}
		ct, err := tx.Exec(ctx, `
			INSERT INTO books (id, portfolio_id, product_id, slug, title, description_md, published, pictures,
				file_key, file_name, file_bytes, file_pages, created_at, updated_at, series_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
			ON CONFLICT (id) DO UPDATE SET slug = EXCLUDED.slug, title = EXCLUDED.title,
				description_md = EXCLUDED.description_md, published = EXCLUDED.published, pictures = EXCLUDED.pictures,
				file_key = EXCLUDED.file_key, file_name = EXCLUDED.file_name, file_bytes = EXCLUDED.file_bytes,
				file_pages = EXCLUDED.file_pages, updated_at = EXCLUDED.updated_at,
				series_id = EXCLUDED.series_id
			WHERE books.portfolio_id = EXCLUDED.portfolio_id AND books.product_id = EXCLUDED.product_id`,
			b.ID, b.PortfolioID, b.Product.ID, b.Slug, b.Title, b.DescriptionMD, b.Published, pictures,
			nullIfZero(b.File.Key), b.File.Name, b.File.Bytes, b.File.Pages, b.CreatedAt, b.UpdatedAt, nullIfZero(b.SeriesID))
		constraint, unique := uniqueConstraint(err)
		switch {
		case unique && constraint == "books_file_key":
			return fmt.Errorf("book %s: %w", b.Slug, app.ErrFileKeyInUse)
		case unique && constraint == "books_slug_key":
			return fmt.Errorf("book %s: %w", b.Slug, app.ErrDuplicateSlug)
		case isForeignKeyViolation(err):
			// The product was saved just above: only the series can be missing, or of another portfolio.
			return fmt.Errorf("book %s: %w", b.Slug, app.ErrSeriesNotFound)
		case err != nil:
			return err
		case ct.RowsAffected() == 0:
			// The identifier already exists in another portfolio.
			return fmt.Errorf("book %s: %w", b.ID, app.ErrBookNotFound)
		}
		return nil
	})
}

const bookQuery = `SELECT b.id, b.portfolio_id, b.slug, b.title, b.description_md, b.published, b.pictures,
	coalesce(b.file_key, ''), b.file_name, b.file_bytes, b.file_pages, b.created_at, b.updated_at, coalesce(b.series_id::text, ''),
	p.id, p.portfolio_id, p.kind, p.label, p.provider, coalesce(p.provider_ref, ''), p.price_cents, p.currency, p.active
	FROM books b JOIN products p ON p.id = b.product_id AND p.portfolio_id = b.portfolio_id
	WHERE b.portfolio_id = $1 `

func scanBook(row pgx.CollectableRow) (domain.Book, error) {
	var b domain.Book
	p := &b.Product
	err := row.Scan(&b.ID, &b.PortfolioID, &b.Slug, &b.Title, &b.DescriptionMD, &b.Published, &b.Pictures,
		&b.File.Key, &b.File.Name, &b.File.Bytes, &b.File.Pages, &b.CreatedAt, &b.UpdatedAt, &b.SeriesID,
		&p.ID, &p.PortfolioID, &p.Kind, &p.Label, &p.Provider, &p.ProviderRef, &p.PriceCents, &p.Currency, &p.Active)
	b.CreatedAt, b.UpdatedAt = b.CreatedAt.UTC(), b.UpdatedAt.UTC()
	return b, err
}

func (r BookRepository) find(ctx context.Context, where string, pid domain.PortfolioID, value string) (domain.Book, error) {
	rows, err := r.Pool.Query(ctx, bookQuery+where, pid, value)
	if err != nil {
		return domain.Book{}, err
	}
	b, err := pgx.CollectExactlyOneRow(rows, scanBook)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Book{}, app.ErrBookNotFound
	}
	return b, err
}

func (r BookRepository) FindByID(ctx context.Context, pid domain.PortfolioID, id domain.BookID) (domain.Book, error) {
	if !isUUID(string(id)) {
		return domain.Book{}, app.ErrBookNotFound
	}
	return r.find(ctx, `AND b.id = $2`, pid, string(id))
}

func (r BookRepository) FindBySlug(ctx context.Context, pid domain.PortfolioID, slug string) (domain.Book, error) {
	return r.find(ctx, `AND b.slug = $2`, pid, slug)
}

func (r BookRepository) FindByProduct(ctx context.Context, pid domain.PortfolioID, id domain.ProductID) (domain.Book, error) {
	if !isUUID(string(id)) {
		return domain.Book{}, app.ErrBookNotFound
	}
	return r.find(ctx, `AND b.product_id = $2`, pid, string(id))
}

func (r BookRepository) List(ctx context.Context, pid domain.PortfolioID) ([]domain.Book, error) {
	rows, err := r.Pool.Query(ctx, bookQuery+`ORDER BY b.created_at DESC, b.id`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanBook)
}

// Delete relies on the foreign key of the orders to the product, like ProductRepository.Delete.
func (r BookRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.BookID) error {
	if !isUUID(string(id)) {
		return app.ErrBookNotFound
	}
	if err := purgeExpiredHolds(ctx, r.Pool, pid); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		var product domain.ProductID
		err := tx.QueryRow(ctx, `DELETE FROM books WHERE portfolio_id = $1 AND id = $2 RETURNING product_id`, pid, id).Scan(&product)
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrBookNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM products WHERE portfolio_id = $1 AND id = $2`, pid, product)
		if heldByCheckout(err) {
			return app.ErrCheckoutOpen
		}
		if isForeignKeyViolation(err) {
			return app.ErrBookHasOrders
		}
		return err
	})
}
