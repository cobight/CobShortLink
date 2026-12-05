package store

import (
	"context"
	"database/sql"

	"github.com/cobight/CobShortLink/internal/model"
)

const domainCols = `d.id, d.host, d.base_url, d.name, d.status, d.is_default, d.created_by, d.created_at, d.updated_at`

func scanDomain(sc rowScanner, d *model.Domain) error {
	var isDefault int
	var createdBy sql.NullInt64
	if err := sc.Scan(&d.ID, &d.Host, &d.BaseURL, &d.Name, &d.Status, &isDefault, &createdBy, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return err
	}
	d.IsDefault = isDefault == 1
	if createdBy.Valid {
		v := createdBy.Int64
		d.CreatedBy = &v
	}
	return nil
}

func (s *Store) CountDomains(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM domains`).Scan(&n)
	return n, translate(err)
}

func (s *Store) ListDomains(ctx context.Context) ([]*model.Domain, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+domainCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.domain_id = d.id) AS link_count
		FROM domains d ORDER BY d.is_default DESC, d.id ASC`)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.Domain{}
	for rows.Next() {
		d := &model.Domain{}
		var isDefault int
		var createdBy sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Host, &d.BaseURL, &d.Name, &d.Status, &isDefault, &createdBy, &d.CreatedAt, &d.UpdatedAt, &d.LinkCount); err != nil {
			return nil, err
		}
		d.IsDefault = isDefault == 1
		if createdBy.Valid {
			v := createdBy.Int64
			d.CreatedBy = &v
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetDomain(ctx context.Context, id int64) (*model.Domain, error) {
	d := &model.Domain{}
	err := scanDomain(s.db.QueryRowContext(ctx, `SELECT `+domainCols+` FROM domains d WHERE d.id = ?`, id), d)
	if err != nil {
		return nil, translate(err)
	}
	var n int64
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM links WHERE domain_id = ?`, id).Scan(&n)
	d.LinkCount = n
	return d, nil
}

func (s *Store) GetDomainByHost(ctx context.Context, host string) (*model.Domain, error) {
	d := &model.Domain{}
	err := scanDomain(s.db.QueryRowContext(ctx, `SELECT `+domainCols+` FROM domains d WHERE d.host = ?`, host), d)
	if err != nil {
		return nil, translate(err)
	}
	return d, nil
}

func (s *Store) GetDefaultDomain(ctx context.Context) (*model.Domain, error) {
	d := &model.Domain{}
	err := scanDomain(s.db.QueryRowContext(ctx, `SELECT `+domainCols+` FROM domains d WHERE d.is_default = 1 LIMIT 1`), d)
	if err != nil {
		return nil, translate(err)
	}
	return d, nil
}

func (s *Store) CreateDomain(ctx context.Context, d *model.Domain) error {
	var createdBy any
	if d.CreatedBy != nil {
		createdBy = *d.CreatedBy
	}
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO domains(host, base_url, name, status, is_default, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Host, d.BaseURL, d.Name, d.Status, boolInt(d.IsDefault), createdBy, ts, ts)
	if err != nil {
		return translate(err)
	}
	d.ID, _ = res.LastInsertId()
	d.CreatedAt, d.UpdatedAt = ts, ts
	return nil
}

func (s *Store) UpdateDomain(ctx context.Context, d *model.Domain) error {
	res, err := s.db.ExecContext(ctx, `UPDATE domains SET host = ?, base_url = ?, name = ?, status = ?, updated_at = ? WHERE id = ?`,
		d.Host, d.BaseURL, d.Name, d.Status, now(), d.ID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteDomain(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM domains WHERE id = ?`, id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) CountLinksForDomain(ctx context.Context, id int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM links WHERE domain_id = ?`, id).Scan(&n)
	return n, translate(err)
}

// SetDefaultDomain 原子地清除旧默认标记并设置新默认域名。
func (s *Store) SetDefaultDomain(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE domains SET is_default = 0 WHERE is_default = 1`); err != nil {
		tx.Rollback()
		return translate(err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE domains SET is_default = 1, updated_at = ? WHERE id = ?`, now(), id)
	if err != nil {
		tx.Rollback()
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		tx.Rollback()
		return model.ErrNotFound
	}
	return tx.Commit()
}

// SeedDomain 仅在域名表为空时插入域名。
func (s *Store) SeedDomain(ctx context.Context, host, baseURL string) error {
	n, err := s.CountDomains(ctx)
	if err != nil || n > 0 {
		return err
	}
	d := &model.Domain{Host: host, BaseURL: baseURL, Name: "默认域名", Status: 1, IsDefault: true}
	return s.CreateDomain(ctx, d)
}
