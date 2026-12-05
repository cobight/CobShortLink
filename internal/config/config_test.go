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

func TestSecureCookiesAuto(t *testing.T) {
	cfg := Default()
	cfg.AdminBaseURL = "https://admin.example.com"
	if !cfg.SecureCookies() {
		t.Fatal("https adminBaseURL should enable Secure")
	}
	cfg.AdminBaseURL = "http://localhost:8080"
	if cfg.SecureCookies() {
		t.Fatal("http should not enable Secure")
	}
	f := true
	cfg.CookieSecure = &f
	if !cfg.SecureCookies() {
		t.Fatal("explicit setting should win")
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
	bad := []string{"/a/b", "/api", "/auth", "/_media", "/healthz", "/a b", "/a?b", strings.Repeat("a", 80)}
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
