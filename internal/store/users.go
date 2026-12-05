package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

func encodePerms(perms []string) string {
	if perms == nil {
		perms = []string{}
	}
	b, _ := json.Marshal(perms)
	return string(b)
}

func decodePerms(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRole(sc rowScanner, r *model.Role) error {
	var perms string
	var system int
	if err := sc.Scan(&r.ID, &r.Code, &r.Name, &r.Description, &perms, &system, &r.CreatedAt, &r.UpdatedAt, &r.UserCount); err != nil {
		return err
	}
	r.Permissions = decodePerms(perms)
	r.IsSystem = system == 1
	return nil
}

const roleCols = `id, code, name, description, permissions, is_system, created_at, updated_at,
	(SELECT COUNT(1) FROM users u WHERE u.role_id = roles.id) AS user_count`

// SeedRole 仅在角色 code 不存在时插入内置角色。已有
// 定义保持不变，方便运营调整非超管角色。
func (s *Store) SeedRole(ctx context.Context, r *model.Role) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO roles(code, name, description, permissions, is_system, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?) ON CONFLICT(code) DO NOTHING`,
		r.Code, r.Name, r.Description, encodePerms(r.Permissions), now(), now())
	return translate(err)
}

func (s *Store) ListRoles(ctx context.Context) ([]*model.Role, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+roleCols+` FROM roles ORDER BY is_system DESC, id ASC`)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.Role{}
	for rows.Next() {
		r := &model.Role{}
		if err := scanRole(rows, r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetRole(ctx context.Context, id int64) (*model.Role, error) {
	r := &model.Role{}
	err := scanRole(s.db.QueryRowContext(ctx, `SELECT `+roleCols+` FROM roles WHERE id = ?`, id), r)
	if err != nil {
		return nil, translate(err)
	}
	return r, nil
}

func (s *Store) GetRoleByCode(ctx context.Context, code string) (*model.Role, error) {
	r := &model.Role{}
	err := scanRole(s.db.QueryRowContext(ctx, `SELECT `+roleCols+` FROM roles WHERE code = ?`, code), r)
	if err != nil {
		return nil, translate(err)
	}
	return r, nil
}

func (s *Store) CreateRole(ctx context.Context, r *model.Role) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO roles(code, name, description, permissions, is_system, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, ?, ?)`,
		r.Code, r.Name, r.Description, encodePerms(r.Permissions), ts, ts)
	if err != nil {
		return translate(err)
	}
	r.ID, _ = res.LastInsertId()
	r.CreatedAt, r.UpdatedAt = ts, ts
	return nil
}

func (s *Store) UpdateRole(ctx context.Context, r *model.Role) error {
	res, err := s.db.ExecContext(ctx, `UPDATE roles SET name = ?, description = ?, permissions = ?, updated_at = ? WHERE id = ?`,
		r.Name, r.Description, encodePerms(r.Permissions), now(), r.ID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteRole(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM roles WHERE id = ? AND is_system = 0`, id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) CountUsersWithRole(ctx context.Context, roleID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE role_id = ?`, roleID).Scan(&n)
	return n, translate(err)
}

func scanUser(sc rowScanner, u *model.User) error {
	var status, mustChange int
	var lastLogin, createdBy sql.NullInt64
	var r model.Role
	var perms string
	var system int
	err := sc.Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.RoleID, &status, &mustChange,
		&lastLogin, &createdBy, &u.CreatedAt, &u.UpdatedAt,
		&r.ID, &r.Code, &r.Name, &r.Description, &perms, &system, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if lastLogin.Valid {
		v := lastLogin.Int64
		u.LastLoginAt = &v
	}
	if createdBy.Valid {
		v := createdBy.Int64
		u.CreatedBy = &v
	}
	u.Status = int(status)
	u.MustChangePassword = mustChange == 1
	r.Permissions = decodePerms(perms)
	r.IsSystem = system == 1
	u.Role = &r
	return nil
}

const userCols = `u.id, u.username, u.password_hash, u.display_name, u.role_id, u.status, u.must_change_password,
	u.last_login_at, u.created_by, u.created_at, u.updated_at,
	r.id, r.code, r.name, r.description, r.permissions, r.is_system, r.created_at, r.updated_at`

const userFrom = ` FROM users u JOIN roles r ON r.id = u.role_id`

func (s *Store) CountUsers(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&n)
	return n, translate(err)
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*model.User, error) {
	u := &model.User{}
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+userFrom+` WHERE u.id = ?`, id), u)
	if err != nil {
		return nil, translate(err)
	}
	return u, nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	u := &model.User{}
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+userFrom+` WHERE u.username = ?`, username), u)
	if err != nil {
		return nil, translate(err)
	}
	return u, nil
}

// ListUsers 支持关键字/角色/状态筛选与从 1 开始的分页。
func (s *Store) ListUsers(ctx context.Context, keyword string, roleID, status int64, page, pageSize int) ([]*model.User, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	if strings.TrimSpace(keyword) != "" {
		where = append(where, "(u.username LIKE ? OR u.display_name LIKE ?)")
		kw := "%" + strings.TrimSpace(keyword) + "%"
		args = append(args, kw, kw)
	}
	if roleID > 0 {
		where = append(where, "u.role_id = ?")
		args = append(args, roleID)
	}
	if status >= 0 {
		where = append(where, "u.status = ?")
		args = append(args, status)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1)`+userFrom+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+userFrom+clause+` ORDER BY u.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.User{}
	for rows.Next() {
		u := &model.User{}
		if err := scanUser(rows, u); err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

func (s *Store) CreateUser(ctx context.Context, u *model.User) error {
	var createdBy any
	if u.CreatedBy != nil {
		createdBy = *u.CreatedBy
	}
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO users(username, password_hash, display_name, role_id, status, must_change_password, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		strings.ToLower(u.Username), u.PasswordHash, u.DisplayName, u.RoleID, u.Status, boolInt(u.MustChangePassword), createdBy, ts, ts)
	if err != nil {
		return translate(err)
	}
	u.ID, _ = res.LastInsertId()
	u.CreatedAt, u.UpdatedAt = ts, ts
	return nil
}

func (s *Store) UpdateUser(ctx context.Context, u *model.User) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET display_name = ?, role_id = ?, status = ?, updated_at = ? WHERE id = ?`,
		u.DisplayName, u.RoleID, u.Status, now(), u.ID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) SetUserPassword(ctx context.Context, id int64, hash string, mustChange bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = ?, updated_at = ? WHERE id = ?`,
		hash, boolInt(mustChange), now(), id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (s *Store) TouchLastLogin(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`, now(), now(), id)
	return translate(err)
}

// CountActiveSuperAdmins 统计角色 code 为 super_admin 的启用用户数。
func (s *Store) CountActiveSuperAdmins(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users u JOIN roles r ON r.id = u.role_id
		WHERE r.code = 'super_admin' AND u.status = 1`).Scan(&n)
	return n, translate(err)
}

// GetFirstSuperAdmin 返回一个启用的超级管理员，用于
// 仅限本地的 COB_SHORT_LINK_INSECURE_NO_AUTH 模式。
func (s *Store) GetFirstSuperAdmin(ctx context.Context) (*model.User, error) {
	u := &model.User{}
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+userFrom+`
		WHERE r.code = 'super_admin' AND u.status = 1 ORDER BY u.id ASC LIMIT 1`), u)
	if err != nil {
		return nil, translate(err)
	}
	return u, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
