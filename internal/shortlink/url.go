package shortlink

import (
	"net/url"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

// ValidateTargetURL 将跳转限制为带 host 的 http(s) URL，
// 长度最多 2048 字符。危险协议永远不会进入 Location 响应头。
func ValidateTargetURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", model.NewError("invalid_url", "目标地址不能为空")
	}
	if len(raw) > 2048 {
		return "", model.NewError("invalid_url", "目标地址不能超过 2048 字符")
	}
	if strings.ContainsAny(raw, "\r\n\t\x00\\") {
		return "", model.NewError("invalid_url", "目标地址包含非法字符")
	}
	low := strings.ToLower(raw)
	for _, bad := range []string{"javascript:", "data:", "file:", "vbscript:"} {
		if strings.HasPrefix(low, bad) {
			return "", model.NewError("invalid_url", "目标地址协议不被允许")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", model.NewError("invalid_url", "目标地址必须是 http(s):// 开头的完整地址")
	}
	return raw, nil
}

// NormalizeCountries 将国家/地区代码转为大写、去重并校验 ISO 两位字母代码。
func NormalizeCountries(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, c := range list {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" {
			continue
		}
		if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
			return nil, model.NewError("invalid_country", "国家/地区代码必须是两位字母，如 CN")
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out, nil
}
