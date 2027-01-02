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
// Status 取值 active（默认，仅未删除）/deleted（仅已删除）/all（全部）。
type FormSubmissionFilter struct {
	FormID   int64
	Keyword  string
	Status   string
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

func (s *Store) scanFormTemplate(sc rowScanner) (*model.FormTemplate, error) {
	t := &model.FormTemplate{}
	var nameRaw, descRaw, fieldsRaw string
	var createdBy, updatedBy sql.NullInt64
	if err := sc.Scan(&t.ID, &nameRaw, &descRaw, &fieldsRaw, &t.Status, &t.Version,
		&createdBy, &updatedBy, &t.CreatedAt, &t.UpdatedAt, &t.FormCount); err != nil {
		return nil, err
	}
	if t.Version <= 0 {
		t.Version = 1
	}
	name, err := s.decryptField("form_templates", "name", t.ID, nameRaw)
	if err != nil {
		return nil, err
	}
	desc, err := s.decryptField("form_templates", "description", t.ID, descRaw)
	if err != nil {
		return nil, err
	}
	fields, err := s.decryptField("form_templates", "fields_json", t.ID, fieldsRaw)
	if err != nil {
		return nil, err
	}
	schema, err := decodeFormSchema(fields)
	if err != nil {
		return nil, err
	}
	t.Name, t.Description, t.Schema = name, desc, schema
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
// 加密字段先以空占位插入取得自增 ID，再按表:列:记录ID 的 AAD 绑定加密回写。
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
		VALUES ('', '', '', ?, 1, ?, ?, ?, ?)`,
		t.Status, nullableID(t.CreatedBy), nullableID(t.UpdatedBy), ts, ts)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	id, _ := res.LastInsertId()
	encName, err := s.encryptField("form_templates", "name", id, t.Name)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encDesc, err := s.encryptField("form_templates", "description", id, t.Description)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encFields, err := s.encryptField("form_templates", "fields_json", id, fieldsJSON)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE form_templates SET name = ?, description = ?, fields_json = ? WHERE id = ?`,
		encName, encDesc, encFields, id); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	vres, err := tx.ExecContext(ctx, `INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
		VALUES (?, 1, '', '', '', '', ?, '', ?, ?)`,
		id, t.Status, nullableID(t.CreatedBy), ts)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	versionRowID, _ := vres.LastInsertId()
	if err := s.writeFormTemplateVersionFields(ctx, tx, versionRowID, t.Name, t.Description, fieldsJSON, settingsJSON, note); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.ID = id
	t.Version = 1
	t.CreatedAt, t.UpdatedAt = ts, ts
	return nil
}

