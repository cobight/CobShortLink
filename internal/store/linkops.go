package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

const linkOperationCols = `id, batch_id, action, actor_id, actor_name, link_id, domain_id, domain_host,
	code, mode, title, target_url, status, item_count, items_json, before_json,
	after_json, source_id, restored_at, restore_op_id, created_at`

const linkOperationSelect = `SELECT ` + linkOperationCols + ` FROM link_operations`

// LinkOperationFilter 是操作记录列表的筛选条件。
type LinkOperationFilter struct {
	Action   string
	Keyword  string
	ActorID  int64
	DomainID int64
	From     int64
	To       int64
	Page     int
	PageSize int
}

func marshalSnapshot(s *model.LinkSnapshot) string {
	if s == nil {
		return ""
	}
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b)
}

func unmarshalSnapshot(raw string) *model.LinkSnapshot {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	s := &model.LinkSnapshot{}
	if err := json.Unmarshal([]byte(raw), s); err != nil {
		return nil
	}
	return s
}

func scanLinkOperation(sc rowScanner) (*model.LinkOperation, error) {
	op := &model.LinkOperation{}
	var actorID, linkID, sourceID, restoredAt, restoreOpID sql.NullInt64
	var itemsRaw, beforeRaw, afterRaw string
	err := sc.Scan(
		&op.ID, &op.BatchID, &op.Action, &actorID, &op.ActorName, &linkID, &op.DomainID, &op.DomainHost,
		&op.Code, &op.Mode, &op.Title, &op.TargetURL, &op.Status, &op.ItemCount, &itemsRaw, &beforeRaw,
		&afterRaw, &sourceID, &restoredAt, &restoreOpID, &op.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	if actorID.Valid {
		v := actorID.Int64
		op.ActorID = &v
	}
	if linkID.Valid {
		v := linkID.Int64
		op.LinkID = &v
	}
	if sourceID.Valid {
		v := sourceID.Int64
		op.SourceID = &v
	}
	if restoredAt.Valid {
		v := restoredAt.Int64
		op.RestoredAt = &v
	}
	if restoreOpID.Valid {
		v := restoreOpID.Int64
		op.RestoreOpID = &v
	}
	if itemsRaw != "" {
		_ = json.Unmarshal([]byte(itemsRaw), &op.Items)
	}
	op.Before = unmarshalSnapshot(beforeRaw)
	op.After = unmarshalSnapshot(afterRaw)
	op.CanRestore = op.Action == model.LinkOpDelete && op.ItemCount == 1 && op.RestoredAt == nil && op.Before != nil
	return op, nil
}

func insertLinkOperation(ctx context.Context, ex execer, op *model.LinkOperation) error {
	if op.ItemCount <= 0 {
		op.ItemCount = 1
	}
	itemsJSON := "[]"
	if len(op.Items) > 0 {
		if b, err := json.Marshal(op.Items); err == nil {
			itemsJSON = string(b)
		}
	}
	var actorID, linkID, sourceID any
	if op.ActorID != nil {
		actorID = *op.ActorID
	}
	if op.LinkID != nil {
		linkID = *op.LinkID
	}
	if op.SourceID != nil {
		sourceID = *op.SourceID
	}
	ts := now()
	res, err := ex.ExecContext(ctx, `INSERT INTO link_operations(
		batch_id, action, actor_id, actor_name, link_id, domain_id, domain_host,
		code, mode, title, target_url, status, item_count, items_json, before_json,
		after_json, source_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.BatchID, op.Action, actorID, op.ActorName, linkID, op.DomainID, op.DomainHost,
		op.Code, op.Mode, op.Title, op.TargetURL, op.Status, op.ItemCount, itemsJSON,
		marshalSnapshot(op.Before), marshalSnapshot(op.After), sourceID, ts)
	if err != nil {
		return translate(err)
	}
	op.ID, _ = res.LastInsertId()
	op.CreatedAt = ts
	return nil
}

// GetLinkOperation 按 ID 读取一条操作记录。
func (s *Store) GetLinkOperation(ctx context.Context, id int64) (*model.LinkOperation, error) {
	op, err := scanLinkOperation(s.db.QueryRowContext(ctx, linkOperationSelect+` WHERE id = ?`, id))
	if err != nil {
		return nil, translate(err)
	}
	return op, nil
}

// ListLinkOperations 分页查询操作记录。
func (s *Store) ListLinkOperations(ctx context.Context, f LinkOperationFilter) ([]*model.LinkOperation, int64, error) {
	where := []string{"1=1"}
	args := []any{}
	switch f.Action {
	case model.LinkOpCreate, model.LinkOpUpdate, model.LinkOpDelete, model.LinkOpRestore:
		where = append(where, "action = ?")
		args = append(args, f.Action)
	}
	if f.ActorID > 0 {
		where = append(where, "actor_id = ?")
		args = append(args, f.ActorID)
	}
	if f.DomainID > 0 {
		where = append(where, "domain_id = ?")
		args = append(args, f.DomainID)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(batch_id LIKE ? OR domain_host LIKE ? OR code LIKE ? OR title LIKE ? OR actor_name LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	if f.From > 0 {
		where = append(where, "created_at >= ?")
		args = append(args, f.From)
	}
	if f.To > 0 {
		where = append(where, "created_at <= ?")
		args = append(args, f.To)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM link_operations`+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	size := f.PageSize
	if size <= 0 || size > 200 {
		size = 20
	}
	args = append(args, size, (page-1)*size)
	rows, err := s.db.QueryContext(ctx, linkOperationSelect+clause+` ORDER BY id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.LinkOperation{}
	for rows.Next() {
		op, err := scanLinkOperation(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, op)
	}
	return out, total, rows.Err()
}

// CreateLinksWithOperation 在同一事务内插入一批链接并写入一条操作记录，
// 任一步失败都会整体回滚。
func (s *Store) CreateLinksWithOperation(ctx context.Context, links []*model.Link, op *model.LinkOperation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, l := range links {
		if err := insertLink(ctx, tx, l); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if op != nil {
		op.Items = make([]model.LinkSnapshot, 0, len(links))
		for _, l := range links {
			op.Items = append(op.Items, *l.Snapshot())
		}
		op.ItemCount = len(links)
		if err := insertLinkOperation(ctx, tx, op); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// UpdateLinkWithOperation 在同一事务内更新链接并写入操作记录。
func (s *Store) UpdateLinkWithOperation(ctx context.Context, l *model.Link, op *model.LinkOperation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := updateLinkRow(ctx, tx, l); err != nil {
		_ = tx.Rollback()
		return err
	}
	if op != nil {
		if err := insertLinkOperation(ctx, tx, op); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// DeleteLinkWithOperation 在同一事务内删除链接并写入操作记录。
func (s *Store) DeleteLinkWithOperation(ctx context.Context, id int64, op *model.LinkOperation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := deleteLinkRow(ctx, tx, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if op != nil {
		if err := insertLinkOperation(ctx, tx, op); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// RestoreLinkWithOperation 在一个事务内完成删除记录的恢复：
// 再次校验未被恢复、短码未被占用，然后重建链接并写入恢复记录。
func (s *Store) RestoreLinkWithOperation(ctx context.Context, deleteOpID int64, l *model.Link, op *model.LinkOperation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var restoredAt sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT restored_at FROM link_operations WHERE id = ? AND action = 'delete'`,
		deleteOpID).Scan(&restoredAt); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if restoredAt.Valid {
		_ = tx.Rollback()
		return model.NewError("conflict", "该链接已恢复过，不能重复恢复")
	}
	var exists int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM links WHERE domain_id = ? AND code = ?`,
		l.DomainID, l.Code).Scan(&exists); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if exists > 0 {
		_ = tx.Rollback()
		return model.NewError("code_conflict", "短码已被占用，无法恢复")
	}
	if err := insertLink(ctx, tx, l); err != nil {
		_ = tx.Rollback()
		return err
	}
	linkID := l.ID
	op.LinkID = &linkID
	op.SourceID = &deleteOpID
	op.Items = []model.LinkSnapshot{*l.Snapshot()}
	op.ItemCount = 1
	if err := insertLinkOperation(ctx, tx, op); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE link_operations SET restored_at = ?, restore_op_id = ? WHERE id = ? AND restored_at IS NULL`,
		now(), op.ID, deleteOpID); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	return tx.Commit()
}
