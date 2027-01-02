package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/assets"
	"github.com/cobight/CobShortLink/defaults"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/datacrypt"
	"github.com/cobight/CobShortLink/internal/geo"
	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

// Ensure 在启动任何监听器之前准备挂载卷。该操作是幂等的：
// 创建目录、从内嵌模板初始化缺失或空配置、合并缺失键、
// 就绪/生成主密钥并释放 geo 地址库。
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
	if err := ensureMasterKey(cfg, log); err != nil {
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
	var preserved map[string]json.RawMessage
	if boolEnv("COB_SHORT_LINK_RESET_CONFIG") {
		if _, statErr := os.Stat(path); statErr == nil {
			// 重置前尽量保留主密钥与数据库迁移版本，避免已有加密数据无法解密或重复执行迁移。
			if oldDoc, _, exists, err := config.ReadConfigDocument(path); err == nil && exists {
				preserved = map[string]json.RawMessage{}
				for _, key := range []string{config.MasterKeyField, config.MasterKeyPreviousField, config.SchemaVersionField} {
					raw, ok := oldDoc[key]
					if !ok || len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
						continue
					}
					if key == config.MasterKeyField {
						var s string
						if json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s) == "" {
							continue
						}
					}
					preserved[key] = raw
				}
			}
			backup := path + ".reset-" + time.Now().Format("20060102150405")
			if err := os.Rename(path, backup); err != nil {
				return fmt.Errorf("重置配置时备份失败: %w", err)
			}
			log.Warn("已按 COB_SHORT_LINK_RESET_CONFIG 备份旧配置", "backup", backup)
			if len(preserved) > 0 {
				log.Info("重置配置已保留原主密钥与 schemaVersion 字段")
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("重置配置时检查 %s 失败: %w", path, statErr)
		}
	}

	doc, raw, exists, err := config.ReadConfigDocument(path)
	if err != nil {
		return fmt.Errorf("%v（备份后设置 COB_SHORT_LINK_RESET_CONFIG=1 可重建）", err)
	}
	if !exists || len(bytes.TrimSpace(raw)) == 0 {
		var template map[string]json.RawMessage
		if err := json.Unmarshal(defaults.ConfigJSON(), &template); err != nil {
			return fmt.Errorf("内置配置模板损坏: %w", err)
		}
		if !exists || len(doc) == 0 {
			doc = template
		}
		for k, v := range preserved {
			doc[k] = v
		}
		merged, err := config.MarshalConfigDocument(doc)
		if err != nil {
			return err
		}
		if err := config.WriteConfigFileAtomic(path, merged); err != nil {
			return fmt.Errorf("初始化配置 %s 失败: %w（请检查卷挂载与 UID/GID）", path, err)
		}
		if len(preserved) > 0 {
			log.Info("已从内置模板重建配置并保留原主密钥与 schemaVersion", "path", path)
		} else {
			log.Info("已从内置模板初始化配置", "path", path)
		}
		return nil
	}

	var template map[string]json.RawMessage
	if err := json.Unmarshal(defaults.ConfigJSON(), &template); err != nil {
		return fmt.Errorf("内置配置模板损坏: %w", err)
	}
	changed := false
	for k, v := range template {
		if _, ok := doc[k]; !ok {
			doc[k] = v
			changed = true
		}
	}
	if !changed {
		return nil
	}
	merged, err := config.MarshalConfigDocument(doc)
	if err != nil {
		return err
	}
	backup := path + ".bak-" + time.Now().Format("20060102150405")
	if err := config.WriteConfigFileAtomic(backup, raw); err != nil {
		return fmt.Errorf("备份配置失败: %w", err)
	}
	if err := config.WriteConfigFileAtomic(path, merged); err != nil {
		return fmt.Errorf("补全配置失败: %w", err)
	}
	log.Info("配置缺少新增键，已补全并备份", "path", path, "backup", backup)
	return nil
}

// setConfigFields 是写入配置字段的内部入口，便于测试模拟只读配置写回失败。
var setConfigFields = config.SetConfigFields

