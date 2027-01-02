package form

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

// ManualSubmissionInput 是管理员手动录入提交记录的输入。
type ManualSubmissionInput struct {
	FormID int64
	Data   map[string]any
	// Notify 为 true 且表单企业微信通知启用时异步触发通知；false 不触发也不创建发送记录。
	Notify bool
	IP     string
	UA     string
	Actor  *model.User
}

// ensureFormCreator 强制校验当前操作者必须是表单创建者；created_by 为空时无人可操作。
func ensureFormCreator(f *model.Form, actor *model.User, action string) error {
	if actor == nil {
		return model.NewError("forbidden", "仅表单创建者可"+action)
	}
	if f == nil || f.CreatedBy == nil || *f.CreatedBy != actor.ID {
		return model.NewError("forbidden", "仅表单创建者可"+action)
	}
	return nil
}

func submissionLogActor(actor *model.User) (*int64, string) {
	if actor == nil {
		return nil, "系统"
	}
	id := actor.ID
	name := strings.TrimSpace(actor.Username)
	if name == "" {
		name = strings.TrimSpace(actor.DisplayName)
	}
	if name == "" {
		name = "管理员"
	}
	return &id, name
}

// CreateManualSubmission 由表单创建者手动录入提交记录。
// 使用表单当前字段规则完整校验并生成当前 schema 快照/版本，写入 source=manual 与创建人，
// 同时记录 create 操作日志；仅在 notify=true 时触发企业微信异步通知。
func (s *Service) CreateManualSubmission(ctx context.Context, in ManualSubmissionInput) (*model.FormSubmission, error) {
	f, err := s.Store.GetForm(ctx, in.FormID)
	if err != nil {
		return nil, err
	}
	if err := ensureFormCreator(f, in.Actor, "手动录入提交记录"); err != nil {
		return nil, err
	}
	data := in.Data
	if data == nil {
		data = map[string]any{}
	}
	normalized, err := ValidateSubmission(f.Schema, data)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil || len(encoded) > MaxSubmissionBytes {
		return nil, invalidf("提交数据不能超过 %d 字节", MaxSubmissionBytes)
	}
	actorID, actorName := submissionLogActor(in.Actor)
	sub := &model.FormSubmission{
		FormID:        f.ID,
		FormVersion:   f.Version,
		Schema:        cloneSchema(f.Schema),
		Data:          normalized,
		EditTokenHash: "",
		Revision:      1,
		IP:            truncateText(in.IP, 128),
		UA:            truncateText(in.UA, 512),
		Source:        model.FormSubmissionSourceManual,
		CreatedBy:     actorID,
		CreatedAt:     0,
	}
	logEntry := &model.FormSubmissionLog{
		Action:    model.FormSubmissionLogActionCreate,
		ActorType: model.FormSubmissionLogActorAdmin,
		ActorID:   actorID,
		ActorName: actorName,
		Summary:   "手动录入",
		Detail:    map[string]any{"source": model.FormSubmissionSourceManual, "notify": in.Notify},
	}
	if err := s.Store.CreateFormSubmissionWithLog(ctx, sub, logEntry); err != nil {
		return nil, err
	}
	saved, err := s.Store.GetFormSubmission(ctx, f.ID, sub.ID)
	if err != nil {
		return nil, err
	}
	if in.Notify && s.Notifications != nil {
		s.Notifications.NotifySubmissionCreated(ctx, f, saved)
	}
	return saved, nil
}

// DeleteSubmissionWithActor 逻辑删除提交记录并记录管理员操作日志（不触发通知）。
func (s *Service) DeleteSubmissionWithActor(ctx context.Context, formID, submissionID int64, actor *model.User) (*model.FormSubmission, error) {
	actorID, actorName := submissionLogActor(actor)
	logEntry := &model.FormSubmissionLog{
		Action:    model.FormSubmissionLogActionDelete,
		ActorType: model.FormSubmissionLogActorAdmin,
		ActorID:   actorID,
		ActorName: actorName,
		Summary:   "删除提交记录",
	}
	return s.Store.SoftDeleteFormSubmission(ctx, formID, submissionID, actorID, logEntry)
}

