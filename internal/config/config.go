package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cobight/CobShortLink/internal/datacrypt"
)

var adminPathRe = regexp.MustCompile(`^/[A-Za-z0-9][A-Za-z0-9._~-]{0,63}$`)
var initAdminUsernameRe = regexp.MustCompile(`^[a-z0-9_.-]{3,32}$`)

var reservedAdminPaths = map[string]bool{
	"api": true, "auth": true, "assets": true, "_media": true,
	"healthz": true, "readyz": true, "favicon.ico": true, "form": true,
}

// Config 是运行时配置。它按默认值 →
// JSON 文件 → COB_SHORT_LINK_* 环境变量 → 命令行
// flag 的顺序构建。启动阶段会按需原子写回 config.json 的 masterKey/masterKeyPrevious
// （配置缺失时由环境变量提供或自动生成）与 schemaVersion（数据库迁移版本），
// 但系统不提供运行期修改配置的 HTTP 接口。
type Config struct {
	ConfigVersion int `json:"configVersion"`
	// SchemaVersion 是已应用的数据库 SQL 迁移版本号（与 config.json 的 schemaVersion 对应）。
	// 0 或缺失表示尚未记录，由启动阶段根据内嵌迁移与数据库 schema_migrations 对齐或升级。
	SchemaVersion int    `json:"schemaVersion"`
	AdminAddr     string `json:"adminAddr"`
	ShortAddr     string `json:"shortAddr"`
	AdminPath     string `json:"adminPath"`
	// PublicBaseURL 是表单公开访问的基础地址（如 https://admin.example.com 或含部署前缀的地址）；
	// 留空时按请求协议与 Host（受信任代理时读取转发头）推断。
	PublicBaseURL string `json:"publicBaseURL"`

	SessionTTLHours    int   `json:"sessionTTLHours"`
	CookieSecure       *bool `json:"cookieSecure,omitempty"` // nil 表示按请求协议自动判断
	LoginMaxAttempts   int   `json:"loginMaxAttempts"`
	LoginWindowMinutes int   `json:"loginWindowMinutes"`

	TrustProxy      bool     `json:"trustProxy"`
	TrustedProxies  []string `json:"trustedProxies"`
	ClientIPHeaders []string `json:"clientIPHeaders"`

	RedirectStatus    int  `json:"redirectStatus"`
	BlockedStatus     int  `json:"blockedStatus"`
	DefaultExpireDays int  `json:"defaultExpireDays"`
	CodeLength        int  `json:"codeLength"`
	AllowUnknownHost  bool `json:"allowUnknownHost"`

	VisitRetentionDays   int    `json:"visitRetentionDays"`
	AllowLAN             bool   `json:"allowLAN"`
	UnknownCountryPolicy string `json:"unknownCountryPolicy"`
	DefaultCountryAllow  string `json:"defaultCountryAllow"`

	MediaDir    string `json:"mediaDir"`
	MaxUploadMB int    `json:"maxUploadMB"`
	ThumbWidth  int    `json:"thumbWidth"`
	// UploadLimitPerHour 是单个账号每小时最多成功上传的图片数；0 表示不限。
	UploadLimitPerHour int `json:"uploadLimitPerHour"`
	// MediaSigningKey 仅从环境变量读取，不进入配置文件或设置页，避免密钥泄漏。
	MediaSigningKey string `json:"-"`
	// FormSigningKey 是公开表单访问 Cookie 的 HMAC 密钥，仅从环境变量读取。
	FormSigningKey string `json:"-"`
	// MasterKey / PreviousMasterKeys 是生效的字段加密主密钥与旧主密钥。
	// 文件中的 masterKey / masterKeyPrevious 由 UnmarshalJSON 读取；运行时字段不参与 JSON 序列化，
	// 避免通过设置页或日志泄漏。config.json 已有非空主密钥时始终以配置文件为准，
	// 环境变量仅在配置缺失/为空时用于提供或补充，并在启动阶段写回 config.json 持久化。
	MasterKey          string   `json:"-"`
	PreviousMasterKeys []string `json:"-"`
	// EnvMasterKey / EnvPreviousMasterKeys 保存环境变量中配置的原始值，
	// 即使配置文件已有值未采用也保留，便于启动阶段对比并打印不一致告警（不输出密钥内容）。
	EnvMasterKey          string   `json:"-"`
	EnvPreviousMasterKeys []string `json:"-"`
	// MasterKeyFromEnv 报告生效主密钥是否由环境变量提供（仅当 config.json 缺失/为空时可能为 true）。
	MasterKeyFromEnv bool `json:"-"`
	// InitAdminUsername / InitAdminPassword 是初始化超级管理员必填环境变量（仅运行时读取）。
	InitAdminUsername string `json:"-"`
	InitAdminPassword string `json:"-"`
	// Keyring 是校验通过后构建的字段加密密钥环，供 store 使用。
	Keyring *datacrypt.Keyring `json:"-"`
	// FormAccessTTLMinutes 是公开表单密码验证后访问 Cookie 的有效期（分钟）。
	FormAccessTTLMinutes int `json:"formAccessTTLMinutes"`
	// FormVerifyMaxAttempts/FormVerifyWindowMinutes 控制密码校验失败限流。
	FormVerifyMaxAttempts   int `json:"formVerifyMaxAttempts"`
	FormVerifyWindowMinutes int `json:"formVerifyWindowMinutes"`
	// FormSubmitMaxAttempts/FormSubmitWindowMinutes 控制公开提交限流。
	FormSubmitMaxAttempts   int    `json:"formSubmitMaxAttempts"`
	FormSubmitWindowMinutes int    `json:"formSubmitWindowMinutes"`
	GeoV4Path               string `json:"geoV4Path"`
	GeoV6Path               string `json:"geoV6Path"`
	LogLevel                string `json:"logLevel"`
	LogFormat               string `json:"logFormat"`

	// 仅运行时字段（不参与序列化）：解析后的路径。
	ConfigPath string `json:"-"`
	DataDir    string `json:"-"`
}

