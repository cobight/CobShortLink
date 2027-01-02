package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testMasterKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", testMasterKey)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", "")
	t.Setenv("COB_SHORT_LINK_ADMIN_PATH", "")
	// 显式清空 ADMIN_PATH 应报错，这里移除环境变量以使用默认值。
	if err := os.Unsetenv("COB_SHORT_LINK_ADMIN_PATH"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadPrecedence(t *testing.T) {
	setRequiredEnv(t)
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
	if cfg.AdminPath != "/admin" {
		t.Fatalf("adminPath 默认值应为 /admin: %s", cfg.AdminPath)
	}
	if cfg.Keyring == nil || cfg.Keyring.CurrentKeyID() == "" {
		t.Fatal("合法主密钥应构建密钥环")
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
		"/admin":                 "/admin",
		"/cob_short_link_admin/": "/cob_short_link_admin",
		"/v1-admin_test":         "/v1-admin_test",
	}
	for input, want := range ok {
		got, err := NormalizeAdminPath(input)
		if err != nil || got != want {
			t.Fatalf("normalize %q = %q err=%v, want %q", input, got, err, want)
		}
	}
	bad := []string{"", " ", "/", "admin", "/a/b", "/api", "/auth", "/_media", "/healthz", "/form", "/a b", " /admin", "/admin ", "/a?b", strings.Repeat("a", 80)}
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

// TestFormSecurityConfigDefaultsAndValidation 验证上传大小与缩略图宽度有明确上限，
// 避免错误配置导致超大请求或内存占用。
func TestFormSecurityConfigDefaultsAndValidation(t *testing.T) {
	cfg := Default()
	if cfg.FormAccessTTLMinutes != 120 || cfg.FormVerifyMaxAttempts != 10 || cfg.FormVerifyWindowMinutes != 5 ||
		cfg.FormSubmitMaxAttempts != 30 || cfg.FormSubmitWindowMinutes != 1 {
		t.Fatalf("表单默认配置异常: %+v", cfg)
	}
	setRequiredEnv(t)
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
		c.MasterKey = testMasterKey
		c.InitAdminUsername = "admin"
		c.InitAdminPassword = "devpassword123"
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
	setRequiredEnv(t)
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
	base := func() *Config {
		c := Default()
		c.MasterKey = testMasterKey
		c.InitAdminUsername = "admin"
		c.InitAdminPassword = "devpassword123"
		return c
	}
	cfg := base()
	cfg.MaxUploadMB = 101
	if err := cfg.Validate(); err == nil {
		t.Fatal("maxUploadMB 超过 100 应被拒绝")
	}
	cfg = base()
	cfg.ThumbWidth = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("thumbWidth 小于 16 应被拒绝")
	}
	cfg = base()
	cfg.ThumbWidth = 2049
	if err := cfg.Validate(); err == nil {
		t.Fatal("thumbWidth 超过 2048 应被拒绝")
	}
	cfg = base()
	cfg.UploadLimitPerHour = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("uploadLimitPerHour 小于 0 应被拒绝")
	}
	cfg = base()
	cfg.MediaSigningKey = "short"
	if err := cfg.Validate(); err == nil {
		t.Fatal("mediaSigningKey 过短应被拒绝")
	}
}

