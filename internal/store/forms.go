package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

const defaultFormSchemaJSON = `{"version":1,"rules":[],"settings":{}}`

// FormTemplateFilter 是表单模板列表的查询条件。
type FormTemplateFilter struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
}

// FormFilter 是表单列表的查询条件。
type FormFilter struct {
	Keyword    string
	Status     string
	TemplateID int64
	Page       int
	PageSize   int
}

// FormSubmissionFilter 是提交记录列表的查询条件。
type FormSubmissionFilter struct {
	FormID   int64
	Keyword  string
	From     int64
	To       int64
	Page     int
	PageSize int
}

func encodeFormSchema(s model.FormSchema) string {
	if s.Version == 0 {
		s.Version = 1
	}
	if s.Rules == nil {
		s.Rules = []map[string]any{}
	}
	if s.Settings == nil {
		s.Settings = map[string]any{}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return defaultFormSchemaJSON
	}
	return string(b)
}

func encodeFormSettings(s model.FormSchema) string {
	if s.Settings == nil {
		return "{}"
	}
	b, err := json.Marshal(s.Settings)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeFormSchema(raw string) (model.FormSchema, error) {
	out := model.FormSchema{Version: 1, Rules: []map[string]any{}, Settings: map[string]any{}}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, fmt.Errorf("解析表单规则失败: %w", err)
	}
	if out.Version == 0 {
		out.Version = 1
	}
	if out.Rules == nil {
		out.Rules = []map[string]any{}
	}
	if out.Settings == nil {
		out.Settings = map[string]any{}
	}
	return out, nil
}

