package form

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/shortlink"
	"github.com/cobight/CobShortLink/internal/store"
)

// Service 提供表单模板、表单实例与提交记录的领域校验和持久化编排。
type Service struct {
	Store *store.Store
	// Links 用于创建表单关联短链与删除表单时级联清理短链，由接口层注入。
	Links *shortlink.Service
	// Notifications 用于新增提交后的企业微信机器人异步通知与发送记录。
	Notifications *NotificationService
}

// New 创建表单领域服务。
func New(st *store.Store) *Service {
	return &Service{Store: st}
}

// SetShortLinkService 注入短链服务，供表单创建短链与删除联动使用。
func (s *Service) SetShortLinkService(links *shortlink.Service) {
	s.Links = links
}

// SetNotificationService 注入企业微信通知服务，供提交创建后异步入队与配置测试使用。
func (s *Service) SetNotificationService(notifications *NotificationService) {
	s.Notifications = notifications
}

// TemplateInput 是创建/更新表单模板的输入。
type TemplateInput struct {
	Name        string
	Description string
	Schema      model.FormSchema
	Status      *int
	// ChangeNote 是本次保存的版本说明，选填，最长 200 字符。
	ChangeNote string
	// BaseVersion 是更新模板时客户端持有的版本号（乐观锁），更新必填且必须为正整数。
	BaseVersion int
}

const maxTemplateVersionNoteLength = 200

