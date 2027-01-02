package form

import (
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

// 客户端限制允许的客户端标识与错误码。
const (
	ClientWeixin            = "weixin"
	ClientDouyin            = "douyin"
	ClientRestrictedCode    = "client_restricted"
	maxClientAllowedEntries = 20
)

// ClientRestrictionConfig 是表单 settings.clientRestriction 的解析结果。
// Enabled 为 false 时不限制任何客户端；Allowed 仅保存去重后的白名单客户端。
type ClientRestrictionConfig struct {
	Enabled bool
	Allowed []string
}

var allowedClientKeys = map[string]bool{
	ClientWeixin: true,
	ClientDouyin: true,
}

// clientUAPatterns 定义各客户端 User-Agent 的识别子串，匹配时统一转小写做包含判断。
// 微信内置浏览器 UA 含 MicroMessenger；抖音内置浏览器常见 UA 含 aweme_、
// ToutiaoMicroApp 或 BytedanceWebview，部分场景也会直接带 douyin 标识。
var clientUAPatterns = map[string][]string{
	ClientWeixin: {"micromessenger"},
	ClientDouyin: {"aweme", "toutiaomicroapp", "bytedancewebview", "douyin"},
}

// ClientDisplayName 返回客户端标识对应的中文展示名。
func ClientDisplayName(client string) string {
	switch client {
	case ClientWeixin:
		return "微信"
	case ClientDouyin:
		return "抖音"
	default:
		return client
	}
}

// ClientRestrictionMessage 按允许客户端列表生成面向用户的提示文案。
func ClientRestrictionMessage(allowed []string) string {
	names := make([]string, 0, len(allowed))
	for _, client := range allowed {
		name := ClientDisplayName(client)
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "当前浏览器不在允许的客户端范围内，请更换允许的客户端打开该表单"
	}
	return "请在" + strings.Join(names, "或") + "中打开该表单"
}

// normalizeClientRestrictionSetting 校验 settings.clientRestriction 并返回规范化对象：
// 仅允许 enabled/allowed 字段，allowed 仅接受 weixin/douyin 并去重；
// enabled=true 时 allowed 不能为空；未提供字段时按关闭处理。
func normalizeClientRestrictionSetting(raw any) (map[string]any, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, invalidf("settings.clientRestriction 必须为对象")
	}
	for key := range m {
		if key != "enabled" && key != "allowed" {
			return nil, invalidf("settings.clientRestriction 包含不允许的属性: %s", key)
		}
	}
	enabled := false
	if v, exists := m["enabled"]; exists {
		b, ok := v.(bool)
		if !ok {
			return nil, invalidf("settings.clientRestriction.enabled 必须为布尔值")
		}
		enabled = b
	}
	allowed := []any{}
	if v, exists := m["allowed"]; exists {
		arr, ok := toSlice(v)
		if !ok {
			return nil, invalidf("settings.clientRestriction.allowed 必须为数组")
		}
		if len(arr) > maxClientAllowedEntries {
			return nil, invalidf("settings.clientRestriction.allowed 数量不能超过 %d", maxClientAllowedEntries)
		}
		seen := map[string]bool{}
		for i, item := range arr {
			client, ok := item.(string)
			if !ok || !allowedClientKeys[client] {
				return nil, invalidf("settings.clientRestriction.allowed[%d] 只能为 weixin 或 douyin", i)
			}
			if seen[client] {
				continue
			}
			seen[client] = true
			allowed = append(allowed, client)
		}
	}
	if enabled && len(allowed) == 0 {
		return nil, invalidf("启用客户端限制时 allowed 至少需要包含 weixin 或 douyin")
	}
	return map[string]any{"enabled": enabled, "allowed": allowed}, nil
}

// ParseClientRestriction 从表单 settings 解析客户端限制配置；
// 未配置、已关闭或配置非法时返回 false，旧表单默认不限制。
func ParseClientRestriction(settings map[string]any) (ClientRestrictionConfig, bool) {
	if settings == nil {
		return ClientRestrictionConfig{}, false
	}
	raw, exists := settings["clientRestriction"]
	if !exists || raw == nil {
		return ClientRestrictionConfig{}, false
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return ClientRestrictionConfig{}, false
	}
	enabled, ok := m["enabled"].(bool)
	if !ok || !enabled {
		return ClientRestrictionConfig{}, false
	}
	rawAllowed, exists := m["allowed"]
	if !exists {
		return ClientRestrictionConfig{}, false
	}
	arr, ok := toSlice(rawAllowed)
	if !ok {
		return ClientRestrictionConfig{}, false
	}
	cfg := ClientRestrictionConfig{Enabled: true}
	seen := map[string]bool{}
	for _, item := range arr {
		client, ok := item.(string)
		if !ok || !allowedClientKeys[client] {
			return ClientRestrictionConfig{}, false
		}
		if seen[client] {
			continue
		}
		seen[client] = true
		cfg.Allowed = append(cfg.Allowed, client)
	}
	if len(cfg.Allowed) == 0 {
		return ClientRestrictionConfig{}, false
	}
	return cfg, true
}

// FormClientRestriction 返回表单当前生效的客户端限制配置。
func FormClientRestriction(f *model.Form) (ClientRestrictionConfig, bool) {
	if f == nil {
		return ClientRestrictionConfig{}, false
	}
	return ParseClientRestriction(f.Schema.Settings)
}

// FormClientMatchesUA 判断 User-Agent 是否匹配指定客户端内置浏览器特征；
// 大小写不敏感，空 User-Agent 不匹配任何客户端。
func FormClientMatchesUA(client, userAgent string) bool {
	patterns := clientUAPatterns[client]
	if len(patterns) == 0 || strings.TrimSpace(userAgent) == "" {
		return false
	}
	ua := strings.ToLower(userAgent)
	for _, pattern := range patterns {
		if strings.Contains(ua, pattern) {
			return true
		}
	}
	return false
}

// ClientRestrictionAllowsUA 判断给定 User-Agent 是否在客户端限制允许范围内；
// 未启用限制时一律放行。
func ClientRestrictionAllowsUA(cfg ClientRestrictionConfig, userAgent string) bool {
	if !cfg.Enabled {
		return true
	}
	for _, client := range cfg.Allowed {
		if FormClientMatchesUA(client, userAgent) {
			return true
		}
	}
	return false
}

// ClientRestrictedError 构造客户端限制拦截错误（403 client_restricted），
// 仅携带允许客户端列表、中文标签与表单主题，不包含任何字段规则或提交数据。
func ClientRestrictedError(f *model.Form, cfg ClientRestrictionConfig) error {
	allowed := append([]string(nil), cfg.Allowed...)
	labels := make([]string, 0, len(allowed))
	for _, client := range allowed {
		labels = append(labels, ClientDisplayName(client))
	}
	err := model.NewError(ClientRestrictedCode, ClientRestrictionMessage(allowed))
	data := map[string]any{
		"allowedClients": allowed,
		"allowedLabels":  labels,
	}
	if f != nil {
		if theme, ok := f.Schema.Settings["theme"].(string); ok && theme != "" {
			data["theme"] = theme
		}
	}
	err.Data = data
	return err
}
