package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/auth"
	"github.com/cobight/CobShortLink/internal/config"
)

// newCSRFTestServer 构建只启用 CSRF 中间件的测试服务。
func newCSRFTestServer(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()
	a := &API{Cfg: cfg}
	h := a.csrf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// csrfRequest 构造一个 POST 请求，可选设置 Origin 与 CSRF 标记头。
func csrfRequest(t *testing.T, srv *httptest.Server, origin string, withHeader bool) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/auth/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if withHeader {
		req.Header.Set("X-Requested-With", "fetch")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req
}

func doCSRF(t *testing.T, req *http.Request) *http.Response {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// TestCSRFAllowsSameOrigin 验证同源请求可通过校验。
func TestCSRFAllowsSameOrigin(t *testing.T) {
	srv := newCSRFTestServer(t, config.Default())
	resp := doCSRF(t, csrfRequest(t, srv, srv.URL, true))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("同源请求被拒绝: %d", resp.StatusCode)
	}
}

// TestCSRFAllowsRefererFallback 验证缺少 Origin 时回退校验 Referer。
func TestCSRFAllowsRefererFallback(t *testing.T) {
	srv := newCSRFTestServer(t, config.Default())
	req := csrfRequest(t, srv, "", true)
	req.Header.Set("Referer", srv.URL+"/admin/")
	resp := doCSRF(t, req)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Referer 同源请求被拒绝: %d", resp.StatusCode)
	}
}

// TestCSRFRejectsUntrusted 验证跨源、缺来源、协议不一致与缺标记头都会被拒绝。
func TestCSRFRejectsUntrusted(t *testing.T) {
	srv := newCSRFTestServer(t, config.Default())
	cases := []struct {
		name   string
		origin string
		header bool
	}{
		{"跨源 Origin", "http://evil.example", true},
		{"缺少 Origin/Referer", "", true},
		{"协议不一致", "https://" + srv.URL[7:], true},
		{"缺少 CSRF 标记头", srv.URL, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doCSRF(t, csrfRequest(t, srv, tc.origin, tc.header))
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s: status=%d want=%d", tc.name, resp.StatusCode, http.StatusForbidden)
			}
		})
	}
}

// TestCSRFTrustedProxyHeaders 验证信任代理时按 X-Forwarded-* 判断同源。
func TestCSRFTrustedProxyHeaders(t *testing.T) {
	cfg := config.Default()
	cfg.TrustProxy = true
	srv := newCSRFTestServer(t, cfg)
	req := csrfRequest(t, srv, "https://admin.example.com", true)
	req.Header.Set("X-Forwarded-Host", "admin.example.com")
	req.Header.Set("X-Forwarded-Proto", "https")
	if resp := doCSRF(t, req); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("可信代理请求被拒绝: %d", resp.StatusCode)
	}

	// 关闭信任代理后，必须按直连 Host 判断，转发头不能放行。
	cfg.TrustProxy = false
	srv2 := newCSRFTestServer(t, cfg)
	req2 := csrfRequest(t, srv2, "https://admin.example.com", true)
	req2.Header.Set("X-Forwarded-Host", "admin.example.com")
	req2.Header.Set("X-Forwarded-Proto", "https")
	if resp := doCSRF(t, req2); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("关闭信任代理后转发头不应放行: %d", resp.StatusCode)
	}
}

// TestSessionCookieSecure 验证 Secure 标记按请求协议或显式配置决定。
func TestSessionCookieSecure(t *testing.T) {
	cfg := config.Default()
	a := &API{Cfg: cfg, Auth: &auth.Service{TTL: time.Hour}}

	cookieSecure := func(t *testing.T, https bool) bool {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://example.com/auth/login", nil)
		if https {
			req.Header.Set("X-Forwarded-Proto", "https")
		}
		rec := httptest.NewRecorder()
		a.setSessionCookie(rec, req, "token")
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("cookie 数量=%d", len(cookies))
		}
		return cookies[0].Secure
	}

	if cookieSecure(t, false) {
		t.Fatal("HTTP 请求不应带 Secure")
	}
	if !cookieSecure(t, true) {
		t.Fatal("HTTPS 请求应带 Secure")
	}

	off := false
	cfg.CookieSecure = &off
	if cookieSecure(t, true) {
		t.Fatal("显式关闭后不应带 Secure")
	}
	on := true
	cfg.CookieSecure = &on
	if !cookieSecure(t, false) {
		t.Fatal("显式开启后应带 Secure")
	}
}
