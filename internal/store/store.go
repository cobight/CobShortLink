package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/cobight/CobShortLink/internal/datacrypt"
	"github.com/cobight/CobShortLink/internal/model"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// migration 表示一个按版本号顺序执行的 SQL 迁移文件。
type migration struct {
	Version int
	Name    string
	Body    string
}

// legacyMigration 表示旧版文件名主键迁移表中的一行记录。
type legacyMigration struct {
	Version   int
	Name      string
	AppliedAt int64
}

// Store 持有 SQLite 句柄。所有访问均通过显式 SQL 完成，
// 不使用 ORM。单连接符合 SQLite 的单写者模型。
type Store struct {
	db   *sql.DB
	keys *datacrypt.Keyring
}

// SchemaVersionUpdate 描述一次需要写回 config.json 的 schemaVersion 变更。
type SchemaVersionUpdate struct {
	// Version 是写回后的版本号。
	Version int
	// Previous 是本次变更前的版本号（对齐时为配置原值，迁移时为上一个已应用版本）。
	Previous int
	// Reason 为 "aligned"（配置版本落后于数据库实际，自动对齐）或 "migrated"（刚提交新迁移）。
	Reason string
	// Migration 是刚应用的迁移文件名（仅 Reason="migrated" 时有效）。
	Migration string
}

// OpenOptions 控制按 config.json 版本号驱动的数据库迁移行为。
type OpenOptions struct {
	// SchemaVersion 是 config.json 中的 schemaVersion；缺失或旧配置为 0。
	SchemaVersion int
	// OnSchemaVersionUpdate 在版本对齐或每个迁移事务成功提交后调用，用于原子写回 config.json。
	// 返回错误会中止启动（已提交的迁移与数据库记录保持有效，下次启动会据此对齐）。
	OnSchemaVersionUpdate func(SchemaVersionUpdate) error
}

// Open 从环境变量读取字段加密主密钥并打开数据库。
func Open(path string) (*Store, error) {
	keys, err := datacrypt.KeyringFromEnv()
	if err != nil {
		return nil, fmt.Errorf("加载字段加密主密钥失败: %w", err)
	}
	return OpenWithKeyring(path, keys)
}

// OpenWithKeyring 创建数据库（如需要）、按默认配置（schemaVersion=0）执行内嵌 schema 迁移，
// 然后执行应用层字段加密迁移/密钥轮换。主密钥缺失时拒绝打开。
func OpenWithKeyring(path string, keys *datacrypt.Keyring) (*Store, error) {
	return OpenWithKeyringVersioned(path, keys, OpenOptions{})
}