// UnmarshalJSON 从 config.json 解析配置，并读取不参与普通序列化的主密钥字段。
// 主密钥只保存在 Config 的运行时字段中，AsMap 等输出不会暴露。
func (c *Config) UnmarshalJSON(data []byte) error {
	type plain Config
	// 保留调用方已填入的默认值，使配置文件缺失字段继续使用默认值。
	p := plain(*c)
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	var extras struct {
		MasterKey         json.RawMessage `json:"masterKey"`
		MasterKeyPrevious json.RawMessage `json:"masterKeyPrevious"`
	}
	if err := json.Unmarshal(data, &extras); err != nil {
		return err
	}
	*c = Config(p)
	c.MasterKey = ""
	c.PreviousMasterKeys = nil
	c.EnvMasterKey = ""
	c.EnvPreviousMasterKeys = nil
	c.MasterKeyFromEnv = false

	if len(extras.MasterKey) > 0 && string(extras.MasterKey) != "null" {
		var key string
		if err := json.Unmarshal(extras.MasterKey, &key); err != nil {
			return errors.New("config.json 的 masterKey 必须是字符串")
		}
		c.MasterKey = strings.TrimSpace(key)
	}
	if len(extras.MasterKeyPrevious) > 0 && string(extras.MasterKeyPrevious) != "null" {
		keys, err := ParsePreviousMasterKeys(extras.MasterKeyPrevious)
		if err != nil {
			return err
		}
		c.PreviousMasterKeys = keys
	}
	return nil
}