// RestoreSubmissionWithActor 恢复已逻辑删除的提交记录；仅表单创建者可操作。
func (s *Service) RestoreSubmissionWithActor(ctx context.Context, formID, submissionID int64, actor *model.User) (*model.FormSubmission, error) {
	f, err := s.Store.GetForm(ctx, formID)
	if err != nil {
		return nil, err
	}
	if err := ensureFormCreator(f, actor, "恢复提交记录"); err != nil {
		return nil, err
	}
	actorID, actorName := submissionLogActor(actor)
	logEntry := &model.FormSubmissionLog{
		Action:    model.FormSubmissionLogActionRestore,
		ActorType: model.FormSubmissionLogActorAdmin,
		ActorID:   actorID,
		ActorName: actorName,
		Summary:   "恢复提交记录",
	}
	return s.Store.RestoreFormSubmission(ctx, formID, submissionID, logEntry)
}

// ListSubmissionLogs 返回提交记录的全部操作日志（正序，按时间与 ID 递增），已删除记录也可查询。
func (s *Service) ListSubmissionLogs(ctx context.Context, formID, submissionID int64) ([]*model.FormSubmissionLog, error) {
	if _, err := s.Store.GetForm(ctx, formID); err != nil {
		return nil, err
	}
	if _, err := s.Store.GetFormSubmission(ctx, formID, submissionID); err != nil {
		return nil, err
	}
	return s.Store.ListFormSubmissionLogs(ctx, formID, submissionID)
}

// canonicalJSONValue 将字段值序列化为稳定 JSON 文本，用于比较修改前后是否变化。
func canonicalJSONValue(v any) string {
	if v == nil {
		return "null"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// formatLogFieldValue 按字段规则格式化日志前后值，并对手机号/身份证等敏感字段脱敏。
func formatLogFieldValue(rule map[string]any, settings map[string]any, value any) string {
	if value == nil {
		return ""
	}
	var display string
	if rule != nil {
		display = FormatSubmissionValue(rule, value)
	} else {
		display = scalarText(value)
	}
	display = fieldDisplayText(display)
	if kind := sensitiveFieldKind(rule, settings); kind != "" {
		display = maskSensitiveValue(kind, display)
	}
	return display
}

// buildSubmissionUpdateLog 生成公开/管理端修改提交后的 update 日志，记录变更字段摘要与前后值（敏感字段脱敏）。
func buildSubmissionUpdateLog(schema model.FormSchema, before, after map[string]any, actorType string, actorID *int64, actorName string) *model.FormSubmissionLog {
	settings := schema.Settings
	seen := map[string]bool{}
	changes := make([]map[string]any, 0)
	labels := make([]string, 0)
	appendChange := func(field string, rule map[string]any, label string) {
		oldValue, oldOK := before[field]
		newValue, newOK := after[field]
		if !oldOK {
			oldValue = nil
		}
		if !newOK {
			newValue = nil
		}
		if canonicalJSONValue(oldValue) == canonicalJSONValue(newValue) {
			return
		}
		changes = append(changes, map[string]any{
			"field":  field,
			"label":  label,
			"before": formatLogFieldValue(rule, settings, oldValue),
			"after":  formatLogFieldValue(rule, settings, newValue),
		})
		labels = append(labels, label)
	}
	for _, rule := range schema.Rules {
		field, _ := rule["field"].(string)
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		appendChange(field, rule, fieldLabel(rule))
	}
	extras := make([]string, 0)
	for field := range before {
		if !seen[field] && field != "" {
			extras = append(extras, field)
		}
	}
	for field := range after {
		if !seen[field] && field != "" {
			seen[field] = true
			extras = append(extras, field)
		}
	}
	sort.Strings(extras)
	for _, field := range extras {
		appendChange(field, map[string]any{"field": field}, field)
	}
	summary := "修改提交内容"
	if len(labels) > 0 {
		summary = truncateText("修改字段："+strings.Join(labels, "、"), 300)
	}
	detail := map[string]any{}
	if len(changes) > 0 {
		detail["changed"] = changes
	}
	return &model.FormSubmissionLog{
		Action:    model.FormSubmissionLogActionUpdate,
		ActorType: actorType,
		ActorID:   actorID,
		ActorName: actorName,
		Summary:   summary,
		Detail:    detail,
	}
}