// OpenWithKeyringVersioned 创建数据库、按配置版本号与数据库 schema_migrations 的差异执行迁移，
// 然后执行应用层字段加密迁移/密钥轮换。主密钥缺失时拒绝打开。
func OpenWithKeyringVersioned(path string, keys *datacrypt.Keyring, opts OpenOptions) (*Store, error) {
	if keys == nil {
		return nil, fmt.Errorf("字段加密主密钥未初始化")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=secure_delete(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	if _, err := db.ExecContext(context.Background(), `PRAGMA secure_delete = ON`); err != nil {
		db.Close()
		return nil, fmt.Errorf("开启 secure_delete 失败: %w", err)
	}
	// 数据库包含密码哈希与会话哈希；保持
	// 仅服务用户可读（非 POSIX 系统上为尽力而为）。
	_ = os.Chmod(path, 0o600)
	s := &Store{db: db, keys: keys}
	if err := s.migrateVersioned(context.Background(), opts); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.migrateFieldEncryption(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) DB() *sql.DB { return s.db }

// loadMigrations 读取内嵌迁移文件并按版本号升序排列。
// 约定文件名以“数字下划线”开头，例如 008_forms.sql，版本号必须唯一且递增。
func loadMigrations() ([]migration, error) {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("读取迁移目录失败: %w", err)
	}
	out := make([]migration, 0, len(entries))
	seen := map[int]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		name := e.Name()
		cut := strings.IndexByte(name, '_')
		if cut <= 0 {
			return nil, fmt.Errorf("迁移文件名缺少版本前缀: %s", name)
		}
		version, err := strconv.Atoi(name[:cut])
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("迁移文件名版本号非法: %s", name)
		}
		if prev, ok := seen[version]; ok {
			return nil, fmt.Errorf("迁移版本号重复: %d（%s 与 %s）", version, prev, name)
		}
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return nil, fmt.Errorf("读取迁移 %s 失败: %w", name, err)
		}
		seen[version] = name
		out = append(out, migration{Version: version, Name: name, Body: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i := 1; i < len(out); i++ {
		if out[i].Version == out[i-1].Version {
			return nil, fmt.Errorf("迁移版本号重复: %d", out[i].Version)
		}
	}
	return out, nil
}

// LatestSchemaVersion 返回内嵌 SQL 迁移的最大版本号（从文件名自动解析，不写死）。
func LatestSchemaVersion() (int, error) {
	migrations, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	latest := 0
	for _, m := range migrations {
		if m.Version > latest {
			latest = m.Version
		}
	}
	return latest, nil
}

// migrateVersioned 加载内嵌迁移并按配置版本号驱动应用到当前数据库。
func (s *Store) migrateVersioned(ctx context.Context, opts OpenOptions) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	return s.applyVersionedMigrations(ctx, migrations, opts)
}

// applyMigrations 保留直接调用语义：按 schemaVersion=0 对传入迁移列表进行版本化应用。
func (s *Store) applyMigrations(ctx context.Context, migrations []migration) error {
	return s.applyVersionedMigrations(ctx, migrations, OpenOptions{})
}

// applyVersionedMigrations 负责迁移表初始化、旧格式迁移表升级，并按版本差顺序执行迁移。
// 每个迁移在独立事务中执行 SQL 并写入 schema_migrations；失败回滚且不记录版本。
// schema_migrations 继续保留用于审计与兼容旧库，config.json 的 schemaVersion 是启动迁移的驱动版本。
func (s *Store) applyVersionedMigrations(ctx context.Context, migrations []migration, opts OpenOptions) error {
	if err := s.ensureMigrationTable(ctx); err != nil {
		return err
	}
	applied, err := s.loadAppliedVersions(ctx)
	if err != nil {
		return err
	}
	latest := 0
	for _, m := range migrations {
		if m.Version > latest {
			latest = m.Version
		}
	}
	appliedMax := 0
	for version := range applied {
		if version > appliedMax {
			appliedMax = version
		}
	}
	if opts.SchemaVersion < 0 {
		return fmt.Errorf("配置 schemaVersion=%d 非法：不能为负数", opts.SchemaVersion)
	}
	if opts.SchemaVersion > latest {
		return fmt.Errorf(
			"配置 schemaVersion=%d 高于当前程序支持的最新数据库迁移版本 %d，已拒绝启动（请检查 config.json 是否被手动改高，或使用了旧版本程序）",
			opts.SchemaVersion, latest)
	}
	if appliedMax > latest {
		return fmt.Errorf(
			"数据库已应用迁移版本 %d 高于当前程序支持的最新版本 %d，已拒绝启动（请升级程序或恢复数据库备份）",
			appliedMax, latest)
	}
	if opts.SchemaVersion > appliedMax {
		return fmt.Errorf(
			"配置 schemaVersion=%d 高于数据库实际已应用迁移版本 %d，版本不一致，已拒绝启动（配置版本不能超前于数据库；请检查是否手动修改 config.json 或数据库被回退）",
			opts.SchemaVersion, appliedMax)
	}

	effective := opts.SchemaVersion
	if opts.SchemaVersion < appliedMax {
		effective = appliedMax
		if opts.OnSchemaVersionUpdate != nil {
			if err := opts.OnSchemaVersionUpdate(SchemaVersionUpdate{
				Version:  effective,
				Previous: opts.SchemaVersion,
				Reason:   "aligned",
			}); err != nil {
				return fmt.Errorf("配置 schemaVersion 对齐数据库版本 %d 时写回失败: %w", effective, err)
			}
		}
	}
	for _, m := range migrations {
		if m.Version <= effective {
			continue
		}
		if _, ok := applied[m.Version]; ok {
			effective = m.Version
			continue
		}
		if err := s.execMigration(ctx, m); err != nil {
			return err
		}
		applied[m.Version] = m.Name
		previous := effective
		effective = m.Version
		if opts.OnSchemaVersionUpdate != nil {
			if err := opts.OnSchemaVersionUpdate(SchemaVersionUpdate{
				Version:   effective,
				Previous:  previous,
				Reason:    "migrated",
				Migration: m.Name,
			}); err != nil {
				return fmt.Errorf("迁移 %s 已提交但写回配置 schemaVersion=%d 失败: %w", m.Name, effective, err)
			}
		}
	}
	return nil
}

// ensureMigrationTable 在空库中创建版本表，并把旧版文件名主键的
// schema_migrations(version TEXT) 无损转换为新版本号主键结构。
func (s *Store) ensureMigrationTable(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始迁移表检查事务失败: %w", err)
	}
	rollback := func(err error) error {
		_ = tx.Rollback()
		return err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&exists); err != nil {
		return rollback(fmt.Errorf("检查迁移表失败: %w", err))
	}
	if exists == 0 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE schema_migrations (
			version    INTEGER PRIMARY KEY,
			name       TEXT    NOT NULL,
			applied_at INTEGER NOT NULL
		)`); err != nil {
			return rollback(fmt.Errorf("创建迁移表失败: %w", err))
		}
		return tx.Commit()
	}

	cols, err := migrationTableColumns(ctx, tx)
	if err != nil {
		return rollback(err)
	}
	versionType, hasVersion := cols["version"]
	_, hasName := cols["name"]
	_, hasAppliedAt := cols["applied_at"]
	// 已是新结构：version 为整数主键，且存在 name/applied_at。
	if hasVersion && strings.EqualFold(strings.TrimSpace(versionType), "INTEGER") && hasName && hasAppliedAt {
		_ = tx.Rollback()
		return nil
	}
	if !hasVersion {
		return rollback(fmt.Errorf("旧迁移表 schema_migrations 缺少 version 列，无法安全升级"))
	}
	if !hasName && !hasAppliedAt {
		return rollback(fmt.Errorf("旧迁移表 schema_migrations 结构异常，无法安全升级"))
	}

	// 读取旧表记录（旧版为 version TEXT 文件名、applied_at INTEGER）。
	query := `SELECT version, applied_at FROM schema_migrations`
	if !hasAppliedAt {
		query = `SELECT version, 0 FROM schema_migrations`
	}
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return rollback(fmt.Errorf("读取旧迁移记录失败: %w", err))
	}
	legacy := make([]legacyMigration, 0)
	seen := map[int]bool{}
	for rows.Next() {
		var rawVersion any
		var appliedAt int64
		if err := rows.Scan(&rawVersion, &appliedAt); err != nil {
			rows.Close()
			return rollback(fmt.Errorf("扫描旧迁移记录失败: %w", err))
		}
		version, err := parseLegacyVersion(fmt.Sprint(rawVersion))
		if err != nil {
			rows.Close()
			return rollback(err)
		}
		if seen[version] {
			rows.Close()
			return rollback(fmt.Errorf("旧迁移表存在重复版本号: %d", version))
		}
		seen[version] = true
		legacy = append(legacy, legacyMigration{Version: version, Name: fmt.Sprint(rawVersion), AppliedAt: appliedAt})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return rollback(fmt.Errorf("读取旧迁移记录失败: %w", err))
	}
	rows.Close()

	if _, err := tx.ExecContext(ctx, `ALTER TABLE schema_migrations RENAME TO schema_migrations_legacy`); err != nil {
		return rollback(fmt.Errorf("重命名旧迁移表失败: %w", err))
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT    NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return rollback(fmt.Errorf("重建迁移表失败: %w", err))
	}
	for _, item := range legacy {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`,
			item.Version, item.Name, item.AppliedAt); err != nil {
			return rollback(fmt.Errorf("迁移旧版本记录失败: %w", err))
		}
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE schema_migrations_legacy`); err != nil {
		return rollback(fmt.Errorf("清理旧迁移表失败: %w", err))
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交迁移表升级失败: %w", err)
	}
	return nil
}

// migrationTableColumns 返回 PRAGMA table_info(schema_migrations) 的列名到声明类型映射。
func migrationTableColumns(ctx context.Context, tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(schema_migrations)`)
	if err != nil {
		return nil, fmt.Errorf("读取迁移表结构失败: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("解析迁移表结构失败: %w", err)
		}
		out[strings.ToLower(name)] = colType
	}
	return out, rows.Err()
}