// TestRequiredStartupEnvValidation 验证必填环境变量缺失/非法时拒绝启动并汇总清晰错误。
func TestRequiredStartupEnvValidation(t *testing.T) {
	dir := t.TempDir()
	missingConfig := filepath.Join(dir, "missing.json")

	// 齐全时可通过，并保留默认 adminPath=/admin。
	setRequiredEnv(t)
	loaded, err := Load([]string{"cob-short-link", "--config", missingConfig})
	if err != nil {
		t.Fatalf("必填环境变量齐全时应通过: %v", err)
	}
	if loaded.AdminPath != "/admin" || loaded.Keyring == nil {
		t.Fatalf("默认配置异常: adminPath=%q keyring=%v", loaded.AdminPath, loaded.Keyring)
	}

	// 主密钥不再必填：缺失时允许通过 config.Load，由启动阶段自动生成并写入 config.json。
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", "")
	noKey, err := Load([]string{"cob-short-link", "--config", missingConfig})
	if err != nil {
		t.Fatalf("缺失主密钥不应在配置加载阶段拒绝启动: %v", err)
	}
	if noKey.MasterKey != "" || noKey.Keyring != nil {
		t.Fatalf("缺失主密钥时应等待启动阶段生成: masterKey=%q keyring=%v", noKey.MasterKey, noKey.Keyring)
	}

	// 初始超管用户名/密码与 adminPath 仍为必填，应一次性汇总三项。
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", "")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "")
	t.Setenv("COB_SHORT_LINK_ADMIN_PATH", "")
	_, err = Load([]string{"cob-short-link", "--config", missingConfig})
	if err == nil {
		t.Fatal("缺少必填环境变量时应拒绝启动")
	}
	msg := err.Error()
	for _, want := range []string{
		"COB_SHORT_LINK_INIT_ADMIN_USERNAME",
		"COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "COB_SHORT_LINK_ADMIN_PATH",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误信息应包含 %s: %s", want, msg)
		}
	}
	if strings.Contains(msg, "缺少必填环境变量 COB_SHORT_LINK_MASTER_KEY") {
		t.Fatalf("主密钥不应再作为必填环境变量校验: %s", msg)
	}

	// 非法主密钥：格式错误、长度错误、不合法 previous、且不回显密钥内容。
	badKeys := []string{"not-a-valid-key-secret", "QUJD", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"}
	for _, key := range badKeys {
		setRequiredEnv(t)
		t.Setenv("COB_SHORT_LINK_MASTER_KEY", key)
		_, err := Load([]string{"cob-short-link", "--config", missingConfig})
		if err == nil || !strings.Contains(err.Error(), "COB_SHORT_LINK_MASTER_KEY") {
			t.Fatalf("非法主密钥 %q 应拒绝并提示环境变量: %v", key, err)
		}
		if strings.Contains(err.Error(), key) {
			t.Fatalf("错误信息不应回显主密钥: %v", err)
		}
	}
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", "bad-previous")
	_, err = Load([]string{"cob-short-link", "--config", missingConfig})
	if err == nil || !strings.Contains(err.Error(), "COB_SHORT_LINK_MASTER_KEY_PREVIOUS") {
		t.Fatalf("非法旧主密钥应拒绝: %v", err)
	}

	// 64 位 hex 主密钥可用。
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", strings.Repeat("ab", 32))
	if _, err := Load([]string{"cob-short-link", "--config", missingConfig}); err != nil {
		t.Fatalf("合法 hex 主密钥应通过: %v", err)
	}

	// 缺少用户名 / 密码 / 弱密码。
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "")
	_, err = Load([]string{"cob-short-link", "--config", missingConfig})
	if err == nil || !strings.Contains(err.Error(), "COB_SHORT_LINK_INIT_ADMIN_USERNAME") {
		t.Fatalf("缺少超管用户名应拒绝: %v", err)
	}
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "")
	_, err = Load([]string{"cob-short-link", "--config", missingConfig})
	if err == nil || !strings.Contains(err.Error(), "COB_SHORT_LINK_INIT_ADMIN_PASSWORD") {
		t.Fatalf("缺少超管密码应拒绝: %v", err)
	}
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "short")
	_, err = Load([]string{"cob-short-link", "--config", missingConfig})
	if err == nil || !strings.Contains(err.Error(), "密码策略") {
		t.Fatalf("弱密码应拒绝: %v", err)
	}
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "admin")
	_, err = Load([]string{"cob-short-link", "--config", missingConfig})
	if err == nil {
		t.Fatal("密码与用户名相同应拒绝")
	}
	// 非法用户名格式（含空格等）。
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "bad user")
	if _, err := Load([]string{"cob-short-link", "--config", missingConfig}); err == nil {
		t.Fatal("非法超管用户名格式应拒绝")
	}

	// adminPath 显式空值、空白、缺少前导 /、保留路径均拒绝。
	for _, path := range []string{"", "  ", "admin", "/", "/api", "/a b"} {
		setRequiredEnv(t)
		t.Setenv("COB_SHORT_LINK_ADMIN_PATH", path)
		_, err := Load([]string{"cob-short-link", "--config", missingConfig})
		if err == nil {
			t.Fatalf("非法 adminPath %q 应拒绝启动", path)
		}
	}
	// 环境变量优先于配置文件；flag 优先于环境变量。
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"adminPath":"/from-file"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	setRequiredEnv(t)
	t.Setenv("COB_SHORT_LINK_ADMIN_PATH", "/from-env")
	c1, err := Load([]string{"cob-short-link", "--config", cfgPath})
	if err != nil || c1.AdminPath != "/from-env" {
		t.Fatalf("环境变量应覆盖配置文件 adminPath: %v %+v", err, c1)
	}
	c2, err := Load([]string{"cob-short-link", "--config", cfgPath, "--admin-path", "/from-flag"})
	if err != nil || c2.AdminPath != "/from-flag" {
		t.Fatalf("flag 应覆盖环境变量 adminPath: %v %+v", err, c2)
	}
	// 配置文件中的显式空 adminPath 也拒绝启动。
	if err := os.WriteFile(cfgPath, []byte(`{"adminPath":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	setRequiredEnv(t)
	if _, err := Load([]string{"cob-short-link", "--config", cfgPath}); err == nil {
		t.Fatal("配置文件显式空 adminPath 应拒绝启动")
	}
}
