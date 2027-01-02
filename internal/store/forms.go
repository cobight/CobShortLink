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

const formTemplateCols = `t.id, t.name, t.description, t.fields_json, t.status,
	t.created_by, t.updated_by, t.created_at, t.updated_at,
	(SELECT COUNT(1) FROM forms f WHERE f.template_id = t.id)`

func scanFormTemplate(sc rowScanner) (*model.FormTemplate, error) {
	t := &model.FormTemplate{}
	var fieldsRaw string
	var createdBy, updatedBy sql.NullInt64
	if err := sc.Scan(&t.ID, &t.Name, &t.Description, &fieldsRaw, &t.Status,
		&createdBy, &updatedBy, &t.CreatedAt, &t.UpdatedAt, &t.FormCount); err != nil {
		return nil, err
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

// CreateFormTemplate 插入表单模板并回填 ID 与时间戳。
func (s *Store) CreateFormTemplate(ctx context.Context, t *model.FormTemplate) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO form_templates
		(name, description, fields_json, status, created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Name, t.Description, encodeFormSchema(t.Schema), t.Status,
		nullableID(t.CreatedBy), nullableID(t.UpdatedBy), ts, ts)
	if err != nil {
		return translate(err)
	}
	t.ID, _ = res.LastInsertId()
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

// UpdateFormTemplate 更新模板内容，不修改创建人/创建时间。
func (s *Store) UpdateFormTemplate(ctx context.Context, t *model.FormTemplate) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `UPDATE form_templates
		SET name = ?, description = ?, fields_json = ?, status = ?, updated_by = ?, updated_at = ?
		WHERE id = ?`,
		t.Name, t.Description, encodeFormSchema(t.Schema), t.Status, nullableID(t.UpdatedBy), ts, t.ID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	t.UpdatedAt = ts
	return nil
}

// DeleteFormTemplate 删除未被表单引用的模板。
func (s *Store) DeleteFormTemplate(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM forms WHERE template_id = ?`, id).Scan(&count); err != nil {
		_ = tx.Rollback()
		return translate(err)
	}
	if count > 0 {
		_ = tx.Rollback()
		return model.NewError("in_use", "表单模板仍被表单引用，无法删除")
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM form_templates WHERE id = ?`, id)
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
	f.domain_id, f.link_id, f.created_by, f.updated_by, f.created_at, f.updated_at,
	(SELECT COUNT(1) FROM form_submissions s WHERE s.form_id = f.id)`

func scanForm(sc rowScanner) (*model.Form, error) {
	f := &model.Form{}
	var templateID, domainID, linkID, createdBy, updatedBy sql.NullInt64
	var fieldsRaw string
	var allowEdit int
	if err := sc.Scan(&f.ID, &templateID, &f.TemplateName, &f.Name, &f.Description, &f.PublicID,
		&fieldsRaw, &f.Version, &f.Status, &f.PasswordHash, &f.PasswordVersion, &allowEdit,
		&domainID, &linkID, &createdBy, &updatedBy, &f.CreatedAt, &f.UpdatedAt, &f.SubmissionCount); err != nil {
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
		allow_edit = ?, domain_id = ?, link_id = ?, updated_by = ?, updated_at = ?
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
	revision, ip, ua, created_at, updated_at`

func scanFormSubmission(sc rowScanner) (*model.FormSubmission, error) {
	sub := &model.FormSubmission{}
	var schemaRaw, dataRaw string
	if err := sc.Scan(&sub.ID, &sub.FormID, &sub.FormVersion, &schemaRaw, &dataRaw,
		&sub.EditTokenHash, &sub.Revision, &sub.IP, &sub.UA, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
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
	return sub, nil
}

// CreateFormSubmission 插入提交记录。
func (s *Store) CreateFormSubmission(ctx context.Context, sub *model.FormSubmission) error {
	if sub.Revision <= 0 {
		sub.Revision = 1
	}
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO form_submissions
		(form_id, form_version, schema_json, data_json, edit_token_hash, revision, ip, ua, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.FormID, sub.FormVersion, encodeFormSchema(sub.Schema), encodeFormData(sub.Data),
		sub.EditTokenHash, sub.Revision, sub.IP, sub.UA, ts, ts)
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
		SET data_json = ?, revision = ?, updated_at = ?
		WHERE id = ? AND form_id = ?`,
		encodeFormData(sub.Data), sub.Revision, ts, sub.ID, sub.FormID)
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
