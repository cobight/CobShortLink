package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAccessLogSkipsHealthPaths 验证健康检查请求不写访问日志，
// 普通请求仍然记录。
func TestAccessLogSkipsHealthPaths(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	handler := withAccessLog(log, serviceAdminWeb, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), nil)

	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s 状态码=%d", path, rec.Code)
		}
		if buf.Len() != 0 {
			t.Fatalf("%s 不应写入访问日志: %s", path, buf.String())
		}
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/links", nil))
	if !strings.Contains(buf.String(), "http_request") {
		t.Fatalf("普通请求应写入访问日志: %s", buf.String())
	}
	if !strings.Contains(buf.String(), "service="+serviceAdminWeb) {
		t.Fatalf("访问日志缺少管理端标识: %s", buf.String())
	}
}

// TestSecurityHeadersAllowsSelfGeolocation 验证安全响应头保留相机/麦克风/支付禁用，
// 同时仅允许同源页面使用定位能力。
func TestSecurityHeadersAllowsSelfGeolocation(t *testing.T) {
	rec := httptest.NewRecorder()
	handler := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/form/demo", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("状态码=%d", rec.Code)
	}
	if got := rec.Header().Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=(self), payment=()" {
		t.Fatalf("Permissions-Policy=%q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options=%q", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options=%q", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy=%q", got)
	}
}

// TestAccessLogServiceField 验证短链端日志带有独立的 service 字段。
func TestAccessLogServiceField(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	handler := withAccessLog(log, serviceShortLink, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusFound)
	}), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/abc", nil))
	if !strings.Contains(buf.String(), "service="+serviceShortLink) {
		t.Fatalf("访问日志缺少短链端标识: %s", buf.String())
	}
}