// normalizeTemplateChangeNote 校验并规范化模板版本说明。
func normalizeTemplateChangeNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if err := validateTextLength(note, maxTemplateVersionNoteLength, "版本说明"); err != nil {
		return "", err
	}
	return note, nil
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
	// CreateShortLink 为 true 时创建指向公开表单地址的跳转短链；
	// 此时 DomainID 必填且 PublicBaseURL 需由接口层按请求或配置提供。
	CreateShortLink bool
	PublicBaseURL   string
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
	// LocationVerification 是位置范围门禁通过后的验证信息；启用 geofence 的表单必填。
	LocationVerification *model.LocationVerification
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
	note, err := normalizeTemplateChangeNote(in.ChangeNote)
	if err != nil {
		return nil, err
	}
	actorID := actorIDPtr(actor)
	t := &model.FormTemplate{
		Name: name, Description: desc, Schema: schema, Status: status,
		CreatedBy: actorID, UpdatedBy: actorID, ChangeNote: note,
	}
	if err := s.Store.CreateFormTemplate(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateTemplate 按乐观锁更新表单模板；baseVersion 必须与当前版本一致，
// 否则返回带最新版本信息的 template_version_conflict 错误且不做任何更改。
// 模板变更不会自动同步到已创建的表单快照。
func (s *Service) UpdateTemplate(ctx context.Context, id int64, in TemplateInput, actor *model.User) (*model.FormTemplate, error) {
	if in.BaseVersion <= 0 {
		return nil, invalidf("baseVersion 不能为空且必须为正整数")
	}
	existing, err := s.Store.GetFormTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing.Version != in.BaseVersion {
		return nil, s.Store.FormTemplateVersionConflict(ctx, id)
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
	note, err := normalizeTemplateChangeNote(in.ChangeNote)
	if err != nil {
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
	existing.ChangeNote = note
	if err := s.Store.UpdateFormTemplate(ctx, existing, in.BaseVersion); err != nil {
		return nil, err
	}
	return s.Store.GetFormTemplate(ctx, id)
}

// TemplateVersionConflict 返回模板当前最新版本对应的冲突错误，供接口层在预检查失败时使用。
func (s *Service) TemplateVersionConflict(ctx context.Context, id int64) error {
	return s.Store.FormTemplateVersionConflict(ctx, id)
}

// GetTemplate 获取模板详情。
func (s *Service) GetTemplate(ctx context.Context, id int64) (*model.FormTemplate, error) {
	return s.Store.GetFormTemplate(ctx, id)
}

// ListTemplates 分页查询模板。
func (s *Service) ListTemplates(ctx context.Context, filter store.FormTemplateFilter) ([]*model.FormTemplate, int64, error) {
	return s.Store.ListFormTemplates(ctx, filter)
}

// DeleteTemplate 按乐观锁删除未被引用的模板及其版本历史；
// baseVersion 必须匹配当前版本，否则返回版本冲突错误且保留模板与历史。
func (s *Service) DeleteTemplate(ctx context.Context, id int64, baseVersion int) error {
	if baseVersion <= 0 {
		return invalidf("baseVersion 不能为空且必须为正整数")
	}
	return s.Store.DeleteFormTemplate(ctx, id, baseVersion)
}

// ListTemplateVersions 返回模板历史版本摘要（倒序）。
func (s *Service) ListTemplateVersions(ctx context.Context, templateID int64) ([]*model.FormTemplateVersionSummary, error) {
	return s.Store.ListFormTemplateVersions(ctx, templateID)
}

// GetTemplateVersion 返回模板指定版本的完整快照。
func (s *Service) GetTemplateVersion(ctx context.Context, templateID int64, version int) (*model.FormTemplateVersion, error) {
	if version <= 0 {
		return nil, model.ErrNotFound
	}
	return s.Store.GetFormTemplateVersion(ctx, templateID, version)
}

// RestoreTemplateVersion 按乐观锁将历史版本内容恢复为模板当前内容，并追加一个新版本记录。
// baseVersion 必须匹配当前版本，冲突时返回带最新版本信息的错误且不生成新版本；
// 恢复不会影响已创建表单（表单保存独立的字段快照）。
func (s *Service) RestoreTemplateVersion(ctx context.Context, templateID int64, version int, baseVersion int, note string, actor *model.User) (*model.FormTemplate, error) {
	if baseVersion <= 0 {
		return nil, invalidf("baseVersion 不能为空且必须为正整数")
	}
	if version <= 0 {
		return nil, model.ErrNotFound
	}
	note, err := normalizeTemplateChangeNote(note)
	if err != nil {
		return nil, err
	}
	return s.Store.RestoreFormTemplateVersion(ctx, templateID, version, baseVersion, note, actorIDPtr(actor))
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
	if in.CreateShortLink {
		if in.LinkID != nil && *in.LinkID > 0 {
			return nil, invalidf("生成短链时不能同时指定 linkId")
		}
		if in.DomainID == nil || *in.DomainID <= 0 {
			return nil, invalidf("生成短链必须选择短链域名")
		}
		if strings.TrimSpace(in.PublicBaseURL) == "" {
			return nil, invalidf("无法确定公开访问基础地址")
		}
		if s.Links == nil {
			return nil, model.NewError("internal_error", "短链服务未配置")
		}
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
	initialDomainID, initialLinkID := in.DomainID, in.LinkID
	if in.CreateShortLink {
		// 由 attachShortLink 在短链创建成功后回写，避免域名无效时在插入阶段触发外键错误。
		initialDomainID, initialLinkID = nil, nil
	}
	f := &model.Form{
		TemplateID: in.TemplateID, TemplateName: templateName,
		Name: name, Description: desc, Schema: schema, Version: 1, Status: status,
		PasswordHash: passwordHash, PasswordVersion: 1, AllowEdit: allowEdit,
		DomainID: initialDomainID, LinkID: initialLinkID,
		CreatedBy: actorID, UpdatedBy: actorID,
	}
	created := false
	if in.PublicID != "" {
		if err := ValidatePublicID(in.PublicID); err != nil {
			return nil, err
		}
		f.PublicID = in.PublicID
		if err := s.Store.CreateForm(ctx, f); err != nil {
			return nil, err
		}
		created = true
	}
	for attempt := 0; !created && attempt < 5; attempt++ {
		publicID, err := GeneratePublicID()
		if err != nil {
			return nil, err
		}
		f.PublicID = publicID
		err = s.Store.CreateForm(ctx, f)
		if err == nil {
			created = true
			break
		}
		if model.ErrorCode(err) != "conflict" {
			return nil, err
		}
		f.ID = 0
	}
	if !created {
		return nil, model.NewError("conflict", "生成表单公开标识失败，请重试")
	}
	if in.CreateShortLink {
		if err := s.attachShortLink(ctx, f, in, actor); err != nil {
			// 短链创建或回写失败时删除刚创建的表单，避免留下半完成表单。
			_ = s.Store.DeleteForm(ctx, f.ID)
			return nil, err
		}
	}
	return s.Store.GetForm(ctx, f.ID)
}

// attachShortLink 为表单创建跳转短链并把 link_id/domain_id 写回表单。
func (s *Service) attachShortLink(ctx context.Context, f *model.Form, in CreateFormInput, actor *model.User) error {
	targetURL := PublicFormURL(in.PublicBaseURL, f.PublicID)
	res, err := s.Links.Create(ctx, shortlink.Input{
		DomainID:  *in.DomainID,
		Mode:      model.LinkModeRedirect,
		TargetURL: targetURL,
		Title:     f.Name,
	}, actor)
	if err != nil {
		return err
	}
	if res == nil || len(res.Links) == 0 || res.Links[0] == nil {
		return model.NewError("internal_error", "创建表单短链失败")
	}
	link := res.Links[0]
	domainID := link.DomainID
	f.LinkID = &link.ID
	f.DomainID = &domainID
	f.UpdatedBy = actorIDPtr(actor)
	if err := s.Store.UpdateForm(ctx, f); err != nil {
		// 回写表单失败时清理已创建短链，避免遗留无归属的脏链。
		_ = s.Links.DeleteByID(ctx, link.ID, actor)
		return err
	}
	return nil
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

// DeleteForm 删除表单及其级联提交记录；若存在关联短链也会一并删除。
func (s *Service) DeleteForm(ctx context.Context, id int64) error {
	return s.DeleteFormWithActor(ctx, id, nil)
}

// DeleteFormWithActor 删除表单并清理关联短链与提交记录。
// 关联短链删除会写入短链操作日志；若短链已不存在则忽略。
// 为避免 form:write 通过篡改 link_id 删除他人或无关链接，仅清理由同一创建人创建且目标为当前表单公开页的短链。
func (s *Service) DeleteFormWithActor(ctx context.Context, id int64, actor *model.User) error {
	current, err := s.Store.GetForm(ctx, id)
	if err != nil {
		return err
	}
	if current.LinkID != nil && *current.LinkID > 0 {
		link, linkErr := s.Store.GetLink(ctx, *current.LinkID)
		if linkErr != nil && !model.Is(linkErr, model.ErrNotFound) {
			return linkErr
		}
		if linkErr == nil && LinkBelongsToForm(current, link) {
			if s.Links != nil {
				if err := s.Links.DeleteByID(ctx, link.ID, actor); err != nil && !model.Is(err, model.ErrNotFound) {
					return err
				}
			} else if err := s.Store.DeleteLink(ctx, link.ID); err != nil && !model.Is(err, model.ErrNotFound) {
				return err
			}
		}
	}
	return s.Store.DeleteForm(ctx, id)
}

// FormOwnsLink 判断短链与表单是否属于同一创建人，避免跨账号泄露关联短链信息。
func FormOwnsLink(f *model.Form, link *model.Link) bool {
	if f == nil || link == nil {
		return false
	}
	return sameOptionalID(f.CreatedBy, link.CreatedBy)
}

// LinkBelongsToForm 判断短链是否为表单自动关联的跳转短链：同创建人且目标指向当前表单公开页。
func LinkBelongsToForm(f *model.Form, link *model.Link) bool {
	if !FormOwnsLink(f, link) || link.Mode != model.LinkModeRedirect {
		return false
	}
	suffix := "/form/" + url.PathEscape(f.PublicID)
	return strings.HasSuffix(strings.TrimSpace(link.TargetURL), suffix)
}

func sameOptionalID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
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
	if _, geofenceEnabled := FormGeofence(f); geofenceEnabled {
		if in.LocationVerification == nil || !in.LocationVerification.Verified {
			return nil, model.NewError("location_verification_required", "请先完成位置范围验证")
		}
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
		FormID:               f.ID,
		FormVersion:          f.Version,
		Schema:               cloneSchema(f.Schema),
		Data:                 normalized,
		EditTokenHash:        HashEditToken(token),
		Revision:             1,
		IP:                   truncateText(in.IP, 128),
		UA:                   truncateText(in.UA, 512),
		LocationVerification: in.LocationVerification,
		Source:               model.FormSubmissionSourcePublic,
	}
	logEntry := &model.FormSubmissionLog{
		Action:    model.FormSubmissionLogActionCreate,
		ActorType: model.FormSubmissionLogActorPublic,
		ActorName: "公开填写",
		Summary:   "公开提交",
	}
	if err := s.Store.CreateFormSubmissionWithLog(ctx, sub, logEntry); err != nil {
		return nil, err
	}
	// 仅在新增提交创建成功后异步触发通知；修改记录不会进入此分支。
	if s.Notifications != nil {
		s.Notifications.NotifySubmissionCreated(ctx, f, sub)
	}
	return &CreatedSubmission{Submission: sub, EditToken: token}, nil
}

// GetSubmission 校验编辑凭证后返回提交记录；已逻辑删除的记录对公开接口一律视为不存在。
func (s *Service) GetSubmission(ctx context.Context, formID, submissionID int64, editToken string) (*model.FormSubmission, error) {
	sub, err := s.Store.GetFormSubmission(ctx, formID, submissionID)
	if err != nil {
		return nil, err
	}
	if sub.DeletedAt > 0 {
		return nil, model.ErrNotFound
	}
	if !VerifyEditToken(editToken, sub.EditTokenHash) {
		return nil, model.ErrNotFound
	}
	return sub, nil
}

// UpdateSubmission 校验编辑凭证和提交时的字段快照后更新提交数据。
// 启用位置范围限制的表单必须传入有效的位置验证信息。
func (s *Service) UpdateSubmission(ctx context.Context, formID, submissionID int64, editToken string, data map[string]any, locationVerification ...*model.LocationVerification) (*model.FormSubmission, error) {
	f, err := s.Store.GetForm(ctx, formID)
	if err != nil {
		return nil, err
	}
	if f.Status != model.FormStatusEnabled {
		return nil, model.NewError("form_unavailable", "表单未发布或已停用")
	}
	var verification *model.LocationVerification
	if len(locationVerification) > 0 {
		verification = locationVerification[0]
	}
	if _, geofenceEnabled := FormGeofence(f); geofenceEnabled {
		if verification == nil || !verification.Verified {
			return nil, model.NewError("location_verification_required", "请先完成位置范围验证")
		}
	}
	sub, err := s.Store.GetFormSubmission(ctx, formID, submissionID)
	if err != nil {
		return nil, err
	}
	if sub.DeletedAt > 0 {
		return nil, model.ErrNotFound
	}
	if !VerifyEditToken(editToken, sub.EditTokenHash) {
		return nil, model.ErrNotFound
	}
	if !f.AllowEdit {
		return nil, model.NewError("forbidden", "该表单不允许修改提交记录")
	}
	normalized, err := ValidateSubmission(sub.Schema, data)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil || len(encoded) > MaxSubmissionBytes {
		return nil, invalidf("提交数据不能超过 %d 字节", MaxSubmissionBytes)
	}
	before := sub.Data
	logEntry := buildSubmissionUpdateLog(sub.Schema, before, normalized,
		model.FormSubmissionLogActorPublic, nil, "公开填写")
	sub.Data = normalized
	sub.Revision++
	if verification != nil {
		sub.LocationVerification = verification
	}
	if err := s.Store.UpdateFormSubmissionWithLog(ctx, sub, logEntry); err != nil {
		return nil, err
	}
	return sub, nil
}

// ListSubmissions 分页查询提交记录。
func (s *Service) ListSubmissions(ctx context.Context, filter store.FormSubmissionFilter) ([]*model.FormSubmission, int64, error) {
	return s.Store.ListFormSubmissions(ctx, filter)
}

// DeleteSubmission 逻辑删除指定表单下的提交记录（未携带操作者时记录系统操作日志）。
func (s *Service) DeleteSubmission(ctx context.Context, formID, submissionID int64) error {
	_, err := s.DeleteSubmissionWithActor(ctx, formID, submissionID, nil)
	return err
}
