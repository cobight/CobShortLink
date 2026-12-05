package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/model"
)

const cookieName = "cob_short_link_sid"

type ctxKey struct{}

func (a *API) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var principal *auth.Principal
		token := ""
		if c, err := r.Cookie(cookieName); err == nil {
			token = c.Value
		}
		if token != "" {
			p, err := a.Auth.Principal(r.Context(), token)
			if err == nil {
				principal = p
			}
		}
		if principal == nil && a.InsecureNoAuth {
			if u, err := a.Auth.SuperUser(r.Context()); err == nil {
				principal = &auth.Principal{User: u, Session: &model.Session{TokenHash: "insecure"}}
			}
		}
		if principal == nil {
			writeError(w, model.ErrUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func principalFrom(r *http.Request) *auth.Principal {
	p, _ := r.Context().Value(ctxKey{}).(*auth.Principal)
	return p
}

func (a *API) requirePerm(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := principalFrom(r)
			if p == nil {
				writeError(w, model.ErrUnauthorized)
				return
			}
			if !p.Can(perm) {
				writeError(w, model.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (a *API) requireSuper(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if p == nil {
			writeError(w, model.ErrUnauthorized)
			return
		}
		if !p.IsSuper() {
			writeError(w, model.ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// passwordGate 在用户被标记为 must_change_password 时，
// 除 me/password/logout 外拦截所有接口。
func (a *API) passwordGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if p != nil && p.User.MustChangePassword {
			switch r.URL.Path {
			case "/auth/me", "/auth/password", "/auth/logout":
			default:
				writeError(w, model.ErrPasswordRequired)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     a.Cfg.CookiePath(),
		HttpOnly: true,
		Secure:   a.secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(a.Auth.TTL.Seconds()),
	})
}

func (a *API) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     a.Cfg.CookiePath(),
		HttpOnly: true,
		Secure:   a.secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// secureCookie 报告当前请求是否应给会话 Cookie 加 Secure 标记。
// 显式配置优先；否则按直连 TLS 或可信代理的 X-Forwarded-Proto 判断。
func (a *API) secureCookie(r *http.Request) bool {
	if a.Cfg.CookieSecure != nil {
		return *a.Cfg.CookieSecure
	}
	return a.requestScheme(r) == "https"
}

// requestScheme 返回浏览器实际使用的协议；信任代理时读取 X-Forwarded-Proto。
func (a *API) requestScheme(r *http.Request) string {
	if a.Cfg.TrustProxy {
		if v := r.Header.Get("X-Forwarded-Proto"); v != "" {
			s := strings.ToLower(strings.TrimSpace(strings.Split(v, ",")[0]))
			if s == "http" || s == "https" {
				return s
			}
		}
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// csrf 对所有改变状态的请求强制要求 fetch 标记头，
// 并校验同源 Origin/Referer。跨站 HTML 表单无法设置自定义头。
func (a *API) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Requested-With") != "fetch" {
			writeError(w, model.NewError("forbidden", "缺少 CSRF 标记"))
			return
		}
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = r.Referer()
		}
		if origin == "" || !a.sameOrigin(origin, r) {
			writeError(w, model.NewError("forbidden", "请求来源不被信任"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin 校验 Origin/Referer 是否与当前请求同源。
// 不依赖固定域名配置：直连时使用请求自身的 Host 与 TLS，
// 信任代理时采用 X-Forwarded-Proto/X-Forwarded-Host，避免反代改写 Host 后误判。
func (a *API) sameOrigin(origin string, r *http.Request) bool {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return false
	}
	host := r.Host
	if a.Cfg.TrustProxy {
		if v := r.Header.Get("X-Forwarded-Host"); v != "" {
			host = strings.TrimSpace(strings.Split(v, ",")[0])
		}
	}
	return strings.EqualFold(o.Host, host) && strings.EqualFold(o.Scheme, a.requestScheme(r))
}

func parseID(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("ID 不合法")
	}
	return id, nil
}

func queryInt(r *http.Request, key string, def int) int {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func queryInt64(r *http.Request, key string, def int64) int64 {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func randomRequestID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}
