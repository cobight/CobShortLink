package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/settings"
)

// encrypted 包装需要应用层加密的 settings 路由。
// 加密中间件位于鉴权与业务处理之外，握手失败返回明文小 JSON（含 crypto_key_mismatch），
// 握手成功后的业务/权限错误响应统一加密。
func (a *API) encrypted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.Crypto == nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"应用层加密服务不可用","code":"crypto_unavailable"}`))
			return
		}
		a.Crypto.Protect(next).ServeHTTP(w, r)
	})
}

// cryptoParams 返回当前进程的公开加密参数，供前端协商临时会话密钥。
func (a *API) cryptoParams(w http.ResponseWriter, r *http.Request) {
	if a.Crypto == nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"应用层加密服务不可用","code":"crypto_unavailable"}`))
		return
	}
	writeJSON(w, http.StatusOK, a.Crypto.Params())
}

func (a *API) settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"config":   a.Cfg.AsMap(),
		"readOnly": true,
		"note":     "运行期配置只读；修改请编辑 config.json 或环境变量后重启。全局集成配置请使用 /api/v1/settings/runtime。",
	})
}

// runtimeSettingsRequest 是 PUT /api/v1/settings/runtime 的请求体。
// 非敏感字段用指针区分省略与显式清空；敏感字段留空不覆盖已保存明文，需显式清除标记。
type runtimeSettingsRequest struct {
	AmapJSAPIKey            string `json:"amapJsApiKey"`
	AmapSecurityJSCode      string `json:"amapSecurityJsCode"`
	ClearAmapJSAPIKey       bool   `json:"clearAmapJsApiKey"`
	ClearAmapSecurityJSCode bool   `json:"clearAmapSecurityJsCode"`

	S3Endpoint             *string `json:"s3Endpoint"`
	S3Region               *string `json:"s3Region"`
	S3Bucket               *string `json:"s3Bucket"`
	S3AccessKeyID          string  `json:"s3AccessKeyId"`
	S3SecretAccessKey      string  `json:"s3SecretAccessKey"`
	S3PathPrefix           *string `json:"s3PathPrefix"`
	S3PublicBaseURL        *string `json:"s3PublicBaseUrl"`
	ClearS3AccessKeyID     bool    `json:"clearS3AccessKeyId"`
	ClearS3SecretAccessKey bool    `json:"clearS3SecretAccessKey"`
}

// getRuntimeSettings 返回全局集成配置的非敏感掩码视图。
func (a *API) getRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	svc := settings.New(a.Store)
	cur, err := svc.Get(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings.View(cur))
}

// updateRuntimeSettings 校验并保存全局集成配置，返回更新后的掩码视图。
func (a *API) updateRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	var req runtimeSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	in := settings.UpdateInput{
		AmapJSAPIKey: req.AmapJSAPIKey, AmapSecurityJSCode: req.AmapSecurityJSCode,
		ClearAmapJSAPIKey: req.ClearAmapJSAPIKey, ClearAmapSecurityJSCode: req.ClearAmapSecurityJSCode,
		S3Endpoint: req.S3Endpoint, S3Region: req.S3Region, S3Bucket: req.S3Bucket,
		S3AccessKeyID: req.S3AccessKeyID, S3SecretAccessKey: req.S3SecretAccessKey,
		S3PathPrefix: req.S3PathPrefix, S3PublicBaseURL: req.S3PublicBaseURL,
		ClearS3AccessKeyID: req.ClearS3AccessKeyID, ClearS3SecretAccessKey: req.ClearS3SecretAccessKey,
	}
	svc := settings.New(a.Store)
	updated, err := svc.Update(r.Context(), in, currentUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings.View(updated))
}

// getAmapSettings 向拥有表单写权限或系统设置写权限的用户返回高德 JS API Key 与安全密钥明文，
// 供管理端表单地图选点弹窗动态加载；只读用户与未登录用户拒绝，明文不写入日志。
func (a *API) getAmapSettings(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p == nil {
		writeError(w, model.ErrUnauthorized)
		return
	}
	if !p.Can(auth.PermFormWrite) && !p.Can(auth.PermFormTemplateWrite) && !p.Can(auth.PermSettingsWrite) {
		writeError(w, model.ErrForbidden)
		return
	}
	svc := settings.New(a.Store)
	cur, err := svc.Get(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	key := strings.TrimSpace(cur.AmapJSAPIKey)
	security := strings.TrimSpace(cur.AmapSecurityJSCode)
	// 两者都未配置时返回空标记，不返回半配置的明文。
	configured := key != "" && security != ""
	if !configured {
		key, security = "", ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":     configured,
		"jsApiKey":       key,
		"securityJsCode": security,
		"jsApiVersion":   "2.0",
	})
}

func (a *API) serverStatus(w http.ResponseWriter, r *http.Request) {
	dbOK := a.Store.Ping(r.Context()) == nil
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"version":   a.appVersion(),
		"buildId":   a.appBuildID(),
		"buildTime": a.BuildTime,
		"startedAt": a.StartedAt.Unix(),
		"uptimeSec": int64(time.Since(a.StartedAt).Seconds()),
		"dbReady":   dbOK,
		"geoReady":  a.Geo != nil && a.Geo.Ready(),
		"geoError":  geoError(a.Geo),
		"adminAddr": a.Cfg.AdminAddr,
		"shortAddr": a.Cfg.ShortAddr,
	})
}

func geoError(g interface{ Err() error }) string {
	if g == nil {
		return ""
	}
	if err := g.Err(); err != nil {
		return err.Error()
	}
	return ""
}
