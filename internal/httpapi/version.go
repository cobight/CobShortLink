package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/buildinfo"
)

// appVersion 返回规范化后的展示版本号。
func (a *API) appVersion() string {
	return buildinfo.NormalizeVersion(a.Version)
}

// appBuildID 返回当前构建标识；未显式注入时按版本生成稳定的回退值。
func (a *API) appBuildID() string {
	if id := strings.TrimSpace(a.BuildID); id != "" {
		return id
	}
	return buildinfo.FallbackBuildID(a.appVersion())
}

// ping 是匿名探针与版本接口，返回运行状态、展示版本和构建标识；
// 响应禁用缓存，供管理端自动更新检测及时获取最新构建。
func (a *API) ping(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"time":    time.Now().Unix(),
		"version": a.appVersion(),
		"buildId": a.appBuildID(),
	})
}
