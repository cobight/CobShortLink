package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cobight/CobShortLink/internal/datacrypt"
)

func testKeyring(t *testing.T) *datacrypt.Keyring {
	t.Helper()
	ring, err := datacrypt.NewKeyring(testMasterKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

// TestVersionedMigrationsFreshDatabase 验证全新库按 schemaVersion=0 顺序执行全部内嵌迁移，
// 每个成功迁移都会回调写回版本，最终版本等于自动解析的 latest，重复打开幂等。
func TestVersionedMigrationsFreshDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh-versioned.db")
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	latest, err := LatestSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	if latest != migrations[len(migrations)-1].Version || latest < 11 {
		t.Fatalf("latest=%d 应为最大迁移号 %d", latest, migrations[len(migrations)-1].Version)
	}
	var persisted int
	var updates []SchemaVersionUpdate
	opts := OpenOptions{
		SchemaVersion: 0,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			persisted = u.Version
			return nil
		},
	}
	st, err := OpenWithKeyringVersioned(path, testKeyring(t), opts)
	if err != nil {
		t.Fatalf("全新库迁移失败: %v", err)
	}
	if persisted != latest {
		t.Fatalf("最终写回版本=%d，期望 latest=%d", persisted, latest)
	}
	if len(updates) != len(migrations) {
		t.Fatalf("应按顺序收到 %d 次迁移回调，实际 %d", len(migrations), len(updates))
	}
	for i, u := range updates {
		want := migrations[i]
		if u.Reason != "migrated" || u.Version != want.Version || u.Migration != want.Name {
			t.Fatalf("第 %d 次回调异常: %+v 期望版本 %d 名称 %s", i, u, want.Version, want.Name)
		}
	}
	versions := queryVersions(t, st.DB())
	if len(versions) != len(migrations) {
		t.Fatalf("schema_migrations 记录数=%d 期望=%d", len(versions), len(migrations))
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// 重复启动：版本相等且无待执行迁移，不重复执行也不回调改写配置。
	called := false
	st2, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{
		SchemaVersion: latest,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			called = true
			return nil
		},
	})
	if err != nil {
		t.Fatalf("重复打开失败: %v", err)
	}
	defer st2.Close()
	if called {
		t.Fatal("版本相等且无待执行迁移时不应回调写配置")
	}
	if len(queryVersions(t, st2.DB())) != len(migrations) {
		t.Fatal("重复打开不应改变 schema_migrations")
	}
}

// TestVersionedMigrationsOldDBAlignsConfigVersion 验证旧库已有 schema_migrations 但 config.json
// 缺失/落后 schemaVersion 时自动对齐到数据库最大已应用版本并写回，不重跑旧迁移（含 010/011）。
func TestVersionedMigrationsOldDBAlignsConfigVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old-align.db")
	latest, err := LatestSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{SchemaVersion: 0})
	if err != nil {
		t.Fatal(err)
	}
	before := queryVersions(t, st.DB())
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// 配置缺失版本（0）→ 对齐到 applied=latest，不执行任何迁移。
	var updates []SchemaVersionUpdate
	aligned, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{
		SchemaVersion: 0,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("旧库对齐失败（可能重复执行了非幂等迁移）: %v", err)
	}
	if len(updates) != 1 || updates[0].Reason != "aligned" || updates[0].Version != latest || updates[0].Previous != 0 {
		t.Fatalf("应对齐到 %d 并写回一次，实际 %+v", latest, updates)
	}
	after := queryVersions(t, aligned.DB())
	if len(after) != len(before) {
		t.Fatalf("对齐不应改变迁移记录: before=%v after=%v", before, after)
	}
	_ = aligned.Close()

	// 配置落后（9 < latest）同样对齐到 applied=latest。
	updates = nil
	behind, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{
		SchemaVersion: 9,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("配置落后对齐失败: %v", err)
	}
	defer behind.Close()
	if len(updates) != 1 || updates[0].Reason != "aligned" || updates[0].Version != latest || updates[0].Previous != 9 {
		t.Fatalf("配置落后应写回 aligned=%d，实际 %+v", latest, updates)
	}
}

