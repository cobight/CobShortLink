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
type FormTemplate struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Schema      FormSchema `json:"schema"`
	Status      int        `json:"status"`
	FormCount   int64      `json:"formCount,omitempty"`
	CreatedBy   *int64     `json:"createdBy,omitempty"`
	UpdatedBy   *int64     `json:"updatedBy,omitempty"`
	CreatedAt   int64      `json:"createdAt"`
	UpdatedAt   int64      `json:"updatedAt"`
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
	AllowEdit       bool       `json:"allowEdit"`
	DomainID        *int64     `json:"domainId,omitempty"`
	LinkID          *int64     `json:"linkId,omitempty"`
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
	CreatedAt     int64          `json:"createdAt"`
	UpdatedAt     int64          `json:"updatedAt"`
}