// ensureMasterKey 准备字段加密主密钥与旧主密钥：
//  1. config.json 已有非空 masterKey 时始终以配置文件为准，环境变量即使不同也只打印告警并忽略，不改写配置；
//  2. config.json 缺失/为空时，优先采用环境变量 COB_SHORT_LINK_MASTER_KEY，否则 crypto/rand 自动生成；
//  3. 采用环境变量或自动生成的主密钥会原子写回 config.json 持久化，以后同样以 config.json 为准；
//  4. masterKeyPrevious 遵循同样规则：config.json 已有值优先，环境变量仅在配置缺失时补充。
//
// 日志只提示差异与备份，不输出任何密钥内容。
func ensureMasterKey(cfg *config.Config, log *slog.Logger) error {
	doc, _, exists, err := config.ReadConfigDocument(cfg.ConfigPath)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("配置文件 %s 不存在，无法准备主密钥", cfg.ConfigPath)
	}
	fileKey, err := documentMasterKey(doc)
	if err != nil {
		return err
	}
	filePrevious, err := documentPreviousMasterKeys(doc)
	if err != nil {
		return err
	}

	envKey := strings.TrimSpace(cfg.EnvMasterKey)
	if envKey == "" {
		envKey = strings.TrimSpace(os.Getenv(datacrypt.EnvMasterKey))
	}
	if envKey == "" && fileKey == "" && strings.TrimSpace(cfg.MasterKey) != "" {
		envKey = strings.TrimSpace(cfg.MasterKey)
	}
	envPrevious := append([]string(nil), cfg.EnvPreviousMasterKeys...)
	if len(envPrevious) == 0 {
		if v := strings.TrimSpace(os.Getenv(datacrypt.EnvPreviousMasterKeys)); v != "" {
			for _, part := range strings.Split(v, ",") {
				if s := strings.TrimSpace(part); s != "" {
					envPrevious = append(envPrevious, s)
				}
			}
		}
	}
	if len(envPrevious) == 0 && len(filePrevious) == 0 && len(cfg.PreviousMasterKeys) > 0 {
		envPrevious = append([]string(nil), cfg.PreviousMasterKeys...)
	}

	key := fileKey
	fromEnv := false
	persistMaster := false
	if key == "" {
		if envKey != "" {
			key = envKey
			fromEnv = true
		} else {
			generated, err := datacrypt.GenerateMasterKey()
			if err != nil {
				return err
			}
			key = generated
		}
		persistMaster = true
	} else if envKey != "" && envKey != fileKey {
		log.Warn("环境变量 COB_SHORT_LINK_MASTER_KEY 与 config.json 的 masterKey 不一致，已忽略环境变量并使用 config.json 的值",
			"path", cfg.ConfigPath)
	}

	previous := filePrevious
	persistPrevious := false
	if len(filePrevious) > 0 {
		if len(envPrevious) > 0 && !previousKeysEqual(filePrevious, envPrevious) {
			log.Warn("环境变量 COB_SHORT_LINK_MASTER_KEY_PREVIOUS 与 config.json 的 masterKeyPrevious 不一致，已忽略环境变量并使用 config.json 的值",
				"path", cfg.ConfigPath)
		}
	} else if len(envPrevious) > 0 {
		previous = envPrevious
		// 配置文件已有主密钥时不再改写 config.json；仅在本次启动使用环境变量补充旧密钥。
		if fileKey == "" {
			persistPrevious = true
		} else {
			log.Info("config.json 未配置 masterKeyPrevious，本次启动使用环境变量提供的旧主密钥补充（未改写配置文件）", "path", cfg.ConfigPath)
		}
	}

	ring, err := datacrypt.NewKeyring(key, previous)
	if err != nil {
		if fromEnv {
			return fmt.Errorf("环境变量 COB_SHORT_LINK_MASTER_KEY 配置非法: %w", err)
		}
		if fileKey != "" {
			return fmt.Errorf("config.json 的 masterKey/masterKeyPrevious 配置非法: %w", err)
		}
		return fmt.Errorf("字段加密主密钥配置非法: %w", err)
	}

	if persistMaster {
		fields := map[string]any{config.MasterKeyField: key}
		if persistPrevious && len(previous) > 0 {
			fields[config.MasterKeyPreviousField] = previous
		}
		if _, err := setConfigFields(cfg.ConfigPath, fields); err != nil {
			return fmt.Errorf("写入主密钥到配置文件 %s 失败: %w（请检查配置文件权限与 config 目录挂载，确保可写）", cfg.ConfigPath, err)
		}
		if fromEnv {
			log.Warn("已将环境变量提供的主密钥写入 config.json 持久化，请妥善备份（丢失后已加密数据将无法恢复）", "path", cfg.ConfigPath)
		} else {
			log.Warn("已在 config.json 生成主密钥，请妥善备份（丢失后已加密数据将无法恢复）", "path", cfg.ConfigPath)
		}
		if persistPrevious && len(previous) > 0 {
			log.Info("已将环境变量提供的旧主密钥写入 config.json 的 masterKeyPrevious", "path", cfg.ConfigPath)
		}
	}

	cfg.MasterKey = key
	cfg.PreviousMasterKeys = previous
	cfg.MasterKeyFromEnv = fromEnv
	cfg.Keyring = ring
	return nil
}

func documentMasterKey(doc map[string]json.RawMessage) (string, error) {
	raw, ok := doc[config.MasterKeyField]
	if !ok {
		return "", nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", nil
	}
	var key string
	if err := json.Unmarshal(trimmed, &key); err != nil {
		return "", errors.New("config.json 的 masterKey 必须是字符串")
	}
	return strings.TrimSpace(key), nil
}

func documentPreviousMasterKeys(doc map[string]json.RawMessage) ([]string, error) {
	raw, ok := doc[config.MasterKeyPreviousField]
	if !ok {
		return nil, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	keys, err := config.ParsePreviousMasterKeys(trimmed)
	if err != nil {
		return nil, err
	}
	return keys, nil
}

// previousKeysEqual 比较两组旧主密钥是否等价：均可解析时按 keyId 集合比较（忽略编码与顺序差异），
// 否则按去除空白后的原始字符串集合比较，用于决定是否打印不一致告警。
func previousKeysEqual(a, b []string) bool {
	if idsA, ok := canonicalKeyIDs(a); ok {
		if idsB, ok := canonicalKeyIDs(b); ok {
			return idsA == idsB
		}
	}
	return strings.Join(normalizedKeyList(a), "\x00") == strings.Join(normalizedKeyList(b), "\x00")
}

func canonicalKeyIDs(list []string) (string, bool) {
	ids := make([]string, 0, len(list))
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		key, err := datacrypt.ParseKey(s)
		if err != nil {
			return "", false
		}
		ids = append(ids, key.ID)
	}
	sort.Strings(ids)
	return strings.Join(ids, "\x00"), true
}

func normalizedKeyList(list []string) []string {
	out := make([]string, 0, len(list))
	for _, raw := range list {
		if s := strings.TrimSpace(raw); s != "" {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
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
		if err := writeAtomic(target, assets.GeoV4(), 0o644); err != nil {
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

// writeAtomic 通过同目录临时文件 + fsync + rename 原子写入普通数据文件。
func writeAtomic(path string, data []byte, mode os.FileMode) error {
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
	if err := os.Chmod(tmpName, mode); err != nil {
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
