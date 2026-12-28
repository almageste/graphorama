package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// EditionRepository stores the limited editions (editions and edition_copies tables, F-70, F-73).
type EditionRepository struct{ Pool *pgxpool.Pool }

var _ app.EditionRepository = EditionRepository{}

const editionColumns = `id, portfolio_id, photo_id, product_id, size, signed, created_at, closed_at`

func scanEdition(row pgx.Row) (domain.EditionRegister, error) {
	var e domain.EditionRegister
	err := row.Scan(&e.ID, &e.PortfolioID, &e.PhotoID, &e.ProductID, &e.Size, &e.Signed, &e.CreatedAt, &e.ClosedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, app.ErrEditionNotFound
	}
	e.CreatedAt, e.ClosedAt = e.CreatedAt.UTC(), utcPtr(e.ClosedAt)
	return e, err
}

func (r EditionRepository) Create(ctx context.Context, e domain.Edition) error {
	if !isUUID(string(e.PhotoID)) {
		return app.ErrPhotoNotFound
	}
	if !isUUID(string(e.ProductID)) {
		return app.ErrProductNotFound
	}
	_, err := r.Pool.Exec(ctx, `INSERT INTO editions (`+editionColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		e.ID, e.PortfolioID, e.PhotoID, e.ProductID, e.Size, e.Signed, e.CreatedAt, e.ClosedAt)
	switch {
	case isUniqueViolation(err):
		return app.ErrDuplicateEdition
	case foreignKeyConstraint(err) == "editions_product_id_portfolio_id_fkey":
		return app.ErrProductNotFound
	case isForeignKeyViolation(err):
		return app.ErrPhotoNotFound
	}
	return err
}

func (r EditionRepository) Find(ctx context.Context, pid domain.PortfolioID, id domain.EditionID) (domain.EditionRegister, error) {
	if !isUUID(string(id)) {
		return domain.EditionRegister{}, app.ErrEditionNotFound
	}
	e, err := scanEdition(r.Pool.QueryRow(ctx, `SELECT `+editionColumns+` FROM editions WHERE portfolio_id = $1 AND id = $2`, pid, id))
	if err != nil {
		return domain.EditionRegister{}, err
	}
	list := []domain.EditionRegister{e}
	if err := addCopies(ctx, r.Pool, pid, list); err != nil {
		return domain.EditionRegister{}, err
	}
	return list[0], nil
}

func (r EditionRepository) ListByPhoto(ctx context.Context, pid domain.PortfolioID, photo domain.PhotoID) ([]domain.EditionRegister, error) {
	if !isUUID(string(photo)) {
		return nil, nil
	}
	rows, err := r.Pool.Query(ctx, `SELECT `+editionColumns+` FROM editions WHERE portfolio_id = $1 AND photo_id = $2 ORDER BY created_at, id`, pid, photo)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.EditionRegister, error) { return scanEdition(row) })
	if err != nil {
		return nil, err
	}
	return list, addCopies(ctx, r.Pool, pid, list)
}

// Change locks the edition for the time of fn: the next change starts from its result.
func (r EditionRepository) Change(ctx context.Context, pid domain.PortfolioID, id domain.EditionID, fn func(*domain.EditionRegister) error) (domain.EditionRegister, error) {
	if !isUUID(string(id)) {
		return domain.EditionRegister{}, app.ErrEditionNotFound
	}
	var out domain.EditionRegister
	err := pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) (err error) {
		out, err = changeEdition(ctx, tx, pid, id, fn)
		return err
	})
	if isForeignKeyViolation(err) {
		err = app.ErrOrderNotFound
	}
	if err != nil {
		return domain.EditionRegister{}, err
	}
	return out, nil
}

