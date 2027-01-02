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
	if versions[8] != "008_forms.sql" || versions[9] != "009_form_notifications.sql" {
		t.Fatalf("008/009 迁移未记录: %v", versions)
	}
	for _, table := range []string{"form_templates", "forms", "form_submissions", "form_notifications", "form_notification_deliveries", "roles", "links", "media"} {
		if !tableExists(t, st.DB(), table) {
			t.Fatalf("缺少表 %s", table)
		}
	}
	var appliedAt int64
	if err := st.DB().QueryRow(`SELECT applied_at FROM schema_migrations WHERE version = 9`).Scan(&appliedAt); err != nil || appliedAt <= 0 {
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
	if versions[1] != "001_rbac.sql" || versions[7] != "007_user_media.sql" || versions[8] != "008_forms.sql" || versions[9] != "009_form_notifications.sql" {
		t.Fatalf("版本记录不符合预期: %v", versions)
	}
	if !tableExists(t, st.DB(), "forms") || !tableExists(t, st.DB(), "form_notifications") {
		t.Fatal("008/009 表单通知表未创建")
	}
	ctx := context.Background()
	admin, err := st.GetRoleByCode(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, perm := range []string{"form:template:read", "form:template:write", "form:read", "form:write", "form:submission:read", "form:submission:delete"} {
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
	for _, perm := range []string{"form:template:write", "form:submission:delete"} {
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
	for _, perm := range []string{"form:template:write", "form:write", "form:submission:read", "form:submission:delete"} {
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
	if len(versions) != 9 || versions[1] != "001_rbac.sql" || versions[8] != "008_forms.sql" || versions[9] != "009_form_notifications.sql" {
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

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