// writeFormTemplateVersionFields 加密并写入指定版本快照行的敏感字段。
func (s *Store) writeFormTemplateVersionFields(ctx context.Context, tx *sql.Tx, rowID int64, name, description, fieldsJSON, settingsJSON, note string) error {
	encName, err := s.encryptField("form_template_versions", "name", rowID, name)
	if err != nil {
		return err
	}
	encDesc, err := s.encryptField("form_template_versions", "description", rowID, description)
	if err != nil {
		return err
	}
	encFields, err := s.encryptField("form_template_versions", "fields_json", rowID, fieldsJSON)
	if err != nil {
		return err
	}
	encSettings, err := s.encryptField("form_template_versions", "settings_json", rowID, settingsJSON)
	if err != nil {
		return err
	}
	encNote, err := s.encryptField("form_template_versions", "change_note", rowID, note)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE form_template_versions
		SET name = ?, description = ?, fields_json = ?, settings_json = ?, change_note = ?
		WHERE id = ?`, encName, encDesc, encFields, encSettings, encNote, rowID)
	return translate(err)
}

// GetFormTemplate 按 ID 获取表单模板。
func (s *Store) GetFormTemplate(ctx context.Context, id int64) (*model.FormTemplate, error) {
	t, err := s.scanFormTemplate(s.db.QueryRowContext(ctx,
		`SELECT `+formTemplateCols+` FROM form_templates t WHERE t.id = ?`, id))
	if err != nil {
		return nil, translate(err)
	}
	return t, nil
}

// templateVersionConflictError 读取模板最新版本信息并构造乐观锁冲突错误。
// q 可以是 *sql.Tx 或 *sql.DB，错误不包含任何敏感字段。
func (s *Store) templateVersionConflictError(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, id int64) error {
	var cur model.FormTemplateVersionConflict
	var updatedBy sql.NullInt64
	var noteRaw string
	var noteRowID int64
	err := q.QueryRowContext(ctx, `SELECT t.version, t.updated_by, t.updated_at,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, ''),
		COALESCE((SELECT v.change_note FROM form_template_versions v
			WHERE v.template_id = t.id AND v.version = t.version), ''),
		COALESCE((SELECT v.id FROM form_template_versions v
			WHERE v.template_id = t.id AND v.version = t.version), 0)
		FROM form_templates t
		LEFT JOIN users u ON u.id = t.updated_by
		WHERE t.id = ?`, id).Scan(
		&cur.CurrentVersion, &updatedBy, &cur.UpdatedAt, &cur.UpdatedByName, &noteRaw, &noteRowID)
	if err != nil {
		return translate(err)
	}
	if noteRowID > 0 {
		note, err := s.decryptField("form_template_versions", "change_note", noteRowID, noteRaw)
		if err != nil {
			return err
		}
		cur.ChangeNote = note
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
	return s.templateVersionConflictError(ctx, s.db, id)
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
	var curNameRaw, curDescRaw, curFieldsRaw string
	var curStatus, curVersion int
	var curCreatedBy, curUpdatedBy sql.NullInt64
	var curCreatedAt, curUpdatedAt int64
	if err := tx.QueryRowContext(ctx, `SELECT name, description, fields_json, status, version,
		created_by, updated_by, created_at, updated_at FROM form_templates WHERE id = ?`, t.ID).Scan(
		&curNameRaw, &curDescRaw, &curFieldsRaw, &curStatus, &curVersion,
		&curCreatedBy, &curUpdatedBy, &curCreatedAt, &curUpdatedAt); err != nil {
		return rollback(translate(err))
	}
	if curVersion <= 0 {
		curVersion = 1
	}
	// 事务内先校验 baseVersion，冲突时不做任何修改也不写版本历史。
	if curVersion != baseVersion {
		return rollback(s.templateVersionConflictError(ctx, tx, t.ID))
	}
	curName, err := s.decryptField("form_templates", "name", t.ID, curNameRaw)
	if err != nil {
		return rollback(err)
	}
	curDesc, err := s.decryptField("form_templates", "description", t.ID, curDescRaw)
	if err != nil {
		return rollback(err)
	}
	curFields, err := s.decryptField("form_templates", "fields_json", t.ID, curFieldsRaw)
	if err != nil {
		return rollback(err)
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
	encName, err := s.encryptField("form_templates", "name", t.ID, t.Name)
	if err != nil {
		return rollback(err)
	}
	encDesc, err := s.encryptField("form_templates", "description", t.ID, t.Description)
	if err != nil {
		return rollback(err)
	}
	encFields, err := s.encryptField("form_templates", "fields_json", t.ID, nextFields)
	if err != nil {
		return rollback(err)
	}
	nextVersion := curVersion + 1
	res, err := tx.ExecContext(ctx, `UPDATE form_templates
		SET name = ?, description = ?, fields_json = ?, status = ?, version = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND version = ?`,
		encName, encDesc, encFields, t.Status, nextVersion,
		nullableID(t.UpdatedBy), ts, t.ID, baseVersion)
	if err != nil {
		return rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rollback(s.templateVersionConflictError(ctx, tx, t.ID))
	}
	vres, err := tx.ExecContext(ctx, `INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
		VALUES (?, ?, '', '', '', '', ?, '', ?, ?)`,
		t.ID, nextVersion, t.Status, nullableID(t.UpdatedBy), ts)
	if err != nil {
		return rollback(translate(err))
	}
	versionRowID, _ := vres.LastInsertId()
	if err := s.writeFormTemplateVersionFields(ctx, tx, versionRowID, t.Name, t.Description,
		nextFields, encodeFormSettings(t.Schema), strings.TrimSpace(t.ChangeNote)); err != nil {
		return rollback(err)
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
		return rollback(s.templateVersionConflictError(ctx, tx, id))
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
		return rollback(s.templateVersionConflictError(ctx, tx, id))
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
	rows, err := s.db.QueryContext(ctx, `SELECT v.id, v.version, v.change_note, v.created_by, v.created_at, v.fields_json,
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
		var rowID int64
		var createdBy sql.NullInt64
		var noteRaw, fieldsRaw string
		if err := rows.Scan(&rowID, &item.Version, &noteRaw, &createdBy, &item.CreatedAt, &fieldsRaw, &item.CreatedByName); err != nil {
			return nil, err
		}
		note, err := s.decryptField("form_template_versions", "change_note", rowID, noteRaw)
		if err != nil {
			return nil, err
		}
		fields, err := s.decryptField("form_template_versions", "fields_json", rowID, fieldsRaw)
		if err != nil {
			return nil, err
		}
		item.ChangeNote = note
		if createdBy.Valid {
			v := createdBy.Int64
			item.CreatedBy = &v
		}
		if schema, err := decodeFormSchema(fields); err == nil {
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
	var nameRaw, descRaw, fieldsRaw, noteRaw string
	var createdBy sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT v.id, v.template_id, v.version, v.name, v.description,
		v.fields_json, v.status, v.change_note, v.created_by, v.created_at,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, '')
		FROM form_template_versions v
		LEFT JOIN users u ON u.id = v.created_by
		WHERE v.template_id = ? AND v.version = ?`, templateID, version).Scan(
		&v.ID, &v.TemplateID, &v.Version, &nameRaw, &descRaw,
		&fieldsRaw, &v.Status, &noteRaw, &createdBy, &v.CreatedAt, &v.CreatedByName)
	if err != nil {
		return nil, translate(err)
	}
	name, err := s.decryptField("form_template_versions", "name", v.ID, nameRaw)
	if err != nil {
		return nil, err
	}
	desc, err := s.decryptField("form_template_versions", "description", v.ID, descRaw)
	if err != nil {
		return nil, err
	}
	fields, err := s.decryptField("form_template_versions", "fields_json", v.ID, fieldsRaw)
	if err != nil {
		return nil, err
	}
	note, err := s.decryptField("form_template_versions", "change_note", v.ID, noteRaw)
	if err != nil {
		return nil, err
	}
	schema, err := decodeFormSchema(fields)
	if err != nil {
		return nil, err
	}
	v.Name, v.Description, v.ChangeNote, v.Schema = name, desc, note, schema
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
		return nil, rollback(s.templateVersionConflictError(ctx, tx, templateID))
	}
	var versionRowID int64
	var nameRaw, descRaw, fieldsRaw string
	var status int
	if err := tx.QueryRowContext(ctx, `SELECT id, name, description, fields_json, status
		FROM form_template_versions WHERE template_id = ? AND version = ?`, templateID, targetVersion).Scan(
		&versionRowID, &nameRaw, &descRaw, &fieldsRaw, &status); err != nil {
		return nil, rollback(translate(err))
	}
	name, err := s.decryptField("form_template_versions", "name", versionRowID, nameRaw)
	if err != nil {
		return nil, rollback(err)
	}
	description, err := s.decryptField("form_template_versions", "description", versionRowID, descRaw)
	if err != nil {
		return nil, rollback(err)
	}
	fieldsDecrypted, err := s.decryptField("form_template_versions", "fields_json", versionRowID, fieldsRaw)
	if err != nil {
		return nil, rollback(err)
	}
	schema, err := decodeFormSchema(fieldsDecrypted)
	if err != nil {
		return nil, rollback(err)
	}
	fieldsJSON := encodeFormSchema(schema)
	settingsJSON := encodeFormSettings(schema)
	nextVersion := curVersion + 1
	encName, err := s.encryptField("form_templates", "name", templateID, name)
	if err != nil {
		return nil, rollback(err)
	}
	encDesc, err := s.encryptField("form_templates", "description", templateID, description)
	if err != nil {
		return nil, rollback(err)
	}
	encFields, err := s.encryptField("form_templates", "fields_json", templateID, fieldsJSON)
	if err != nil {
		return nil, rollback(err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE form_templates
		SET name = ?, description = ?, fields_json = ?, status = ?, version = ?, updated_by = ?, updated_at = ?
		WHERE id = ? AND version = ?`,
		encName, encDesc, encFields, status, nextVersion, nullableID(actorID), ts, templateID, baseVersion)
	if err != nil {
		return nil, rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, rollback(s.templateVersionConflictError(ctx, tx, templateID))
	}
	note := strings.TrimSpace(changeNote)
	if note == "" {
		note = fmt.Sprintf("恢复自 v%d", targetVersion)
	}
	vres, err := tx.ExecContext(ctx, `INSERT INTO form_template_versions
		(template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
		VALUES (?, ?, '', '', '', '', ?, '', ?, ?)`,
		templateID, nextVersion, status, nullableID(actorID), ts)
	if err != nil {
		return nil, rollback(translate(err))
	}
	newRowID, _ := vres.LastInsertId()
	if err := s.writeFormTemplateVersionFields(ctx, tx, newRowID, name, description, fieldsJSON, settingsJSON, note); err != nil {
		return nil, rollback(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetFormTemplate(ctx, templateID)
}

// paginateItems 按页码与页大小切分应用层过滤后的切片。
func paginateItems[T any](items []T, page, size int) []T {
	start := (page - 1) * size
	if start >= len(items) {
		return []T{}
	}
	end := start + size
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

// ListFormTemplates 分页查询表单模板。
// name/description 为加密列，关键字搜索在应用层解密后过滤再分页。
func (s *Store) ListFormTemplates(ctx context.Context, f FormTemplateFilter) ([]*model.FormTemplate, int64, error) {
	page, size := normalizePage(f.Page, f.PageSize)
	where := []string{"1=1"}
	args := []any{}
	if f.Status == "0" || f.Status == "1" {
		where = append(where, "t.status = ?")
		args = append(args, f.Status)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	keyword := strings.ToLower(strings.TrimSpace(f.Keyword))
	if keyword == "" {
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
			t, err := s.scanFormTemplate(rows)
			if err != nil {
				return nil, 0, err
			}
			out = append(out, t)
		}
		return out, total, rows.Err()
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+formTemplateCols+` FROM form_templates t`+clause+
		` ORDER BY t.updated_at DESC, t.id DESC`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	filtered := []*model.FormTemplate{}
	for rows.Next() {
		t, err := s.scanFormTemplate(rows)
		if err != nil {
			return nil, 0, err
		}
		if strings.Contains(strings.ToLower(t.Name), keyword) ||
			strings.Contains(strings.ToLower(t.Description), keyword) {
			filtered = append(filtered, t)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	total := int64(len(filtered))
	return paginateItems(filtered, page, size), total, nil
}

const formCols = `f.id, f.template_id, COALESCE(t.name, ''), f.name, f.description, f.public_id,
	f.fields_json, f.version, f.status, f.password_hash, f.password_version, f.allow_edit,
	f.geofence_revision, f.domain_id, f.link_id, f.created_by, f.updated_by, f.created_at, f.updated_at,
	(SELECT COUNT(1) FROM form_submissions s WHERE s.form_id = f.id AND s.deleted_at = 0)`

func (s *Store) scanForm(sc rowScanner) (*model.Form, error) {
	f := &model.Form{}
	var templateID, domainID, linkID, createdBy, updatedBy sql.NullInt64
	var nameRaw, descRaw, fieldsRaw, passwordRaw, templateNameRaw string
	var allowEdit int
	if err := sc.Scan(&f.ID, &templateID, &templateNameRaw, &nameRaw, &descRaw, &f.PublicID,
		&fieldsRaw, &f.Version, &f.Status, &passwordRaw, &f.PasswordVersion, &allowEdit,
		&f.GeofenceRevision, &domainID, &linkID, &createdBy, &updatedBy, &f.CreatedAt, &f.UpdatedAt, &f.SubmissionCount); err != nil {
		return nil, err
	}
	name, err := s.decryptField("forms", "name", f.ID, nameRaw)
	if err != nil {
		return nil, err
	}
	desc, err := s.decryptField("forms", "description", f.ID, descRaw)
	if err != nil {
		return nil, err
	}
	fields, err := s.decryptField("forms", "fields_json", f.ID, fieldsRaw)
	if err != nil {
		return nil, err
	}
	passwordHash, err := s.decryptField("forms", "password_hash", f.ID, passwordRaw)
	if err != nil {
		return nil, err
	}
	templateName := ""
	if templateID.Valid {
		templateName, err = s.decryptField("form_templates", "name", templateID.Int64, templateNameRaw)
		if err != nil {
			return nil, err
		}
	}
	schema, err := decodeFormSchema(fields)
	if err != nil {
		return nil, err
	}
	f.Name, f.Description, f.TemplateName = name, desc, templateName
	f.PasswordHash = passwordHash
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

// CreateForm 插入表单实例；敏感字段先以空占位插入取得自增 ID 后加密回写。
func (s *Store) CreateForm(ctx context.Context, f *model.Form) error {
	if f.Version <= 0 {
		f.Version = 1
	}
	if f.PasswordVersion <= 0 {
		f.PasswordVersion = 1
	}
	ts := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO forms
		(template_id, name, description, public_id, fields_json, version, status,
		 password_hash, password_version, allow_edit, domain_id, link_id,
		 created_by, updated_by, created_at, updated_at)
		VALUES (?, '', '', ?, '', ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullableID(f.TemplateID), f.PublicID, f.Version, f.Status,
		f.PasswordVersion, boolInt(f.AllowEdit),
		nullableID(f.DomainID), nullableID(f.LinkID), nullableID(f.CreatedBy), nullableID(f.UpdatedBy), ts, ts)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	id, _ := res.LastInsertId()
	encName, err := s.encryptField("forms", "name", id, f.Name)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encDesc, err := s.encryptField("forms", "description", id, f.Description)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encFields, err := s.encryptField("forms", "fields_json", id, encodeFormSchema(f.Schema))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encPassword, err := s.encryptField("forms", "password_hash", id, f.PasswordHash)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE forms SET name = ?, description = ?, fields_json = ?, password_hash = ? WHERE id = ?`,
		encName, encDesc, encFields, encPassword, id); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	f.ID = id
	f.HasPassword = f.PasswordHash != ""
	f.PasswordEnabled = f.HasPassword
	f.CreatedAt, f.UpdatedAt = ts, ts
	return nil
}

// GetForm 按 ID 获取表单实例。
func (s *Store) GetForm(ctx context.Context, id int64) (*model.Form, error) {
	f, err := s.scanForm(s.db.QueryRowContext(ctx,
		`SELECT `+formCols+` FROM forms f LEFT JOIN form_templates t ON t.id = f.template_id WHERE f.id = ?`, id))
	if err != nil {
		return nil, translate(err)
	}
	return f, nil
}

// GetFormByPublicID 按公开标识获取表单实例。
func (s *Store) GetFormByPublicID(ctx context.Context, publicID string) (*model.Form, error) {
	f, err := s.scanForm(s.db.QueryRowContext(ctx,
		`SELECT `+formCols+` FROM forms f LEFT JOIN form_templates t ON t.id = f.template_id WHERE f.public_id = ?`, publicID))
	if err != nil {
		return nil, translate(err)
	}
	return f, nil
}

// UpdateForm 更新表单元数据与字段规则，不修改密码字段（密码单独通过专用方法修改）。
func (s *Store) UpdateForm(ctx context.Context, f *model.Form) error {
	ts := now()
	encName, err := s.encryptField("forms", "name", f.ID, f.Name)
	if err != nil {
		return err
	}
	encDesc, err := s.encryptField("forms", "description", f.ID, f.Description)
	if err != nil {
		return err
	}
	encFields, err := s.encryptField("forms", "fields_json", f.ID, encodeFormSchema(f.Schema))
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE forms SET
		template_id = ?, name = ?, description = ?, fields_json = ?, version = ?, status = ?,
		allow_edit = ?, domain_id = ?, link_id = ?, updated_by = ?, updated_at = ?,
		geofence_revision = geofence_revision + 1
		WHERE id = ?`,
		nullableID(f.TemplateID), encName, encDesc, encFields, f.Version, f.Status,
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
	encPassword, err := s.encryptField("forms", "password_hash", id, passwordHash)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE forms SET
		password_hash = ?, password_version = password_version + 1, updated_by = ?, updated_at = ?
		WHERE id = ?`, encPassword, nullableID(updatedBy), ts, id)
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
// name/description 为加密列，关键字搜索在应用层解密后结合 public_id 过滤再分页。
func (s *Store) ListForms(ctx context.Context, f FormFilter) ([]*model.Form, int64, error) {
	page, size := normalizePage(f.Page, f.PageSize)
	where := []string{"1=1"}
	args := []any{}
	if f.Status == "0" || f.Status == "1" {
		where = append(where, "f.status = ?")
		args = append(args, f.Status)
	}
	if f.TemplateID > 0 {
		where = append(where, "f.template_id = ?")
		args = append(args, f.TemplateID)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	keyword := strings.ToLower(strings.TrimSpace(f.Keyword))
	if keyword == "" {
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
			item, err := s.scanForm(rows)
			if err != nil {
				return nil, 0, err
			}
			out = append(out, item)
		}
		return out, total, rows.Err()
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+formCols+`
		FROM forms f LEFT JOIN form_templates t ON t.id = f.template_id`+clause+
		` ORDER BY f.updated_at DESC, f.id DESC`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	filtered := []*model.Form{}
	for rows.Next() {
		item, err := s.scanForm(rows)
		if err != nil {
			return nil, 0, err
		}
		if strings.Contains(strings.ToLower(item.Name), keyword) ||
			strings.Contains(strings.ToLower(item.Description), keyword) ||
			strings.Contains(strings.ToLower(item.PublicID), keyword) {
			filtered = append(filtered, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	total := int64(len(filtered))
	return paginateItems(filtered, page, size), total, nil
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

const formSubmissionCols = `s.id, s.form_id, s.form_version, s.schema_json, s.data_json, s.edit_token_hash,
	s.revision, s.ip, s.ua, s.location_verification_json, s.source, s.created_by, s.deleted_at, s.deleted_by,
	s.created_at, s.updated_at,
	COALESCE((SELECT COALESCE(NULLIF(TRIM(u.display_name), ''), u.username) FROM users u WHERE u.id = s.created_by), ''),
	COALESCE((SELECT COALESCE(NULLIF(TRIM(u.display_name), ''), u.username) FROM users u WHERE u.id = s.deleted_by), '')`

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

func (s *Store) scanFormSubmission(sc rowScanner) (*model.FormSubmission, error) {
	sub := &model.FormSubmission{}
	var schemaRaw, dataRaw, ipRaw, uaRaw, verificationRaw string
	var createdBy, deletedBy sql.NullInt64
	if err := sc.Scan(&sub.ID, &sub.FormID, &sub.FormVersion, &schemaRaw, &dataRaw,
		&sub.EditTokenHash, &sub.Revision, &ipRaw, &uaRaw, &verificationRaw,
		&sub.Source, &createdBy, &sub.DeletedAt, &deletedBy,
		&sub.CreatedAt, &sub.UpdatedAt, &sub.CreatedByName, &sub.DeletedByName); err != nil {
		return nil, err
	}
	if sub.Source == "" {
		sub.Source = model.FormSubmissionSourcePublic
	}
	if createdBy.Valid {
		v := createdBy.Int64
		sub.CreatedBy = &v
	}
	if deletedBy.Valid {
		v := deletedBy.Int64
		sub.DeletedBy = &v
	}
	id := sub.ID
	schemaPlain, err := s.decryptField("form_submissions", "schema_json", id, schemaRaw)
	if err != nil {
		return nil, err
	}
	dataPlain, err := s.decryptField("form_submissions", "data_json", id, dataRaw)
	if err != nil {
		return nil, err
	}
	ip, err := s.decryptField("form_submissions", "ip", id, ipRaw)
	if err != nil {
		return nil, err
	}
	ua, err := s.decryptField("form_submissions", "ua", id, uaRaw)
	if err != nil {
		return nil, err
	}
	verificationPlain, err := s.decryptField("form_submissions", "location_verification_json", id, verificationRaw)
	if err != nil {
		return nil, err
	}
	schema, err := decodeFormSchema(schemaPlain)
	if err != nil {
		return nil, err
	}
	data, err := decodeFormData(dataPlain)
	if err != nil {
		return nil, err
	}
	sub.Schema = schema
	sub.Data = data
	sub.IP = ip
	sub.UA = ua
	sub.LocationVerification = decodeLocationVerification(verificationPlain)
	return sub, nil
}

// CreateFormSubmission 插入提交记录；敏感负载先占位插入取得 ID 后加密回写。
func (s *Store) CreateFormSubmission(ctx context.Context, sub *model.FormSubmission) error {
	return s.CreateFormSubmissionWithLog(ctx, sub, nil)
}

// CreateFormSubmissionWithLog 在同一事务内插入提交记录与创建日志（log 可为 nil）。
func (s *Store) CreateFormSubmissionWithLog(ctx context.Context, sub *model.FormSubmission, logEntry *model.FormSubmissionLog) error {
	if sub.Revision <= 0 {
		sub.Revision = 1
	}
	if sub.Source == "" {
		sub.Source = model.FormSubmissionSourcePublic
	}
	ts := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO form_submissions
		(form_id, form_version, schema_json, data_json, edit_token_hash, revision, ip, ua,
		 location_verification_json, source, created_by, deleted_at, deleted_by, created_at, updated_at)
		VALUES (?, ?, '', '', ?, ?, '', '', '', ?, ?, 0, NULL, ?, ?)`,
		sub.FormID, sub.FormVersion, sub.EditTokenHash, sub.Revision, sub.Source,
		nullableID(sub.CreatedBy), ts, ts)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	id, _ := res.LastInsertId()
	encSchema, err := s.encryptField("form_submissions", "schema_json", id, encodeFormSchema(sub.Schema))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encData, err := s.encryptField("form_submissions", "data_json", id, encodeFormData(sub.Data))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encIP, err := s.encryptField("form_submissions", "ip", id, sub.IP)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encUA, err := s.encryptField("form_submissions", "ua", id, sub.UA)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	encVerification, err := s.encryptField("form_submissions", "location_verification_json", id, encodeLocationVerification(sub.LocationVerification))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE form_submissions
		SET schema_json = ?, data_json = ?, ip = ?, ua = ?, location_verification_json = ?
		WHERE id = ?`,
		encSchema, encData, encIP, encUA, encVerification, id); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if logEntry != nil {
		logEntry.FormID = sub.FormID
		logEntry.SubmissionID = id
		if err := s.insertSubmissionLogTx(ctx, tx, logEntry, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	sub.ID = id
	sub.CreatedAt, sub.UpdatedAt = ts, ts
	sub.DeletedAt = 0
	return nil
}

// GetFormSubmission 按表单与提交 ID 获取提交记录（包含已逻辑删除记录，供管理端查看/日志/恢复使用）。
func (s *Store) GetFormSubmission(ctx context.Context, formID, id int64) (*model.FormSubmission, error) {
	sub, err := s.scanFormSubmission(s.db.QueryRowContext(ctx,
		`SELECT `+formSubmissionCols+` FROM form_submissions s WHERE s.id = ? AND s.form_id = ?`, id, formID))
	if err != nil {
		return nil, translate(err)
	}
	return sub, nil
}

// UpdateFormSubmission 更新未删除提交记录的数据与修订号。
func (s *Store) UpdateFormSubmission(ctx context.Context, sub *model.FormSubmission) error {
	return s.UpdateFormSubmissionWithLog(ctx, sub, nil)
}

// UpdateFormSubmissionWithLog 在同一事务内更新提交记录并写入修改日志（log 可为 nil）。
// 已逻辑删除的记录不允许再次更新，返回 ErrNotFound。
func (s *Store) UpdateFormSubmissionWithLog(ctx context.Context, sub *model.FormSubmission, logEntry *model.FormSubmissionLog) error {
	ts := now()
	encData, err := s.encryptField("form_submissions", "data_json", sub.ID, encodeFormData(sub.Data))
	if err != nil {
		return err
	}
	encVerification, err := s.encryptField("form_submissions", "location_verification_json", sub.ID, encodeLocationVerification(sub.LocationVerification))
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE form_submissions
		SET data_json = ?, revision = ?, location_verification_json = ?, updated_at = ?
		WHERE id = ? AND form_id = ? AND deleted_at = 0`,
		encData, sub.Revision, encVerification, ts, sub.ID, sub.FormID)
	if err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_ = tx.Rollback()
		return model.ErrNotFound
	}
	if logEntry != nil {
		logEntry.FormID = sub.FormID
		logEntry.SubmissionID = sub.ID
		if err := s.insertSubmissionLogTx(ctx, tx, logEntry, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	sub.UpdatedAt = ts
	return nil
}

// SoftDeleteFormSubmission 逻辑删除提交记录并写入删除日志（log 可为 nil）。
// 记录不存在返回 ErrNotFound；已删除再次删除返回 conflict。
func (s *Store) SoftDeleteFormSubmission(ctx context.Context, formID, id int64, deletedBy *int64, logEntry *model.FormSubmissionLog) (*model.FormSubmission, error) {
	ts := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	rollback := func(err error) (*model.FormSubmission, error) {
		_ = tx.Rollback()
		return nil, err
	}
	var deletedAt int64
	if err := tx.QueryRowContext(ctx, `SELECT deleted_at FROM form_submissions WHERE id = ? AND form_id = ?`, id, formID).Scan(&deletedAt); err != nil {
		return rollback(translate(err))
	}
	if deletedAt > 0 {
		return rollback(model.NewError("conflict", "提交记录已删除，请勿重复删除"))
	}
	res, err := tx.ExecContext(ctx, `UPDATE form_submissions SET deleted_at = ?, deleted_by = ?, updated_at = ?
		WHERE id = ? AND form_id = ? AND deleted_at = 0`, ts, nullableID(deletedBy), ts, id, formID)
	if err != nil {
		return rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rollback(model.NewError("conflict", "提交记录已删除，请勿重复删除"))
	}
	if logEntry != nil {
		logEntry.FormID = formID
		logEntry.SubmissionID = id
		if err := s.insertSubmissionLogTx(ctx, tx, logEntry, ts); err != nil {
			return rollback(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetFormSubmission(ctx, formID, id)
}

// RestoreFormSubmission 恢复已逻辑删除的提交记录并写入恢复日志（log 可为 nil）。
// 记录不存在返回 ErrNotFound；记录未删除返回 conflict。
func (s *Store) RestoreFormSubmission(ctx context.Context, formID, id int64, logEntry *model.FormSubmissionLog) (*model.FormSubmission, error) {
	ts := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	rollback := func(err error) (*model.FormSubmission, error) {
		_ = tx.Rollback()
		return nil, err
	}
	var deletedAt int64
	if err := tx.QueryRowContext(ctx, `SELECT deleted_at FROM form_submissions WHERE id = ? AND form_id = ?`, id, formID).Scan(&deletedAt); err != nil {
		return rollback(translate(err))
	}
	if deletedAt == 0 {
		return rollback(model.NewError("conflict", "提交记录未删除，无需恢复"))
	}
	res, err := tx.ExecContext(ctx, `UPDATE form_submissions SET deleted_at = 0, deleted_by = NULL, updated_at = ?
		WHERE id = ? AND form_id = ? AND deleted_at > 0`, ts, id, formID)
	if err != nil {
		return rollback(translate(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rollback(model.NewError("conflict", "提交记录未删除，无需恢复"))
	}
	if logEntry != nil {
		logEntry.FormID = formID
		logEntry.SubmissionID = id
		if err := s.insertSubmissionLogTx(ctx, tx, logEntry, ts); err != nil {
			return rollback(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetFormSubmission(ctx, formID, id)
}

// insertSubmissionLogTx 在事务内写入一条提交操作日志，并对负载列应用字段加密。
func (s *Store) insertSubmissionLogTx(ctx context.Context, tx *sql.Tx, logEntry *model.FormSubmissionLog, ts int64) error {
	if logEntry.CreatedAt <= 0 {
		logEntry.CreatedAt = ts
	}
	if logEntry.ActorType == "" {
		logEntry.ActorType = model.FormSubmissionLogActorAdmin
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO form_submission_logs
		(form_id, submission_id, action, actor_type, actor_id, actor_name, summary, detail_json, created_at)
		VALUES (?, ?, ?, ?, ?, '', '', '', ?)`,
		logEntry.FormID, logEntry.SubmissionID, logEntry.Action, logEntry.ActorType,
		nullableID(logEntry.ActorID), logEntry.CreatedAt)
	if err != nil {
		return translate(err)
	}
	id, _ := res.LastInsertId()
	encName, err := s.encryptField("form_submission_logs", "actor_name", id, logEntry.ActorName)
	if err != nil {
		return err
	}
	encSummary, err := s.encryptField("form_submission_logs", "summary", id, logEntry.Summary)
	if err != nil {
		return err
	}
	detailJSON := ""
	if len(logEntry.Detail) > 0 {
		if b, err := json.Marshal(logEntry.Detail); err == nil {
			detailJSON = string(b)
		}
	}
	encDetail, err := s.encryptField("form_submission_logs", "detail_json", id, detailJSON)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE form_submission_logs
		SET actor_name = ?, summary = ?, detail_json = ? WHERE id = ?`,
		encName, encSummary, encDetail, id); err != nil {
		return translate(err)
	}
	logEntry.ID = id
	return nil
}

// ListFormSubmissionLogs 返回指定提交记录的全部操作日志（按 created_at、id 正序）。
func (s *Store) ListFormSubmissionLogs(ctx context.Context, formID, submissionID int64) ([]*model.FormSubmissionLog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, form_id, submission_id, action, actor_type,
		actor_id, actor_name, summary, detail_json, created_at
		FROM form_submission_logs
		WHERE form_id = ? AND submission_id = ?
		ORDER BY created_at ASC, id ASC`, formID, submissionID)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.FormSubmissionLog{}
	for rows.Next() {
		item := &model.FormSubmissionLog{}
		var actorID sql.NullInt64
		var nameRaw, summaryRaw, detailRaw string
		if err := rows.Scan(&item.ID, &item.FormID, &item.SubmissionID, &item.Action, &item.ActorType,
			&actorID, &nameRaw, &summaryRaw, &detailRaw, &item.CreatedAt); err != nil {
			return nil, err
		}
		if actorID.Valid {
			v := actorID.Int64
			item.ActorID = &v
		}
		name, err := s.decryptField("form_submission_logs", "actor_name", item.ID, nameRaw)
		if err != nil {
			return nil, err
		}
		summary, err := s.decryptField("form_submission_logs", "summary", item.ID, summaryRaw)
		if err != nil {
			return nil, err
		}
		detailPlain, err := s.decryptField("form_submission_logs", "detail_json", item.ID, detailRaw)
		if err != nil {
			return nil, err
		}
		item.ActorName = name
		item.Summary = summary
		if strings.TrimSpace(detailPlain) != "" {
			detail := map[string]any{}
			if err := json.Unmarshal([]byte(detailPlain), &detail); err == nil {
				item.Detail = detail
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// submissionStatusCondition 根据状态筛选生成 SQL 条件与参数；未知值按 active 处理。
func submissionStatusCondition(status string) (string, []any) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "deleted":
		return "s.deleted_at > 0", nil
	case "all":
		return "1=1", nil
	default:
		return "s.deleted_at = 0", nil
	}
}

// ListFormSubmissions 分页查询提交记录，按表单、状态和时间筛选。
// data_json/ip/ua 为加密列，关键字搜索在应用层解密后过滤再分页。
func (s *Store) ListFormSubmissions(ctx context.Context, f FormSubmissionFilter) ([]*model.FormSubmission, int64, error) {
	page, size := normalizePage(f.Page, f.PageSize)
	statusCond, statusArgs := submissionStatusCondition(f.Status)
	where := []string{"1=1", statusCond}
	args := append([]any{}, statusArgs...)
	if f.FormID > 0 {
		where = append(where, "s.form_id = ?")
		args = append(args, f.FormID)
	}
	if f.From > 0 {
		where = append(where, "s.created_at >= ?")
		args = append(args, f.From)
	}
	if f.To > 0 {
		where = append(where, "s.created_at <= ?")
		args = append(args, f.To)
	}
	clause := " WHERE " + strings.Join(where, " AND ")
	keyword := strings.ToLower(strings.TrimSpace(f.Keyword))
	if keyword == "" {
		var total int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM form_submissions s`+clause, args...).Scan(&total); err != nil {
			return nil, 0, translate(err)
		}
		queryArgs := append(append([]any{}, args...), size, (page-1)*size)
		rows, err := s.db.QueryContext(ctx, `SELECT `+formSubmissionCols+` FROM form_submissions s`+clause+
			` ORDER BY s.created_at DESC, s.id DESC LIMIT ? OFFSET ?`, queryArgs...)
		if err != nil {
			return nil, 0, translate(err)
		}
		defer rows.Close()
		out := []*model.FormSubmission{}
		for rows.Next() {
			item, err := s.scanFormSubmission(rows)
			if err != nil {
				return nil, 0, err
			}
			out = append(out, item)
		}
		return out, total, rows.Err()
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+formSubmissionCols+` FROM form_submissions s`+clause+
		` ORDER BY s.created_at DESC, s.id DESC`, args...)
	if err != nil {
		return nil, 0, translate(err)
	}
	defer rows.Close()
	filtered := []*model.FormSubmission{}
	for rows.Next() {
		item, err := s.scanFormSubmission(rows)
		if err != nil {
			return nil, 0, err
		}
		dataJSON := strings.ToLower(encodeFormData(item.Data))
		if strings.Contains(dataJSON, keyword) ||
			strings.Contains(strings.ToLower(item.IP), keyword) ||
			strings.Contains(strings.ToLower(item.UA), keyword) {
			filtered = append(filtered, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	total := int64(len(filtered))
	return paginateItems(filtered, page, size), total, nil
}

// ListAllFormSubmissions 返回表单全部提交记录（按提交时间升序），供 XLSX 导出使用。
func (s *Store) ListAllFormSubmissions(ctx context.Context, formID int64) ([]*model.FormSubmission, error) {
	return s.ListFormSubmissionsByStatus(ctx, formID, "all")
}

// ListFormSubmissionsByStatus 按状态返回表单全部提交记录（按提交时间升序）。
func (s *Store) ListFormSubmissionsByStatus(ctx context.Context, formID int64, status string) ([]*model.FormSubmission, error) {
	statusCond, statusArgs := submissionStatusCondition(status)
	args := append([]any{formID}, statusArgs...)
	rows, err := s.db.QueryContext(ctx, `SELECT `+formSubmissionCols+`
		FROM form_submissions s WHERE s.form_id = ? AND `+statusCond+`
		ORDER BY s.created_at ASC, s.id ASC`, args...)
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	out := []*model.FormSubmission{}
	for rows.Next() {
		item, err := s.scanFormSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteFormSubmission 逻辑删除指定表单下的提交记录（不写操作日志，供内部/兼容调用）。
func (s *Store) DeleteFormSubmission(ctx context.Context, formID, id int64) error {
	_, err := s.SoftDeleteFormSubmission(ctx, formID, id, nil, nil)
	return err
}
