package form

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

// Service 提供表单模板、表单实例与提交记录的领域校验和持久化编排。
type Service struct {
	Store *store.Store
}

// New 创建表单领域服务。
func New(st *store.Store) *Service {
	return &Service{Store: st}
}

// TemplateInput 是创建/更新表单模板的输入。
type TemplateInput struct {
	Name        string
	Description string
	Schema      model.FormSchema
	Status      *int
}

// CreateFormInput 是创建表单实例的输入。
type CreateFormInput struct {
	TemplateID  *int64
	Name        string
	Description string
	Schema      *model.FormSchema
	Password    string
	AllowEdit   *bool
	Status      *int
	DomainID    *int64
	LinkID      *int64
	PublicID    string
}

// UpdateFormInput 是更新表单实例的输入；nil 字段保持原值。
type UpdateFormInput struct {
	Name        *string
	Description *string
	Schema      *model.FormSchema
	Status      *int
	AllowEdit   *bool
	DomainID    *int64
	LinkID      *int64
}

// CreateSubmissionInput 是创建提交记录的输入。
type CreateSubmissionInput struct {
	FormID int64
	Data   map[string]any
	IP     string
	UA     string
}

// CreatedSubmission 包含提交记录与只返回一次的编辑凭证明文。
type CreatedSubmission struct {
	Submission *model.FormSubmission
	EditToken  string
}

func actorIDPtr(actor *model.User) *int64 {
	if actor == nil {
		return nil
	}
	id := actor.ID
	return &id
}

func validStatus(status int) bool {
	return status == 0 || status == 1
}

func validateTextLength(text string, max int, field string) error {
	if utf8.RuneCountInString(text) > max {
		return invalidf("%s不能超过 %d 字符", field, max)
	}
	return nil
}

func cloneSchema(schema model.FormSchema) model.FormSchema {
	b, err := json.Marshal(schema)
	if err != nil {
		return DefaultSchema()
	}
	var out model.FormSchema
	if err := json.Unmarshal(b, &out); err != nil {
		return DefaultSchema()
	}
	if out.Version == 0 {
		out.Version = CurrentSchemaVersion
	}
	if out.Rules == nil {
		out.Rules = []map[string]any{}
	}
	if out.Settings == nil {
		out.Settings = map[string]any{}
	}
	return out
}

func truncateText(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

// CreateTemplate 校验并创建表单模板。
func (s *Service) CreateTemplate(ctx context.Context, in TemplateInput, actor *model.User) (*model.FormTemplate, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, invalidf("模板名称不能为空")
	}
	if err := validateTextLength(name, 100, "模板名称"); err != nil {
		return nil, err
	}
	desc := strings.TrimSpace(in.Description)
	if err := validateTextLength(desc, 2000, "模板描述"); err != nil {
		return nil, err
	}
	schema := cloneSchema(in.Schema)
	if err := ValidateSchema(schema); err != nil {
		return nil, err
	}
	status := model.FormTemplateStatusEnabled
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return nil, invalidf("模板状态只能为 0 或 1")
		}
		status = *in.Status
	}
	actorID := actorIDPtr(actor)
	t := &model.FormTemplate{
		Name: name, Description: desc, Schema: schema, Status: status,
		CreatedBy: actorID, UpdatedBy: actorID,
	}
	if err := s.Store.CreateFormTemplate(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateTemplate 更新表单模板；模板变更不会自动同步到已创建的表单快照。
func (s *Service) UpdateTemplate(ctx context.Context, id int64, in TemplateInput, actor *model.User) (*model.FormTemplate, error) {
	existing, err := s.Store.GetFormTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, invalidf("模板名称不能为空")
	}
	if err := validateTextLength(name, 100, "模板名称"); err != nil {
		return nil, err
	}
	desc := strings.TrimSpace(in.Description)
	if err := validateTextLength(desc, 2000, "模板描述"); err != nil {
		return nil, err
	}
	schema := cloneSchema(in.Schema)
	if err := ValidateSchema(schema); err != nil {
		return nil, err
	}
	existing.Name, existing.Description, existing.Schema = name, desc, schema
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return nil, invalidf("模板状态只能为 0 或 1")
		}
		existing.Status = *in.Status
	}
	existing.UpdatedBy = actorIDPtr(actor)
	if err := s.Store.UpdateFormTemplate(ctx, existing); err != nil {
		return nil, err
	}
	return s.Store.GetFormTemplate(ctx, id)
}

// GetTemplate 获取模板详情。
func (s *Service) GetTemplate(ctx context.Context, id int64) (*model.FormTemplate, error) {
	return s.Store.GetFormTemplate(ctx, id)
}

// ListTemplates 分页查询模板。
func (s *Service) ListTemplates(ctx context.Context, filter store.FormTemplateFilter) ([]*model.FormTemplate, int64, error) {
	return s.Store.ListFormTemplates(ctx, filter)
}

// DeleteTemplate 删除未被引用的模板。
func (s *Service) DeleteTemplate(ctx context.Context, id int64) error {
	return s.Store.DeleteFormTemplate(ctx, id)
}