// TestVersionedMigrationsUpgradeFromV9 验证 config.schemaVersion=9 时只按顺序执行 010、011，
// 旧迁移不重复执行并保留原有记录。
func TestVersionedMigrationsUpgradeFromV9(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade-v9-versioned.db")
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
	seeder := &Store{db: raw}
	if err := seeder.applyMigrations(context.Background(), prefix); err != nil {
		t.Fatalf("预置 1~9 迁移失败: %v", err)
	}
	var appliedAtBefore int64
	if err := raw.QueryRow(`SELECT applied_at FROM schema_migrations WHERE version = 1`).Scan(&appliedAtBefore); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	var updates []SchemaVersionUpdate
	persisted := 9
	st, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{
		SchemaVersion: 9,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			persisted = u.Version
			return nil
		},
	})
	if err != nil {
		t.Fatalf("从 schemaVersion=9 升级失败: %v", err)
	}
	defer st.Close()
	if persisted != 12 {
		t.Fatalf("升级后版本=%d，期望 12", persisted)
	}
	if len(updates) != 3 {
		t.Fatalf("应只执行 010、011、012 三次迁移，实际 %+v", updates)
	}
	for i, want := range []struct {
		version int
		name    string
	}{{10, "010_form_template_versions.sql"}, {11, "011_global_settings_geofence.sql"}, {12, "012_form_submission_lifecycle.sql"}} {
		u := updates[i]
		if u.Reason != "migrated" || u.Version != want.version || u.Migration != want.name {
			t.Fatalf("第 %d 次升级回调异常: %+v", i, u)
		}
	}
	versions := queryVersions(t, st.DB())
	for _, m := range all {
		if versions[m.Version] != m.Name {
			t.Fatalf("迁移记录缺失或不匹配: version %d got %q want %q", m.Version, versions[m.Version], m.Name)
		}
	}
	var appliedAtAfter int64
	if err := st.DB().QueryRow(`SELECT applied_at FROM schema_migrations WHERE version = 1`).Scan(&appliedAtAfter); err != nil {
		t.Fatal(err)
	}
	if appliedAtBefore != appliedAtAfter {
		t.Fatal("已应用的旧迁移不应被重复执行")
	}
}

