package store

import (
	"context"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

type VisitFilter struct {
	OwnerID  int64
	DomainID int64
	LinkID   int64
	IP       string
	Country  string
	Result   string
	From     int64
	To       int64
	Page     int
	PageSize int
}

type CountryCount struct {
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	Count       int64  `json:"count"`
}

type LinkStats struct {
	Total    int64          `json:"total"`
	Hit      int64          `json:"hit"`
	Blocked  int64          `json:"blocked"`
	Disabled int64          `json:"disabled"`
	Expired  int64          `json:"expired"`
	Error    int64          `json:"error"`
	Top      []CountryCount `json:"topCountries"`
}

func (s *Store) InsertVisits(ctx context.Context, visits []*model.Visit) error {
	if len(visits) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO visits(link_id, domain_id, visited_at, result, status_code,
		ip, ip_source, country, country_code, ua, referer) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, v := range visits {
		if _, err := stmt.ExecContext(ctx, v.LinkID, v.DomainID, v.VisitedAt, v.Result, v.StatusCode,
			v.IP, v.IPSource, v.Country, v.CountryCode, v.UA, v.Referer); err != nil {
			tx.Rollback()
			// 已排队的访问记录可能引用了刚被删除的链接。回退为
			// 逐行插入并静默跳过孤儿记录，避免一次竞态
			// 导致整批丢失。
			return s.insertVisitsSkippingOrphans(ctx, visits)
		}
	}
	return tx.Commit()
}

func (s *Store) insertVisitsSkippingOrphans(ctx context.Context, visits []*model.Visit) error {
	for _, v := range visits {
		_, err := s.db.ExecContext(ctx, `INSERT INTO visits(link_id, domain_id, visited_at, result, status_code,
			ip, ip_source, country, country_code, ua, referer) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.LinkID, v.DomainID, v.VisitedAt, v.Result, v.StatusCode,
			v.IP, v.IPSource, v.Country, v.CountryCode, v.UA, v.Referer)
		if err != nil && !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
			return err
		}
	}
	return nil
}

func (f VisitFilter) where() (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	if f.OwnerID > 0 {
		where = append(where, "v.link_id IN (SELECT id FROM links WHERE created_by = ?)")
		args = append(args, f.OwnerID)
	}
	if f.DomainID > 0 {
		where = append(where, "v.domain_id = ?")
		args = append(args, f.DomainID)
	}
	if f.LinkID > 0 {
		where = append(where, "v.link_id = ?")
		args = append(args, f.LinkID)
	}
	if strings.TrimSpace(f.IP) != "" {
		where = append(where, "v.ip = ?")
		args = append(args, strings.TrimSpace(f.IP))
	}
	if strings.TrimSpace(f.Country) != "" {
		where = append(where, "v.country_code = ?")
		args = append(args, strings.ToUpper(strings.TrimSpace(f.Country)))
	}
	if strings.TrimSpace(f.Result) != "" {
		where = append(where, "v.result = ?")
		args = append(args, strings.TrimSpace(f.Result))
	}
	if f.From > 0 {
		where = append(where, "v.visited_at >= ?")
		args = append(args, f.From)
	}
	if f.To > 0 {
		where = append(where, "v.visited_at <= ?")
		args = append(args, f.To)
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

func (s *Store) ListVisits(ctx context.Context, f VisitFilter) ([]*model.Visit, int64, error) {
	clause, args := f.where()
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM visits v`+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 500 {
		f.PageSize = 20
	}
	args = append(args, f.PageSize, (f.Page-1)*f.PageSize)
	rows, err := s.db.QueryContext(ctx, `SELECT v.id, v.link_id, v.domain_id, d.host, l.code, v.visited_at, v.result, v.status_code,
		v.ip, v.ip_source, v.country, v.country_code, v.ua, v.referer
		FROM visits v
		LEFT JOIN domains d ON d.id = v.domain_id
		LEFT JOIN links l ON l.id = v.link_id`+clause+` ORDER BY v.visited_at DESC, v.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.Visit{}
	for rows.Next() {
		v := &model.Visit{}
		if err := rows.Scan(&v.ID, &v.LinkID, &v.DomainID, &v.DomainHost, &v.LinkCode, &v.VisitedAt, &v.Result,
			&v.StatusCode, &v.IP, &v.IPSource, &v.Country, &v.CountryCode, &v.UA, &v.Referer); err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, rows.Err()
}

// ExportVisits 返回用于 CSV 导出的全部匹配记录（有上限）。
func (s *Store) ExportVisits(ctx context.Context, f VisitFilter, limit int) ([]*model.Visit, error) {
	clause, args := f.where()
	if limit <= 0 || limit > 100000 {
		limit = 100000
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `SELECT v.id, v.link_id, v.domain_id, d.host, l.code, v.visited_at, v.result, v.status_code,
		v.ip, v.ip_source, v.country, v.country_code, v.ua, v.referer
		FROM visits v
		LEFT JOIN domains d ON d.id = v.domain_id
		LEFT JOIN links l ON l.id = v.link_id`+clause+` ORDER BY v.visited_at DESC, v.id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.Visit{}
	for rows.Next() {
		v := &model.Visit{}
		if err := rows.Scan(&v.ID, &v.LinkID, &v.DomainID, &v.DomainHost, &v.LinkCode, &v.VisitedAt, &v.Result,
			&v.StatusCode, &v.IP, &v.IPSource, &v.Country, &v.CountryCode, &v.UA, &v.Referer); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) ClearVisits(ctx context.Context, f VisitFilter) (int64, error) {
	clause, args := f.where()
	// where() 使用 v 别名，删除时用子查询保持条件一致。
	res, err := s.db.ExecContext(ctx, `DELETE FROM visits WHERE id IN (SELECT v.id FROM visits v`+clause+`)`, args...)
	if err != nil {
		return 0, translate(err)
	}
	return res.RowsAffected()
}

func (s *Store) DeleteVisitsBefore(ctx context.Context, ts int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM visits WHERE visited_at < ?`, ts)
	if err != nil {
		return 0, translate(err)
	}
	return res.RowsAffected()
}

func (s *Store) LinkStats(ctx context.Context, linkID int64) (*LinkStats, error) {
	stats := &LinkStats{Top: []CountryCount{}}
	rows, err := s.db.QueryContext(ctx, `SELECT result, COUNT(1) FROM visits WHERE link_id = ? GROUP BY result`, linkID)
	if err != nil {
		return nil, translate(err)
	}
	for rows.Next() {
		var result string
		var n int64
		if err := rows.Scan(&result, &n); err != nil {
			rows.Close()
			return nil, err
		}
		switch result {
		case model.VisitResultHit:
			stats.Hit = n
		case model.VisitResultBlocked:
			stats.Blocked = n
		case model.VisitResultDisabled:
			stats.Disabled = n
		case model.VisitResultExpired:
			stats.Expired = n
		case model.VisitResultError:
			stats.Error = n
		}
		stats.Total += n
	}
	rows.Close()
	top, err := s.db.QueryContext(ctx, `SELECT country, country_code, COUNT(1) AS n FROM visits
		WHERE link_id = ? AND country_code <> '' GROUP BY country_code ORDER BY n DESC LIMIT 10`, linkID)
	if err != nil {
		return nil, translate(err)
	}
	defer top.Close()
	for top.Next() {
		var c CountryCount
		if err := top.Scan(&c.Country, &c.CountryCode, &c.Count); err != nil {
			return nil, err
		}
		stats.Top = append(stats.Top, c)
	}
	return stats, top.Err()
}