// CreateForm 创建表单实例；指定模板时深拷贝模板规则作为表单快照。
func (s *Service) CreateForm(ctx context.Context, in CreateFormInput, actor *model.User) (*model.Form, error) {
	var schema model.FormSchema
	templateName := ""
	if in.TemplateID != nil {
		tpl, err := s.Store.GetFormTemplate(ctx, *in.TemplateID)
		if err != nil {
			if model.Is(err, model.ErrNotFound) {
				return nil, invalidf("表单模板不存在")
			}
			return nil, err
		}
		if in.Schema != nil {
			return nil, invalidf("使用模板创建表单时不能同时传入自定义规则")
		}
		schema = cloneSchema(tpl.Schema)
		templateName = tpl.Name
	} else {
		if in.Schema == nil {
			return nil, invalidf("必须提供表单规则或选择模板")
		}
		schema = cloneSchema(*in.Schema)
	}
	if err := ValidateSchema(schema); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = strings.TrimSpace(templateName)
	}
	if name == "" {
		return nil, invalidf("表单名称不能为空")
	}
	if err := validateTextLength(name, 100, "表单名称"); err != nil {
		return nil, err
	}
	desc := strings.TrimSpace(in.Description)
	if err := validateTextLength(desc, 2000, "表单描述"); err != nil {
		return nil, err
	}
	status := model.FormStatusDisabled
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return nil, invalidf("表单状态只能为 0 或 1")
		}
		status = *in.Status
	}
	allowEdit := true
	if in.AllowEdit != nil {
		allowEdit = *in.AllowEdit
	}
	passwordHash := ""
	if in.Password != "" {
		hash, err := HashFormPassword(in.Password)
		if err != nil {
			return nil, err
		}
		passwordHash = hash
	}
	actorID := actorIDPtr(actor)
	f := &model.Form{
		TemplateID: in.TemplateID, TemplateName: templateName,
		Name: name, Description: desc, Schema: schema, Version: 1, Status: status,
		PasswordHash: passwordHash, PasswordVersion: 1, AllowEdit: allowEdit,
		DomainID: in.DomainID, LinkID: in.LinkID,
		CreatedBy: actorID, UpdatedBy: actorID,
	}
	if in.PublicID != "" {
		if err := ValidatePublicID(in.PublicID); err != nil {
			return nil, err
		}
		f.PublicID = in.PublicID
		if err := s.Store.CreateForm(ctx, f); err != nil {
			return nil, err
		}
		return s.Store.GetForm(ctx, f.ID)
	}
	for attempt := 0; attempt < 5; attempt++ {
		publicID, err := GeneratePublicID()
		if err != nil {
			return nil, err
		}
		f.PublicID = publicID
		err = s.Store.CreateForm(ctx, f)
		if err == nil {
			return s.Store.GetForm(ctx, f.ID)
		}
		if model.ErrorCode(err) != "conflict" {
			return nil, err
		}
		f.ID = 0
	}
	return nil, model.NewError("conflict", "生成表单公开标识失败，请重试")
}

// UpdateForm 更新表单元数据/规则；规则实际变化时 version 自增。
func (s *Service) UpdateForm(ctx context.Context, id int64, in UpdateFormInput, actor *model.User) (*model.Form, error) {
	existing, err := s.Store.GetForm(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, invalidf("表单名称不能为空")
		}
		if err := validateTextLength(name, 100, "表单名称"); err != nil {
			return nil, err
		}
		existing.Name = name
	}
	if in.Description != nil {
		desc := strings.TrimSpace(*in.Description)
		if err := validateTextLength(desc, 2000, "表单描述"); err != nil {
			return nil, err
		}
		existing.Description = desc
	}
	if in.Schema != nil {
		schema := cloneSchema(*in.Schema)
		if err := ValidateSchema(schema); err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(existing.Schema, schema) {
			existing.Schema = schema
			existing.Version++
		}
	}
	if in.Status != nil {
		if !validStatus(*in.Status) {
			return nil, invalidf("表单状态只能为 0 或 1")
		}
		existing.Status = *in.Status
	}
	if in.AllowEdit != nil {
		existing.AllowEdit = *in.AllowEdit
	}
	if in.DomainID != nil {
		if *in.DomainID <= 0 {
			existing.DomainID = nil
		} else {
			existing.DomainID = in.DomainID
		}
	}
	if in.LinkID != nil {
		if *in.LinkID <= 0 {
			existing.LinkID = nil
		} else {
			existing.LinkID = in.LinkID
		}
	}
	existing.UpdatedBy = actorIDPtr(actor)
	if err := s.Store.UpdateForm(ctx, existing); err != nil {
		return nil, err
	}
	return s.Store.GetForm(ctx, id)
}

// GetForm 获取表单详情。
func (s *Service) GetForm(ctx context.Context, id int64) (*model.Form, error) {
	return s.Store.GetForm(ctx, id)
}

// GetFormByPublicID 按公开标识获取表单。
func (s *Service) GetFormByPublicID(ctx context.Context, publicID string) (*model.Form, error) {
	return s.Store.GetFormByPublicID(ctx, publicID)
}