// TestVersionedMigrationsRejectsInconsistentVersions 验证配置版本高于数据库、配置版本高于
// 当前程序 latest、数据库版本高于当前程序均拒绝启动并给出清晰提示。
func TestVersionedMigrationsRejectsInconsistentVersions(t *testing.T) {
	latest, err := LatestSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}

	// 全新空库但配置版本领先于数据库实际（applied=0）。
	freshPath := filepath.Join(t.TempDir(), "fresh-ahead.db")
	if _, err := OpenWithKeyringVersioned(freshPath, testKeyring(t), OpenOptions{SchemaVersion: 1}); err == nil {
		t.Fatal("配置版本高于数据库实际应拒绝启动")
	} else if !strings.Contains(err.Error(), "高于数据库实际已应用迁移版本") || !strings.Contains(err.Error(), "已拒绝启动") {
		t.Fatalf("配置高于数据库错误提示不清晰: %v", err)
	}

	// 配置版本高于程序支持的最新迁移版本。
	latestPath := filepath.Join(t.TempDir(), "config-ahead.db")
	if _, err := OpenWithKeyringVersioned(latestPath, testKeyring(t), OpenOptions{SchemaVersion: latest + 1}); err == nil {
		t.Fatal("配置版本高于 latest 应拒绝启动")
	} else if !strings.Contains(err.Error(), "高于当前程序支持的最新数据库迁移版本") || !strings.Contains(err.Error(), "已拒绝启动") {
		t.Fatalf("配置高于 latest 错误提示不清晰: %v", err)
	}

	// 数据库已应用版本高于当前程序支持的最新版本。
	dbAheadPath := filepath.Join(t.TempDir(), "db-ahead.db")
	st, err := OpenWithKeyringVersioned(dbAheadPath, testKeyring(t), OpenOptions{SchemaVersion: 0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`, latest+1, "999_future.sql", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWithKeyringVersioned(dbAheadPath, testKeyring(t), OpenOptions{SchemaVersion: latest}); err == nil {
		t.Fatal("数据库版本高于程序最新版本应拒绝启动")
	} else if !strings.Contains(err.Error(), "数据库已应用迁移版本") || !strings.Contains(err.Error(), "已拒绝启动") {
		t.Fatalf("数据库版本过高错误提示不清晰: %v", err)
	}
}

// TestVersionedMigrationsFailureRollsBackAndVersionStops 验证迁移失败时事务回滚、失败版本不记录，
// 配置版本停留在已完成的前序迁移；修复后从该版本继续且不重复执行已完成迁移。
func TestVersionedMigrationsFailureRollsBackAndVersionStops(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versioned-failure.db")
	raw := openRawDB(t, path)
	st := &Store{db: raw}
	ctx := context.Background()
	persisted := 0
	var updates []SchemaVersionUpdate
	opts := OpenOptions{
		SchemaVersion: 0,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			persisted = u.Version
			return nil
		},
	}
	bad := []migration{
		{Version: 1, Name: "001_ok.sql", Body: `CREATE TABLE t_one(id INTEGER PRIMARY KEY);`},
		{Version: 2, Name: "002_ok.sql", Body: `CREATE TABLE t_two(id INTEGER PRIMARY KEY);`},
		{Version: 3, Name: "003_bad.sql", Body: `CREATE TABLE t_three(id INTEGER PRIMARY KEY); INSERT INTO missing_table(id) VALUES (1);`},
	}
	err := st.applyVersionedMigrations(ctx, bad, opts)
	if err == nil {
		t.Fatal("期望 003 迁移失败")
	}
	if persisted != 2 {
		t.Fatalf("失败后配置版本应停在 2，实际 %d", persisted)
	}
	if len(updates) != 2 || updates[0].Version != 1 || updates[1].Version != 2 {
		t.Fatalf("失败前应写回已完成版本 1、2，实际 %+v", updates)
	}
	if !tableExists(t, raw, "t_one") || !tableExists(t, raw, "t_two") || tableExists(t, raw, "t_three") {
		t.Fatal("失败迁移应整体回滚，已完成迁移保留")
	}
	versions := queryVersions(t, raw)
	if len(versions) != 2 || versions[1] != "001_ok.sql" || versions[2] != "002_ok.sql" {
		t.Fatalf("失败版本不应记录: %v", versions)
	}
	if _, err := raw.Exec(`INSERT INTO t_one(id) VALUES (101)`); err != nil {
		t.Fatal(err)
	}

	// 修复后从 persisted=2 继续，只执行版本 3。
	updates = nil
	fixed := []migration{
		bad[0], bad[1],
		{Version: 3, Name: "003_bad.sql", Body: `CREATE TABLE t_three(id INTEGER PRIMARY KEY);`},
	}
	if err := st.applyVersionedMigrations(ctx, fixed, OpenOptions{
		SchemaVersion: persisted,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			persisted = u.Version
			return nil
		},
	}); err != nil {
		t.Fatalf("修复后继续迁移失败: %v", err)
	}
	if persisted != 3 || len(updates) != 1 || updates[0].Version != 3 {
		t.Fatalf("修复后应只执行版本 3: persisted=%d updates=%+v", persisted, updates)
	}
	if !tableExists(t, raw, "t_three") {
		t.Fatal("修复后应创建 t_three")
	}
	var n int
	if err := raw.QueryRow(`SELECT COUNT(1) FROM t_one WHERE id = 101`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("已完成迁移不应重复执行并破坏数据: n=%d err=%v", n, err)
	}
}

// TestVersionedMigrationsUpgradeFailureKeepsCompletedVersion 验证从 9 升级到 11 时若 011 失败，
// 010 已提交并写回版本 10，011 回滚且版本不推进到 11；修复后可继续执行 011。
func TestVersionedMigrationsUpgradeFailureKeepsCompletedVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade-v9-fail.db")
	raw := openRawDB(t, path)
	ctx := context.Background()
	base := make([]migration, 0, 9)
	for i := 1; i <= 9; i++ {
		base = append(base, migration{Version: i, Name: "00" + string(rune('0'+i)) + "_base.sql", Body: "CREATE TABLE IF NOT EXISTS base_" + string(rune('0'+i)) + "(id INTEGER PRIMARY KEY);"})
	}
	st := &Store{db: raw}
	if err := st.applyVersionedMigrations(ctx, base, OpenOptions{}); err != nil {
		t.Fatal(err)
	}
	persisted := 9
	bad := append(append([]migration{}, base...),
		migration{Version: 10, Name: "010_ok.sql", Body: `CREATE TABLE t_ten(id INTEGER PRIMARY KEY);`},
		migration{Version: 11, Name: "011_bad.sql", Body: `ALTER TABLE missing_table ADD COLUMN x INTEGER;`},
	)
	var updates []SchemaVersionUpdate
	err := st.applyVersionedMigrations(ctx, bad, OpenOptions{
		SchemaVersion: 9,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			persisted = u.Version
			return nil
		},
	})
	if err == nil {
		t.Fatal("011 失败应返回错误")
	}
	if persisted != 10 || len(updates) != 1 || updates[0].Version != 10 || updates[0].Reason != "migrated" {
		t.Fatalf("011 失败后应保留并写回版本 10: persisted=%d updates=%+v", persisted, updates)
	}
	if !tableExists(t, raw, "t_ten") {
		t.Fatal("已完成的 010 应保留")
	}
	versions := queryVersions(t, raw)
	if versions[10] != "010_ok.sql" || versions[11] != "" {
		t.Fatalf("schema_migrations 应只记录到 10: %v", versions)
	}
	// 修复 011 后从 10 继续。
	fixed := append(append([]migration{}, base...),
		bad[9],
		migration{Version: 11, Name: "011_bad.sql", Body: `CREATE TABLE t_eleven(id INTEGER PRIMARY KEY);`},
	)
	updates = nil
	if err := st.applyVersionedMigrations(ctx, fixed, OpenOptions{
		SchemaVersion: persisted,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			updates = append(updates, u)
			persisted = u.Version
			return nil
		},
	}); err != nil {
		t.Fatalf("修复 011 失败: %v", err)
	}
	if persisted != 11 || len(updates) != 1 || updates[0].Version != 11 {
		t.Fatalf("修复后应只执行 011: persisted=%d updates=%+v", persisted, updates)
	}
	if !tableExists(t, raw, "t_eleven") {
		t.Fatal("修复后应创建 t_eleven")
	}
}

// TestVersionedMigrationCallbackFailureStopsStartup 验证数据库迁移已提交但写回配置版本失败时拒绝启动，
// 下次启动按数据库已应用版本对齐而不是重复执行迁移。
func TestVersionedMigrationCallbackFailureStopsStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "callback-fail.db")
	sentinel := errors.New("配置只读")
	_, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{
		SchemaVersion: 0,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			return sentinel
		},
	})
	if err == nil || !errors.Is(err, sentinel) {
		t.Fatalf("配置写回失败应中止启动并保留原因: %v", err)
	}
	// 001 已提交并记录，重新打开时 schemaVersion=0 会对齐到已应用最大版本后继续执行其余迁移。
	var persisted int
	var aligned bool
	st, err := OpenWithKeyringVersioned(path, testKeyring(t), OpenOptions{
		SchemaVersion: 0,
		OnSchemaVersionUpdate: func(u SchemaVersionUpdate) error {
			if u.Reason == "aligned" {
				aligned = true
			}
			persisted = u.Version
			return nil
		},
	})
	if err != nil {
		t.Fatalf("写回失败后重新启动失败: %v", err)
	}
	defer st.Close()
	if !aligned {
		t.Fatal("重新启动应对齐数据库已应用的迁移版本")
	}
	latest, _ := LatestSchemaVersion()
	if persisted != latest {
		t.Fatalf("重新启动后最终版本=%d，期望 %d", persisted, latest)
	}
}
