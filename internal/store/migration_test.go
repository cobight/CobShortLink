package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/model"
	_ "modernc.org/sqlite"
)

func openRawDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func migrationTableInfo(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(schema_migrations)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		out[name] = typ
	}
	return out
}

func queryVersions(t *testing.T, db *sql.DB) map[int]string {
	t.Helper()
	rows, err := db.Query(`SELECT version, name FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var v int
		var name string
		if err := rows.Scan(&v, &name); err != nil {
			t.Fatal(err)
		}
		out[v] = name
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func tableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(1) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func runEmbeddedMigrations(t *testing.T, db *sql.DB, maxVersion int) []migration {
	t.Helper()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) < 9 {
		t.Fatalf("迁移文件数量不足: %d", len(migrations))
	}
	for _, m := range migrations {
		if m.Version > maxVersion {
			break
		}
		if _, err := db.Exec(m.Body); err != nil {
			t.Fatalf("执行 %s 失败: %v", m.Name, err)
		}
	}
	return migrations
}

// TestMigrationEmptyDatabase 验证空库建表、版本表结构、全部迁移记录与表单表。
func TestMigrationEmptyDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if got := migrationTableInfo(t, st.DB()); got["version"] == "" || !strings.EqualFold(got["version"], "INTEGER") || got["name"] != "TEXT" || got["applied_at"] == "" {
		t.Fatalf("schema_migrations 结构不符合预期: %v", got)
	}
	versions := queryVersions(t, st.DB())
	if len(versions) != len(migrations) {
		t.Fatalf("已执行版本数=%d，期望=%d", len(versions), len(migrations))
	}
	for _, m := range migrations {
		if versions[m.Version] != m.Name {
			t.Fatalf("版本 %d 名称=%q，期望=%q", m.Version, versions[m.Version], m.Name)
		}
	}
	if versions[8] != "008_forms.sql" || versions[9] != "009_form_notifications.sql" ||
		versions[10] != "010_form_template_versions.sql" || versions[11] != "011_global_settings_geofence.sql" ||
		versions[12] != "012_form_submission_lifecycle.sql" {
		t.Fatalf("008~012 迁移未记录: %v", versions)
	}
	for _, table := range []string{"form_templates", "form_template_versions", "forms", "form_submissions", "form_submission_logs", "form_notifications", "form_notification_deliveries", "app_settings", "roles", "links", "media"} {
		if !tableExists(t, st.DB(), table) {
			t.Fatalf("缺少表 %s", table)
		}
	}
	var appliedAt int64
	if err := st.DB().QueryRow(`SELECT applied_at FROM schema_migrations WHERE version = 10`).Scan(&appliedAt); err != nil || appliedAt <= 0 {
		t.Fatalf("applied_at=%d err=%v", appliedAt, err)
	}
}

// TestMigrationRepeatedOpenIsIdempotent 验证重复启动不会重复执行迁移或丢失数据。
func TestMigrationRepeatedOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "repeat.db")
	ctx := context.Background()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	migrations, _ := loadMigrations()
	tpl := &model.FormTemplate{
		Name: "重复启动测试", Status: 1,
		Schema: model.FormSchema{Version: 1, Rules: []map[string]any{}, Settings: map[string]any{}},
	}
	if err := st.CreateFormTemplate(ctx, tpl); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if len(queryVersions(t, st2.DB())) != len(migrations) {
		t.Fatalf("重复启动后版本数量变化: %v", queryVersions(t, st2.DB()))
	}
	got, err := st2.GetFormTemplate(ctx, tpl.ID)
	if err != nil || got.Name != tpl.Name {
		t.Fatalf("重复启动后模板丢失: got=%+v err=%v", got, err)
	}
}

// TestMigrationUpgradesLegacyVersionTable 模拟旧版文件名主键迁移表：
// 应升级为整数版本表、保留原有 1~7 版本记录、执行 008 并补齐内置角色表单权限。
func TestMigrationUpgradesLegacyVersionTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db := openRawDB(t, path)
	migrations := runEmbeddedMigrations(t, db, 7)
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.Version > 7 {
			continue
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, m.Name, 1700000000+m.Version); err != nil {
			t.Fatal(err)
		}
	}
	oldAdmin := `["link:read","link:write","link:delete","link:audit","link:restore","media:read","media:write","media:delete","visit:read","visit:export","visit:delete","domain:read","domain:write","settings:read"]`
	oldOperator := `["link:read","link:write","media:read","media:write","visit:read","domain:read"]`
	oldViewer := `["link:read","media:read","visit:read","domain:read"]`
	for _, item := range []struct {
		code  string
		name  string
		perms string
	}{
		{"admin", "管理员", oldAdmin},
		{"operator", "运营", oldOperator},
		{"viewer", "只读", oldViewer},
	} {
		if _, err := db.Exec(`INSERT INTO roles(code, name, description, permissions, is_system, created_at, updated_at)
			VALUES (?, ?, '', ?, 1, 1, 1)`, item.code, item.name, item.perms); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	info := migrationTableInfo(t, st.DB())
	if !strings.EqualFold(info["version"], "INTEGER") || info["name"] == "" || info["applied_at"] == "" {
		t.Fatalf("旧迁移表升级失败: %v", info)
	}
	versions := queryVersions(t, st.DB())
	if len(versions) != len(migrations) {
		t.Fatalf("版本数=%d 期望=%d: %v", len(versions), len(migrations), versions)
	}
	if versions[1] != "001_rbac.sql" || versions[7] != "007_user_media.sql" || versions[8] != "008_forms.sql" || versions[9] != "009_form_notifications.sql" ||
		versions[10] != "010_form_template_versions.sql" || versions[11] != "011_global_settings_geofence.sql" ||
		versions[12] != "012_form_submission_lifecycle.sql" {
		t.Fatalf("版本记录不符合预期: %v", versions)
	}
	if !tableExists(t, st.DB(), "forms") || !tableExists(t, st.DB(), "form_notifications") || !tableExists(t, st.DB(), "form_template_versions") || !tableExists(t, st.DB(), "app_settings") {
		t.Fatal("008/009/010/011 表单相关表未创建")
	}
	ctx := context.Background()
	admin, err := st.GetRoleByCode(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, perm := range []string{"form:template:read", "form:template:write", "form:read", "form:write", "form:submission:read", "form:submission:delete", "settings:write"} {
		if !containsString(admin.Permissions, perm) {
			t.Fatalf("admin 缺少权限 %s: %v", perm, admin.Permissions)
		}
	}
	if !containsString(admin.Permissions, "link:read") {
		t.Fatalf("admin 原有权限丢失: %v", admin.Permissions)
	}
	operator, _ := st.GetRoleByCode(ctx, "operator")
	for _, perm := range []string{"form:template:read", "form:read", "form:write", "form:submission:read"} {
		if !containsString(operator.Permissions, perm) {
			t.Fatalf("operator 缺少权限 %s: %v", perm, operator.Permissions)
		}
	}
	for _, perm := range []string{"form:template:write", "form:submission:delete", "settings:write"} {
		if containsString(operator.Permissions, perm) {
			t.Fatalf("operator 不应有权限 %s: %v", perm, operator.Permissions)
		}
	}
	viewer, _ := st.GetRoleByCode(ctx, "viewer")
	for _, perm := range []string{"form:template:read", "form:read"} {
		if !containsString(viewer.Permissions, perm) {
			t.Fatalf("viewer 缺少权限 %s: %v", perm, viewer.Permissions)
		}
	}
	for _, perm := range []string{"form:template:write", "form:write", "form:submission:read", "form:submission:delete", "settings:write"} {
		if containsString(viewer.Permissions, perm) {
			t.Fatalf("viewer 不应有权限 %s: %v", perm, viewer.Permissions)
		}
	}
}

// TestMigrationBaselinesExistingSchemaWithoutVersionTable 模拟已有业务表但没有
// schema_migrations 表的旧库：按序执行可幂等迁移并补齐版本记录，不丢数据。
func TestMigrationBaselinesExistingSchemaWithoutVersionTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-version.db")
	db := openRawDB(t, path)
	runEmbeddedMigrations(t, db, 7)
	if _, err := db.Exec(`INSERT INTO roles(code, name, description, permissions, is_system, created_at, updated_at)
		VALUES('operator', '运营', '', '["link:read"]', 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO domains(host, base_url, name, status, is_default, created_at, updated_at)
		VALUES('keep.test', 'https://keep.test', '保留域名', 1, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	versions := queryVersions(t, st.DB())
	if len(versions) != 12 || versions[1] != "001_rbac.sql" || versions[8] != "008_forms.sql" || versions[9] != "009_form_notifications.sql" ||
		versions[10] != "010_form_template_versions.sql" || versions[11] != "011_global_settings_geofence.sql" ||
		versions[12] != "012_form_submission_lifecycle.sql" {
		t.Fatalf("版本记录不完整: %v", versions)
	}
	var host string
	if err := st.DB().QueryRow(`SELECT host FROM domains WHERE id = 1`).Scan(&host); err != nil || host != "keep.test" {
		t.Fatalf("已有域名数据丢失: host=%q err=%v", host, err)
	}
	ctx := context.Background()
	op, err := st.GetRoleByCode(ctx, "operator")
	if err != nil || !containsString(op.Permissions, "link:read") || !containsString(op.Permissions, "form:write") {
		t.Fatalf("已有角色升级结果异常: %+v err=%v", op, err)
	}
}

// TestMigrationFailureRollsBackAndDoesNotRecordVersion 验证迁移失败时事务回滚、
// 版本号不前进；修复后再次执行不会重复执行已完成版本。
func TestMigrationFailureRollsBackAndDoesNotRecordVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "failure.db")
	db := openRawDB(t, path)
	st := &Store{db: db}
	ctx := context.Background()
	bad := []migration{
		{Version: 1, Name: "001_ok.sql", Body: `CREATE TABLE t_one(id INTEGER PRIMARY KEY);`},
		{Version: 2, Name: "002_bad.sql", Body: `CREATE TABLE t_two(id INTEGER PRIMARY KEY); INSERT INTO missing_table(id) VALUES (1);`},
	}
	if err := st.applyMigrations(ctx, bad); err == nil {
		t.Fatal("期望迁移失败")
	}
	if !tableExists(t, db, "t_one") {
		t.Fatal("第一版迁移应已提交")
	}
	if tableExists(t, db, "t_two") {
		t.Fatal("失败迁移中的表应回滚")
	}
	versions := queryVersions(t, db)
	if len(versions) != 1 || versions[1] != "001_ok.sql" {
		t.Fatalf("失败版本不应记录: %v", versions)
	}
	if _, err := db.Exec(`INSERT INTO t_one(id) VALUES (101)`); err != nil {
		t.Fatal(err)
	}
	fixed := []migration{
		{Version: 1, Name: "001_ok.sql", Body: `CREATE TABLE t_one(id INTEGER PRIMARY KEY);`},
		{Version: 2, Name: "002_bad.sql", Body: `CREATE TABLE t_two(id INTEGER PRIMARY KEY);`},
	}
	if err := st.applyMigrations(ctx, fixed); err != nil {
		t.Fatalf("修复后迁移失败: %v", err)
	}
	if !tableExists(t, db, "t_two") {
		t.Fatal("修复后的迁移未创建表")
	}
	versions = queryVersions(t, db)
	if len(versions) != 2 || versions[2] != "002_bad.sql" {
		t.Fatalf("版本记录异常: %v", versions)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(1) FROM t_one WHERE id = 101`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("已完成版本不应重复执行并破坏数据: n=%d err=%v", n, err)
	}
}

// TestMigrationBackfillsFormTemplateVersionsFromV9 验证从 009 升级到 010 时：
// form_templates 增加 version=1，既有模板自动回填完整 v1 快照，重复打开幂等。
func TestMigrationBackfillsFormTemplateVersionsFromV9(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade-v9.db")
	raw := openRawDB(t, path)
	all, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]migration, 0, 9)
	for _, m := range all {
		if m.Version <= 9 {
			prefix = append(prefix, m)
		}
	}
	if len(prefix) != 9 {
		t.Fatalf("1~9 迁移数量=%d", len(prefix))
	}
	st := &Store{db: raw}
	if err := st.applyMigrations(context.Background(), prefix); err != nil {
		t.Fatalf("应用 1~9 迁移失败: %v", err)
	}
	if _, err := raw.Exec(`INSERT INTO roles(code, name, permissions, is_system, created_at, updated_at)
		VALUES('admin', '管理员', '[]', 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO users(username, password_hash, display_name, role_id, status, created_at, updated_at)
		VALUES('saver', 'x', '保存人', 1, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	fieldsJSON := `{"version":1,"rules":[{"type":"input","field":"name","title":"姓名"}],"settings":{"theme":"sakura","submitText":"提交"}}`
	res, err := raw.Exec(`INSERT INTO form_templates
		(name, description, fields_json, status, created_by, updated_by, created_at, updated_at)
		VALUES('旧模板', '旧描述', ?, 1, 1, 1, 1700000000, 1700000100)`, fieldsJSON)
	if err != nil {
		t.Fatal(err)
	}
	tplID, _ := res.LastInsertId()
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	opened, err := Open(path)
	if err != nil {
		t.Fatalf("升级到 010 失败: %v", err)
	}
	versions := queryVersions(t, opened.DB())
	if versions[10] != "010_form_template_versions.sql" {
		t.Fatalf("010 迁移未记录: %v", versions)
	}
	var tplVersion int
	if err := opened.DB().QueryRow(`SELECT version FROM form_templates WHERE id = ?`, tplID).Scan(&tplVersion); err != nil || tplVersion != 1 {
		t.Fatalf("旧模板 version=%d err=%v", tplVersion, err)
	}
	var name, desc, storedFields, storedSettings, note string
	var status int
	var createdBy sql.NullInt64
	var createdAt int64
	if err := opened.DB().QueryRow(`SELECT name, description, fields_json, settings_json, status, change_note, created_by, created_at
		FROM form_template_versions WHERE template_id = ? AND version = 1`, tplID).Scan(
		&name, &desc, &storedFields, &storedSettings, &status, &note, &createdBy, &createdAt); err != nil {
		t.Fatalf("读取回填快照失败: %v", err)
	}
	if status != 1 || !createdBy.Valid || createdBy.Int64 != 1 || createdAt != 1700000000 {
		t.Fatalf("回填快照字段异常: status=%d createdBy=%v createdAt=%d", status, createdBy, createdAt)
	}
	// 启动加密迁移后，快照中的名称/描述/规则/设置/版本说明应全部为 enc:v1 密文。
	for field, raw := range map[string]string{
		"name": name, "description": desc, "fields_json": storedFields,
		"settings_json": storedSettings, "change_note": note,
	} {
		if !strings.HasPrefix(raw, "enc:v1:") {
			t.Fatalf("快照字段 %s 未加密: %q", field, raw)
		}
		if strings.Contains(raw, "旧模板") || strings.Contains(raw, "旧描述") || strings.Contains(raw, `"theme":"sakura"`) || strings.Contains(raw, "初始版本") {
			t.Fatalf("快照字段 %s 密文中含明文: %q", field, raw)
		}
	}
	got, err := opened.GetFormTemplateVersion(context.Background(), tplID, 1)
	if err != nil {
		t.Fatalf("读取 v1 快照失败: %v", err)
	}
	if got.CreatedByName != "保存人" || got.Schema.Version != 1 || len(got.Schema.Rules) != 1 ||
		got.Schema.Settings["theme"] != "sakura" {
		t.Fatalf("v1 快照明细异常: %+v", got)
	}
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var snapshotCount int
	if err := reopened.DB().QueryRow(`SELECT COUNT(1) FROM form_template_versions WHERE template_id = ?`, tplID).Scan(&snapshotCount); err != nil || snapshotCount != 1 {
		t.Fatalf("重复打开后快照数量=%d err=%v", snapshotCount, err)
	}
	if got, err := reopened.GetFormTemplate(context.Background(), tplID); err != nil || got.Version != 1 {
		t.Fatalf("重复打开后模板状态异常: %+v err=%v", got, err)
	}
}

// TestMigrationUpgradesV10ToV11GlobalSettingsAndGeofence 验证从 010 升级到 011：
// 创建 app_settings 单行表并写入默认空配置、为 forms/form_submissions 增加位置门禁审计列，
// 且仅内置 admin 角色补齐 settings:write，operator 与自定义角色不变；旧数据保留。
func TestMigrationUpgradesV10ToV11GlobalSettingsAndGeofence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade-v10.db")
	raw := openRawDB(t, path)
	all, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]migration, 0, 10)
	for _, m := range all {
		if m.Version <= 10 {
			prefix = append(prefix, m)
		}
	}
	st := &Store{db: raw}
	if err := st.applyMigrations(context.Background(), prefix); err != nil {
		t.Fatalf("应用 1~10 迁移失败: %v", err)
	}
	for _, item := range []struct {
		code  string
		perms string
		sys   int
	}{
		{"admin", `["link:read","settings:read"]`, 1},
		{"operator", `["link:read"]`, 1},
		{"custom", `["link:read"]`, 0},
	} {
		if _, err := raw.Exec(`INSERT INTO roles(code, name, permissions, is_system, created_at, updated_at)
			VALUES(?, ?, ?, ?, 1, 1)`, item.code, item.code, item.perms, item.sys); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec(`INSERT INTO forms(name, description, public_id, fields_json, version, status, password_hash, password_version, allow_edit, created_at, updated_at)
		VALUES('旧表单', '', 'oldpublic12345678', '{"version":1,"rules":[],"settings":{}}', 2, 1, '', 1, 1, 1700000000, 1700000000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO form_submissions(form_id, form_version, schema_json, data_json, edit_token_hash, revision, ip, ua, created_at, updated_at)
		VALUES(1, 2, '{"version":1,"rules":[],"settings":{}}', '{"name":"旧提交"}', 'hash', 1, '1.1.1.1', 'ua', 1700000001, 1700000001)`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	opened, err := Open(path)
	if err != nil {
		t.Fatalf("升级到 011 失败: %v", err)
	}
	defer opened.Close()
	versions := queryVersions(t, opened.DB())
	if versions[11] != "011_global_settings_geofence.sql" {
		t.Fatalf("011 迁移未记录: %v", versions)
	}
	// 全局配置默认单行。
	cfg, err := opened.GetAppSettings(context.Background())
	if err != nil {
		t.Fatalf("读取默认全局配置失败: %v", err)
	}
	if cfg.ID != 1 || cfg.AmapJSAPIKey != "" || cfg.S3Endpoint != "" || cfg.UpdatedAt != 0 {
		t.Fatalf("默认全局配置异常: %+v", cfg)
	}
	var revision int
	if err := opened.DB().QueryRow(`SELECT geofence_revision FROM forms WHERE public_id = 'oldpublic12345678'`).Scan(&revision); err != nil || revision != 0 {
		t.Fatalf("旧表单 geofence_revision=%d err=%v", revision, err)
	}
	old, err := opened.GetFormByPublicID(context.Background(), "oldpublic12345678")
	if err != nil || old.Version != 2 || old.Schema.Version != 1 {
		t.Fatalf("旧表单数据丢失: %+v err=%v", old, err)
	}
	subs, total, err := opened.ListFormSubmissions(context.Background(), FormSubmissionFilter{FormID: old.ID})
	if err != nil || total != 1 || len(subs) != 1 || subs[0].Data["name"] != "旧提交" || subs[0].LocationVerification != nil {
		t.Fatalf("旧提交数据异常: %+v total=%d err=%v", subs, total, err)
	}
	adminRole, _ := opened.GetRoleByCode(context.Background(), "admin")
	if !containsString(adminRole.Permissions, "settings:write") || !containsString(adminRole.Permissions, "link:read") {
		t.Fatalf("admin 权限补齐异常: %v", adminRole.Permissions)
	}
	operatorRole, _ := opened.GetRoleByCode(context.Background(), "operator")
	if containsString(operatorRole.Permissions, "settings:write") {
		t.Fatalf("operator 不应获得 settings:write: %v", operatorRole.Permissions)
	}
	customRole, _ := opened.GetRoleByCode(context.Background(), "custom")
	if containsString(customRole.Permissions, "settings:write") {
		t.Fatalf("自定义角色不应被修改: %v", customRole.Permissions)
	}
}

// TestMigrationUpgradesV11ToV12SubmissionLifecycle 验证从 011 升级到 012：
// 旧提交记录默认未删除、来源 public、创建人/删除人为空，且无补写操作日志；日志表与索引创建成功。
func TestMigrationUpgradesV11ToV12SubmissionLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade-v11.db")
	raw := openRawDB(t, path)
	all, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]migration, 0, 11)
	for _, m := range all {
		if m.Version <= 11 {
			prefix = append(prefix, m)
		}
	}
	if len(prefix) != 11 {
		t.Fatalf("1~11 迁移数量=%d", len(prefix))
	}
	st := &Store{db: raw}
	if err := st.applyMigrations(context.Background(), prefix); err != nil {
		t.Fatalf("应用 1~11 迁移失败: %v", err)
	}
	if _, err := raw.Exec(`INSERT INTO forms(name, description, public_id, fields_json, version, status, password_hash, password_version, allow_edit, created_at, updated_at)
		VALUES('旧表单', '', 'oldpublic12345678', '{"version":1,"rules":[],"settings":{}}', 1, 1, '', 1, 1, 1700000000, 1700000000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO form_submissions(form_id, form_version, schema_json, data_json, edit_token_hash, revision, ip, ua, created_at, updated_at)
		VALUES(1, 1, '{"version":1,"rules":[],"settings":{}}', '{"name":"旧提交"}', 'hash', 1, '1.1.1.1', 'ua', 1700000001, 1700000001)`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	opened, err := Open(path)
	if err != nil {
		t.Fatalf("升级到 012 失败: %v", err)
	}
	defer opened.Close()
	versions := queryVersions(t, opened.DB())
	if versions[12] != "012_form_submission_lifecycle.sql" {
		t.Fatalf("012 迁移未记录: %v", versions)
	}
	if !tableExists(t, opened.DB(), "form_submission_logs") {
		t.Fatal("缺少 form_submission_logs 表")
	}
	ctx := context.Background()
	subs, total, err := opened.ListFormSubmissions(ctx, FormSubmissionFilter{FormID: 1})
	if err != nil || total != 1 || len(subs) != 1 {
		t.Fatalf("旧提交默认列表查询异常: total=%d err=%v", total, err)
	}
	old := subs[0]
	if old.DeletedAt != 0 || old.DeletedBy != nil || old.Source != model.FormSubmissionSourcePublic ||
		old.CreatedBy != nil || old.Data["name"] != "旧提交" {
		t.Fatalf("旧提交默认字段异常: %+v", old)
	}
	logs, err := opened.ListFormSubmissionLogs(ctx, 1, old.ID)
	if err != nil || len(logs) != 0 {
		t.Fatalf("旧提交不应自动补写日志: %+v err=%v", logs, err)
	}
	// 升级后可按 deleted 状态筛选与恢复状态机正常工作。
	restored, err := opened.RestoreFormSubmission(ctx, 1, old.ID, nil)
	if err == nil || model.ErrorCode(err) != "conflict" || restored != nil {
		t.Fatalf("未删除旧记录恢复应返回 conflict: %+v err=%v", restored, err)
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
