package store

import (
	"context"
	"database/sql"

	"github.com/cobight/CobShortLink/internal/model"
)

func (s *Store) CreateSession(ctx context.Context, sess *model.Session) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions(token_hash, user_id, ip, ua, created_at, last_seen_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sess.TokenHash, sess.UserID, sess.IP, sess.UA, sess.CreatedAt, sess.LastSeenAt, sess.ExpiresAt)
	return translate(err)
}

// GetSessionUser 通过一次查询将会话、用户与角色关联起来，
// 并拒绝已过期的会话。
func (s *Store) GetSessionUser(ctx context.Context, tokenHash string, at int64) (*model.Session, *model.User, error) {
	sess := &model.Session{}
	var u model.User
	var status, mustChange int
	var lastLogin, createdBy sql.NullInt64
	var r model.Role
	var perms string
	var system int
	err := s.db.QueryRowContext(ctx, `SELECT
			s.token_hash, s.user_id, s.ip, s.ua, s.created_at, s.last_seen_at, s.expires_at,
			`+userCols+`
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		JOIN roles r ON r.id = u.role_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, at).Scan(
		&sess.TokenHash, &sess.UserID, &sess.IP, &sess.UA, &sess.CreatedAt, &sess.LastSeenAt, &sess.ExpiresAt,
		&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.RoleID, &status, &mustChange,
		&lastLogin, &createdBy, &u.CreatedAt, &u.UpdatedAt,
		&r.ID, &r.Code, &r.Name, &r.Description, &perms, &system, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, nil, translate(err)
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
	return sess, &u, nil
}

func (s *Store) TouchSession(ctx context.Context, tokenHash string, at int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, at, tokenHash)
	return translate(err)
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return translate(err)
}

func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, keepHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepHash)
	return translate(err)
}

func (s *Store) DeleteSessionsForUser(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return translate(err)
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, at int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, at)
	if err != nil {
		return 0, translate(err)
	}
	return res.RowsAffected()
}
