package form

import (
	"net/url"
	"strings"
)

// PublicFormURL 按公开访问基础地址拼接表单公开页地址。
func PublicFormURL(baseURL, publicID string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" || publicID == "" {
		return ""
	}
	return base + "/form/" + url.PathEscape(publicID)
}
