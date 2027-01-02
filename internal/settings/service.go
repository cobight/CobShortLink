package settings

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

// 全局集成配置各字段的长度与格式上限。
const (
	MaxAmapKeyLength       = 200
	MaxAmapSecurityLength  = 200
	MaxEndpointLength      = 500
	MaxRegionLength        = 100
	MaxBucketLength        = 128
	MaxAccessKeyIDLength   = 256
	MaxSecretAccessLength  = 512
	MaxPathPrefixLength    = 500
	MaxPublicBaseURLLength = 500
)

var (
	regionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	bucketRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

// Service 负责全局集成配置的读取、校验、保存与掩码视图构建。
type Service struct {
	Store *store.Store
}

// New 创建全局配置服务。
func New(st *store.Store) *Service { return &Service{Store: st} }

// UpdateInput 是 PUT /api/v1/settings/runtime 的更新输入。
// 非敏感字段使用指针区分“未提供（保持原值）”与“显式空字符串（清除）”；
// 敏感字段留空表示不覆盖已保存明文，需通过 Clear* 标记显式清除。
type UpdateInput struct {
	AmapJSAPIKey            string
	AmapSecurityJSCode      string
	ClearAmapJSAPIKey       bool
	ClearAmapSecurityJSCode bool

	S3Endpoint             *string
	S3Region               *string
	S3Bucket               *string
	S3AccessKeyID          string
	S3SecretAccessKey      string
	S3PathPrefix           *string
	S3PublicBaseURL        *string
	ClearS3AccessKeyID     bool
	ClearS3SecretAccessKey bool
}

// Get 返回当前全局集成配置明文（仅内部使用，接口必须输出掩码视图）。
func (s *Service) Get(ctx context.Context) (*model.AppSettings, error) {
	return s.Store.GetAppSettings(ctx)
}

// Update 应用更新、校验并保存全局集成配置；返回保存后的最新配置。
func (s *Service) Update(ctx context.Context, in UpdateInput, actor *model.User) (*model.AppSettings, error) {
	cur, err := s.Store.GetAppSettings(ctx)
	if err != nil {
		return nil, err
	}
	next := *cur
	if in.ClearAmapJSAPIKey {
		next.AmapJSAPIKey = ""
	} else if v := strings.TrimSpace(in.AmapJSAPIKey); v != "" {
		next.AmapJSAPIKey = v
	}
	if in.ClearAmapSecurityJSCode {
		next.AmapSecurityJSCode = ""
	} else if v := strings.TrimSpace(in.AmapSecurityJSCode); v != "" {
		next.AmapSecurityJSCode = v
	}
	if in.ClearS3AccessKeyID {
		next.S3AccessKeyID = ""
	} else if v := strings.TrimSpace(in.S3AccessKeyID); v != "" {
		next.S3AccessKeyID = v
	}
	if in.ClearS3SecretAccessKey {
		next.S3SecretAccessKey = ""
	} else if v := strings.TrimSpace(in.S3SecretAccessKey); v != "" {
		next.S3SecretAccessKey = v
	}
	if in.S3Endpoint != nil {
		next.S3Endpoint = strings.TrimSpace(*in.S3Endpoint)
	}
	if in.S3Region != nil {
		next.S3Region = strings.TrimSpace(*in.S3Region)
	}
	if in.S3Bucket != nil {
		next.S3Bucket = strings.TrimSpace(*in.S3Bucket)
	}
	if in.S3PathPrefix != nil {
		next.S3PathPrefix = strings.TrimSpace(*in.S3PathPrefix)
	}
	if in.S3PublicBaseURL != nil {
		next.S3PublicBaseURL = strings.TrimSpace(*in.S3PublicBaseURL)
	}
	if err := Validate(&next); err != nil {
		return nil, err
	}
	if actor != nil {
		id := actor.ID
		next.UpdatedBy = &id
	} else {
		next.UpdatedBy = nil
	}
	if err := s.Store.SaveAppSettings(ctx, &next); err != nil {
		return nil, err
	}
	return s.Store.GetAppSettings(ctx)
}

// Validate 校验全局集成配置的字段长度、URL 与 S3 组合完整性。
func Validate(s *model.AppSettings) error {
	if s == nil {
		return model.NewError("invalid_argument", "全局配置不能为空")
	}
	if err := validateAmapSecret(s.AmapJSAPIKey, "高德 JS API Key"); err != nil {
		return err
	}
	if err := validateAmapSecret(s.AmapSecurityJSCode, "高德安全密钥 securityJsCode"); err != nil {
		return err
	}
	if err := validateS3Text(s.S3Region, MaxRegionLength, "S3 Region"); err != nil {
		return err
	}
	if s.S3Region != "" && !regionRe.MatchString(s.S3Region) {
		return model.NewError("invalid_argument", "S3 Region 格式不合法，仅允许字母、数字、点、下划线和中划线")
	}
	if err := validateS3Text(s.S3Bucket, MaxBucketLength, "S3 Bucket"); err != nil {
		return err
	}
	if s.S3Bucket != "" && !bucketRe.MatchString(s.S3Bucket) {
		return model.NewError("invalid_argument", "S3 Bucket 名称不合法：需为 3-63 位小写字母、数字、点或中划线，且首尾为字母或数字")
	}
	if strings.Contains(s.S3Bucket, "..") {
		return model.NewError("invalid_argument", "S3 Bucket 名称不能包含连续的 ..")
	}
	if err := validateS3Text(s.S3AccessKeyID, MaxAccessKeyIDLength, "S3 Access Key ID"); err != nil {
		return err
	}
	if err := validateS3Text(s.S3SecretAccessKey, MaxSecretAccessLength, "S3 Secret Access Key"); err != nil {
		return err
	}
	if err := validateS3Text(s.S3PathPrefix, MaxPathPrefixLength, "S3 路径前缀"); err != nil {
		return err
	}
	if err := validateS3Text(s.S3PublicBaseURL, MaxPublicBaseURLLength, "S3 公开访问域名"); err != nil {
		return err
	}
	if s.S3Endpoint != "" {
		if len(s.S3Endpoint) > MaxEndpointLength {
			return model.NewError("invalid_argument", fmt.Sprintf("S3 Endpoint 长度不能超过 %d 字符", MaxEndpointLength))
		}
		if _, err := parseHTTPURL(s.S3Endpoint, true, "S3 Endpoint"); err != nil {
			return err
		}
	}
	if s.S3PublicBaseURL != "" {
		if _, err := parseHTTPURL(s.S3PublicBaseURL, false, "S3 公开访问域名"); err != nil {
			return err
		}
	}
	// 整组留空合法；填写任一 S3 字段时要求核心字段齐全。
	anyS3 := s.S3Endpoint != "" || s.S3Region != "" || s.S3Bucket != "" ||
		s.S3AccessKeyID != "" || s.S3SecretAccessKey != "" ||
		s.S3PathPrefix != "" || s.S3PublicBaseURL != ""
	if anyS3 {
		missing := make([]string, 0, 5)
		if s.S3Endpoint == "" {
			missing = append(missing, "Endpoint")
		}
		if s.S3Region == "" {
			missing = append(missing, "Region")
		}
		if s.S3Bucket == "" {
			missing = append(missing, "Bucket")
		}
		if s.S3AccessKeyID == "" {
			missing = append(missing, "Access Key ID")
		}
		if s.S3SecretAccessKey == "" {
			missing = append(missing, "Secret Access Key")
		}
		if len(missing) > 0 {
			return model.NewError("invalid_argument", "S3 配置不完整，缺少: "+strings.Join(missing, "、"))
		}
	}
	return nil
}

func validateAmapSecret(value, label string) error {
	if value == "" {
		return nil
	}
	if len(value) > MaxAmapKeyLength {
		return model.NewError("invalid_argument", fmt.Sprintf("%s 长度不能超过 %d 字节", label, MaxAmapKeyLength))
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return model.NewError("invalid_argument", label+" 不能包含空白或控制字符")
		}
	}
	return nil
}

