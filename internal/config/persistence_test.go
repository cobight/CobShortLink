package config

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const otherMasterKey = "YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXowMTIzNDU="

func setAdminEnv(t *testing.T) {
	t.Helper()
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", "")
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", "")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	if err := os.Unsetenv("COB_SHORT_LINK_ADMIN_PATH"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMasterKeyFromConfigAndEnvOverride(t *testing.T) {
	setAdminEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{
  "adminPath": "/from-file",
  "schemaVersion": 7,
  "masterKey": "` + testMasterKey + `",
  "masterKeyPrevious": ["` + otherMasterKey + `"],
  "customField": {"keep": true}
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load([]string{"cob-short-link", "--config", path})
	if err != nil {
		t.Fatalf("加载配置文件主密钥失败: %v", err)
	}
	if cfg.MasterKey != testMasterKey || cfg.MasterKeyFromEnv {
		t.Fatalf("应从 config.json 读取主密钥: fromEnv=%v", cfg.MasterKeyFromEnv)
	}
	if cfg.Keyring == nil || cfg.Keyring.CurrentKeyID() == "" {
		t.Fatal("配置文件主密钥应构建密钥环")
	}
	if len(cfg.PreviousMasterKeys) != 1 || cfg.PreviousMasterKeys[0] != otherMasterKey {
		t.Fatalf("masterKeyPrevious 解析异常: %v", cfg.PreviousMasterKeys)
	}
	if cfg.SchemaVersion != 7 {
		t.Fatalf("schemaVersion 解析异常: %d", cfg.SchemaVersion)
	}

	// config.json 已有主密钥时始终以配置文件为准；环境变量保留原始值用于启动阶段告警，不生效也不合并旧密钥。
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", otherMasterKey)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", testMasterKey)
	overridden, err := Load([]string{"cob-short-link", "--config", path})
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if overridden.MasterKey != testMasterKey || overridden.MasterKeyFromEnv {
		t.Fatalf("config.json 已有主密钥应优先于环境变量: fromEnv=%v", overridden.MasterKeyFromEnv)
	}
	if overridden.Keyring == nil || overridden.Keyring.CurrentKeyID() == "" {
		t.Fatal("配置文件主密钥应构建密钥环")
	}
	if overridden.EnvMasterKey != otherMasterKey || len(overridden.EnvPreviousMasterKeys) != 1 || overridden.EnvPreviousMasterKeys[0] != testMasterKey {
		t.Fatalf("应保留环境变量原始值用于比对告警: envKeySet=%v envPrev=%v", overridden.EnvMasterKey != "", overridden.EnvPreviousMasterKeys)
	}
	if len(overridden.PreviousMasterKeys) != 1 || overridden.PreviousMasterKeys[0] != otherMasterKey {
		t.Fatalf("配置文件已有 masterKeyPrevious 时不应合并环境变量: %v", overridden.PreviousMasterKeys)
	}
	// Load 不应改写 config.json。
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != content {
		t.Fatalf("Load 不应改写配置文件: %s", after)
	}

	// config.json 缺失主密钥/旧密钥时，环境变量作为来源生效（启动阶段再写回 config.json）。
	noKeyPath := filepath.Join(dir, "no-key.json")
	if err := os.WriteFile(noKeyPath, []byte(`{"adminPath":"/admin","schemaVersion":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fromEnv, err := Load([]string{"cob-short-link", "--config", noKeyPath})
	if err != nil {
		t.Fatalf("配置缺失主密钥时环境变量应生效: %v", err)
	}
	if fromEnv.MasterKey != otherMasterKey || !fromEnv.MasterKeyFromEnv {
		t.Fatalf("配置缺失主密钥时应使用环境变量: fromEnv=%v", fromEnv.MasterKeyFromEnv)
	}
	if len(fromEnv.PreviousMasterKeys) != 1 || fromEnv.PreviousMasterKeys[0] != testMasterKey {
		t.Fatalf("配置缺失旧密钥时应使用环境变量: %v", fromEnv.PreviousMasterKeys)
	}

	// map 输出不得泄漏密钥，且应包含 schemaVersion。
	asMap := overridden.AsMap()
	for _, key := range []string{"masterKey", "masterKeyPrevious", "previousMasterKeys"} {
		if _, ok := asMap[key]; ok {
			t.Fatalf("AsMap 不应暴露字段 %s", key)
		}
	}
	if asMap["schemaVersion"] != float64(7) {
		t.Fatalf("AsMap 缺少 schemaVersion: %v", asMap["schemaVersion"])
	}
	encoded, _ := json.Marshal(overridden)
	if strings.Contains(string(encoded), testMasterKey) || strings.Contains(string(encoded), otherMasterKey) {
		t.Fatalf("Config JSON 序列化不应包含主密钥: %s", encoded)
	}
}

func TestLoadMasterKeyInvalidExplicitConfigRejected(t *testing.T) {
	setAdminEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"masterKey":"not-valid-secret-key","masterKeyPrevious":"bad-old-key","schemaVersion":-1,"adminPath":"/admin"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load([]string{"cob-short-link", "--config", path})
	if err == nil {
		t.Fatal("非法配置文件主密钥与版本号应拒绝启动")
	}
	msg := err.Error()
	if !strings.Contains(msg, "主密钥") || !strings.Contains(msg, "schemaVersion") {
		t.Fatalf("错误应说明主密钥与版本号问题: %s", msg)
	}
	if strings.Contains(msg, "not-valid-secret-key") || strings.Contains(msg, "bad-old-key") {
		t.Fatalf("错误信息不应回显密钥内容: %s", msg)
	}
	// 当前密钥合法但旧密钥非法同样拒绝启动。
	if err := os.WriteFile(path, []byte(`{"masterKey":"`+testMasterKey+`","masterKeyPrevious":"bad-old-key","adminPath":"/admin"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load([]string{"cob-short-link", "--config", path}); err == nil || !strings.Contains(err.Error(), "旧密钥") {
		t.Fatalf("非法旧主密钥应拒绝启动: %v", err)
	} else if strings.Contains(err.Error(), "bad-old-key") {
		t.Fatalf("错误信息不应回显旧密钥内容: %v", err)
	}

	// masterKeyPrevious 也可以是逗号分隔字符串。
	if err := os.WriteFile(path, []byte(`{"masterKey":"`+testMasterKey+`","masterKeyPrevious":"`+otherMasterKey+`","adminPath":"/admin"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load([]string{"cob-short-link", "--config", path})
	if err != nil {
		t.Fatalf("字符串形式 masterKeyPrevious 应被接受: %v", err)
	}
	if len(cfg.PreviousMasterKeys) != 1 || cfg.PreviousMasterKeys[0] != otherMasterKey {
		t.Fatalf("字符串形式 masterKeyPrevious 解析异常: %v", cfg.PreviousMasterKeys)
	}

	// 配置文件已有合法主密钥时，非法环境变量被忽略（启动阶段打印不一致告警，不阻断启动）。
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", "invalid-env-key")
	ignored, err := Load([]string{"cob-short-link", "--config", path})
	if err != nil {
		t.Fatalf("配置文件已有主密钥时非法环境变量应被忽略: %v", err)
	}
	if ignored.MasterKey != testMasterKey || ignored.EnvMasterKey != "invalid-env-key" {
		t.Fatal("应保留配置文件主密钥并记录环境变量原始值")
	}

	// config.json 缺失主密钥时，显式非法环境变量应拒绝启动且不回显。
	noKey := filepath.Join(dir, "no-key.json")
	if err := os.WriteFile(noKey, []byte(`{"adminPath":"/admin"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load([]string{"cob-short-link", "--config", noKey}); err == nil || !strings.Contains(err.Error(), "COB_SHORT_LINK_MASTER_KEY") {
		t.Fatalf("配置缺失主密钥时非法环境变量应拒绝启动: %v", err)
	} else if strings.Contains(err.Error(), "invalid-env-key") {
		t.Fatalf("错误不应回显非法密钥: %v", err)
	}
}

func TestConfigFileUpdatePreservesFieldsAndPermission(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := `{
  "adminAddr": ":9999",
  "masterKey": "` + testMasterKey + `",
  "masterKeyPrevious": ["` + otherMasterKey + `"],
  "schemaVersion": 0,
  "customField": {"keep": true, "list": [1, 2, 3]}
}
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := SetConfigField(path, SchemaVersionField, 11)
	if err != nil || !changed {
		t.Fatalf("更新 schemaVersion 失败: changed=%v err=%v", changed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("写回后 JSON 非法: %v\n%s", err, data)
	}
	if doc["schemaVersion"] != float64(11) || doc["adminAddr"] != ":9999" || doc["masterKey"] != testMasterKey {
		t.Fatalf("写回丢失或改写了已有字段: %v", doc)
	}
	custom, ok := doc["customField"].(map[string]any)
	if !ok || custom["keep"] != true {
		t.Fatalf("写回丢失未知字段: %v", doc["customField"])
	}
	if prev, ok := doc["masterKeyPrevious"].([]any); !ok || len(prev) != 1 || prev[0] != otherMasterKey {
		t.Fatalf("写回丢失 masterKeyPrevious: %v", doc["masterKeyPrevious"])
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("配置文件写回后权限应为 0600，实际为 %o", perm)
		}
	}
	// 值未变化时跳过写入（字节保持不变）。
	before, _ := os.ReadFile(path)
	changed, err = SetConfigField(path, SchemaVersionField, 11)
	if err != nil || changed {
		t.Fatalf("相同值不应重复写入: changed=%v err=%v", changed, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("值未变化时不应改写配置文件")
	}
	// 单个非法值也能安全解析。
	if _, err := SetConfigFields(path, map[string]any{"masterKey": testMasterKey, "schemaVersion": 11}); err != nil {
		t.Fatal(err)
	}
}

func TestReadConfigDocumentErrors(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	doc, raw, exists, err := ReadConfigDocument(missing)
	if err != nil || exists || len(doc) != 0 || raw != nil {
		t.Fatalf("缺失配置应返回 exists=false: doc=%v raw=%v exists=%v err=%v", doc, raw, exists, err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{ invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, exists, err := ReadConfigDocument(bad); err == nil || !exists {
		t.Fatalf("非法 JSON 应报错: exists=%v err=%v", exists, err)
	}
	if _, err := SetConfigField(missing, SchemaVersionField, 1); err == nil {
		t.Fatal("更新不存在的配置文件应报错")
	}
}

func TestGenerateMasterKeyFormat(t *testing.T) {
	// 主密钥生成在 datacrypt 包测试覆盖；此处验证 testMasterKey 常量确实是 32 字节 base64。
	raw, err := base64.StdEncoding.DecodeString(testMasterKey)
	if err != nil || len(raw) != 32 {
		t.Fatalf("测试主密钥格式异常: len=%d err=%v", len(raw), err)
	}
}
