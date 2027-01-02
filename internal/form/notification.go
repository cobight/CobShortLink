package form

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

const (
	defaultNotificationWorkers     = 2
	defaultNotificationQueueSize   = 128
	defaultNotificationMaxAttempts = 3
	defaultNotificationBackoff     = 400 * time.Millisecond
)

// exportLocation 固定使用东八区（Asia/Shanghai）作为导出与通知时间格式，避免依赖运行环境时区数据。
var exportLocation = time.FixedZone("Asia/Shanghai", 8*3600)

func formatLocalTime(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).In(exportLocation).Format("2006-01-02 15:04:05")
}

// NotificationUpdate 是保存企业微信通知配置的输入；WebhookURL/Secret 为空表示保持原值。
type NotificationUpdate struct {
	Enabled       *bool
	WebhookURL    string
	Secret        string
	ClearWebhook  bool
	ClearSecret   bool
	MaskSensitive *bool
	HideLocation  *bool
}

// NotificationTestResult 是发送测试消息的结果，错误信息已脱敏。
type NotificationTestResult struct {
	OK           bool   `json:"ok"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
	ResponseCode int    `json:"responseCode,omitempty"`
}

type notificationJob struct {
	formID       int64
	submissionID int64
	deliveryID   int64
}

// NotificationService 负责表单企业微信通知配置、异步发送队列、发送记录与手动重试。
type NotificationService struct {
	Store  *store.Store
	Sender *WecomSender

	Queue          chan notificationJob
	WorkerCount    int
	MaxAttempts    int
	RetryBaseDelay time.Duration

	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

// NewNotificationService 创建通知服务并启动有界 worker；调用方应在退出时调用 Shutdown 优雅排空队列。
func NewNotificationService(st *store.Store, client *http.Client) *NotificationService {
	s := &NotificationService{
		Store:          st,
		Sender:         NewWecomSender(client),
		Queue:          make(chan notificationJob, defaultNotificationQueueSize),
		WorkerCount:    defaultNotificationWorkers,
		MaxAttempts:    defaultNotificationMaxAttempts,
		RetryBaseDelay: defaultNotificationBackoff,
	}
	for i := 0; i < s.WorkerCount; i++ {
		s.wg.Add(1)
		go s.worker()
	}
	return s
}

// Shutdown 停止接收新任务并等待已入队任务处理完成；ctx 超时后返回错误。
func (s *NotificationService) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.Queue)
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *NotificationService) enqueue(job notificationJob) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.Queue <- job:
		return true
	default:
		return false
	}
}

func (s *NotificationService) worker() {
	defer s.wg.Done()
	for job := range s.Queue {
		s.processJob(job)
	}
}

// NotifySubmissionCreated 仅在新提交创建后调用：满足条件时创建唯一发送记录并入队，不阻塞公开提交响应。
func (s *NotificationService) NotifySubmissionCreated(ctx context.Context, f *model.Form, sub *model.FormSubmission) {
	if s == nil || s.Store == nil || f == nil || sub == nil {
		return
	}
	if f.Status != model.FormStatusEnabled {
		return
	}
	cfg, err := s.Store.GetFormNotification(ctx, f.ID)
	if err != nil || cfg == nil || !cfg.Enabled || !cfg.NotifyOnCreate || strings.TrimSpace(cfg.WebhookURL) == "" {
		return
	}
	delivery, created, err := s.Store.EnsureFormNotificationDelivery(ctx, f.ID, sub.ID)
	if err != nil || !created || delivery == nil {
		return
	}
	job := notificationJob{formID: f.ID, submissionID: sub.ID, deliveryID: delivery.ID}
	if !s.enqueue(job) {
		delivery.Status = model.FormNotificationStatusFailed
		delivery.LastError = "通知队列已满，请稍后手动重试"
		delivery.ResponseCode = 0
		_ = s.Store.UpdateFormNotificationDelivery(ctx, delivery)
	}
}

func (s *NotificationService) processJob(job notificationJob) {
	ctx := context.Background()
	delivery, err := s.Store.GetFormNotificationDelivery(ctx, job.deliveryID)
	if err != nil || delivery == nil {
		return
	}
	markFailed := func(msg string) {
		delivery.Status = model.FormNotificationStatusFailed
		delivery.LastError = truncateNotificationError(msg)
		_ = s.Store.UpdateFormNotificationDelivery(ctx, delivery)
	}
	form, err := s.Store.GetForm(ctx, job.formID)
	if err != nil || form == nil {
		markFailed("表单已删除，未发送通知")
		return
	}
	if form.Status != model.FormStatusEnabled {
		markFailed("表单已停用，未发送通知")
		return
	}
	sub, err := s.Store.GetFormSubmission(ctx, job.formID, job.submissionID)
	if err != nil || sub == nil {
		markFailed("提交记录不存在，未发送通知")
		return
	}
	if sub.DeletedAt > 0 {
		markFailed("提交记录已删除，未发送通知")
		return
	}
	cfg, err := s.Store.GetFormNotification(ctx, job.formID)
	if err != nil || cfg == nil || !cfg.Enabled || !cfg.NotifyOnCreate || strings.TrimSpace(cfg.WebhookURL) == "" {
		markFailed("企业微信通知未启用或未配置 Webhook")
		return
	}
	markdown := BuildSubmissionMarkdown(form.Name, sub, cfg)
	attempts := 0
	maxAttempts := s.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultNotificationMaxAttempts
	}
	var lastErr error
	var lastCode int
	for attempt := 0; attempt < maxAttempts; attempt++ {
		attempts++
		result, sendErr := s.Sender.Send(ctx, cfg.WebhookURL, cfg.WecomSecret, markdown, time.Now())
		lastCode = result.ResponseCode
		if sendErr == nil {
			delivery.Status = model.FormNotificationStatusSuccess
			delivery.Attempts = attempts
			delivery.LastError = ""
			delivery.ResponseCode = result.ResponseCode
			_ = s.Store.UpdateFormNotificationDelivery(ctx, delivery)
			return
		}
		lastErr = sendErr
		if attempt < maxAttempts-1 {
			delay := s.RetryBaseDelay << attempt
			if delay > 0 {
				time.Sleep(delay)
			}
		}
	}
	delivery.Status = model.FormNotificationStatusFailed
	delivery.Attempts = attempts
	delivery.ResponseCode = lastCode
	if lastErr != nil {
		delivery.LastError = truncateNotificationError(sanitizeWecomText(lastErr.Error(), cfg.WebhookURL, cfg.WecomSecret))
	} else {
		delivery.LastError = "发送失败"
	}
	_ = s.Store.UpdateFormNotificationDelivery(ctx, delivery)
}

func truncateNotificationError(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "发送失败"
	}
	runes := []rune(msg)
	if len(runes) > 500 {
		msg = string(runes[:500])
	}
	return msg
}

func toNotificationView(cfg *model.FormNotificationConfig) *model.FormNotificationView {
	if cfg == nil {
		cfg = &model.FormNotificationConfig{NotifyOnCreate: true, MaskSensitive: true}
	}
	return &model.FormNotificationView{
		FormID:         cfg.FormID,
		Enabled:        cfg.Enabled,
		HasWebhook:     strings.TrimSpace(cfg.WebhookURL) != "",
		WebhookMasked:  MaskWecomWebhookURL(cfg.WebhookURL),
		HasSecret:      strings.TrimSpace(cfg.WecomSecret) != "",
		NotifyOnCreate: true,
		MaskSensitive:  cfg.MaskSensitive,
		HideLocation:   cfg.HideLocation,
		UpdatedAt:      cfg.UpdatedAt,
	}
}

// GetFormNotification 返回脱敏后的通知配置；表单未配置时返回默认关闭值。
func (s *Service) GetFormNotification(ctx context.Context, formID int64) (*model.FormNotificationView, error) {
	if _, err := s.Store.GetForm(ctx, formID); err != nil {
		return nil, err
	}
	cfg, err := s.Store.GetFormNotification(ctx, formID)
	if err != nil {
		if model.Is(err, model.ErrNotFound) {
			return toNotificationView(&model.FormNotificationConfig{FormID: formID, NotifyOnCreate: true, MaskSensitive: true}), nil
		}
		return nil, err
	}
	return toNotificationView(cfg), nil
}

// SaveFormNotification 校验并保存通知配置；空 URL/Secret 保持原值，显式清除标记可清空。
func (s *Service) SaveFormNotification(ctx context.Context, formID int64, in NotificationUpdate) (*model.FormNotificationView, error) {
	if _, err := s.Store.GetForm(ctx, formID); err != nil {
		return nil, err
	}
	cfg, err := s.Store.GetFormNotification(ctx, formID)
	if err != nil {
		if !model.Is(err, model.ErrNotFound) {
			return nil, err
		}
		cfg = &model.FormNotificationConfig{FormID: formID, NotifyOnCreate: true, MaskSensitive: true}
	}
	if in.Enabled != nil {
		cfg.Enabled = *in.Enabled
	}
	webhook := strings.TrimSpace(in.WebhookURL)
	if in.ClearWebhook && webhook != "" {
		return nil, invalidf("不能同时填写并清除 Webhook URL")
	}
	if in.ClearWebhook {
		cfg.WebhookURL = ""
	} else if webhook != "" {
		valid, err := ValidateWecomWebhookURL(webhook)
		if err != nil {
			return nil, err
		}
		cfg.WebhookURL = valid
	}
	secret := strings.TrimSpace(in.Secret)
	if in.ClearSecret && secret != "" {
		return nil, invalidf("不能同时填写并清除加签 Secret")
	}
	if in.ClearSecret {
		cfg.WecomSecret = ""
	} else if secret != "" {
		valid, err := ValidateWecomSecret(secret)
		if err != nil {
			return nil, err
		}
		cfg.WecomSecret = valid
	}
	if in.MaskSensitive != nil {
		cfg.MaskSensitive = *in.MaskSensitive
	}
	if in.HideLocation != nil {
		cfg.HideLocation = *in.HideLocation
	}
	if cfg.Enabled && strings.TrimSpace(cfg.WebhookURL) == "" {
		return nil, invalidf("启用企业微信通知前请先配置 Webhook URL，或先关闭启用")
	}
	cfg.FormID = formID
	cfg.NotifyOnCreate = true
	if err := s.Store.SaveFormNotification(ctx, cfg); err != nil {
		return nil, err
	}
	return toNotificationView(cfg), nil
}

// TestFormNotification 使用已保存配置同步发送测试消息；失败原因经过脱敏后返回。
func (s *Service) TestFormNotification(ctx context.Context, formID int64) (*NotificationTestResult, error) {
	form, err := s.Store.GetForm(ctx, formID)
	if err != nil {
		return nil, err
	}
	cfg, err := s.Store.GetFormNotification(ctx, formID)
	if err != nil {
		if model.Is(err, model.ErrNotFound) {
			return nil, invalidf("请先保存 Webhook URL 后再发送测试消息")
		}
		return nil, err
	}
	if strings.TrimSpace(cfg.WebhookURL) == "" {
		return nil, invalidf("请先保存 Webhook URL 后再发送测试消息")
	}
	if s.Notifications == nil {
		return nil, model.NewError("internal_error", "通知服务未初始化")
	}
	markdown := BuildTestNotificationMarkdown(form.Name, time.Now())
	result, sendErr := s.Notifications.Sender.Send(ctx, cfg.WebhookURL, cfg.WecomSecret, markdown, time.Now())
	out := &NotificationTestResult{ResponseCode: result.ResponseCode}
	if sendErr != nil {
		out.OK = false
		out.Error = sanitizeWecomText(sendErr.Error(), cfg.WebhookURL, cfg.WecomSecret)
		if out.Error == "" {
			out.Error = "测试消息发送失败"
		}
		return out, nil
	}
	out.OK = true
	out.Message = "测试消息发送成功"
	return out, nil
}

// GetSubmissionNotification 返回提交记录的通知发送状态；未触发通知时返回 nil, nil。
func (s *Service) GetSubmissionNotification(ctx context.Context, formID, submissionID int64) (*model.FormNotificationDelivery, error) {
	d, err := s.Store.GetFormNotificationDeliveryBySubmission(ctx, formID, submissionID)
	if err != nil {
		if model.Is(err, model.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return d, nil
}

// RetrySubmissionNotification 对失败记录同步重试一次并复用同一记录累加 attempts。
func (s *Service) RetrySubmissionNotification(ctx context.Context, formID, submissionID int64) (*model.FormNotificationDelivery, error) {
	form, err := s.Store.GetForm(ctx, formID)
	if err != nil {
		return nil, err
	}
	if form.Status != model.FormStatusEnabled {
		return nil, invalidf("表单已停用，无法发送通知")
	}
	delivery, err := s.Store.GetFormNotificationDeliveryBySubmission(ctx, formID, submissionID)
	if err != nil {
		if model.Is(err, model.ErrNotFound) {
			return nil, model.NewError("not_found", "未找到通知发送记录")
		}
		return nil, err
	}
	if delivery.Status == model.FormNotificationStatusSuccess {
		return nil, invalidf("该提交记录的通知已发送成功，无需重试")
	}
	if delivery.Status == model.FormNotificationStatusPending {
		return nil, invalidf("通知正在发送中，请稍后重试")
	}
	sub, err := s.Store.GetFormSubmission(ctx, formID, submissionID)
	if err != nil {
		return nil, model.NewError("not_found", "提交记录不存在")
	}
	if sub.DeletedAt > 0 {
		return nil, invalidf("提交记录已删除，无法发送通知")
	}
	cfg, err := s.Store.GetFormNotification(ctx, formID)
	if err != nil || !cfg.Enabled || !cfg.NotifyOnCreate || strings.TrimSpace(cfg.WebhookURL) == "" {
		return nil, invalidf("企业微信通知未启用或未配置 Webhook")
	}
	if s.Notifications == nil {
		return nil, model.NewError("internal_error", "通知服务未初始化")
	}
	markdown := BuildSubmissionMarkdown(form.Name, sub, cfg)
	result, sendErr := s.Notifications.Sender.Send(ctx, cfg.WebhookURL, cfg.WecomSecret, markdown, time.Now())
	delivery.Attempts++
	delivery.ResponseCode = result.ResponseCode
	if sendErr == nil {
		delivery.Status = model.FormNotificationStatusSuccess
		delivery.LastError = ""
	} else {
		delivery.Status = model.FormNotificationStatusFailed
		delivery.LastError = truncateNotificationError(sanitizeWecomText(sendErr.Error(), cfg.WebhookURL, cfg.WecomSecret))
	}
	if err := s.Store.UpdateFormNotificationDelivery(ctx, delivery); err != nil {
		return nil, err
	}
	return delivery, nil
}

func fieldPresetValue(settings map[string]any, field string) string {
	if settings == nil {
		return ""
	}
	switch presets := settings["fieldPresets"].(type) {
	case map[string]any:
		if v, ok := presets[field].(string); ok {
			return v
		}
	case map[string]string:
		return presets[field]
	}
	return ""
}

// sensitiveFieldKind 判断字段是否应按手机号或身份证脱敏（字段预设、输入类型与中英文语义）。
func sensitiveFieldKind(rule map[string]any, settings map[string]any) string {
	if rule == nil {
		return ""
	}
	field, _ := rule["field"].(string)
	if preset := fieldPresetValue(settings, field); preset == "phone" || preset == "id_card" {
		return preset
	}
	if props, ok := rule["props"].(map[string]any); ok {
		if t, _ := props["type"].(string); t == "tel" {
			return "phone"
		}
	}
	fieldLower := strings.ToLower(field)
	labelLower := strings.ToLower(fieldLabel(rule))
	for _, kw := range []string{"id_card", "idcard", "identity", "身份证"} {
		if strings.Contains(fieldLower, kw) || strings.Contains(labelLower, kw) {
			return "id_card"
		}
	}
	for _, kw := range []string{"phone", "mobile", "tel", "手机", "电话"} {
		if strings.Contains(fieldLower, kw) || strings.Contains(labelLower, kw) {
			return "phone"
		}
	}
	return ""
}

func maskPhoneValue(value string) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) == 0 {
		return ""
	}
	if len(runes) >= 7 {
		return string(runes[:3]) + "****" + string(runes[len(runes)-4:])
	}
	if len(runes) >= 3 {
		return string(runes[:1]) + "***" + string(runes[len(runes)-1:])
	}
	return "****"
}

func maskIDCardValue(value string) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) == 0 {
		return ""
	}
	if len(runes) >= 8 {
		return string(runes[:3]) + strings.Repeat("*", len(runes)-7) + string(runes[len(runes)-4:])
	}
	if len(runes) >= 3 {
		return string(runes[:1]) + "***" + string(runes[len(runes)-1:])
	}
	return "****"
}

// maskSensitiveValue 仅对手机号/身份证字段按配置脱敏，其余值保持原样。
func maskSensitiveValue(kind, value string) string {
	switch kind {
	case "phone":
		return maskPhoneValue(value)
	case "id_card":
		return maskIDCardValue(value)
	default:
		return value
	}
}

// BuildSubmissionMarkdown 生成新增提交的企业微信 Markdown 摘要；敏感字段与定位按配置隐藏/脱敏。
func BuildSubmissionMarkdown(formName string, sub *model.FormSubmission, cfg *model.FormNotificationConfig) string {
	if cfg == nil {
		cfg = &model.FormNotificationConfig{MaskSensitive: true}
	}
	name := fieldDisplayText(formName)
	if name == "" {
		name = "未命名表单"
	}
	lines := []string{
		"### 新提交通知",
		"> 表单：" + name,
		"> 提交时间：" + formatLocalTime(sub.CreatedAt),
		fmt.Sprintf("> 提交记录：#%d", sub.ID),
		"",
		"**字段摘要**",
	}
	settings := sub.Schema.Settings
	seen := map[string]bool{}
	added := 0
	for _, rule := range sub.Schema.Rules {
		field, _ := rule["field"].(string)
		if field == "" {
			continue
		}
		seen[field] = true
		value, ok := sub.Data[field]
		if !ok || value == nil {
			continue
		}
		if ruleTypeOf(rule) == "hidden_location" && cfg.HideLocation {
			continue
		}
		display := FormatSubmissionValue(rule, value)
		if cfg.MaskSensitive {
			display = maskSensitiveValue(sensitiveFieldKind(rule, settings), display)
		}
		display = fieldDisplayText(display)
		if display == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("- **%s**：%s", fieldDisplayText(fieldLabel(rule)), display))
		added++
	}
	// 兜底输出提交数据里不在快照规则中的旧字段，避免旧数据在通知中丢失。
	extraKeys := make([]string, 0)
	for field := range sub.Data {
		if !seen[field] {
			extraKeys = append(extraKeys, field)
		}
	}
	sort.Strings(extraKeys)
	for _, field := range extraKeys {
		value := sub.Data[field]
		if value == nil {
			continue
		}
		display := scalarText(value)
		if cfg.MaskSensitive {
			display = maskSensitiveValue(sensitiveFieldKind(map[string]any{"field": field}, settings), display)
		}
		display = fieldDisplayText(display)
		if display == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("- **%s**：%s", fieldDisplayText(field), display))
		added++
	}
	if added == 0 {
		lines = append(lines, "- （无可展示字段）")
	}
	return TruncateWecomMarkdown(strings.Join(lines, "\n"))
}