// ParsePreviousMasterKeys 兼容字符串（逗号分隔）与字符串数组两种 masterKeyPrevious 写法。
func ParsePreviousMasterKeys(raw json.RawMessage) ([]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal([]byte(trimmed), &s); err != nil {
			return nil, errors.New("config.json 的 masterKeyPrevious 必须是字符串或字符串数组")
		}
		return splitList(s), nil
	}
	var list []string
	if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
		return nil, errors.New("config.json 的 masterKeyPrevious 必须是字符串或字符串数组")
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := strings.TrimSpace(item); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// Default 返回内置默认值。这些值同时也是写入
// 空 config/ 卷的模板。
func Default() *Config {
	return &Config{
		ConfigVersion:           1,
		SchemaVersion:           0,
		AdminAddr:               ":8080",
		ShortAddr:               ":8081",
		AdminPath:               "/admin",
		SessionTTLHours:         168,
		LoginMaxAttempts:        5,
		LoginWindowMinutes:      5,
		TrustProxy:              true,
		TrustedProxies:          []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7", "fe80::/10", "::1/128"},
		ClientIPHeaders:         []string{"X-Real-IP", "X-Forwarded-For"},
		RedirectStatus:          302,
		BlockedStatus:           404,
		DefaultExpireDays:       0,
		CodeLength:              7,
		AllowUnknownHost:        false,
		VisitRetentionDays:      90,
		AllowLAN:                true,
		UnknownCountryPolicy:    "deny",
		DefaultCountryAllow:     "",
		MediaDir:                "pic",
		MaxUploadMB:             10,
		ThumbWidth:              480,
		UploadLimitPerHour:      5,
		FormAccessTTLMinutes:    120,
		FormVerifyMaxAttempts:   10,
		FormVerifyWindowMinutes: 5,
		FormSubmitMaxAttempts:   30,
		FormSubmitWindowMinutes: 1,
		GeoV4Path:               "geo/ip2region_v4.xdb",
		GeoV6Path:               "",
		LogLevel:                "info",
		LogFormat:               "text",
		ConfigPath:              "config/config.json",
		DataDir:                 "data",
	}
}

// SecureCookies 报告是否显式强制会话 Cookie 带 Secure 标记。
// 未显式配置时由请求协议自动判断（直连 TLS 或可信代理的 X-Forwarded-Proto）。
func (c *Config) SecureCookies() bool {
	return c.CookieSecure != nil && *c.CookieSecure
}

// MediaPath 将可能为相对路径的媒体目录解析到 DataDir 下。
func (c *Config) MediaPath() string {
	return resolve(c.DataDir, c.MediaDir)
}

// GeoV4Abs 将配置的 IPv4 地址库路径解析到 DataDir 下。
func (c *Config) GeoV4Abs() string {
	return resolve(c.DataDir, c.GeoV4Path)
}

// GeoV6Abs 将配置的 IPv6 地址库路径解析到 DataDir 下。
func (c *Config) GeoV6Abs() string {
	return resolve(c.DataDir, c.GeoV6Path)
}

// DBPath 返回数据卷中的 SQLite 数据库位置。
func (c *Config) DBPath() string {
	return filepath.Join(c.DataDir, "cob-short-link.db")
}

func resolve(base, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

// NormalizeAdminPath 规范化管理端一级路径。路径必须非空、以 / 开头、
// 不含空白，且只能是没有尾随斜杠的单级路径（例如 /admin）。
func NormalizeAdminPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("adminPath 不能为空，请设置如 /admin 的管理端一级路径")
	}
	if strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("adminPath 不能包含空白字符")
	}
	path := raw
	if !strings.HasPrefix(path, "/") {
		return "", errors.New("adminPath 必须以 / 开头，例如 /admin")
	}
	path = strings.TrimRight(path, "/")
	if path == "" || !adminPathRe.MatchString(path) {
		return "", errors.New("adminPath 必须是单级路径，只允许字母、数字、._~-，例如 /admin")
	}
	if reservedAdminPaths[strings.TrimPrefix(path, "/")] {
		return "", errors.New("adminPath 不能使用 api、auth、assets、_media、healthz、readyz、form 等保留路径")
	}
	return path, nil
}

