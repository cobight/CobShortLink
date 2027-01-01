package main

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"time"

	"github.com/cobight/CobShortLink/internal/visit"
)

var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// withSecurityHeaders 为所有响应添加低风险的产品级安全加固。
// CSP 仅限制页面嵌套，因此不会破坏 Element Plus 的内联样式。
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(self), payment=()")
		next.ServeHTTP(w, r)
	})
}

func newRequestID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(buf)
}

func withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				slog.Error("请求处理 panic", "error", rec, "stack", string(debug.Stack()), "path", r.URL.Path)
				http.Error(w, "服务器内部错误", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

const (
	// serviceAdminWeb 标识管理端 :8080 的访问日志来源。
	serviceAdminWeb = "adminweb"
	// serviceShortLink 标识短链端 :8081 的访问日志来源。
	serviceShortLink = "shortlink"
)

// isHealthPath 判断是否为健康检查路径。K8s 探针会高频访问，
// 这些请求不写入访问日志，避免挤占正常业务日志。
func isHealthPath(path string) bool {
	return path == "/healthz" || path == "/readyz"
}

// withAccessLog 为每个请求生成请求 ID、记录一行访问日志，并且绝不
// 记录 Cookie 或密码。健康检查请求不记录；service 用于区分管理端与短链端。
func withAccessLog(log *slog.Logger, service string, next http.Handler, extractor *visit.Extractor) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isHealthPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		reqID := r.Header.Get("X-Request-Id")
		if !requestIDRe.MatchString(reqID) {
			reqID = newRequestID()
		}
		w.Header().Set("X-Request-Id", reqID)
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		ip := ""
		if extractor != nil {
			ip = extractor.Extract(r.RemoteAddr, r.Header).IP
		}
		log.Info("http_request",
			"service", service,
			"request_id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"duration_ms", time.Since(start).Milliseconds(),
			"ip", ip,
			"host", r.Host,
		)
	})
}
