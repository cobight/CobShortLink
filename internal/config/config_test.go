package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPrecedence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"adminAddr":":9999","sessionTTLHours":10}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COB_SHORT_LINK_ADMIN_ADDR", ":7777")
	cfg, err := Load([]string{"cob-short-link", "--config", path, "--data-dir", dir})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminAddr != ":7777" {
		t.Fatalf("env should override file: %s", cfg.AdminAddr)
	}
	if cfg.SessionTTLHours != 10 {
		t.Fatalf("file should override default: %d", cfg.SessionTTLHours)
	}
	if cfg.ShortAddr != Default().ShortAddr {
		t.Fatalf("missing key should keep default: %s", cfg.ShortAddr)
	}
	cfg2, err := Load([]string{"cob-short-link", "--config", path, "--data-dir", dir, "--admin-addr", ":6666"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.AdminAddr != ":6666" {
		t.Fatalf("flag should override env: %s", cfg2.AdminAddr)
	}
	cfg3, err := Load([]string{"cob-short-link", "--config=" + path, "--data-dir=" + dir, "--admin-addr=:5555"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg3.ConfigPath != path || cfg3.DataDir != dir || cfg3.AdminAddr != ":5555" {
		t.Fatalf("equals flags not parsed: %+v", cfg3)
	}
}

func TestSecureCookiesExplicit(t *testing.T) {
	cfg := Default()
	if cfg.SecureCookies() {
		t.Fatal("未显式配置时不应强制 Secure")
	}
	f := false
	cfg.CookieSecure = &f
	if cfg.SecureCookies() {
		t.Fatal("显式关闭时应生效")
	}
	tr := true
	cfg.CookieSecure = &tr
	if !cfg.SecureCookies() {
		t.Fatal("显式开启时应生效")
	}
}

func TestNormalizeAdminPath(t *testing.T) {
	ok := map[string]string{
		"":                       "",
		"/":                      "",
		"admin":                  "/admin",
		"/cob_short_link_admin/": "/cob_short_link_admin",
		"/v1-admin_test":         "/v1-admin_test",
	}
	for input, want := range ok {
		got, err := NormalizeAdminPath(input)
		if err != nil || got != want {
			t.Fatalf("normalize %q = %q err=%v, want %q", input, got, err, want)
		}
	}
	bad := []string{"/a/b", "/api", "/auth", "/_media", "/healthz", "/form", "/a b", "/a?b", strings.Repeat("a", 80)}
	for _, input := range bad {
		if _, err := NormalizeAdminPath(input); err == nil {
			t.Fatalf("%q should be rejected", input)
		}
	}
}

func TestPaths(t *testing.T) {
	cfg := Default()
	cfg.DataDir = "data"
	if cfg.DBPath() != filepath.Join("data", "cob-short-link.db") {
		t.Fatalf("db path: %s", cfg.DBPath())
	}
	if cfg.MediaPath() != filepath.Join("data", "pic") {
		t.Fatalf("media path: %s", cfg.MediaPath())
	}
}

// TestValidateUploadBounds 验证上传大小与缩略图宽度有明确上限，
// 避免错误配置导致超大请求或内存占用。
func TestFormSecurityConfigDefaultsAndValidation(t *testing.T) {
	cfg := Default()
	if cfg.FormAccessTTLMinutes != 120 || cfg.FormVerifyMaxAttempts != 10 || cfg.FormVerifyWindowMinutes != 5 ||
		cfg.FormSubmitMaxAttempts != 30 || cfg.FormSubmitWindowMinutes != 1 {
		t.Fatalf("表单默认配置异常: %+v", cfg)
	}
	t.Setenv("COB_SHORT_LINK_FORM_SIGNING_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("COB_SHORT_LINK_FORM_ACCESS_TTL_MINUTES", "60")
	t.Setenv("COB_SHORT_LINK_FORM_VERIFY_MAX_ATTEMPTS", "7")
	t.Setenv("COB_SHORT_LINK_FORM_VERIFY_WINDOW_MINUTES", "3")
	t.Setenv("COB_SHORT_LINK_FORM_SUBMIT_MAX_ATTEMPTS", "12")
	t.Setenv("COB_SHORT_LINK_FORM_SUBMIT_WINDOW_MINUTES", "2")
	loaded, err := Load([]string{"cob-short-link", "--config", filepath.Join(t.TempDir(), "missing.json")})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.FormSigningKey != "0123456789abcdef0123456789abcdef" || loaded.FormAccessTTLMinutes != 60 ||
		loaded.FormVerifyMaxAttempts != 7 || loaded.FormVerifyWindowMinutes != 3 ||
		loaded.FormSubmitMaxAttempts != 12 || loaded.FormSubmitWindowMinutes != 2 {
		t.Fatalf("表单环境变量配置未生效: %+v", loaded)
	}
	badCases := []func(*Config){
		func(c *Config) { c.FormSigningKey = "short" },
		func(c *Config) { c.FormAccessTTLMinutes = 0 },
		func(c *Config) { c.FormAccessTTLMinutes = 1441 },
		func(c *Config) { c.FormVerifyMaxAttempts = 0 },
		func(c *Config) { c.FormVerifyWindowMinutes = 0 },
		func(c *Config) { c.FormSubmitMaxAttempts = 0 },
		func(c *Config) { c.FormSubmitWindowMinutes = 0 },
	}
	for _, mutate := range badCases {
		c := Default()
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Fatalf("非法表单配置应被拒绝: %+v", c)
		}
	}
}

func TestPublicBaseURLConfig(t *testing.T) {
	cfg := Default()
	if cfg.PublicBaseURL != "" {
		t.Fatalf("默认 publicBaseURL 应为空: %q", cfg.PublicBaseURL)
	}
	t.Setenv("COB_SHORT_LINK_PUBLIC_BASE_URL", " https://Admin.Example.com/prefix/ ")
	loaded, err := Load([]string{"cob-short-link", "--config", filepath.Join(t.TempDir(), "missing.json")})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PublicBaseURL != "https://Admin.Example.com/prefix" {
		t.Fatalf("publicBaseURL 环境变量规范化异常: %q", loaded.PublicBaseURL)
	}
	cases := map[string]string{
		"":                                     "",
		"https://example.com/":                 "https://example.com",
		"http://example.com:8080/deploy/form/": "http://example.com:8080/deploy/form",
		"https://example.com/a/b":              "https://example.com/a/b",
	}
	for input, want := range cases {
		got, err := NormalizePublicBaseURL(input)
		if err != nil || got != want {
			t.Fatalf("NormalizePublicBaseURL(%q)=%q err=%v want=%q", input, got, err, want)
		}
	}
	badCases := []string{
		"ftp://example.com", "example.com", "https://", "https://example.com/?a=1",
		"https://example.com/#x", "https://user:pass@example.com", "https://example.com/a b",
	}
	for _, input := range badCases {
		if _, err := NormalizePublicBaseURL(input); err == nil {
			t.Fatalf("非法 publicBaseURL 应被拒绝: %q", input)
		}
	}
}

func TestValidateUploadBounds(t *testing.T) {
	cfg := Default()
	cfg.MaxUploadMB = 101
	if err := cfg.Validate(); err == nil {
		t.Fatal("maxUploadMB 超过 100 应被拒绝")
	}
	cfg = Default()
	cfg.ThumbWidth = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("thumbWidth 小于 16 应被拒绝")
	}
	cfg = Default()
	cfg.ThumbWidth = 2049
	if err := cfg.Validate(); err == nil {
		t.Fatal("thumbWidth 超过 2048 应被拒绝")
	}
	cfg = Default()
	cfg.UploadLimitPerHour = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("uploadLimitPerHour 小于 0 应被拒绝")
	}
	cfg = Default()
	cfg.MediaSigningKey = "short"
	if err := cfg.Validate(); err == nil {
		t.Fatal("mediaSigningKey 过短应被拒绝")
	}
}
