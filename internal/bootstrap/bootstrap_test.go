package bootstrap

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/config"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestEnsureEmptyVolume(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.ConfigPath = filepath.Join(dir, "config", "config.json")
	if err := Ensure(cfg, testLogger()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfg.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m["shortAddr"] != ":8081" {
		t.Fatalf("template missing shortAddr: %v", m)
	}
	for _, path := range []string{cfg.DataDir, cfg.MediaPath(), filepath.Join(cfg.DataDir, "geo"), filepath.Join(cfg.DataDir, "tmp")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing dir %s: %v", path, err)
		}
	}
	// 第二次执行必须保持幂等。
	if err := Ensure(cfg, testLogger()); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureRecoversEmptyFile(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.ConfigPath = filepath.Join(dir, "config", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.ConfigPath, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(cfg, testLogger()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(cfg.ConfigPath)
	if !strings.Contains(string(data), "adminAddr") {
		t.Fatal("empty config should be re-seeded")
	}
}

func TestEnsureMergesMissingKeys(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.ConfigPath = filepath.Join(dir, "config", "config.json")
	_ = os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755)
	_ = os.WriteFile(cfg.ConfigPath, []byte(`{"adminAddr":":9999"}`), 0o644)
	if err := Ensure(cfg, testLogger()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(cfg.ConfigPath)
	if !strings.Contains(string(data), "shortAddr") || !strings.Contains(string(data), ":9999") {
		t.Fatalf("merge failed: %s", data)
	}
	backups, _ := filepath.Glob(cfg.ConfigPath + ".bak-*")
	if len(backups) != 1 {
		t.Fatalf("expected one backup, got %v", backups)
	}
}

func TestEnsureRejectsBadJSON(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.ConfigPath = filepath.Join(dir, "config", "config.json")
	_ = os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755)
	broken := []byte("{ not json")
	_ = os.WriteFile(cfg.ConfigPath, broken, 0o644)
	if err := Ensure(cfg, testLogger()); err == nil {
		t.Fatal("bad JSON should refuse to start")
	}
	data, _ := os.ReadFile(cfg.ConfigPath)
	if string(data) != string(broken) {
		t.Fatal("bad config must not be overwritten")
	}
}
