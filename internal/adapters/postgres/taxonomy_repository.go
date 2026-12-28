package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Management of series and tags from the admin (F-32). Merges run in a transaction: an error leaves
// no photo half moved.

func (r SeriesRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.SeriesID) error {
	if !isUUID(string(id)) {
		return app.ErrSeriesNotFound
	}
	// photo_series follows by ON DELETE CASCADE: the photos stay, without that series.
	tag, err := r.Pool.Exec(ctx, `DELETE FROM series WHERE portfolio_id = $1 AND id = $2`, pid, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrSeriesNotFound
	}
	return nil
}

func (r SeriesRepository) SetPhotoOrder(ctx context.Context, pid domain.PortfolioID, series domain.SeriesID, photos []domain.PhotoID) error {
	if _, err := r.FindByID(ctx, pid, series); err != nil {
		return err
	}
	ids := make([]string, 0, len(photos))
	for _, p := range photos {
		if isUUID(string(p)) {
			ids = append(ids, string(p))
		}
	}
	_, err := r.Pool.Exec(ctx, `
		UPDATE photo_series ps SET position = o.ord - 1
		FROM unnest($3::uuid[]) WITH ORDINALITY AS o(photo_id, ord)
		WHERE ps.portfolio_id = $1 AND ps.series_id = $2 AND ps.photo_id = o.photo_id`, pid, series, ids)
	return err
}

func (r SeriesRepository) Merge(ctx context.Context, pid domain.PortfolioID, from, into domain.SeriesID) error {
	for _, id := range []domain.SeriesID{from, into} {
		if _, err := r.FindByID(ctx, pid, id); err != nil {
			return err
		}
	}
	if from == into {
		return nil
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO photo_series (portfolio_id, photo_id, series_id, position)
			SELECT ps.portfolio_id, ps.photo_id, $3,
				(SELECT coalesce(max(position) + 1, 0) FROM photo_series WHERE portfolio_id = $1 AND series_id = $3)
				+ row_number() OVER (ORDER BY ps.position, ps.photo_id) - 1
			FROM photo_series ps
			WHERE ps.portfolio_id = $1 AND ps.series_id = $2
			  AND NOT EXISTS (SELECT 1 FROM photo_series x WHERE x.portfolio_id = $1 AND x.series_id = $3 AND x.photo_id = ps.photo_id)`,
			pid, from, into)
		if err != nil {
			return fmt.Errorf("series merge: %w", err)
		}
		if _, err = tx.Exec(ctx, `UPDATE books SET series_id = $3 WHERE portfolio_id = $1 AND series_id = $2`, pid, from, into); err != nil {
			return fmt.Errorf("series merge: %w", err)
		}
		_, err = tx.Exec(ctx, `DELETE FROM series WHERE portfolio_id = $1 AND id = $2`, pid, from)
		return err
	})
}

func (r TagRepository) ListWithCounts(ctx context.Context, pid domain.PortfolioID) ([]app.TagUsage, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT t.id, t.portfolio_id, t.slug, t.label, count(pt.photo_id)
		FROM tags t
		LEFT JOIN photo_tags pt ON pt.tag_id = t.id AND pt.portfolio_id = t.portfolio_id
		WHERE t.portfolio_id = $1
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

func (r TagRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.TagID) error {
	if !isUUID(string(id)) {
		return app.ErrTagNotFound
	}
	tag, err := r.Pool.Exec(ctx, `DELETE FROM tags WHERE portfolio_id = $1 AND id = $2`, pid, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return app.ErrTagNotFound
	}
	return nil
}

func (r TagRepository) Merge(ctx context.Context, pid domain.PortfolioID, from, into domain.TagID) error {
	for _, id := range []domain.TagID{from, into} {
		if !isUUID(string(id)) {
			return app.ErrTagNotFound
		}
		var n int
		if err := r.Pool.QueryRow(ctx, `SELECT count(*) FROM tags WHERE portfolio_id = $1 AND id = $2`, pid, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return app.ErrTagNotFound
		}
	}
	if from == into {
		return nil
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO photo_tags (portfolio_id, photo_id, tag_id, source, accepted_at)
			SELECT portfolio_id, photo_id, $3, source, accepted_at FROM photo_tags
			WHERE portfolio_id = $1 AND tag_id = $2
			ON CONFLICT (photo_id, tag_id) DO NOTHING`, pid, from, into)
		if err != nil {
			return fmt.Errorf("tag merge: %w", err)
		}
		_, err = tx.Exec(ctx, `DELETE FROM tags WHERE portfolio_id = $1 AND id = $2`, pid, from)
		return err
	})
}
