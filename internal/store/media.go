package store

import (
	"context"
	"database/sql"

	"github.com/cobight/CobShortLink/internal/model"
)

const mediaCols = `m.id, m.public_id, m.rel_path, m.thumb_path, m.mime, m.width, m.height, m.size_bytes, m.sha256, m.created_by, m.created_at`

func scanMedia(sc rowScanner, m *model.Media, refCount *int64) error {
	var createdBy sql.NullInt64
	if err := sc.Scan(&m.ID, &m.PublicID, &m.RelPath, &m.ThumbPath, &m.Mime, &m.Width, &m.Height,
		&m.SizeBytes, &m.SHA256, &createdBy, &m.CreatedAt, refCount); err != nil {
		return err
	}
	if createdBy.Valid {
		v := createdBy.Int64
		m.CreatedBy = &v
	}
	return nil
}

func (s *Store) CreateMedia(ctx context.Context, m *model.Media) error {
	var createdBy any
	if m.CreatedBy != nil {
		createdBy = *m.CreatedBy
	}
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO media(public_id, rel_path, thumb_path, mime, width, height, size_bytes, sha256, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.PublicID, m.RelPath, m.ThumbPath, m.Mime, m.Width, m.Height, m.SizeBytes, m.SHA256, createdBy, ts)
	if err != nil {
		return translate(err)
	}
	m.ID, _ = res.LastInsertId()
	m.CreatedAt = ts
	return nil
}

func (s *Store) GetMedia(ctx context.Context, id int64) (*model.Media, error) {
	var ref int64
	m := &model.Media{}
	err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id) FROM media m WHERE m.id = ?`, id), m, &ref)
	if err != nil {
		return nil, translate(err)
	}
	m.RefCount = ref
	return m, nil
}

func (s *Store) GetMediaByPublicID(ctx context.Context, publicID string) (*model.Media, error) {
	var ref int64
	m := &model.Media{}
	err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id) FROM media m WHERE m.public_id = ?`, publicID), m, &ref)
	if err != nil {
		return nil, translate(err)
	}
	m.RefCount = ref
	return m, nil
}

func (s *Store) GetMediaBySHA(ctx context.Context, sha string) (*model.Media, error) {
	var ref int64
	m := &model.Media{}
	err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id) FROM media m WHERE m.sha256 = ?`, sha), m, &ref)
	if err != nil {
		return nil, translate(err)
	}
	m.RefCount = ref
	return m, nil
}

func (s *Store) ListMedia(ctx context.Context, page, pageSize int) ([]*model.Media, int64, error) {
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM media`).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 40
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id)
		FROM media m ORDER BY m.id DESC LIMIT ? OFFSET ?`, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.Media{}
	for rows.Next() {
		var ref int64
		m := &model.Media{}
		if err := scanMedia(rows, m, &ref); err != nil {
			return nil, 0, err
		}
		m.RefCount = ref
		out = append(out, m)
	}
	return out, total, rows.Err()
}

func (s *Store) ListAllMedia(ctx context.Context) ([]*model.Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id) FROM media m`)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.Media{}
	for rows.Next() {
		var ref int64
		m := &model.Media{}
		if err := scanMedia(rows, m, &ref); err != nil {
			return nil, err
		}
		m.RefCount = ref
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMedia(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM media WHERE id = ?`, id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) CountLinksForMedia(ctx context.Context, id int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM links WHERE media_id = ?`, id).Scan(&n)
	return n, translate(err)
}