// parseLegacyVersion 从旧迁移记录的版本字符串（如 001_rbac.sql）解析版本号。
func parseLegacyVersion(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("旧迁移记录版本号为空")
	}
	if cut := strings.IndexByte(s, '_'); cut > 0 {
		s = s[:cut]
	}
	version, err := strconv.Atoi(s)
	if err != nil || version <= 0 {
		return 0, fmt.Errorf("旧迁移记录版本号无法解析: %s", raw)
	}
	return version, nil
}

// loadAppliedVersions 读取已执行迁移的版本号集合。
func (s *Store) loadAppliedVersions(ctx context.Context) (map[int]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version, name FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("读取已执行迁移失败: %w", err)
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var version int
		var name string
		if err := rows.Scan(&version, &name); err != nil {
			return nil, fmt.Errorf("解析已执行迁移失败: %w", err)
		}
		out[version] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取已执行迁移失败: %w", err)
	}
	return out, nil
}

// execMigration 在单个事务中执行迁移 SQL 并记录版本号。
func (s *Store) execMigration(ctx context.Context, m migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始迁移 %s 事务失败: %w", m.Name, err)
	}
	if _, err := tx.ExecContext(ctx, m.Body); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("执行迁移 %s 失败: %w", m.Name, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`,
		m.Version, m.Name, now()); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("记录迁移 %s 失败: %w", m.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交迁移 %s 失败: %w", m.Name, err)
	}
	return nil
}

func now() int64 { return timeNow() }

// translate 将驱动错误映射为领域错误，使处理函数无需
// 导入 SQLite 细节即可返回稳定错误码。
func translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotFound
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed: unique") {
		return model.NewError("conflict", "数据已存在，请检查唯一字段")
	}
	if strings.Contains(msg, "foreign key constraint") {
		return model.NewError("in_use", "存在关联数据，无法完成操作")
	}
	return err
}
