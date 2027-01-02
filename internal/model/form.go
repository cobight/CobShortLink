package model

// 表单状态常量，与现有链接/域名状态保持 1 启用、0 停用的约定。
const (
	FormTemplateStatusDisabled = 0
	FormTemplateStatusEnabled  = 1
	FormStatusDisabled         = 0
	FormStatusEnabled          = 1
)

// FormSchema 是 fields_json 列保存的 form-create 规则包装结构。
// 当前约定 version 为规则结构版本，rules 为 form-create 规则数组，
// settings 保存提交按钮/成功提示/字段预设等非组件配置。
type FormSchema struct {
	Version  int              `json:"version"`
	Rules    []map[string]any `json:"rules"`
	Settings map[string]any   `json:"settings"`
}

// FormTemplate 是可复用的表单模板。Schema 对应数据库 fields_json 列。
// Version 是模板内容版本号，每次实质内容变更递增并写入 form_template_versions。
// ChangeNote 仅用于传入本次保存的版本说明，不直接出现在模板 JSON 响应中。
type FormTemplate struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Schema      FormSchema `json:"schema"`
	Status      int        `json:"status"`
	Version     int        `json:"version"`
	FormCount   int64      `json:"formCount,omitempty"`
	CreatedBy   *int64     `json:"createdBy,omitempty"`
	UpdatedBy   *int64     `json:"updatedBy,omitempty"`
	CreatedAt   int64      `json:"createdAt"`
	UpdatedAt   int64      `json:"updatedAt"`
	ChangeNote  string     `json:"-"`
}

// FormTemplateVersion 是模板历史版本的完整快照。
// Schema 对应快照的 fields_json，包含完整 rules 与 settings。
type FormTemplateVersion struct {
	ID            int64      `json:"id"`
	TemplateID    int64      `json:"templateId"`
	Version       int        `json:"version"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Schema        FormSchema `json:"schema"`
	Status        int        `json:"status"`
	ChangeNote    string     `json:"changeNote"`
	CreatedBy     *int64     `json:"createdBy,omitempty"`
	CreatedByName string     `json:"createdByName"`
	CreatedAt     int64      `json:"createdAt"`
}

// FormTemplateVersionConflict 描述模板乐观锁冲突时的最新版本信息。
// 仅返回冲突处理需要的非敏感字段，不包含密码、会话等内部数据。
type FormTemplateVersionConflict struct {
	TemplateID     int64  `json:"templateId"`
	CurrentVersion int    `json:"currentVersion"`
	UpdatedBy      *int64 `json:"updatedBy,omitempty"`
	UpdatedByName  string `json:"updatedByName"`
	UpdatedAt      int64  `json:"updatedAt"`
	ChangeNote     string `json:"changeNote"`
}

// FormTemplateVersionConflictError 表示模板写入时的乐观锁版本冲突，
// 携带最新版本信息供前端展示冲突对话框。
type FormTemplateVersionConflictError struct {
	AppError
	Current *FormTemplateVersionConflict `json:"current"`
}

// NewFormTemplateVersionConflictError 构造模板乐观锁版本冲突错误。
func NewFormTemplateVersionConflictError(current *FormTemplateVersionConflict) *FormTemplateVersionConflictError {
	return &FormTemplateVersionConflictError{
		AppError: AppError{Code: "template_version_conflict", Message: "模板已被其他操作更新，请刷新后重试"},
		Current:  current,
	}
}

// Unwrap 返回内嵌的 AppError，便于通过 errors.As 提取错误码与消息。
func (e *FormTemplateVersionConflictError) Unwrap() error { return &e.AppError }

// FormTemplateVersionSummary 是模板版本历史列表项，不含完整规则内容。
type FormTemplateVersionSummary struct {
	Version       int    `json:"version"`
	ChangeNote    string `json:"changeNote"`
	CreatedBy     *int64 `json:"createdBy,omitempty"`
	CreatedByName string `json:"createdByName"`
	CreatedAt     int64  `json:"createdAt"`
	FieldCount    int    `json:"fieldCount"`
	Current       bool   `json:"current"`
}

// Form 是表单实例。创建时保存模板字段快照，后续模板变更不影响已有表单。
// PasswordHash 与 PasswordVersion 仅内部使用，不通过 JSON 暴露。
type Form struct {
	ID              int64      `json:"id"`
	TemplateID      *int64     `json:"templateId,omitempty"`
	TemplateName    string     `json:"templateName,omitempty"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	PublicID        string     `json:"publicId"`
	Schema          FormSchema `json:"schema"`
	Version         int        `json:"version"`
	Status          int        `json:"status"`
	PasswordHash    string     `json:"-"`
	HasPassword     bool       `json:"hasPassword"`
	PasswordEnabled bool       `json:"passwordEnabled"`
	PasswordVersion int        `json:"passwordVersion"`
	// GeofenceRevision 每次更新表单时递增，用于使旧位置验证凭证失效。
	GeofenceRevision int    `json:"-"`
	AllowEdit        bool   `json:"allowEdit"`
	DomainID         *int64 `json:"domainId,omitempty"`
	LinkID           *int64 `json:"linkId,omitempty"`
	// PublicURL、ShortURL 与 Domain 由接口层按请求基础地址与关联短链填充。
	PublicURL       string  `json:"publicUrl,omitempty"`
	ShortURL        string  `json:"shortUrl,omitempty"`
	Domain          *Domain `json:"domain,omitempty"`
	SubmissionCount int64   `json:"submissionCount,omitempty"`
	CreatedBy       *int64  `json:"createdBy,omitempty"`
	UpdatedBy       *int64  `json:"updatedBy,omitempty"`
	CreatedAt       int64   `json:"createdAt"`
	UpdatedAt       int64   `json:"updatedAt"`
}