func encodeFormData(data map[string]any) string {
	if data == nil {
		return "{}"
	}
	b, err := json.Marshal(data)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeFormData(raw string) (map[string]any, error) {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, fmt.Errorf("解析表单提交数据失败: %w", err)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func nullableID(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func normalizePage(page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}

const formTemplateCols = `t.id, t.name, t.description, t.fields_json, t.status, t.version,
	t.created_by, t.updated_by, t.created_at, t.updated_at,
	(SELECT COUNT(1) FROM forms f WHERE f.template_id = t.id)`

func scanFormTemplate(sc rowScanner) (*model.FormTemplate, error) {
	t := &model.FormTemplate{}
	var fieldsRaw string
	var createdBy, updatedBy sql.NullInt64
	if err := sc.Scan(&t.ID, &t.Name, &t.Description, &fieldsRaw, &t.Status, &t.Version,
		&createdBy, &updatedBy, &t.CreatedAt, &t.UpdatedAt, &t.FormCount); err != nil {
		return nil, err
	}
	if t.Version <= 0 {
		t.Version = 1
	}
	schema, err := decodeFormSchema(fieldsRaw)
	if err != nil {
		return nil, err
	}
	t.Schema = schema
	if createdBy.Valid {
		v := createdBy.Int64
		t.CreatedBy = &v
	}
	if updatedBy.Valid {
		v := updatedBy.Int64
		t.UpdatedBy = &v
	}
	return t, nil
}

// CreateFormTemplate 插入表单模板并在同一事务中写入 v1 版本快照，回填 ID 与时间戳。
func (s *Store) CreateFormTemplate(ctx context.Context, t *model.FormTemplate) error {
	ts := now()
	fieldsJSON := encodeFormSchema(t.Schema)
	settingsJSON := encodeFormSettings(t.Schema)
	note := strings.TrimSpace(t.ChangeNote)
	if note == "" {
		note = "初始版本"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO form_templates
		(name, description, fields_json, status, version, created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?)`,
		t.Name, t.Description, fieldsJSON, t.Status,
		nullableID(t.CreatedBy), nullableID(t.UpdatedBy), ts, ts)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
		VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, t.Name, t.Description, fieldsJSON, settingsJSON, t.Status,
		note, nullableID(t.CreatedBy), ts); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.ID = id
	t.Version = 1
	t.CreatedAt, t.UpdatedAt = ts, ts
	return nil
}

// GetFormTemplate 按 ID 获取表单模板。
func (s *Store) GetFormTemplate(ctx context.Context, id int64) (*model.FormTemplate, error) {
	t, err := scanFormTemplate(s.db.QueryRowContext(ctx,
		`SELECT `+formTemplateCols+` FROM form_templates t WHERE t.id = ?`, id))
	if err != nil {
		return nil, translate(err)
	}
	return t, nil
}

// templateVersionConflictError 读取模板最新版本信息并构造乐观锁冲突错误。
// q 可以是 *sql.Tx 或 *sql.DB，错误不包含任何敏感字段。
func templateVersionConflictError(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, id int64) error {
	var cur model.FormTemplateVersionConflict
	var updatedBy sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT t.version, t.updated_by, t.updated_at,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, ''),
		COALESCE((SELECT v.change_note FROM form_template_versions v
			WHERE v.template_id = t.id AND v.version = t.version), '')
		FROM form_templates t
		LEFT JOIN users u ON u.id = t.updated_by
		WHERE t.id = ?`, id).Scan(
		&cur.CurrentVersion, &updatedBy, &cur.UpdatedAt, &cur.UpdatedByName, &cur.ChangeNote)
	if err != nil {
		return translate(err)
	}
	cur.TemplateID = id
	if cur.CurrentVersion <= 0 {
		cur.CurrentVersion = 1
	}
	if updatedBy.Valid {
		v := updatedBy.Int64
		cur.UpdatedBy = &v
	}
	return model.NewFormTemplateVersionConflictError(&cur)
}

// FormTemplateVersionConflict 返回模板当前最新版本信息对应的冲突错误；
// 模板不存在时返回 ErrNotFound。
func (s *Store) FormTemplateVersionConflict(ctx context.Context, id int64) error {
	return templateVersionConflictError(ctx, s.db, id)
}

// UpdateFormTemplate 按乐观锁更新模板内容：必须在事务内校验 baseVersion 等于
// 当前 version，条件更新使用 WHERE id = ? AND version = ? 并检查影响行数。
// 仅在实质内容（名称/描述/规则/状态）变化时递增 version 并写入新的版本快照；
// 无变化时不修改模板，也不生成新版本（仍要求 baseVersion 匹配）。
// 保存人记录在 updated_by，版本快照的 created_by 使用本次保存人。
func (s *Store) UpdateFormTemplate(ctx context.Context, t *model.FormTemplate, baseVersion int) error {
	if baseVersion <= 0 {
		return model.NewError("invalid_argument", "baseVersion 不能为空且必须为正整数")
	}
	ts := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	rollback := func(err error) error {
		_ = tx.Rollback()
		return err
	}
	var curName, curDesc, curFields string
	var curStatus, curVersion int
	var curCreatedBy, curUpdatedBy sql.NullInt64
	var curCreatedAt, curUpdatedAt int64
	if err := tx.QueryRowContext(ctx, `SELECT name, description, fields_json, status, version,
		created_by, updated_by, created_at, updated_at FROM form_templates WHERE id = ?`, t.ID).Scan(
		&curName, &curDesc, &curFields, &curStatus, &curVersion,
		&curCreatedBy, &curUpdatedBy, &curCreatedAt, &curUpdatedAt); err != nil {
		return rollback(translate(err))
	}
	if curVersion <= 0 {
		curVersion = 1
	}
	// 事务内先校验 baseVersion，冲突时不做任何修改也不写版本历史。
	if curVersion != baseVersion {
		return rollback(templateVersionConflictError(ctx, tx, t.ID))
	}
	curSchema, err := decodeFormSchema(curFields)
	if err != nil {
		return rollback(err)
	}
	nextFields := encodeFormSchema(t.Schema)
	changed := curName != t.Name || curDesc != t.Description ||
		curStatus != t.Status || encodeFormSchema(curSchema) != nextFields
	if !changed {
		if err := tx.Commit(); err != nil {
			return err
		}
		t.Version = curVersion
		t.CreatedAt = curCreatedAt
		t.UpdatedAt = curUpdatedAt
		if curCreatedBy.Valid {
			v := curCreatedBy.Int64
			t.CreatedBy = &v
		}
		if curUpdatedBy.Valid {
			v := curUpdatedBy.Int64
			t.UpdatedBy = &v
		}
		return nil
	}
	nextVersion := curVersion + 1
	res, err := tx.ExecContext(ctx, `UPDATE form_templates
		SET name = ?, description = ?, fields_json = ?, status = ?, version = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND version = ?`,
		t.Name, t.Description, nextFields, t.Status, nextVersion,
		nullableID(t.UpdatedBy), ts, t.ID, baseVersion)
	if err != nil {
		return rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rollback(templateVersionConflictError(ctx, tx, t.ID))
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, nextVersion, t.Name, t.Description, nextFields, encodeFormSettings(t.Schema),
		t.Status, strings.TrimSpace(t.ChangeNote), nullableID(t.UpdatedBy), ts); err != nil {
		return rollback(translate(err))
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.Version = nextVersion
	t.UpdatedAt = ts
	return nil
}

// DeleteFormTemplate 按乐观锁删除未被表单引用的模板，并清理其版本历史。
// baseVersion 必须匹配当前 version，否则返回版本冲突错误且不删除任何数据。
func (s *Store) DeleteFormTemplate(ctx context.Context, id int64, baseVersion int) error {
	if baseVersion <= 0 {
		return model.NewError("invalid_argument", "baseVersion 不能为空且必须为正整数")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	rollback := func(err error) error {
		_ = tx.Rollback()
		return err
	}
	var curVersion int
	if err := tx.QueryRowContext(ctx, `SELECT version FROM form_templates WHERE id = ?`, id).Scan(&curVersion); err != nil {
		return rollback(translate(err))
	}
	if curVersion <= 0 {
		curVersion = 1
	}
	if curVersion != baseVersion {
		return rollback(templateVersionConflictError(ctx, tx, id))
	}
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM forms WHERE template_id = ?`, id).Scan(&count); err != nil {
		return rollback(translate(err))
	}
	if count > 0 {
		return rollback(model.NewError("in_use", "表单模板仍被表单引用，无法删除"))
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM form_template_versions WHERE template_id = ?`, id); err != nil {
		return rollback(translate(err))
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM form_templates WHERE id = ? AND version = ?`, id, baseVersion)
	if err != nil {
		return rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rollback(templateVersionConflictError(ctx, tx, id))
	}
	return tx.Commit()
}

// ListFormTemplateVersions 按版本号倒序返回模板的历史版本摘要；
// current 标记与 form_templates.version 一致的当前版本。
func (s *Store) ListFormTemplateVersions(ctx context.Context, templateID int64) ([]*model.FormTemplateVersionSummary, error) {
	var currentVersion int
	if err := s.db.QueryRowContext(ctx, `SELECT version FROM form_templates WHERE id = ?`, templateID).Scan(&currentVersion); err != nil {
		return nil, translate(err)
	}
	if currentVersion <= 0 {
		currentVersion = 1
	}
	rows, err := s.db.QueryContext(ctx, `SELECT v.version, v.change_note, v.created_by, v.created_at, v.fields_json,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, '')
		FROM form_template_versions v
		LEFT JOIN users u ON u.id = v.created_by
		WHERE v.template_id = ?
		ORDER BY v.version DESC`, templateID)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.FormTemplateVersionSummary{}
	for rows.Next() {
		item := &model.FormTemplateVersionSummary{}
		var createdBy sql.NullInt64
		var fieldsRaw string
		if err := rows.Scan(&item.Version, &item.ChangeNote, &createdBy, &item.CreatedAt, &fieldsRaw, &item.CreatedByName); err != nil {
			return nil, err
		}
		if createdBy.Valid {
			v := createdBy.Int64
			item.CreatedBy = &v
		}
		if schema, err := decodeFormSchema(fieldsRaw); err == nil {
			item.FieldCount = len(schema.Rules)
		}
		item.Current = item.Version == currentVersion
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetFormTemplateVersion 返回指定版本的完整快照。
func (s *Store) GetFormTemplateVersion(ctx context.Context, templateID int64, version int) (*model.FormTemplateVersion, error) {
	v := &model.FormTemplateVersion{}
	var fieldsRaw string
	var createdBy sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT v.id, v.template_id, v.version, v.name, v.description,
		v.fields_json, v.status, v.change_note, v.created_by, v.created_at,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, '')
		FROM form_template_versions v
		LEFT JOIN users u ON u.id = v.created_by
		WHERE v.template_id = ? AND v.version = ?`, templateID, version).Scan(
		&v.ID, &v.TemplateID, &v.Version, &v.Name, &v.Description,
		&fieldsRaw, &v.Status, &v.ChangeNote, &createdBy, &v.CreatedAt, &v.CreatedByName)
	if err != nil {
		return nil, translate(err)
	}
	schema, err := decodeFormSchema(fieldsRaw)
	if err != nil {
		return nil, err
	}
	v.Schema = schema
	if createdBy.Valid {
		id := createdBy.Int64
		v.CreatedBy = &id
	}
	return v, nil
}

// RestoreFormTemplateVersion 按乐观锁将历史版本内容写回模板，并追加一个新版本快照。
// baseVersion 必须匹配当前 version，冲突时不做任何更改也不生成新版本；
// 即使恢复内容与当前内容一致也会生成新版本，以保留恢复操作审计记录；
// 旧版本历史全部保留。
func (s *Store) RestoreFormTemplateVersion(ctx context.Context, templateID int64, targetVersion int, baseVersion int, changeNote string, actorID *int64) (*model.FormTemplate, error) {
	if baseVersion <= 0 {
		return nil, model.NewError("invalid_argument", "baseVersion 不能为空且必须为正整数")
	}
	ts := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	rollback := func(err error) error {
		_ = tx.Rollback()
		return err
	}
	var curVersion int
	if err := tx.QueryRowContext(ctx, `SELECT version FROM form_templates WHERE id = ?`, templateID).Scan(&curVersion); err != nil {
		return nil, rollback(translate(err))
	}
	if curVersion <= 0 {
		curVersion = 1
	}
	if curVersion != baseVersion {
		return nil, rollback(templateVersionConflictError(ctx, tx, templateID))
	}
	var name, description, fieldsJSON string
	var status int
	if err := tx.QueryRowContext(ctx, `SELECT name, description, fields_json, status
		FROM form_template_versions WHERE template_id = ? AND version = ?`, templateID, targetVersion).Scan(
		&name, &description, &fieldsJSON, &status); err != nil {
		return nil, rollback(translate(err))
	}
	schema, err := decodeFormSchema(fieldsJSON)
	if err != nil {
		return nil, rollback(err)
	}
	fieldsJSON = encodeFormSchema(schema)
	settingsJSON := encodeFormSettings(schema)
	nextVersion := curVersion + 1
	res, err := tx.ExecContext(ctx, `UPDATE form_templates
		SET name = ?, description = ?, fields_json = ?, status = ?, version = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND version = ?`,
		name, description, fieldsJSON, status, nextVersion, nullableID(actorID), ts, templateID, baseVersion)
	if err != nil {
		return nil, rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, rollback(templateVersionConflictError(ctx, tx, templateID))
	}
	note := strings.TrimSpace(changeNote)
	if note == "" {
		note = fmt.Sprintf("恢复自 v%d", targetVersion)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		templateID, nextVersion, name, description, fieldsJSON, settingsJSON, status,
		note, nullableID(actorID), ts); err != nil {
		return nil, rollback(translate(err))
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetFormTemplate(ctx, templateID)
}

// ListFormTemplates 分页查询表单模板。
func (s *Store) ListFormTemplates(ctx context.Context, f FormTemplateFilter) ([]*model.FormTemplate, int64, error) {
	page, size := normalizePage(f.Page, f.PageSize)
	where := []string{"1=1"}
	args := []any{}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(t.name LIKE ? OR t.description LIKE ?)")
		args = append(args, like, like)
	}
	if f.Status == "0" || f.Status == "1" {
		where = append(where, "t.status = ?")
		args = append(args, f.Status)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM form_templates t`+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := s.db.QueryContext(ctx, `SELECT `+formTemplateCols+` FROM form_templates t`+clause+
		` ORDER BY t.updated_at DESC, t.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.FormTemplate{}
	for rows.Next() {
		t, err := scanFormTemplate(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

const formCols = `f.id, f.template_id, COALESCE(t.name, ''), f.name, f.description, f.public_id,
	f.fields_json, f.version, f.status, f.password_hash, f.password_version, f.allow_edit,
	f.geofence_revision, f.domain_id, f.link_id, f.created_by, f.updated_by, f.created_at, f.updated_at,
	(SELECT COUNT(1) FROM form_submissions s WHERE s.form_id = f.id)`

func scanForm(sc rowScanner) (*model.Form, error) {
	f := &model.Form{}
	var templateID, domainID, linkID, createdBy, updatedBy sql.NullInt64
	var fieldsRaw string
	var allowEdit int
	if err := sc.Scan(&f.ID, &templateID, &f.TemplateName, &f.Name, &f.Description, &f.PublicID,
		&fieldsRaw, &f.Version, &f.Status, &f.PasswordHash, &f.PasswordVersion, &allowEdit,
		&f.GeofenceRevision, &domainID, &linkID, &createdBy, &updatedBy, &f.CreatedAt, &f.UpdatedAt, &f.SubmissionCount); err != nil {
		return nil, err
	}
	schema, err := decodeFormSchema(fieldsRaw)
	if err != nil {
		return nil, err
	}
	f.Schema = schema
	f.HasPassword = f.PasswordHash != ""
	f.PasswordEnabled = f.HasPassword
	f.AllowEdit = allowEdit == 1
	if templateID.Valid {
		v := templateID.Int64
		f.TemplateID = &v
	}
	if domainID.Valid {
		v := domainID.Int64
		f.DomainID = &v
	}
	if linkID.Valid {
		v := linkID.Int64
		f.LinkID = &v
	}
	if createdBy.Valid {
		v := createdBy.Int64
		f.CreatedBy = &v
	}
	if updatedBy.Valid {
		v := updatedBy.Int64
		f.UpdatedBy = &v
	}
	return f, nil
}

// CreateForm 插入表单实例。
func (s *Store) CreateForm(ctx context.Context, f *model.Form) error {
	if f.Version <= 0 {
		f.Version = 1
	}
	if f.PasswordVersion <= 0 {
		f.PasswordVersion = 1
	}
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO forms
		(template_id, name, description, public_id, fields_json, version, status,
		 password_hash, password_version, allow_edit, domain_id, link_id,
		 created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullableID(f.TemplateID), f.Name, f.Description, f.PublicID, encodeFormSchema(f.Schema),
		f.Version, f.Status, f.PasswordHash, f.PasswordVersion, boolInt(f.AllowEdit),
		nullableID(f.DomainID), nullableID(f.LinkID), nullableID(f.CreatedBy), nullableID(f.UpdatedBy), ts, ts)
	if err != nil {
		return translate(err)
	}
	f.ID, _ = res.LastInsertId()
	f.HasPassword = f.PasswordHash != ""
	f.PasswordEnabled = f.HasPassword
	f.CreatedAt, f.UpdatedAt = ts, ts
	return nil
}

// GetForm 按 ID 获取表单实例。
func (s *Store) GetForm(ctx context.Context, id int64) (*model.Form, error) {
	f, err := scanForm(s.db.QueryRowContext(ctx,
		`SELECT `+formCols+` FROM forms f LEFT JOIN form_templates t ON t.id = f.template_id WHERE f.id = ?`, id))
	if err != nil {
		return nil, translate(err)
	}
	return f, nil
}

// GetFormByPublicID 按公开标识获取表单实例。
func (s *Store) GetFormByPublicID(ctx context.Context, publicID string) (*model.Form, error) {
	f, err := scanForm(s.db.QueryRowContext(ctx,
		`SELECT `+formCols+` FROM forms f LEFT JOIN form_templates t ON t.id = f.template_id WHERE f.public_id = ?`, publicID))
	if err != nil {
		return nil, translate(err)
	}
	return f, nil
}

// UpdateForm 更新表单元数据与字段规则，不修改密码字段（密码单独通过专用方法修改）。
func (s *Store) UpdateForm(ctx context.Context, f *model.Form) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `UPDATE forms SET
		template_id = ?, name = ?, description = ?, fields_json = ?, version = ?, status = ?,
		allow_edit = ?, domain_id = ?, link_id = ?, updated_by = ?, updated_at = ?,
		geofence_revision = geofence_revision + 1
		WHERE id = ?`,
		nullableID(f.TemplateID), f.Name, f.Description, encodeFormSchema(f.Schema), f.Version, f.Status,
		boolInt(f.AllowEdit), nullableID(f.DomainID), nullableID(f.LinkID), nullableID(f.UpdatedBy), ts, f.ID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	f.UpdatedAt = ts
	f.GeofenceRevision++
	return nil
}

// SetFormPassword 设置/替换表单密码并递增 password_version，使旧访问令牌失效。
func (s *Store) SetFormPassword(ctx context.Context, id int64, passwordHash string, updatedBy *int64) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `UPDATE forms SET
		password_hash = ?, password_version = password_version + 1, updated_by = ?, updated_at = ?
		WHERE id = ?`, passwordHash, nullableID(updatedBy), ts, id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// ClearFormPassword 清除表单密码并递增 password_version，使旧访问令牌失效。
func (s *Store) ClearFormPassword(ctx context.Context, id int64, updatedBy *int64) error {
	return s.SetFormPassword(ctx, id, "", updatedBy)
}

// ListForms 分页查询表单实例。
func (s *Store) ListForms(ctx context.Context, f FormFilter) ([]*model.Form, int64, error) {
	page, size := normalizePage(f.Page, f.PageSize)
	where := []string{"1=1"}
	args := []any{}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(f.name LIKE ? OR f.description LIKE ? OR f.public_id LIKE ?)")
		args = append(args, like, like, like)
	}
	if f.Status == "0" || f.Status == "1" {
		where = append(where, "f.status = ?")
		args = append(args, f.Status)
	}
	if f.TemplateID > 0 {
		where = append(where, "f.template_id = ?")
		args = append(args, f.TemplateID)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM forms f`+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := s.db.QueryContext(ctx, `SELECT `+formCols+`
		FROM forms f LEFT JOIN form_templates t ON t.id = f.template_id`+clause+
		` ORDER BY f.updated_at DESC, f.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.Form{}
	for rows.Next() {
		item, err := scanForm(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// DeleteForm 删除表单；关联提交记录由外键 ON DELETE CASCADE 一并删除。
func (s *Store) DeleteForm(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM forms WHERE id = ?`, id)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

const formSubmissionCols = `id, form_id, form_version, schema_json, data_json, edit_token_hash,
	revision, ip, ua, location_verification_json, created_at, updated_at`

func encodeLocationVerification(v *model.LocationVerification) string {
	if v == nil || !v.Verified {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeLocationVerification(raw string) *model.LocationVerification {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := &model.LocationVerification{}
	if err := json.Unmarshal([]byte(raw), out); err != nil || !out.Verified {
		return nil
	}
	return out
}

func scanFormSubmission(sc rowScanner) (*model.FormSubmission, error) {
	sub := &model.FormSubmission{}
	var schemaRaw, dataRaw, verificationRaw string
	if err := sc.Scan(&sub.ID, &sub.FormID, &sub.FormVersion, &schemaRaw, &dataRaw,
		&sub.EditTokenHash, &sub.Revision, &sub.IP, &sub.UA, &verificationRaw, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
		return nil, err
	}
	schema, err := decodeFormSchema(schemaRaw)
	if err != nil {
		return nil, err
	}
	data, err := decodeFormData(dataRaw)
	if err != nil {
		return nil, err
	}
	sub.Schema = schema
	sub.Data = data
	sub.LocationVerification = decodeLocationVerification(verificationRaw)
	return sub, nil
}

// CreateFormSubmission 插入提交记录。
func (s *Store) CreateFormSubmission(ctx context.Context, sub *model.FormSubmission) error {
	if sub.Revision <= 0 {
		sub.Revision = 1
	}
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO form_submissions
		(form_id, form_version, schema_json, data_json, edit_token_hash, revision, ip, ua,
		 location_verification_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.FormID, sub.FormVersion, encodeFormSchema(sub.Schema), encodeFormData(sub.Data),
		sub.EditTokenHash, sub.Revision, sub.IP, sub.UA, encodeLocationVerification(sub.LocationVerification), ts, ts)
	if err != nil {
		return translate(err)
	}
	sub.ID, _ = res.LastInsertId()
	sub.CreatedAt, sub.UpdatedAt = ts, ts
	return nil
}

// GetFormSubmission 按表单与提交 ID 获取提交记录。
func (s *Store) GetFormSubmission(ctx context.Context, formID, id int64) (*model.FormSubmission, error) {
	sub, err := scanFormSubmission(s.db.QueryRowContext(ctx,
		`SELECT `+formSubmissionCols+` FROM form_submissions WHERE id = ? AND form_id = ?`, id, formID))
	if err != nil {
		return nil, translate(err)
	}
	return sub, nil
}

// UpdateFormSubmission 更新提交数据与修订号。
func (s *Store) UpdateFormSubmission(ctx context.Context, sub *model.FormSubmission) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `UPDATE form_submissions
		SET data_json = ?, revision = ?, location_verification_json = ?, updated_at = ?
		WHERE id = ? AND form_id = ?`,
		encodeFormData(sub.Data), sub.Revision, encodeLocationVerification(sub.LocationVerification), ts, sub.ID, sub.FormID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	sub.UpdatedAt = ts
	return nil
}

// ListFormSubmissions 分页查询提交记录，按表单和时间筛选。
func (s *Store) ListFormSubmissions(ctx context.Context, f FormSubmissionFilter) ([]*model.FormSubmission, int64, error) {
	page, size := normalizePage(f.Page, f.PageSize)
	where := []string{"1=1"}
	args := []any{}
	if f.FormID > 0 {
		where = append(where, "form_id = ?")
		args = append(args, f.FormID)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(data_json LIKE ? OR ip LIKE ? OR ua LIKE ?)")
		args = append(args, like, like, like)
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
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM form_submissions`+clause, args...).Scan(&total); err != nil {
		return nil, 0, translate(err)
	}
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	rows, err := s.db.QueryContext(ctx, `SELECT `+formSubmissionCols+` FROM form_submissions`+clause+
		` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	out := []*model.FormSubmission{}
	for rows.Next() {
		item, err := scanFormSubmission(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// ListAllFormSubmissions 返回表单全部提交记录（按提交时间升序），供 XLSX 导出使用。
func (s *Store) ListAllFormSubmissions(ctx context.Context, formID int64) ([]*model.FormSubmission, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+formSubmissionCols+`
		FROM form_submissions WHERE form_id = ? ORDER BY created_at ASC, id ASC`, formID)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.FormSubmission{}
	for rows.Next() {
		item, err := scanFormSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteFormSubmission 删除指定表单下的提交记录。
func (s *Store) DeleteFormSubmission(ctx context.Context, formID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM form_submissions WHERE id = ? AND form_id = ?`, id, formID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}
