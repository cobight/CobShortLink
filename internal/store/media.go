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

func insertMedia(ctx context.Context, ex execer, m *model.Media) error {
	var createdBy any
	if m.CreatedBy != nil {
		createdBy = *m.CreatedBy
	}
	ts := now()
	res, err := ex.ExecContext(ctx, `INSERT INTO media(public_id, rel_path, thumb_path, mime, width, height, size_bytes, sha256, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.PublicID, m.RelPath, m.ThumbPath, m.Mime, m.Width, m.Height, m.SizeBytes, m.SHA256, createdBy, ts)
	if err != nil {
		return translate(err)
	}
	m.ID, _ = res.LastInsertId()
	m.CreatedAt = ts
	return nil
}

func (s *Store) CreateMedia(ctx context.Context, m *model.Media) error {
	return insertMedia(ctx, s.db, m)
}

// CreateMediaForUser 在同一事务内写入全局媒体记录和用户关联。
func (s *Store) CreateMediaForUser(ctx context.Context, m *model.Media, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := insertMedia(ctx, tx, m); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_media(user_id, media_id, created_at)
		VALUES (?, ?, ?)`, userID, m.ID, m.CreatedAt); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	return tx.Commit()
}

// AttachUserMedia 建立或恢复用户与图片的关联。
func (s *Store) AttachUserMedia(ctx context.Context, userID, mediaID int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_media(user_id, media_id, created_at, deleted_at)
		VALUES (?, ?, ?, NULL)
		ON CONFLICT(user_id, media_id) DO UPDATE SET deleted_at = NULL`,
		userID, mediaID, now())
	return translate(err)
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

// GetMediaForUser 只在用户与图片存在有效关联时返回记录。
func (s *Store) GetMediaForUser(ctx context.Context, userID, id int64) (*model.Media, error) {
	var ref int64
	m := &model.Media{}
	err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id)
		FROM media m
		JOIN user_media um ON um.media_id = m.id AND um.user_id = ? AND um.deleted_at IS NULL
		WHERE m.id = ?`, userID, id), m, &ref)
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

// ListMediaForUser 只列出当前用户有效关联的图片。
func (s *Store) ListMediaForUser(ctx context.Context, userID int64, page, pageSize int) ([]*model.Media, int64, error) {
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM user_media um
		WHERE um.user_id = ? AND um.deleted_at IS NULL`, userID).Scan(&total); err != nil {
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
		FROM media m
		JOIN user_media um ON um.media_id = m.id
		WHERE um.user_id = ? AND um.deleted_at IS NULL
		ORDER BY um.id DESC LIMIT ? OFFSET ?`, userID, pageSize, (page-1)*pageSize)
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

// DeleteUserMedia 只对关联做逻辑删除，不动 media 与磁盘文件。
func (s *Store) DeleteUserMedia(ctx context.Context, userID, mediaID int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE user_media SET deleted_at = ?
		WHERE user_id = ? AND media_id = ? AND deleted_at IS NULL`, now(), userID, mediaID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// ListOrphanMedia 返回既没有任何有效用户关联、也没有链接引用的图片。
func (s *Store) ListOrphanMedia(ctx context.Context) ([]*model.Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+`,
		(SELECT COUNT(1) FROM links l WHERE l.media_id = m.id)
		FROM media m
		WHERE NOT EXISTS (SELECT 1 FROM user_media um WHERE um.media_id = m.id AND um.deleted_at IS NULL)
		  AND NOT EXISTS (SELECT 1 FROM links l WHERE l.media_id = m.id)`)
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

// DeleteMedia 物理删除全局媒体及其所有用户关联；
// 事务内再次确认无有效关联、无链接引用，避免与并发上传/建链竞争。
func (s *Store) DeleteMedia(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var active, refs int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM user_media WHERE media_id = ? AND deleted_at IS NULL`, id).Scan(&active); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM links WHERE media_id = ?`, id).Scan(&refs); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if active > 0 || refs > 0 {
		_ = tx.Rollback()
		return model.ErrInUse
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_media WHERE media_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM media WHERE id = ?`, id)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_ = tx.Rollback()
		return model.ErrNotFound
	}
	return tx.Commit()
}