// NormalizePublicBaseURL 规范化公开访问基础地址；空字符串表示留空并按请求推断。
func NormalizePublicBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", errors.New("publicBaseURL 不能包含空白字符")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("publicBaseURL 必须是包含协议与主机名的完整 http(s) 地址")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("publicBaseURL 只支持 http 或 https 协议")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", errors.New("publicBaseURL 不能包含用户信息、查询参数或片段")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// CookiePath 返回会话 Cookie 的作用路径；配置管理端前缀时只发送给管理端。
func (c *Config) CookiePath() string {
	if c.AdminPath == "" {
		return "/"
	}
	return c.AdminPath
}

// Load 根据参数（[程序名, flags...]）构建生效配置。
func Load(args []string) (*Config, error) {
	cfg := Default()

	// 先解析配置路径，以便在读取环境变量/flags 之前读取文件。
	configPath := envString("COB_SHORT_LINK_CONFIG", cfg.ConfigPath)
	dataDir := envString("COB_SHORT_LINK_DATA_DIR", cfg.DataDir)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case strings.HasPrefix(arg, "--config="):
			configPath = strings.TrimPrefix(arg, "--config=")
		case strings.HasPrefix(arg, "-config="):
			configPath = strings.TrimPrefix(arg, "-config=")
		case strings.HasPrefix(arg, "--data-dir="):
			dataDir = strings.TrimPrefix(arg, "--data-dir=")
		case strings.HasPrefix(arg, "-data-dir="):
			dataDir = strings.TrimPrefix(arg, "-data-dir=")
		case strings.HasPrefix(arg, "--admin-addr="):
			cfg.AdminAddr = strings.TrimPrefix(arg, "--admin-addr=")
		case strings.HasPrefix(arg, "--short-addr="):
			cfg.ShortAddr = strings.TrimPrefix(arg, "--short-addr=")
		}
		switch args[i] {
		case "--config", "-config":
			if i+1 < len(args) {
				configPath = args[i+1]
				i++
			}
		case "--data-dir", "-data-dir":
			if i+1 < len(args) {
				dataDir = args[i+1]
				i++
			}
		case "--admin-addr", "-admin-addr":
			if i+1 < len(args) {
				cfg.AdminAddr = args[i+1]
				i++
			}
		case "--short-addr", "-short-addr":
			if i+1 < len(args) {
				cfg.ShortAddr = args[i+1]
				i++
			}
		}
	}

	if data, err := os.ReadFile(configPath); err == nil && strings.TrimSpace(string(data)) != "" {
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("解析配置文件 %s 失败: %w", configPath, err)
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", configPath, err)
	}

	cfg.ConfigPath = configPath
	cfg.DataDir = dataDir

	applyEnv(cfg)
	if err := applyFlags(cfg, args); err != nil {
		return nil, err
	}
	cfg.ConfigPath = configPath
	cfg.DataDir = dataDir

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyFlags(cfg *Config, args []string) error {
	fs := flag.NewFlagSet("cob-short-link", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&cfg.AdminAddr, "admin-addr", cfg.AdminAddr, "管理后台监听地址")
	fs.StringVar(&cfg.ShortAddr, "short-addr", cfg.ShortAddr, "短链监听地址")
	fs.StringVar(&cfg.ConfigPath, "config", cfg.ConfigPath, "配置文件路径")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "数据目录")
	fs.StringVar(&cfg.AdminPath, "admin-path", cfg.AdminPath, "管理端一级路径前缀，如 /admin")
	fs.StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "日志级别 debug/info/warn/error")
	fs.StringVar(&cfg.LogFormat, "log-format", cfg.LogFormat, "日志格式 text/json")
	return fs.Parse(args[1:])
}