func validateS3Text(value string, max int, label string) error {
	if utf8.RuneCountInString(value) > max {
		return model.NewError("invalid_argument", fmt.Sprintf("%s 长度不能超过 %d 字符", label, max))
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return model.NewError("invalid_argument", label+" 不能包含控制字符")
		}
	}
	if strings.TrimSpace(value) != value {
		return model.NewError("invalid_argument", label+" 不能包含首尾空白")
	}
	return nil
}

// parseHTTPURL 校验 http/https 绝对地址；allowPath 为 true 时允许非根路径（如 MinIO endpoint）。
func parseHTTPURL(raw string, allowPath bool, label string) (*url.URL, error) {
	if strings.ContainsAny(raw, " \t\r\n") {
		return nil, model.NewError("invalid_argument", label+" 不能包含空白字符")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, model.NewError("invalid_argument", label+" 必须是包含协议与主机名的 http(s) 地址")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, model.NewError("invalid_argument", label+" 只支持 http 或 https 协议")
	}
	if u.User != nil {
		return nil, model.NewError("invalid_argument", label+" 不能包含用户信息")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, model.NewError("invalid_argument", label+" 不能包含查询参数或片段")
	}
	if !allowPath && u.Path != "" && u.Path != "/" {
		return nil, model.NewError("invalid_argument", label+" 不能包含路径")
	}
	if allowPath {
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
	}
	return u, nil
}

// MaskSecret 返回敏感配置的掩码视图：过短的值完全隐藏，较长的值仅保留首尾各 4 位。
func MaskSecret(value string) string {
	if value == "" {
		return ""
	}
	runes := []rune(value)
	if len(runes) < 12 {
		return "****"
	}
	return string(runes[:4]) + "****" + string(runes[len(runes)-4:])
}

// View 把全局配置转换为不含明文的掩码视图。
func View(s *model.AppSettings) model.AppSettingsView {
	if s == nil {
		s = &model.AppSettings{}
	}
	amapConfigured := s.AmapJSAPIKey != "" && s.AmapSecurityJSCode != ""
	s3Configured := s.S3Endpoint != "" && s.S3Region != "" && s.S3Bucket != "" &&
		s.S3AccessKeyID != "" && s.S3SecretAccessKey != ""
	return model.AppSettingsView{
		Amap: model.AmapSettingsView{
			Configured:           amapConfigured,
			HasJSAPIKey:          s.AmapJSAPIKey != "",
			JSAPIKeyMasked:       MaskSecret(s.AmapJSAPIKey),
			HasSecurityJSCode:    s.AmapSecurityJSCode != "",
			SecurityJSCodeMasked: MaskSecret(s.AmapSecurityJSCode),
		},
		S3: model.S3SettingsView{
			Configured:            s3Configured,
			Endpoint:              s.S3Endpoint,
			Region:                s.S3Region,
			Bucket:                s.S3Bucket,
			HasAccessKeyID:        s.S3AccessKeyID != "",
			AccessKeyIDMasked:     MaskSecret(s.S3AccessKeyID),
			HasSecretAccessKey:    s.S3SecretAccessKey != "",
			SecretAccessKeyMasked: MaskSecret(s.S3SecretAccessKey),
			PathPrefix:            s.S3PathPrefix,
			PublicBaseURL:         s.S3PublicBaseURL,
		},
		UpdatedBy:     s.UpdatedBy,
		UpdatedByName: s.UpdatedByName,
		UpdatedAt:     s.UpdatedAt,
	}
}