// changeEdition is Change within a transaction.
func changeEdition(ctx context.Context, tx pgx.Tx, pid domain.PortfolioID, id domain.EditionID, fn func(*domain.EditionRegister) error) (domain.EditionRegister, error) {
	var out domain.EditionRegister
	e, err := scanEdition(tx.QueryRow(ctx, `SELECT `+editionColumns+` FROM editions WHERE portfolio_id = $1 AND id = $2 FOR UPDATE`, pid, id))
	if err != nil {
		return out, err
	}
	list := []domain.EditionRegister{e}
	if err := addCopies(ctx, tx, pid, list); err != nil {
		return out, err
	}
	out = list[0]
	before, reservations := slices.Clone(out.Copies), slices.Clone(out.Reservations)
	if err := fn(&out); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `UPDATE editions SET size = $3, signed = $4, closed_at = $5 WHERE portfolio_id = $1 AND id = $2`,
		pid, id, out.Size, out.Signed, out.ClosedAt); err != nil {
		return out, err
	}
	// The lines that end come first: their number may go to a new line.
	var added []domain.EditionCopy
	for _, c := range out.Copies {
		i := slices.IndexFunc(before, func(b domain.EditionCopy) bool { return b.ID == c.ID })
		if i < 0 {
			added = append(added, c)
			continue
		}
		if before[i] == c {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE edition_copies SET status = $4, holder = $5, note = $6, signed_at = $7, ended_at = $8
			WHERE portfolio_id = $1 AND edition_id = $2 AND id = $3`,
			pid, id, c.ID, c.Status, c.Holder, c.Note, c.SignedAt, c.EndedAt); err != nil {
			return out, err
		}
	}
	for _, c := range added {
		if _, err := tx.Exec(ctx, `INSERT INTO edition_copies (portfolio_id, edition_id, id, number, proof, status, order_id, test,
				holder, note, assigned_at, signed_at, ended_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			pid, id, c.ID, c.Number, c.Proof, c.Status, nullIfZero(string(c.OrderID)), c.Test,
			c.Holder, c.Note, c.AssignedAt, c.SignedAt, c.EndedAt); err != nil {
			return out, err
		}
	}
	if !slices.Equal(reservations, out.Reservations) {
		if _, err := tx.Exec(ctx, `DELETE FROM edition_reservations WHERE portfolio_id = $1 AND edition_id = $2`, pid, id); err != nil {
			return out, err
		}
		for _, x := range out.Reservations {
			if _, err := tx.Exec(ctx, `INSERT INTO edition_reservations (portfolio_id, edition_id, id, buyer, test, expires_at)
				VALUES ($1, $2, $3, $4, $5, $6)`, pid, id, x.ID, x.Buyer, x.Test, x.ExpiresAt); err != nil {
				return out, err
			}
		}
	}
	domain.SortCopies(out.Copies)
	return out, nil
}

func (r EditionRepository) Numbered(ctx context.Context, pid domain.PortfolioID, product domain.ProductID, at time.Time) (bool, error) {
	if !isUUID(string(product)) {
		return false, nil
	}
	var numbered bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM editions e
		JOIN edition_copies c ON c.portfolio_id = e.portfolio_id AND c.edition_id = e.id
		WHERE e.portfolio_id = $1 AND e.product_id = $2 AND NOT c.test)
		OR EXISTS (SELECT 1 FROM editions e
		JOIN edition_reservations r ON r.portfolio_id = e.portfolio_id AND r.edition_id = e.id
		WHERE e.portfolio_id = $1 AND e.product_id = $2 AND NOT r.test AND r.expires_at > $3)`, pid, product, at).Scan(&numbered)
	return numbered, err
}

func (r EditionRepository) HasProduct(ctx context.Context, pid domain.PortfolioID, product domain.ProductID) (bool, error) {
	if !isUUID(string(product)) {
		return false, nil
	}
	var found bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM editions WHERE portfolio_id = $1 AND product_id = $2)`, pid, product).Scan(&found)
	return found, err
}

func (r EditionRepository) Delete(ctx context.Context, pid domain.PortfolioID, id domain.EditionID) error {
	if !isUUID(string(id)) {
		return app.ErrEditionNotFound
	}
	ct, err := r.Pool.Exec(ctx, `DELETE FROM editions WHERE portfolio_id = $1 AND id = $2`, pid, id)
	switch {
	case isForeignKeyViolation(err):
		return app.ErrEditionInUse
	case err != nil:
		return err
	case ct.RowsAffected() == 0:
		return app.ErrEditionNotFound
	}
	return nil
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// addCopies completes the editions with their registers and their reservations.
func addCopies(ctx context.Context, q querier, pid domain.PortfolioID, list []domain.EditionRegister) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	index := map[domain.EditionID]int{}
	for i, e := range list {
		ids[i], index[e.ID] = string(e.ID), i
	}
	rows, err := q.Query(ctx, `SELECT edition_id, id, number, proof, status, coalesce(order_id::text, ''), test, holder, note, assigned_at, signed_at, ended_at
		FROM edition_copies WHERE portfolio_id = $1 AND edition_id = ANY($2::uuid[])`, pid, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e domain.EditionID
		var c domain.EditionCopy
		if err := rows.Scan(&e, &c.ID, &c.Number, &c.Proof, &c.Status, &c.OrderID, &c.Test, &c.Holder, &c.Note, &c.AssignedAt, &c.SignedAt, &c.EndedAt); err != nil {
			return err
		}
		c.AssignedAt, c.SignedAt, c.EndedAt = c.AssignedAt.UTC(), utcPtr(c.SignedAt), utcPtr(c.EndedAt)
		x := &list[index[e]]
		x.Copies = append(x.Copies, c)
	}
	for i := range list {
		domain.SortCopies(list[i].Copies)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT edition_id, id, buyer, test, expires_at FROM edition_reservations
		WHERE portfolio_id = $1 AND edition_id = ANY($2::uuid[]) ORDER BY expires_at, id`, pid, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e domain.EditionID
		var x domain.EditionReservation
		if err := rows.Scan(&e, &x.ID, &x.Buyer, &x.Test, &x.ExpiresAt); err != nil {
			return err
		}
		x.ExpiresAt = x.ExpiresAt.UTC()
		reg := &list[index[e]]
		reg.Reservations = append(reg.Reservations, x)
	}
	return rows.Err()
}
