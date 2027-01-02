package bootstrap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/defaults"
	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/datacrypt"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

const (
	bootstrapTestKey  = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	bootstrapOtherKey = "YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXowMTIzNDU="
)

func captureLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return log, &buf
}

func testConfig(t *testing.T, dir string) *config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.ConfigPath = filepath.Join(dir, "config", "config.json")
	cfg.DataDir = filepath.Join(dir, "data")
	return cfg
}

// TestEnsureGeneratesAndPersistsMasterKey 验证缺失主密钥时自动生成 32 字节 base64 主密钥，
// 写入实际的 config.json、保留其它字段与权限、日志提示备份但不输出密钥，且重启复用同一密钥。
func TestEnsureGeneratesAndPersistsMasterKey(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.AdminPath = "/custom"
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	original := `{"adminPath":"/custom","customField":{"keep":true}}`
	if err := os.WriteFile(cfg.ConfigPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	log, buf := captureLogger()
	if err := Ensure(cfg, log); err != nil {
		t.Fatalf("首次启动失败: %v", err)
	}
	data, err := os.ReadFile(cfg.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("写回后的 config.json 非法: %v\n%s", err, data)
	}
	var key string
	if err := json.Unmarshal(doc["masterKey"], &key); err != nil {
		t.Fatalf("config.json 缺少合法 masterKey 字段: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(decoded) != datacrypt.KeySize {
		t.Fatalf("自动生成主密钥不是 32 字节标准 base64: len=%d err=%v", len(decoded), err)
	}
	if _, err := datacrypt.ParseKey(key); err != nil {
		t.Fatalf("自动生成主密钥无法解析: %v", err)
	}
	if cfg.MasterKey != key || cfg.Keyring == nil || cfg.Keyring.CurrentKeyID() == "" {
		t.Fatal("运行时配置未使用自动生成的主密钥")
	}
	if cfg.AdminPath != "/custom" {
		t.Fatalf("自动写回不应丢失已有配置: adminPath=%q", cfg.AdminPath)
	}
	if !bytes.Contains(data, []byte(`"customField"`)) || !bytes.Contains(data, []byte(`"schemaVersion": 0`)) {
		t.Fatalf("写回应保留未知字段并补全模板字段: %s", data)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(cfg.ConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("包含主密钥的配置文件权限应为 0600，实际 %o", perm)
		}
	}
	logs := buf.String()
	if !strings.Contains(logs, "已在 config.json 生成主密钥") || !strings.Contains(logs, "请妥善备份") {
		t.Fatalf("日志应明确提示已生成主密钥并备份: %s", logs)
	}
	if strings.Contains(logs, key) {
		t.Fatalf("日志不得打印主密钥: %s", logs)
	}

	// 模拟重启：新加载的配置应复用同一密钥，且不再重复生成或改写。
	cfg2 := testConfig(t, dir)
	before, _ := os.ReadFile(cfg.ConfigPath)
	log2, buf2 := captureLogger()
	if err := Ensure(cfg2, log2); err != nil {
		t.Fatalf("重启引导失败: %v", err)
	}
	if cfg2.MasterKey != key || cfg2.Keyring == nil || cfg2.Keyring.CurrentKeyID() != cfg.Keyring.CurrentKeyID() {
		t.Fatal("重启未复用 config.json 中的主密钥")
	}
	after, _ := os.ReadFile(cfg.ConfigPath)
	if string(before) != string(after) {
		t.Fatal("重启复用已有主密钥时不应改写 config.json")
	}
	if strings.Contains(buf2.String(), "已在 config.json 生成主密钥") {
		t.Fatalf("已有主密钥时不应再次生成: %s", buf2.String())
	}
}

// TestEnsureReusesConfigMasterKeyAndEnvDifferenceWarns 验证 config.json 已有主密钥时始终以配置为准，
// 环境变量即使不同也被忽略并打印明确告警（不打印密钥明文），且不改写 config.json。
func TestEnsureReusesConfigMasterKeyAndEnvDifferenceWarns(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	original := `{"adminPath":"/admin","masterKey":"` + bootstrapTestKey + `","masterKeyPrevious":["` + bootstrapOtherKey + `"]}`
	if err := os.WriteFile(cfg.ConfigPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(cfg, testLogger()); err != nil {
		t.Fatal(err)
	}
	if cfg.MasterKey != bootstrapTestKey || cfg.Keyring == nil {
		t.Fatal("应复用 config.json 中已有主密钥")
	}
	before, _ := os.ReadFile(cfg.ConfigPath)

	// 环境变量与 config.json 不同：忽略环境变量、使用配置值、不改写文件字节，并打印不含明文的 warning。
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", bootstrapOtherKey)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", bootstrapTestKey)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	if err := os.Unsetenv("COB_SHORT_LINK_ADMIN_PATH"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load([]string{"cob-short-link", "--config", cfg.ConfigPath, "--data-dir", cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MasterKey != bootstrapTestKey || loaded.MasterKeyFromEnv {
		t.Fatal("config.json 已有主密钥时应忽略环境变量")
	}
	if len(loaded.PreviousMasterKeys) != 1 || loaded.PreviousMasterKeys[0] != bootstrapOtherKey {
		t.Fatalf("config.json 已有 masterKeyPrevious 时应忽略环境变量: %v", loaded.PreviousMasterKeys)
	}
	log, buf := captureLogger()
	if err := Ensure(loaded, log); err != nil {
		t.Fatal(err)
	}
	if loaded.MasterKey != bootstrapTestKey || loaded.Keyring == nil || loaded.Keyring.CurrentKeyID() != cfg.Keyring.CurrentKeyID() {
		t.Fatal("应使用 config.json 的主密钥与密钥环")
	}
	logs := buf.String()
	if !strings.Contains(logs, "不一致") || !strings.Contains(logs, "已忽略环境变量") || !strings.Contains(logs, "使用 config.json 的值") {
		t.Fatalf("应打印环境变量与 config.json 不一致并忽略环境变量的 warning: %s", logs)
	}
	if !strings.Contains(logs, "COB_SHORT_LINK_MASTER_KEY_PREVIOUS") {
		t.Fatalf("应打印旧主密钥环境变量不一致 warning: %s", logs)
	}
	if strings.Contains(logs, bootstrapTestKey) || strings.Contains(logs, bootstrapOtherKey) {
		t.Fatalf("告警日志不得泄露密钥明文: %s", logs)
	}
	after, _ := os.ReadFile(cfg.ConfigPath)
	if string(before) != string(after) {
		t.Fatalf("环境变量差异不应改写 config.json 字节: before=%s after=%s", before, after)
	}
}

// TestEnsureConfigMissingMasterKeyUsesEnvAndPersists 验证 config.json 缺失/为空主密钥时采用环境变量并写回配置，
// 写回后再次启动即便环境变量变化也以 config.json 为准。
func TestEnsureConfigMissingMasterKeyUsesEnvAndPersists(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	// 直接写一份完整模板并把 masterKey 设为空字符串，验证“为空”也走环境变量并写回。
	var doc map[string]any
	if err := json.Unmarshal(defaults.ConfigJSON(), &doc); err != nil {
		t.Fatal(err)
	}
	doc["masterKey"] = ""
	templateWithEmptyKey, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.ConfigPath, append(templateWithEmptyKey, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", bootstrapOtherKey)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", bootstrapTestKey)
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	if err := os.Unsetenv("COB_SHORT_LINK_ADMIN_PATH"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load([]string{"cob-short-link", "--config", cfg.ConfigPath, "--data-dir", cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MasterKey != bootstrapOtherKey || !loaded.MasterKeyFromEnv {
		t.Fatal("config.json 主密钥为空时应采用环境变量")
	}
	log, buf := captureLogger()
	if err := Ensure(loaded, log); err != nil {
		t.Fatal(err)
	}
	if loaded.MasterKey != bootstrapOtherKey || !loaded.MasterKeyFromEnv || loaded.Keyring == nil {
		t.Fatal("应使用环境变量提供的主密钥")
	}
	raw, _ := os.ReadFile(cfg.ConfigPath)
	var stored struct {
		MasterKey         string   `json:"masterKey"`
		MasterKeyPrevious []string `json:"masterKeyPrevious"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.MasterKey != bootstrapOtherKey {
		t.Fatalf("环境变量提供的主密钥应写回 config.json: %q", stored.MasterKey)
	}
	if len(stored.MasterKeyPrevious) != 1 || stored.MasterKeyPrevious[0] != bootstrapTestKey {
		t.Fatalf("环境变量提供的旧主密钥应补充写入 config.json: %v", stored.MasterKeyPrevious)
	}
	logs := buf.String()
	if !strings.Contains(logs, "写入 config.json 持久化") || !strings.Contains(logs, "请妥善备份") {
		t.Fatalf("写回环境变量主密钥应打印备份提示: %s", logs)
	}
	if strings.Contains(logs, bootstrapOtherKey) || strings.Contains(logs, bootstrapTestKey) {
		t.Fatalf("日志不得泄露密钥明文: %s", logs)
	}

	// 写回后 config.json 成为权威：移除环境变量或修改为其他值都不影响（重启仍用配置值）。
	before, _ := os.ReadFile(cfg.ConfigPath)
	t.Setenv("COB_SHORT_LINK_MASTER_KEY", "")
	t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", "")
	restarted, err := config.Load([]string{"cob-short-link", "--config", cfg.ConfigPath, "--data-dir", cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	if restarted.MasterKey != bootstrapOtherKey || restarted.MasterKeyFromEnv {
		t.Fatal("重启后应以 config.json 中写回的主密钥为准")
	}
	if err := Ensure(restarted, testLogger()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(cfg.ConfigPath)
	if string(before) != string(after) {
		t.Fatal("配置已有主密钥时重启不应改写 config.json")
	}
}

// TestEnsureResetPreservesMasterKeyAndSchemaVersion 验证重置配置时保留 masterKey/masterKeyPrevious/schemaVersion。
func TestEnsureResetPreservesMasterKeyAndSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{
  "configVersion": 1,
  "schemaVersion": 9,
  "adminAddr": ":9999",
  "adminPath": "/custom",
  "masterKey": "` + bootstrapTestKey + `",
  "masterKeyPrevious": ["` + bootstrapOtherKey + `"],
  "customOldField": "drop-me"
}`
	if err := os.WriteFile(cfg.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COB_SHORT_LINK_RESET_CONFIG", "1")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
	t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
	if err := os.Unsetenv("COB_SHORT_LINK_ADMIN_PATH"); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load([]string{"cob-short-link", "--config", cfg.ConfigPath, "--data-dir", cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	log, buf := captureLogger()
	if err := Ensure(loaded, log); err != nil {
		t.Fatalf("重置配置失败: %v", err)
	}
	backups, err := filepath.Glob(cfg.ConfigPath + ".reset-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("应备份旧配置，实际 %v err=%v", backups, err)
	}
	data, err := os.ReadFile(cfg.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var key string
	_ = json.Unmarshal(doc["masterKey"], &key)
	var prev []string
	_ = json.Unmarshal(doc["masterKeyPrevious"], &prev)
	var schemaVersion int
	var adminAddr, adminPath string
	_ = json.Unmarshal(doc["schemaVersion"], &schemaVersion)
	_ = json.Unmarshal(doc["adminAddr"], &adminAddr)
	_ = json.Unmarshal(doc["adminPath"], &adminPath)
	if key != bootstrapTestKey {
		t.Fatalf("重置后主密钥丢失: %q", key)
	}
	if len(prev) != 1 || prev[0] != bootstrapOtherKey {
		t.Fatalf("重置后 masterKeyPrevious 丢失: %v", prev)
	}
	if schemaVersion != 9 {
		t.Fatalf("重置后 schemaVersion 丢失: %d", schemaVersion)
	}
	if adminAddr != ":8080" || adminPath != "/admin" {
		t.Fatalf("重置后其它配置应恢复默认值: adminAddr=%q adminPath=%q", adminAddr, adminPath)
	}
	if bytes.Contains(data, []byte("customOldField")) {
		t.Fatalf("重置后旧自定义字段应被清理: %s", data)
	}
	if loaded.Keyring == nil || loaded.Keyring.CurrentKeyID() == "" {
		t.Fatal("重置后主密钥应可用")
	}
	if strings.Contains(buf.String(), bootstrapTestKey) {
		t.Fatalf("日志不得输出主密钥: %s", buf.String())
	}
}

// TestEnsureMasterKeyWriteFailureBlocksStartup 验证写回 config.json 失败时明确报错并阻止启动。
func TestEnsureMasterKeyWriteFailureBlocksStartup(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.ConfigPath, defaults.ConfigJSON(), 0o600); err != nil {
		t.Fatal(err)
	}
	orig := setConfigFields
	setConfigFields = func(path string, fields map[string]any) (bool, error) {
		return false, errors.New("permission denied")
	}
	defer func() { setConfigFields = orig }()
	err := Ensure(cfg, testLogger())
	if err == nil {
		t.Fatal("写回主密钥失败时应阻止启动")
	}
	msg := err.Error()
	if !strings.Contains(msg, cfg.ConfigPath) || !strings.Contains(msg, "权限") || !strings.Contains(msg, "permission denied") {
		t.Fatalf("错误信息应说明路径与权限原因: %v", err)
	}
	if cfg.MasterKey != "" || cfg.Keyring != nil {
		t.Fatal("写回失败后不应留下可用密钥状态")
	}
}

// TestMasterKeyPersistsAcrossRestartAndWrongKeyFailsSafely 验证完整启动流程：
// 自动生成主密钥并写回 config.json，重启复用同一密钥可读已加密数据；替换为新密钥时安全失败。
func TestMasterKeyPersistsAcrossRestartAndWrongKeyFailsSafely(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	log, _ := captureLogger()
	if err := Ensure(cfg, log); err != nil {
		t.Fatal(err)
	}
	open := func(c *config.Config) (*store.Store, error) {
		return store.OpenWithKeyringVersioned(c.DBPath(), c.Keyring, store.OpenOptions{
			SchemaVersion: c.SchemaVersion,
			OnSchemaVersionUpdate: func(u store.SchemaVersionUpdate) error {
				if _, err := config.SetConfigField(c.ConfigPath, config.SchemaVersionField, u.Version); err != nil {
					return err
				}
				c.SchemaVersion = u.Version
				return nil
			},
		})
	}
	st, err := open(cfg)
	if err != nil {
		t.Fatalf("首次打开数据库失败: %v", err)
	}
	ctx := context.Background()
	tpl := &model.FormTemplate{
		Name: "主密钥持久化测试", Status: 1,
		Schema: model.FormSchema{Version: 1, Rules: []map[string]any{}, Settings: map[string]any{}},
	}
	if err := st.CreateFormTemplate(ctx, tpl); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	loadCfg := func(envMasterKey string) *config.Config {
		t.Helper()
		t.Setenv("COB_SHORT_LINK_MASTER_KEY", envMasterKey)
		t.Setenv("COB_SHORT_LINK_MASTER_KEY_PREVIOUS", "")
		t.Setenv("COB_SHORT_LINK_INIT_ADMIN_USERNAME", "admin")
		t.Setenv("COB_SHORT_LINK_INIT_ADMIN_PASSWORD", "devpassword123")
		if err := os.Unsetenv("COB_SHORT_LINK_ADMIN_PATH"); err != nil {
			t.Fatal(err)
		}
		loaded, err := config.Load([]string{"cob-short-link", "--config", cfg.ConfigPath, "--data-dir", cfg.DataDir})
		if err != nil {
			t.Fatal(err)
		}
		return loaded
	}
	configBeforeRestart, err := os.ReadFile(cfg.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	// 重启时环境变量给了不同的主密钥：必须仍以 config.json 为准、打印 warning 且不改写配置，数据仍可解密。
	restarted := loadCfg(bootstrapOtherKey)
	if restarted.MasterKey != cfg.MasterKey || restarted.MasterKeyFromEnv {
		t.Fatal("重启后应以 config.json 主密钥为准，忽略环境变量")
	}
	if restarted.SchemaVersion != 11 {
		t.Fatalf("首次启动后 config.json schemaVersion 应更新为 11，实际 %d", restarted.SchemaVersion)
	}
	restartLog, restartBuf := captureLogger()
	if err := Ensure(restarted, restartLog); err != nil {
		t.Fatal(err)
	}
	restartLogs := restartBuf.String()
	if !strings.Contains(restartLogs, "不一致") || !strings.Contains(restartLogs, "已忽略环境变量") {
		t.Fatalf("环境变量与配置不一致时应打印 warning: %s", restartLogs)
	}
	if strings.Contains(restartLogs, cfg.MasterKey) || strings.Contains(restartLogs, bootstrapOtherKey) {
		t.Fatalf("warning 不得泄露主密钥明文: %s", restartLogs)
	}
	configAfterEnsure, _ := os.ReadFile(cfg.ConfigPath)
	if string(configBeforeRestart) != string(configAfterEnsure) {
		t.Fatal("环境变量主密钥变化不应改写 config.json")
	}
	st2, err := open(restarted)
	if err != nil {
		t.Fatalf("重启打开数据库失败: %v", err)
	}
	got, err := st2.GetFormTemplate(ctx, tpl.ID)
	if err != nil || got.Name != tpl.Name {
		t.Fatalf("重启后无法读取加密数据: got=%+v err=%v", got, err)
	}
	_ = st2.Close()
	configAfterOpen, _ := os.ReadFile(cfg.ConfigPath)
	if string(configBeforeRestart) != string(configAfterOpen) {
		t.Fatal("重启幂等打开不应改写 config.json")
	}

	// 替换 config.json 中的主密钥后，库中密文无法解密，应保持安全失败且不改写数据。
	if _, err := config.SetConfigField(cfg.ConfigPath, config.MasterKeyField, bootstrapOtherKey); err != nil {
		t.Fatal(err)
	}
	wrong := loadCfg("")
	if err := Ensure(wrong, log); err != nil {
		t.Fatal(err)
	}
	if _, err := open(wrong); err == nil {
		t.Fatal("主密钥被替换后应拒绝打开包含密文的数据库")
	} else if !strings.Contains(err.Error(), "已拒绝启动") || !strings.Contains(err.Error(), "COB_SHORT_LINK_MASTER_KEY") {
		t.Fatalf("主密钥不匹配错误提示不清晰: %v", err)
	}
}