func applyEnv(cfg *Config) {
	cfg.AdminAddr = envString("COB_SHORT_LINK_ADMIN_ADDR", cfg.AdminAddr)
	cfg.ShortAddr = envString("COB_SHORT_LINK_SHORT_ADDR", cfg.ShortAddr)
	// adminPath 显式设置为空也覆盖配置值，由 Validate 拒绝启动。
	if v, ok := os.LookupEnv("COB_SHORT_LINK_ADMIN_PATH"); ok {
		cfg.AdminPath = v
	}
	cfg.PublicBaseURL = envString("COB_SHORT_LINK_PUBLIC_BASE_URL", cfg.PublicBaseURL)
	cfg.SessionTTLHours = envInt("COB_SHORT_LINK_SESSION_TTL_HOURS", cfg.SessionTTLHours)
	cfg.LoginMaxAttempts = envInt("COB_SHORT_LINK_LOGIN_MAX_ATTEMPTS", cfg.LoginMaxAttempts)
	cfg.LoginWindowMinutes = envInt("COB_SHORT_LINK_LOGIN_WINDOW_MINUTES", cfg.LoginWindowMinutes)
	cfg.TrustProxy = envBool("COB_SHORT_LINK_TRUST_PROXY", cfg.TrustProxy)
	cfg.DefaultExpireDays = envInt("COB_SHORT_LINK_DEFAULT_EXPIRE_DAYS", cfg.DefaultExpireDays)
	cfg.CodeLength = envInt("COB_SHORT_LINK_CODE_LENGTH", cfg.CodeLength)
	cfg.AllowUnknownHost = envBool("COB_SHORT_LINK_ALLOW_UNKNOWN_HOST", cfg.AllowUnknownHost)
	cfg.VisitRetentionDays = envInt("COB_SHORT_LINK_VISIT_RETENTION_DAYS", cfg.VisitRetentionDays)
	cfg.AllowLAN = envBool("COB_SHORT_LINK_ALLOW_LAN", cfg.AllowLAN)
	cfg.UnknownCountryPolicy = envString("COB_SHORT_LINK_UNKNOWN_COUNTRY_POLICY", cfg.UnknownCountryPolicy)
	cfg.DefaultCountryAllow = envString("COB_SHORT_LINK_DEFAULT_COUNTRY_ALLOW", cfg.DefaultCountryAllow)
	cfg.MediaDir = envString("COB_SHORT_LINK_MEDIA_DIR", cfg.MediaDir)
	cfg.MaxUploadMB = envInt("COB_SHORT_LINK_MAX_UPLOAD_MB", cfg.MaxUploadMB)
	cfg.ThumbWidth = envInt("COB_SHORT_LINK_THUMB_WIDTH", cfg.ThumbWidth)
	cfg.UploadLimitPerHour = envInt("COB_SHORT_LINK_UPLOAD_LIMIT_PER_HOUR", cfg.UploadLimitPerHour)
	cfg.MediaSigningKey = envString("COB_SHORT_LINK_MEDIA_SIGNING_KEY", cfg.MediaSigningKey)
	cfg.FormSigningKey = envString("COB_SHORT_LINK_FORM_SIGNING_KEY", cfg.FormSigningKey)
	// config.json 已有非空主密钥时始终以配置文件为准；环境变量仅记录原始值用于启动阶段比对告警。
	envMasterKey := strings.TrimSpace(os.Getenv(datacrypt.EnvMasterKey))
	cfg.EnvMasterKey = envMasterKey
	if strings.TrimSpace(cfg.MasterKey) == "" && envMasterKey != "" {
		cfg.MasterKey = envMasterKey
		cfg.MasterKeyFromEnv = true
	} else {
		cfg.MasterKeyFromEnv = false
	}
	// 旧主密钥同样以 config.json 的 masterKeyPrevious 优先；仅在配置缺失/为空时使用环境变量补充。
	envPrevious := []string(nil)
	if v := strings.TrimSpace(os.Getenv(datacrypt.EnvPreviousMasterKeys)); v != "" {
		envPrevious = splitList(v)
	}
	cfg.EnvPreviousMasterKeys = envPrevious
	if len(cfg.PreviousMasterKeys) == 0 && len(envPrevious) > 0 {
		cfg.PreviousMasterKeys = append([]string(nil), envPrevious...)
	}
	cfg.InitAdminUsername = strings.TrimSpace(os.Getenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME"))
	cfg.InitAdminPassword = os.Getenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD")
	cfg.FormAccessTTLMinutes = envInt("COB_SHORT_LINK_FORM_ACCESS_TTL_MINUTES", cfg.FormAccessTTLMinutes)
	cfg.FormVerifyMaxAttempts = envInt("COB_SHORT_LINK_FORM_VERIFY_MAX_ATTEMPTS", cfg.FormVerifyMaxAttempts)
	cfg.FormVerifyWindowMinutes = envInt("COB_SHORT_LINK_FORM_VERIFY_WINDOW_MINUTES", cfg.FormVerifyWindowMinutes)
	cfg.FormSubmitMaxAttempts = envInt("COB_SHORT_LINK_FORM_SUBMIT_MAX_ATTEMPTS", cfg.FormSubmitMaxAttempts)
	cfg.FormSubmitWindowMinutes = envInt("COB_SHORT_LINK_FORM_SUBMIT_WINDOW_MINUTES", cfg.FormSubmitWindowMinutes)
	cfg.GeoV4Path = envString("COB_SHORT_LINK_GEO_V4_PATH", cfg.GeoV4Path)
	cfg.GeoV6Path = envString("COB_SHORT_LINK_GEO_V6_PATH", cfg.GeoV6Path)
	cfg.LogLevel = envString("COB_SHORT_LINK_LOG_LEVEL", cfg.LogLevel)
	cfg.LogFormat = envString("COB_SHORT_LINK_LOG_FORMAT", cfg.LogFormat)
	cfg.RedirectStatus = envInt("COB_SHORT_LINK_REDIRECT_STATUS", cfg.RedirectStatus)
	cfg.BlockedStatus = envInt("COB_SHORT_LINK_BLOCKED_STATUS", cfg.BlockedStatus)
	if v, ok := os.LookupEnv("COB_SHORT_LINK_COOKIE_SECURE"); ok {
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err == nil {
			cfg.CookieSecure = &b
		}
	}
	if v := os.Getenv("COB_SHORT_LINK_TRUSTED_PROXIES"); strings.TrimSpace(v) != "" {
		cfg.TrustedProxies = splitList(v)
	}
	if v := os.Getenv("COB_SHORT_LINK_CLIENT_IP_HEADERS"); strings.TrimSpace(v) != "" {
		cfg.ClientIPHeaders = splitList(v)
	}
}

func (c *Config) Validate() error {
	problems := make([]string, 0, 8)
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	if c.AdminAddr == "" || c.ShortAddr == "" {
		add("adminAddr 与 shortAddr 不能为空")
	}
	if c.SessionTTLHours <= 0 {
		add("sessionTTLHours 必须大于 0")
	}
	if c.CodeLength < 4 || c.CodeLength > 32 {
		add("codeLength 必须在 4 到 32 之间")
	}
	if c.MaxUploadMB <= 0 || c.MaxUploadMB > 100 {
		add("maxUploadMB 必须在 1 到 100 之间")
	}
	if c.ThumbWidth < 16 || c.ThumbWidth > 2048 {
		add("thumbWidth 必须在 16 到 2048 之间")
	}
	if c.UploadLimitPerHour < 0 || c.UploadLimitPerHour > 1000 {
		add("uploadLimitPerHour 必须在 0 到 1000 之间")
	}
	if c.MediaSigningKey != "" && len(c.MediaSigningKey) < 16 {
		add("mediaSigningKey 至少需要 16 个字符")
	}
	if c.FormSigningKey != "" && len(c.FormSigningKey) < 16 {
		add("formSigningKey 至少需要 16 个字符")
	}
	if c.FormAccessTTLMinutes < 1 || c.FormAccessTTLMinutes > 1440 {
		add("formAccessTTLMinutes 必须在 1 到 1440 之间")
	}
	if c.FormVerifyMaxAttempts < 1 || c.FormVerifyMaxAttempts > 1000 {
		add("formVerifyMaxAttempts 必须在 1 到 1000 之间")
	}
	if c.FormVerifyWindowMinutes < 1 || c.FormVerifyWindowMinutes > 1440 {
		add("formVerifyWindowMinutes 必须在 1 到 1440 之间")
	}
	if c.FormSubmitMaxAttempts < 1 || c.FormSubmitMaxAttempts > 10000 {
		add("formSubmitMaxAttempts 必须在 1 到 10000 之间")
	}
	if c.FormSubmitWindowMinutes < 1 || c.FormSubmitWindowMinutes > 1440 {
		add("formSubmitWindowMinutes 必须在 1 到 1440 之间")
	}
	if c.UnknownCountryPolicy != "allow" && c.UnknownCountryPolicy != "deny" {
		add("unknownCountryPolicy 只能是 allow 或 deny")
	}
	if c.LogFormat != "text" && c.LogFormat != "json" {
		add("logFormat 只能是 text 或 json")
	}

	if c.SchemaVersion < 0 {
		add("schemaVersion 不能为负数")
	}

	// 字段加密主密钥：缺失时由启动阶段自动生成并写入 config.json；显式配置非法时拒绝启动。
	c.Keyring = nil
	if strings.TrimSpace(c.MasterKey) == "" {
		// 当前主密钥尚未就绪时也先校验旧主密钥格式，避免启动阶段生成后才失败。
		for i, raw := range c.PreviousMasterKeys {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			if _, err := datacrypt.ParseKey(raw); err != nil {
				add("字段加密旧主密钥配置非法（第 %d 个）: %v", i+1, err)
			}
		}
	} else if keyring, err := datacrypt.NewKeyring(c.MasterKey, c.PreviousMasterKeys); err != nil {
		add("字段加密主密钥配置非法: %v", err)
	} else {
		c.Keyring = keyring
	}

	username := strings.ToLower(strings.TrimSpace(c.InitAdminUsername))
	if username == "" {
		add("缺少必填环境变量 COB_SHORT_LINK_INIT_ADMIN_USERNAME（初始超级管理员用户名）")
	} else if !initAdminUsernameRe.MatchString(username) {
		add("COB_SHORT_LINK_INIT_ADMIN_USERNAME 格式非法：需为 3-32 位字母、数字、下划线、点或连字符")
	}
	password := c.InitAdminPassword
	if strings.TrimSpace(password) == "" {
		add("缺少必填环境变量 COB_SHORT_LINK_INIT_ADMIN_PASSWORD（初始超级管理员密码）")
	} else {
		switch {
		case utf8.RuneCountInString(password) < 10:
			add("COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: 密码至少需要 10 位")
		case len(password) > 72:
			add("COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: 密码不能超过 72 字节")
		case username != "" && strings.EqualFold(password, username):
			add("COB_SHORT_LINK_INIT_ADMIN_PASSWORD 不符合密码策略: 密码不能与用户名相同")
		}
	}

	adminPath, err := NormalizeAdminPath(c.AdminPath)
	if err != nil {
		add("COB_SHORT_LINK_ADMIN_PATH 非法: %v", err)
	} else {
		c.AdminPath = adminPath
	}
	publicBaseURL, err := NormalizePublicBaseURL(c.PublicBaseURL)
	if err != nil {
		add("%v", err)
	} else {
		c.PublicBaseURL = publicBaseURL
	}

	if len(problems) > 0 {
		return errors.New("启动前配置校验失败:\n- " + strings.Join(problems, "\n- "))
	}
	return nil
}

func envString(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func envInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			return b
		}
	}
	return def
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// AsMap 将生效配置渲染为只读设置页所需的形式。主密钥、旧主密钥等敏感字段
// 使用 json:"-"，不会出现在输出中，可安全暴露给拥有 settings:read 权限的用户。
func (c *Config) AsMap() map[string]any {
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	m["cookieSecure"] = c.SecureCookies()
	m["dataDir"] = c.DataDir
	m["mediaPath"] = c.MediaPath()
	return m
}