// ListForms 分页查询表单。
func (s *Service) ListForms(ctx context.Context, filter store.FormFilter) ([]*model.Form, int64, error) {
	return s.Store.ListForms(ctx, filter)
}

// DeleteForm 删除表单及其级联提交记录。
func (s *Service) DeleteForm(ctx context.Context, id int64) error {
	return s.Store.DeleteForm(ctx, id)
}

// SetFormPassword 设置/修改表单密码，旧访问令牌通过 password_version 失效。
func (s *Service) SetFormPassword(ctx context.Context, formID int64, password string, actor *model.User) (*model.Form, error) {
	if password == "" {
		return nil, invalidf("表单密码不能为空")
	}
	hash, err := HashFormPassword(password)
	if err != nil {
		return nil, err
	}
	if err := s.Store.SetFormPassword(ctx, formID, hash, actorIDPtr(actor)); err != nil {
		return nil, err
	}
	return s.Store.GetForm(ctx, formID)
}

// ClearFormPassword 清除表单密码并递增 password_version。
func (s *Service) ClearFormPassword(ctx context.Context, formID int64, actor *model.User) (*model.Form, error) {
	if err := s.Store.ClearFormPassword(ctx, formID, actorIDPtr(actor)); err != nil {
		return nil, err
	}
	return s.Store.GetForm(ctx, formID)
}

// VerifyFormPassword 校验表单密码；未设置密码的表单直接返回 true。
func VerifyFormPassword(f *model.Form, password string) bool {
	if f == nil {
		return false
	}
	if f.PasswordHash == "" {
		return true
	}
	return CheckFormPassword(f.PasswordHash, password)
}

// CreateSubmission 校验提交数据、生成编辑凭证并保存提交记录。
func (s *Service) CreateSubmission(ctx context.Context, in CreateSubmissionInput) (*CreatedSubmission, error) {
	f, err := s.Store.GetForm(ctx, in.FormID)
	if err != nil {
		return nil, err
	}
	if f.Status != model.FormStatusEnabled {
		return nil, model.NewError("form_unavailable", "表单未发布或已停用")
	}
	normalized, err := ValidateSubmission(f.Schema, in.Data)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil || len(encoded) > MaxSubmissionBytes {
		return nil, invalidf("提交数据不能超过 %d 字节", MaxSubmissionBytes)
	}
	token, err := GenerateEditToken()
	if err != nil {
		return nil, err
	}
	sub := &model.FormSubmission{
		FormID:        f.ID,
		FormVersion:   f.Version,
		Schema:        cloneSchema(f.Schema),
		Data:          normalized,
		EditTokenHash: HashEditToken(token),
		Revision:      1,
		IP:            truncateText(in.IP, 128),
		UA:            truncateText(in.UA, 512),
	}
	if err := s.Store.CreateFormSubmission(ctx, sub); err != nil {
		return nil, err
	}
	return &CreatedSubmission{Submission: sub, EditToken: token}, nil
}

// GetSubmission 校验编辑凭证后返回提交记录。
func (s *Service) GetSubmission(ctx context.Context, formID, submissionID int64, editToken string) (*model.FormSubmission, error) {
	sub, err := s.Store.GetFormSubmission(ctx, formID, submissionID)
	if err != nil {
		return nil, err
	}
	if !VerifyEditToken(editToken, sub.EditTokenHash) {
		return nil, model.ErrNotFound
	}
	return sub, nil
}

// UpdateSubmission 校验编辑凭证和提交时的字段快照后更新提交数据。
func (s *Service) UpdateSubmission(ctx context.Context, formID, submissionID int64, editToken string, data map[string]any) (*model.FormSubmission, error) {
	f, err := s.Store.GetForm(ctx, formID)
	if err != nil {
		return nil, err
	}
	if f.Status != model.FormStatusEnabled {
		return nil, model.NewError("form_unavailable", "表单未发布或已停用")
	}
	if !f.AllowEdit {
		return nil, model.NewError("forbidden", "该表单不允许修改提交记录")
	}
	sub, err := s.Store.GetFormSubmission(ctx, formID, submissionID)
	if err != nil {
		return nil, err
	}
	if !VerifyEditToken(editToken, sub.EditTokenHash) {
		return nil, model.ErrNotFound
	}
	normalized, err := ValidateSubmission(sub.Schema, data)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil || len(encoded) > MaxSubmissionBytes {
		return nil, invalidf("提交数据不能超过 %d 字节", MaxSubmissionBytes)
	}
	sub.Data = normalized
	sub.Revision++
	if err := s.Store.UpdateFormSubmission(ctx, sub); err != nil {
		return nil, err
	}
	return sub, nil
}

// ListSubmissions 分页查询提交记录。
func (s *Service) ListSubmissions(ctx context.Context, filter store.FormSubmissionFilter) ([]*model.FormSubmission, int64, error) {
	return s.Store.ListFormSubmissions(ctx, filter)
}

// DeleteSubmission 删除指定表单下的提交记录。
func (s *Service) DeleteSubmission(ctx context.Context, formID, submissionID int64) error {
	return s.Store.DeleteFormSubmission(ctx, formID, submissionID)
}
