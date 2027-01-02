package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/apicrypt"
	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/domain"
	"github.com/cobight/CobShortLink/internal/form"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/cobight/CobShortLink/internal/media"
	"github.com/cobight/CobShortLink/internal/shortlink"
	"github.com/cobight/CobShortLink/internal/store"
	"github.com/cobight/CobShortLink/internal/visit"
)

// API 组装管理端监听器（管理 SPA + JSON API）。
type API struct {
	Cfg            *config.Config
	Store          *store.Store
	Auth           *auth.Service
	Domains        *domain.Service
	Links          *shortlink.Service
	Media          *media.Service
	Forms          *form.Service
	FormSecurity   *FormSecurity
	Geo            *geo.Locator
	Extractor      *visit.Extractor
	Crypto         *apicrypt.Server
	Log            *slog.Logger
	Version        string
	BuildID        string
	BuildTime      string
	StartedAt      time.Time
	InsecureNoAuth bool
	SPA            http.Handler
}

// Handler 构建管理端 mux。每个 /api/v1 管理路由都必须声明
// 权限、超管或登录要求；匿名路由仅限登录、探针、ping、
// 不可枚举的媒体预览与显式 a.public 包装的公开表单接口。
func (a *API) Handler() http.Handler {
	if a.Forms == nil && a.Store != nil {
		a.Forms = form.New(a.Store)
	}
	if a.Forms != nil && a.Forms.Links == nil && a.Links != nil {
		a.Forms.SetShortLinkService(a.Links)
	}
	if a.FormSecurity == nil {
		a.FormSecurity = NewFormSecurity(a.Cfg, a.Log)
	}
	if a.Crypto == nil {
		cryptoServer, err := apicrypt.NewServer()
		if err != nil {
			// 临时密钥对生成失败属于极端熵源错误；保留 nil 时加密路由会显式拒绝并返回错误。
			if a.Log != nil {
				a.Log.Error("初始化 settings 接口应用层加密密钥失败", "error", err)
			}
		} else {
			a.Crypto = cryptoServer
		}
	}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Store.Ping(r.Context()); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/v1/ping", a.ping)

	// 认证接口。
	mux.HandleFunc("POST /auth/login", a.login)
	mux.Handle("POST /auth/logout", a.loginRequired(a.logout))
	mux.Handle("GET /auth/me", a.loginRequired(a.me))
	mux.Handle("POST /auth/password", a.loginRequired(a.changePassword))

	// 用户与角色：仅超级管理员。
	mux.Handle("GET /api/v1/users", a.super(a.listUsers))
	mux.Handle("POST /api/v1/users", a.super(a.createUser))
	mux.Handle("PATCH /api/v1/users/{id}", a.super(a.updateUser))
	mux.Handle("POST /api/v1/users/{id}/reset-password", a.super(a.resetPassword))
	mux.Handle("GET /api/v1/roles", a.super(a.listRoles))
	mux.Handle("POST /api/v1/roles", a.super(a.createRole))
	mux.Handle("PATCH /api/v1/roles/{id}", a.super(a.updateRole))
	mux.Handle("DELETE /api/v1/roles/{id}", a.super(a.deleteRole))

	// 域名。
	mux.Handle("GET /api/v1/domains", a.perm(auth.PermDomainRead, a.listDomains))
	mux.Handle("POST /api/v1/domains", a.perm(auth.PermDomainWrite, a.createDomain))
	mux.Handle("PATCH /api/v1/domains/{id}", a.perm(auth.PermDomainWrite, a.updateDomain))
	mux.Handle("DELETE /api/v1/domains/{id}", a.perm(auth.PermDomainWrite, a.deleteDomain))
	mux.Handle("POST /api/v1/domains/{id}/default", a.perm(auth.PermDomainWrite, a.setDefaultDomain))

	// 链接。
	mux.Handle("GET /api/v1/links", a.perm(auth.PermLinkRead, a.listLinks))
	mux.Handle("POST /api/v1/links", a.perm(auth.PermLinkWrite, a.createLink))
	mux.Handle("GET /api/v1/links/check", a.perm(auth.PermLinkRead, a.checkLinkCode))
	mux.Handle("GET /api/v1/links/{id}", a.perm(auth.PermLinkRead, a.getLink))
	mux.Handle("PATCH /api/v1/links/{id}", a.perm(auth.PermLinkWrite, a.updateLink))
	mux.Handle("DELETE /api/v1/links/{id}", a.perm(auth.PermLinkDelete, a.deleteLink))
	mux.Handle("POST /api/v1/links/{id}/status", a.perm(auth.PermLinkWrite, a.setLinkStatus))
	mux.Handle("GET /api/v1/links/{id}/stats", a.perm(auth.PermLinkRead, a.linkStats))
	mux.Handle("GET /api/v1/links/{id}/qrcode", a.perm(auth.PermLinkRead, a.linkQRCode))

	// 链接操作记录。
	mux.Handle("GET /api/v1/link-operations", a.perm(auth.PermLinkAudit, a.listLinkOperations))
	mux.Handle("GET /api/v1/link-operations/{id}", a.perm(auth.PermLinkAudit, a.getLinkOperation))
	mux.Handle("GET /api/v1/link-operations/{id}/csv", a.perm(auth.PermLinkAudit, a.exportLinkOperationCSV))
	mux.Handle("POST /api/v1/link-operations/{id}/restore", a.perm(auth.PermLinkRestore, a.restoreLinkOperation))

	// 媒体。
	mux.Handle("GET /api/v1/media", a.perm(auth.PermMediaRead, a.listMedia))
	mux.Handle("POST /api/v1/media", a.perm(auth.PermMediaWrite, a.uploadMedia))
	mux.Handle("DELETE /api/v1/media/{id}", a.perm(auth.PermMediaDelete, a.deleteMedia))
	mux.Handle("POST /api/v1/media/cleanup", a.perm(auth.PermMediaDelete, a.cleanupMedia))

	// 访问日志。
	mux.Handle("GET /api/v1/visits", a.perm(auth.PermVisitRead, a.listVisits))
	mux.Handle("POST /api/v1/visits/clear", a.perm(auth.PermVisitDelete, a.clearVisits))
	mux.Handle("GET /api/v1/visits/export", a.perm(auth.PermVisitExport, a.exportVisits))

	// 表单模板。
	mux.Handle("GET /api/v1/form-templates", a.perm(auth.PermFormTemplateRead, a.listFormTemplates))
	mux.Handle("POST /api/v1/form-templates", a.perm(auth.PermFormTemplateWrite, a.createFormTemplate))
	mux.Handle("GET /api/v1/form-templates/{id}", a.perm(auth.PermFormTemplateRead, a.getFormTemplate))
	mux.Handle("PATCH /api/v1/form-templates/{id}", a.perm(auth.PermFormTemplateWrite, a.updateFormTemplate))
	mux.Handle("DELETE /api/v1/form-templates/{id}", a.perm(auth.PermFormTemplateWrite, a.deleteFormTemplate))
	mux.Handle("GET /api/v1/form-templates/{id}/versions", a.perm(auth.PermFormTemplateRead, a.listFormTemplateVersions))
	mux.Handle("GET /api/v1/form-templates/{id}/versions/{version}", a.perm(auth.PermFormTemplateRead, a.getFormTemplateVersion))
	mux.Handle("POST /api/v1/form-templates/{id}/versions/{version}/restore", a.perm(auth.PermFormTemplateWrite, a.restoreFormTemplateVersion))

	// 表单。
	mux.Handle("GET /api/v1/forms", a.perm(auth.PermFormRead, a.listForms))
	mux.Handle("POST /api/v1/forms", a.perm(auth.PermFormWrite, a.createForm))
	mux.Handle("GET /api/v1/forms/{id}", a.perm(auth.PermFormRead, a.getForm))
	mux.Handle("GET /api/v1/forms/{id}/qrcode", a.perm(auth.PermFormRead, a.formQRCode))
	mux.Handle("PATCH /api/v1/forms/{id}", a.perm(auth.PermFormWrite, a.updateForm))
	mux.Handle("DELETE /api/v1/forms/{id}", a.perm(auth.PermFormWrite, a.deleteForm))
	mux.Handle("PUT /api/v1/forms/{id}/password", a.perm(auth.PermFormWrite, a.setFormPassword))
	mux.Handle("DELETE /api/v1/forms/{id}/password", a.perm(auth.PermFormWrite, a.clearFormPassword))
	mux.Handle("GET /api/v1/forms/{id}/notification", a.perm(auth.PermFormWrite, a.getFormNotification))
	mux.Handle("PUT /api/v1/forms/{id}/notification", a.perm(auth.PermFormWrite, a.updateFormNotification))
	mux.Handle("POST /api/v1/forms/{id}/notification/test", a.perm(auth.PermFormWrite, a.testFormNotification))
	mux.Handle("GET /api/v1/forms/{id}/submissions", a.perm(auth.PermFormSubmissionRead, a.listFormSubmissions))
	mux.Handle("POST /api/v1/forms/{id}/submissions", a.perm(auth.PermFormWrite, a.createManualFormSubmission))
	mux.Handle("GET /api/v1/forms/{id}/submissions/export.xlsx", a.perm(auth.PermFormSubmissionRead, a.exportFormSubmissionsXLSX))
	mux.Handle("GET /api/v1/forms/{id}/submissions/{sid}", a.perm(auth.PermFormSubmissionRead, a.getFormSubmission))
	mux.Handle("GET /api/v1/forms/{id}/submissions/{sid}/logs", a.perm(auth.PermFormSubmissionRead, a.listFormSubmissionLogs))
	mux.Handle("DELETE /api/v1/forms/{id}/submissions/{sid}", a.perm(auth.PermFormSubmissionDelete, a.deleteFormSubmission))
	mux.Handle("POST /api/v1/forms/{id}/submissions/{sid}/restore", a.perm(auth.PermFormWrite, a.restoreFormSubmission))
	mux.Handle("POST /api/v1/forms/{id}/submissions/{sid}/notification/retry", a.perm(auth.PermFormWrite, a.retryFormSubmissionNotification))

	// 公开表单接口：匿名、不加载 Session，但保留全局 CSRF/同源校验与 no-store。
	mux.Handle("GET /api/v1/public/forms/{publicId}", a.public(a.publicGetForm))
	mux.Handle("POST /api/v1/public/forms/{publicId}/verify-password", a.public(a.publicVerifyPassword))
	mux.Handle("POST /api/v1/public/forms/{publicId}/verify-location", a.public(a.publicVerifyLocation))
	mux.Handle("POST /api/v1/public/forms/{publicId}/submissions", a.public(a.publicCreateSubmission))
	mux.Handle("GET /api/v1/public/forms/{publicId}/submissions/{sid}", a.public(a.publicGetSubmission))
	mux.Handle("PATCH /api/v1/public/forms/{publicId}/submissions/{sid}", a.public(a.publicUpdateSubmission))

	// 其他只读接口与全局集成配置。
	mux.Handle("GET /api/v1/countries", a.loginRequired(a.countries))
	// 公开加密参数：匿名只读，随进程生命周期轮换（重启即更换 keyId）。
	mux.Handle("GET /api/v1/crypto/params", a.public(a.cryptoParams))
	mux.Handle("GET /api/v1/settings", a.perm(auth.PermSettingsRead, a.settings))
	// 敏感 settings 接口强制应用层加密：crypto 中间件在最外层包裹鉴权与业务处理，
	// 使鉴权失败/校验失败等业务错误响应也经过加密。
	mux.Handle("GET /api/v1/settings/runtime", a.encrypted(a.perm(auth.PermSettingsRead, a.getRuntimeSettings)))
	mux.Handle("PUT /api/v1/settings/runtime", a.encrypted(a.perm(auth.PermSettingsWrite, a.updateRuntimeSettings)))
	mux.Handle("GET /api/v1/settings/amap", a.encrypted(a.loginRequired(a.getAmapSettings)))
	mux.Handle("GET /api/v1/server/status", a.perm(auth.PermSettingsRead, a.serverStatus))

	// 仅管理端提供、匿名但不可枚举的媒体预览。
	mux.HandleFunc("GET /_media/{publicID}", a.mediaPreview(false))
	mux.HandleFunc("GET /_media/{publicID}/thumb", a.mediaPreview(true))

	// 未知 API 路径必须返回 JSON，绝不能落到 SPA。
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, errNotFound("接口不存在"))
	})
	mux.HandleFunc("/auth/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, errNotFound("接口不存在"))
	})

	// SPA 回退。
	if a.SPA != nil {
		mux.Handle("/", a.SPA)
	}
	return a.csrf(a.withAdminPath(mux))
}

