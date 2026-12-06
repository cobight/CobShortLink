package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

func encodeCountries(list []string) string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, c := range list {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return strings.Join(out, ",")
}

func decodeCountries(raw string) []string {
	out := []string{}
	for _, p := range strings.Split(raw, ",") {
		if s := strings.ToUpper(strings.TrimSpace(p)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

const linkSelect = `SELECT
	l.id, l.domain_id, l.code, l.mode, l.target_url, l.media_id, l.title, l.status, l.expires_at,
	l.country_allow, l.hit_count, l.last_hit_at, l.created_by, l.updated_by, l.created_at, l.updated_at,
	d.id, d.host, d.base_url, d.name, d.status, d.is_default,
	m.id, m.public_id, m.mime, m.width, m.height, m.size_bytes, m.sha256
	FROM links l
	JOIN domains d ON d.id = l.domain_id
	LEFT JOIN media m ON m.id = l.media_id`

func scanLink(sc rowScanner) (*model.Link, error) {
	l := &model.Link{}
	var expiresAt, lastHit, createdBy, updatedBy sql.NullInt64
	var mediaID, mid sql.NullInt64
	var countryRaw string
	var d model.Domain
	var publicID, mime, sha sql.NullString
	var width, height, sizeBytes sql.NullInt64
	var dStatus, dDefault int
	err := sc.Scan(
		&l.ID, &l.DomainID, &l.Code, &l.Mode, &l.TargetURL, &mediaID, &l.Title, &l.Status, &expiresAt,
		&countryRaw, &l.HitCount, &lastHit, &createdBy, &updatedBy, &l.CreatedAt, &l.UpdatedAt,
		&d.ID, &d.Host, &d.BaseURL, &d.Name, &dStatus, &dDefault,
		&mid, &publicID, &mime, &width, &height, &sizeBytes, &sha,
	)
	d.Status = dStatus
	d.IsDefault = dDefault == 1
	if err != nil {
		return nil, err
	}
	if expiresAt.Valid {
		v := expiresAt.Int64
		l.ExpiresAt = &v
	}
	if lastHit.Valid {
		v := lastHit.Int64
		l.LastHitAt = &v
	}
	if createdBy.Valid {
		v := createdBy.Int64
		l.CreatedBy = &v
	}
	if updatedBy.Valid {
		v := updatedBy.Int64
		l.UpdatedBy = &v
	}
	if mediaID.Valid {
		v := mediaID.Int64
		l.MediaID = &v
	}
	l.CountryAllow = decodeCountries(countryRaw)
	l.Domain = &d
	l.ShortURL = strings.TrimRight(d.BaseURL, "/") + "/" + l.Code
	if mid.Valid && publicID.Valid {
		l.Media = &model.Media{
			ID:        mid.Int64,
			PublicID:  publicID.String,
			Mime:      mime.String,
			Width:     int(width.Int64),
			Height:    int(height.Int64),
			SizeBytes: sizeBytes.Int64,
			SHA256:    sha.String,
		}
	}
	return l, nil
}

func (s *Store) GetLink(ctx context.Context, id int64) (*model.Link, error) {
	l, err := scanLink(s.db.QueryRowContext(ctx, linkSelect+` WHERE l.id = ?`, id))
	if err != nil {
		return nil, translate(err)
	}
	return l, nil
}

// GetLinkForUser 只在链接由指定用户创建时返回记录。
func (s *Store) GetLinkForUser(ctx context.Context, id, ownerID int64) (*model.Link, error) {
	l, err := scanLink(s.db.QueryRowContext(ctx, linkSelect+` WHERE l.id = ? AND l.created_by = ?`, id, ownerID))
	if err != nil {
		return nil, translate(err)
	}
	return l, nil
}

func (s *Store) GetLinkByCode(ctx context.Context, domainID int64, code string) (*model.Link, error) {
	l, err := scanLink(s.db.QueryRowContext(ctx, linkSelect+` WHERE l.domain_id = ? AND l.code = ?`, domainID, code))
	if err != nil {
		return nil, translate(err)
	}
	return l, nil
}

func (s *Store) ListLinks(ctx context.Context, ownerID, domainID int64, keyword, status, mode string, page, pageSize int) ([]*model.Link, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	if ownerID > 0 {
		where = append(where, "l.created_by = ?")
		args = append(args, ownerID)
	}
	if domainID > 0 {
		where = append(where, "l.domain_id = ?")
		args = append(args, domainID)
	}
	if strings.TrimSpace(keyword) != "" {
		kw := "%" + strings.TrimSpace(keyword) + "%"
		where = append(where, "(l.code LIKE ? OR l.target_url LIKE ? OR l.title LIKE ?)")
		args = append(args, kw, kw, kw)
	}
	if status == "1" || status == "0" {
		where = append(where, "l.status = ?")
		args = append(args, status)
	}
	if mode == model.LinkModeRedirect || mode == model.LinkModeImage {
		where = append(where, "l.mode = ?")
		args = append(args, mode)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM links l`+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(ctx, linkSelect+clause+` ORDER BY l.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.Link{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, rows.Err()
}

// execer 抽象 *sql.DB 与 *sql.Tx，便于同一段 SQL
// 在普通写入与事务内复用。
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func insertLink(ctx context.Context, ex execer, l *model.Link) error {
	var media any
	if l.MediaID != nil {
		media = *l.MediaID
	}
	var createdBy, updatedBy any
	if l.CreatedBy != nil {
		createdBy = *l.CreatedBy
		updatedBy = *l.CreatedBy
	}
	ts := now()
	res, err := ex.ExecContext(ctx, `INSERT INTO links(domain_id, code, mode, target_url, media_id, title, status, expires_at,
		country_allow, hit_count, created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
		l.DomainID, l.Code, l.Mode, l.TargetURL, media, l.Title, l.Status, l.ExpiresAt,
		encodeCountries(l.CountryAllow), createdBy, updatedBy, ts, ts)
	if err != nil {
		terr := translate(err)
		if model.ErrorCode(terr) == "conflict" {
			return model.NewError("code_conflict", "该域名下短码已被占用")
		}
		return terr
	}
	l.ID, _ = res.LastInsertId()
	l.CreatedAt, l.UpdatedAt = ts, ts
	return nil
}

func (s *Store) CreateLink(ctx context.Context, l *model.Link) error {
	return insertLink(ctx, s.db, l)
}

func updateLinkRow(ctx context.Context, ex execer, l *model.Link) error {
	var media any
	if l.MediaID != nil {
		media = *l.MediaID
	}
	var updatedBy any
	if l.UpdatedBy != nil {
		updatedBy = *l.UpdatedBy
	}
	res, err := ex.ExecContext(ctx, `UPDATE links SET domain_id = ?, code = ?, mode = ?, target_url = ?, media_id = ?, title = ?,
		status = ?, expires_at = ?, country_allow = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
		l.DomainID, l.Code, l.Mode, l.TargetURL, media, l.Title, l.Status, l.ExpiresAt, encodeCountries(l.CountryAllow),
		updatedBy, now(), l.ID)
	if err != nil {
		terr := translate(err)
		if model.ErrorCode(terr) == "conflict" {
			return model.NewError("code_conflict", "该域名下短码已被占用")
		}
		return terr
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateLink(ctx context.Context, l *model.Link) error {
	return updateLinkRow(ctx, s.db, l)
}

func deleteLinkRow(ctx context.Context, ex execer, id int64) error {
	res, err := ex.ExecContext(ctx, `DELETE FROM links WHERE id = ?`, id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteLink(ctx context.Context, id int64) error {
	return deleteLinkRow(ctx, s.db, id)
}

func (s *Store) SetLinkStatus(ctx context.Context, id int64, status int, updatedBy *int64) error {
	var by any
	if updatedBy != nil {
		by = *updatedBy
	}
	res, err := s.db.ExecContext(ctx, `UPDATE links SET status = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
		status, by, now(), id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) IncrementLinkHit(ctx context.Context, id int64, at int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE links SET hit_count = hit_count + 1, last_hit_at = ? WHERE id = ?`, at, id)
	return translate(err)
}

// LinkCodeExists 检查 (domain_id, code) 唯一性；
// 编辑时可排除指定链接 ID。
func (s *Store) LinkCodeExists(ctx context.Context, domainID int64, code string, excludeID int64) (bool, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM links WHERE domain_id = ? AND code = ? AND id <> ?`,
		domainID, code, excludeID).Scan(&n)
	return n > 0, translate(err)
}
