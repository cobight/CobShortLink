package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/assets"
	"github.com/cobight/CobShortLink/defaults"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

// Ensure 在启动任何监听器之前准备挂载卷。该操作是幂等的：
// 创建目录、从内嵌模板初始化缺失或空配置、合并缺失键，
// 并释放 geo 地址库。
func Ensure(cfg *config.Config, log *slog.Logger) error {
	dirs := []struct {
		path string
		mode os.FileMode
	}{
		{filepath.Dir(cfg.ConfigPath), 0o755},
		{cfg.DataDir, 0o755},
		{cfg.MediaPath(), 0o755},
		{filepath.Join(cfg.DataDir, "geo"), 0o755},
		{filepath.Join(cfg.DataDir, "tmp"), 0o755},
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d.path, d.mode); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w（请检查卷挂载与 UID/GID）", d.path, err)
		}
	}
	if err := ensureConfig(cfg, log); err != nil {
		return err
	}
	for _, dir := range []string{cfg.DataDir, cfg.MediaPath(), filepath.Join(cfg.DataDir, "tmp")} {
		if err := checkWritable(dir); err != nil {
			return err
		}
	}
	if err := ensureGeo(cfg, log); err != nil {
		return err
	}
	return nil
}

func ensureConfig(cfg *config.Config, log *slog.Logger) error {
	path := cfg.ConfigPath
	if boolEnv("COB_SHORT_LINK_RESET_CONFIG") {
		if _, err := os.Stat(path); err == nil {
			backup := path + ".reset-" + time.Now().Format("20060102150405")
			if err := os.Rename(path, backup); err != nil {
				return fmt.Errorf("重置配置时备份失败: %w", err)
			}
			log.Warn("已按 COB_SHORT_LINK_RESET_CONFIG 备份旧配置", "backup", backup)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("读取配置 %s 失败: %w", path, err)
	}
	if errors.Is(err, os.ErrNotExist) || len(bytes.TrimSpace(data)) == 0 {
		if err := writeAtomic(path, defaults.ConfigJSON()); err != nil {
			return fmt.Errorf("初始化配置 %s 失败: %w（请检查卷挂载与 UID/GID）", path, err)
		}
		log.Info("已从内置模板初始化配置", "path", path)
		return nil
	}

	var existing map[string]json.RawMessage
	if err := json.Unmarshal(data, &existing); err != nil {
		return fmt.Errorf("配置文件 %s 不是合法 JSON，已拒绝启动（备份后设置 COB_SHORT_LINK_RESET_CONFIG=1 可重建）: %w", path, err)
	}
	var template map[string]json.RawMessage
	if err := json.Unmarshal(defaults.ConfigJSON(), &template); err != nil {
		return fmt.Errorf("内置配置模板损坏: %w", err)
	}
	changed := false
	for k, v := range template {
		if _, ok := existing[k]; !ok {
			existing[k] = v
			changed = true
		}
	}
	if !changed {
		return nil
	}
	merged, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return err
	}
	merged = append(merged, '\n')
	backup := path + ".bak-" + time.Now().Format("20060102150405")
	if err := os.WriteFile(backup, data, 0o644); err != nil {
		return fmt.Errorf("备份配置失败: %w", err)
	}
	if err := writeAtomic(path, merged); err != nil {
		return fmt.Errorf("补全配置失败: %w", err)
	}
	log.Info("配置缺少新增键，已补全并备份", "path", path, "backup", backup)
	return nil
}

func ensureGeo(cfg *config.Config, log *slog.Logger) error {
	target := cfg.GeoV4Abs()
	if target == "" {
		return nil
	}
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		if len(assets.GeoV4()) == 0 {
			log.Warn("未内置 IP 地址库，国家识别将降级", "path", target)
			return nil
		}
		if err := writeAtomic(target, assets.GeoV4()); err != nil {
			return fmt.Errorf("释放 IP 地址库失败: %w", err)
		}
		log.Info("已释放 IP 地址库", "path", target)
	}
	if !verifyGeo(target) {
		log.Warn("IP 地址库校验失败，国家识别将降级到 unknownCountryPolicy", "path", target, "ready", false)
	}
	return nil
}

func verifyGeo(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return xdb.Verify(f) == nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return fmt.Errorf("目录 %s 不可写: %w（请检查卷挂载与 UID/GID）", dir, err)
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}

func boolEnv(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// GeoReady 报告 cfg 指定路径的地址库能否加载。
func GeoReady(cfg *config.Config) bool {
	loc := geo.Open(cfg.GeoV4Abs(), cfg.GeoV6Abs())
	defer loc.Close()
	return loc.Ready()
}
