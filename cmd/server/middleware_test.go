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