// 企业微信通知发送状态。
const (
	FormNotificationStatusPending = "pending"
	FormNotificationStatusSuccess = "success"
	FormNotificationStatusFailed  = "failed"
)

// FormNotificationConfig 是表单的企业微信机器人通知配置，每个表单最多一份。
// WebhookURL 与 WecomSecret 属于敏感配置，不直接通过 JSON 输出，外部只使用专用视图脱敏。
type FormNotificationConfig struct {
	FormID         int64  `json:"formId"`
	Enabled        bool   `json:"enabled"`
	WebhookURL     string `json:"-"`
	WecomSecret    string `json:"-"`
	NotifyOnCreate bool   `json:"notifyOnCreate"`
	MaskSensitive  bool   `json:"maskSensitive"`
	HideLocation   bool   `json:"hideLocation"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// FormNotificationView 是管理接口返回的通知配置，只暴露是否配置与掩码。
type FormNotificationView struct {
	FormID         int64  `json:"formId"`
	Enabled        bool   `json:"enabled"`
	HasWebhook     bool   `json:"hasWebhook"`
	WebhookMasked  string `json:"webhookMasked"`
	HasSecret      bool   `json:"hasSecret"`
	NotifyOnCreate bool   `json:"notifyOnCreate"`
	MaskSensitive  bool   `json:"maskSensitive"`
	HideLocation   bool   `json:"hideLocation"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// FormNotificationDelivery 是某条提交记录的企业微信通知发送状态。
type FormNotificationDelivery struct {
	ID           int64  `json:"id"`
	FormID       int64  `json:"formId"`
	SubmissionID int64  `json:"submissionId"`
	Status       string `json:"status"`
	Attempts     int    `json:"attempts"`
	LastError    string `json:"lastError"`
	ResponseCode int    `json:"responseCode"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// 提交记录来源常量。
const (
	FormSubmissionSourcePublic = "public"
	FormSubmissionSourceManual = "manual"
)

// 提交操作日志动作与操作者类型常量。
const (
	FormSubmissionLogActionCreate  = "create"
	FormSubmissionLogActionUpdate  = "update"
	FormSubmissionLogActionDelete  = "delete"
	FormSubmissionLogActionRestore = "restore"

	FormSubmissionLogActorAdmin  = "admin"
	FormSubmissionLogActorPublic = "public"
)

// FormSubmission 是表单的一次提交记录。Schema 保存提交时的字段结构快照，
// Data 为字段 key 到提交值的映射；EditTokenHash 仅内部使用，不通过 JSON 暴露。
type FormSubmission struct {
	ID            int64          `json:"id"`
	FormID        int64          `json:"formId"`
	FormVersion   int            `json:"formVersion"`
	Schema        FormSchema     `json:"schema"`
	Data          map[string]any `json:"data"`
	EditTokenHash string         `json:"-"`
	Revision      int            `json:"revision"`
	IP            string         `json:"ip,omitempty"`
	UA            string         `json:"ua,omitempty"`
	// LocationVerification 必填位置门禁通过后的审计信息；无位置门禁的表单可为空。
	LocationVerification *LocationVerification `json:"locationVerification,omitempty"`
	// Source 为提交来源（public 公开填写 / manual 管理员手动录入）。
	Source string `json:"source"`
	// CreatedBy 仅手动录入时记录创建管理员 ID；CreatedByName 为展示名（展示名缺失时回退用户名）。
	CreatedBy     *int64 `json:"createdBy,omitempty"`
	CreatedByName string `json:"createdByName,omitempty"`
	// DeletedAt 为逻辑删除时间戳，0 表示未删除；DeletedBy 记录删除管理员。
	DeletedAt     int64  `json:"deletedAt"`
	DeletedBy     *int64 `json:"deletedBy,omitempty"`
	DeletedByName string `json:"deletedByName,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
}

// FormSubmissionLog 是提交记录的操作日志。actor_name/summary/detail_json 在存储层加密。
// Detail 保存字段变更明细等结构；旧数据无日志时列表返回空数组。
type FormSubmissionLog struct {
	ID           int64          `json:"id"`
	FormID       int64          `json:"formId"`
	SubmissionID int64          `json:"submissionId"`
	Action       string         `json:"action"`
	ActorType    string         `json:"actorType"`
	ActorID      *int64         `json:"actorId,omitempty"`
	ActorName    string         `json:"actorName"`
	Summary      string         `json:"summary,omitempty"`
	Detail       map[string]any `json:"detail,omitempty"`
	CreatedAt    int64          `json:"createdAt"`
}
