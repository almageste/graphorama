package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// SourceRepository stores the master folders and where the photos come from (F-86, F-87).
type SourceRepository struct{ Pool *pgxpool.Pool }

var _ app.SourceRepository = SourceRepository{}

func (r SourceRepository) SaveMaster(ctx context.Context, m domain.MasterFolder) error {
	if !isUUID(string(m.ID)) {
		return app.ErrMasterNotFound
	}
	_, err := r.Pool.Exec(ctx, `INSERT INTO master_folders (id, portfolio_id, name, created_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (id, portfolio_id) DO UPDATE SET name = EXCLUDED.name`, m.ID, m.PortfolioID, m.Name, m.CreatedAt)
	if isUniqueViolation(err) {
		return app.ErrDuplicateMaster
	}
	return err
}

func (r SourceRepository) ListMasters(ctx context.Context, pid domain.PortfolioID) ([]app.MasterUsage, error) {
	rows, err := r.Pool.Query(ctx, `SELECT m.id, m.portfolio_id, m.name, m.created_at,
			(SELECT count(DISTINCT l.photo_id) FROM photo_locations l WHERE l.portfolio_id = m.portfolio_id AND l.master_folder_id = m.id)
		FROM master_folders m WHERE m.portfolio_id = $1 ORDER BY lower(m.name)`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.MasterUsage, error) {
		var u app.MasterUsage
		m := &u.Master
		err := row.Scan(&m.ID, &m.PortfolioID, &m.Name, &m.CreatedAt, &u.Photos)
		m.CreatedAt = m.CreatedAt.UTC()
		return u, err
	})
}

func (r SourceRepository) DeleteMaster(ctx context.Context, pid domain.PortfolioID, id domain.MasterFolderID) error {
	if !isUUID(string(id)) {
		return app.ErrMasterNotFound
	}
	ct, err := r.Pool.Exec(ctx, `DELETE FROM master_folders WHERE portfolio_id = $1 AND id = $2`, pid, id)
	if err == nil && ct.RowsAffected() == 0 {
		return app.ErrMasterNotFound
	}
	return err
}

func (r SourceRepository) SaveSource(ctx context.Context, s domain.PhotoSource) error {
	if !isUUID(string(s.PhotoID)) {
		return app.ErrPhotoNotFound
	}
	return pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO photo_sources (photo_id, portfolio_id, export_digest, original_digest, spec_digest, pushed_at)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (photo_id, portfolio_id) DO UPDATE SET export_digest = EXCLUDED.export_digest,
			original_digest = EXCLUDED.original_digest, spec_digest = EXCLUDED.spec_digest, pushed_at = EXCLUDED.pushed_at`,
			s.PhotoID, s.PortfolioID, s.ExportDigest, s.OriginalDigest, s.SpecDigest, s.PushedAt)
		if isForeignKeyViolation(err) {
			return app.ErrPhotoNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM photo_locations WHERE portfolio_id = $1 AND photo_id = $2`, s.PortfolioID, s.PhotoID); err != nil {
			return err
		}
		for _, l := range s.Locations {
			if l.Master != "" && !isUUID(string(l.Master)) {
				return app.ErrMasterNotFound
			}
			_, err := tx.Exec(ctx, `INSERT INTO photo_locations (photo_id, portfolio_id, kind, master_folder_id, path, checked_at)
				VALUES ($1, $2, $3, $4, $5, $6)`, s.PhotoID, s.PortfolioID, l.Kind, nullIfZero(l.Master), l.Path, l.CheckedAt)
			if isForeignKeyViolation(err) {
				return app.ErrMasterNotFound
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (r SourceRepository) ListSources(ctx context.Context, pid domain.PortfolioID) ([]domain.PhotoSource, error) {
	rows, err := r.Pool.Query(ctx, `SELECT photo_id, export_digest, original_digest, spec_digest, pushed_at FROM photo_sources WHERE portfolio_id = $1`, pid)
	if err != nil {
		return nil, err
	}
	index := map[domain.PhotoID]int{}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.PhotoSource, error) {
		s := domain.PhotoSource{PortfolioID: pid}
		err := row.Scan(&s.PhotoID, &s.ExportDigest, &s.OriginalDigest, &s.SpecDigest, &s.PushedAt)
		s.PushedAt = s.PushedAt.UTC()
		index[s.PhotoID] = len(index)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	rows, err = r.Pool.Query(ctx, `SELECT photo_id, kind, coalesce(master_folder_id::text, ''), path, checked_at FROM photo_locations
		WHERE portfolio_id = $1 ORDER BY kind, checked_at DESC, path`, pid)
	if err != nil {
		return nil, err
	}
	var (
		photo domain.PhotoID
		l     domain.SourceLocation
	)
	_, err = pgx.ForEachRow(rows, []any{&photo, &l.Kind, &l.Master, &l.Path, &l.CheckedAt}, func() error {
		// A record written between the two queries is left out.
		if i, ok := index[photo]; ok {
			l.CheckedAt = l.CheckedAt.UTC()
			list[i].Locations = append(list[i].Locations, l)
		}
		return nil
	})
	return list, err
}

func (r SourceRepository) FindSource(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) (domain.PhotoSource, error) {
	s := domain.PhotoSource{PhotoID: photo, PortfolioID: pid}
	if !isUUID(string(photo)) {
		return s, app.ErrNoSource
	}
	err := r.Pool.QueryRow(ctx, `SELECT export_digest, original_digest, spec_digest, pushed_at FROM photo_sources
		WHERE portfolio_id = $1 AND photo_id = $2`, pid, photo).Scan(&s.ExportDigest, &s.OriginalDigest, &s.SpecDigest, &s.PushedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, app.ErrNoSource
	}
	if err != nil {
		return s, err
	}
	s.PushedAt = s.PushedAt.UTC()
	rows, err := r.Pool.Query(ctx, `SELECT kind, coalesce(master_folder_id::text, ''), path, checked_at FROM photo_locations
		WHERE portfolio_id = $1 AND photo_id = $2 ORDER BY kind, checked_at DESC, path`, pid, photo)
	if err != nil {
		return s, err
	}
	s.Locations, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.SourceLocation, error) {
		var l domain.SourceLocation
		err := row.Scan(&l.Kind, &l.Master, &l.Path, &l.CheckedAt)
		l.CheckedAt = l.CheckedAt.UTC()
		return l, err
	})
	return s, err
}
