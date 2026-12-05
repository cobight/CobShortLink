package domain

import (
	"net/url"
	"strings"

	"github.com/cobight/CobShortLink/internal/model"
)

// normalizeDomain 校验 host/baseURL 一致性并返回
// 清洗后的值。拒绝 IDN 域名：punycode 与 TLS 证书必须
// 完全一致，静默转换会导致难以排查的线上故障。
func normalizeDomain(rawHost, rawBaseURL string) (string, string, error) {
	host := normalizeHost(rawHost)
	if host == "" {
		return "", "", model.NewError("invalid_argument", "域名不能为空")
	}
	if strings.ContainsAny(host, "/\\?#@ \t\r\n") || strings.Contains(host, "://") {
		return "", "", model.NewError("invalid_argument", "域名不能包含协议、路径、端口或用户信息")
	}
	for _, r := range host {
		if r > 127 {
			return "", "", model.NewError("invalid_argument", "暂不支持国际化域名，请填写 ASCII 域名")
		}
	}
	baseURL := strings.TrimRight(strings.TrimSpace(rawBaseURL), "/")
	if baseURL == "" {
		return "", "", model.NewError("invalid_argument", "baseUrl 不能为空")
	}
	if strings.ContainsAny(baseURL, "\r\n\t\x00") {
		return "", "", model.NewError("invalid_argument", "baseUrl 包含非法字符")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", model.NewError("invalid_argument", "baseUrl 必须是 http(s):// 开头的完整地址")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", "", model.NewError("invalid_argument", "baseUrl 不能包含查询参数或锚点")
	}
	if u.User != nil {
		return "", "", model.NewError("invalid_argument", "baseUrl 不能包含用户名或密码")
	}
	if !strings.EqualFold(u.Hostname(), host) {
		return "", "", model.NewError("invalid_argument", "baseUrl 的主机名必须与域名一致")
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		return "", "", model.NewError("invalid_argument", "baseUrl 不能包含路径")
	}
	return host, baseURL, nil
}

func getenv(key string) string {
	// 该包装便于测试；os.Getenv 在调用时读取。
	return envLookup(key)
}