// isPublicFormSPAPath 报告请求是否命中根路径下的公开填表页面。
func isPublicFormSPAPath(path string) bool {
	return path == "/form" || strings.HasPrefix(path, "/form/")
}

// withAdminPath 将管理端请求限定在配置的一级路径下。
// 例如 adminPath=/admin 时，/admin/api/v1/links 会去前缀后交给内部 mux。
// 探针、根路径 favicon.ico 与公开填表页面 /form/* 允许直接访问根路径：
// 前者供容器健康检查，favicon 供浏览器在任意页面根路径请求图标，
// 公开填表页面是投放给填写者的公开链接（不带 adminPath 前缀）且由同一个 SPA 提供。
func (a *API) withAdminPath(next http.Handler) http.Handler {
	prefix := a.Cfg.AdminPath
	if prefix == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/favicon.ico" {
			next.ServeHTTP(w, r)
			return
		}
		if isPublicFormSPAPath(r.URL.Path) &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead) {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == prefix {
			target := prefix + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		clone.URL.RawPath = ""
		next.ServeHTTP(w, clone)
	})
}

func (a *API) perm(perm string, h http.HandlerFunc) http.Handler {
	var hh http.Handler = h
	hh = a.requirePerm(perm)(hh)
	hh = a.passwordGate(hh)
	return a.withSession(hh)
}

func (a *API) super(h http.HandlerFunc) http.Handler {
	var hh http.Handler = h
	hh = a.requireSuper(hh)
	hh = a.passwordGate(hh)
	return a.withSession(hh)
}

func (a *API) loginRequired(h http.HandlerFunc) http.Handler {
	var hh http.Handler = h
	hh = a.passwordGate(hh)
	return a.withSession(hh)
}

// public 标记显式公开路由：不加载管理端 Session、不要求登录或权限。
// 公开路由仍经过全局 CSRF/同源校验与 withAdminPath 前缀处理。
func (a *API) public(h http.HandlerFunc) http.Handler {
	return h
}
