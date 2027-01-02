package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/cobight/CobShortLink/internal/datacrypt"
)

// encryptedColumnSpec 描述一张表中需要应用层加密的列。
// IDColumn 是该表用于 AAD 绑定与定位更新的记录标识列（通常为 id，form_notifications 为 form_id）。
type encryptedColumnSpec struct {
	Table    string
	IDColumn string
	Columns  []string
}

// encryptedColumnSpecs 是全部需要加密的表与列清单。
// 明文保留仅限索引、排序、关联与分页所需的最小字段。
var encryptedColumnSpecs = []encryptedColumnSpec{
	{
		Table: "app_settings", IDColumn: "id",
		Columns: []string{
			"amap_js_api_key", "amap_security_js_code",
			"s3_endpoint", "s3_region", "s3_bucket",
			"s3_access_key_id", "s3_secret_access_key",
			"s3_path_prefix", "s3_public_base_url",
		},
	},
	{
		Table: "form_templates", IDColumn: "id",
		Columns: []string{"name", "description", "fields_json"},
	},
	{
		Table: "form_template_versions", IDColumn: "id",
		Columns: []string{"name", "description", "fields_json", "settings_json", "change_note"},
	},
	{
		Table: "forms", IDColumn: "id",
		Columns: []string{"name", "description", "fields_json", "password_hash"},
	},
	{
		Table: "form_submissions", IDColumn: "id",
		Columns: []string{"schema_json", "data_json", "ip", "ua", "location_verification_json"},
	},
	{
		Table: "form_notifications", IDColumn: "form_id",
		Columns: []string{"wecom_webhook_url", "wecom_secret"},
	},
	{
		Table: "form_notification_deliveries", IDColumn: "id",
		Columns: []string{"last_error"},
	},
	{
		Table: "form_submission_logs", IDColumn: "id",
		Columns: []string{"actor_name", "summary", "detail_json"},
	},
}

// encryptField 使用当前主密钥加密指定表/列/记录 ID 的字段值。
func (s *Store) encryptField(table, column string, id int64, plaintext string) (string, error) {
	if s.keys == nil {
		return "", fmt.Errorf("字段加密密钥环未初始化（%s.%s）", table, column)
	}
	next, err := s.keys.Encrypt(plaintext, datacrypt.ColumnAAD(table, column, id))
	if err != nil {
		return "", fmt.Errorf("加密字段失败（%s.%s 记录 %d）: %w", table, column, id, err)
	}
	return next, nil
}

// decryptField 解密指定表/列/记录 ID 的字段值。
// 空值返回空；非 enc: 前缀的旧明文按兼容模式原样返回；带 enc: 前缀但损坏/密钥不匹配时返回错误。
func (s *Store) decryptField(table, column string, id int64, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if !datacrypt.IsEncrypted(raw) {
		return raw, nil
	}
	if s.keys == nil {
		return "", fmt.Errorf("字段解密密钥环未初始化（%s.%s）", table, column)
	}
	plain, err := s.keys.Decrypt(raw, datacrypt.ColumnAAD(table, column, id))
	if err != nil {
		return "", fmt.Errorf("解密字段失败（%s.%s 记录 %d）: %w", table, column, id, err)
	}
	return plain, nil
}

// encryptMigrationStats 记录启动加密迁移的写入统计。
type encryptMigrationStats struct {
	RowsUpdated   int
	FieldsRewrote int
}

// migrateFieldEncryption 在 schema 迁移后执行应用层字段加密迁移与密钥轮换：
//   - 明文值使用当前主密钥加密；
//   - 旧密钥密文（keyId 非当前）用当前密钥重新加密；
//   - 无法解密的密文直接返回错误并拒绝启动，不静默覆盖；
//   - 发生写入后执行 WAL checkpoint(TRUNCATE) 与 VACUUM 清理残旧明文；
//   - 已全部为当前密文时幂等跳过且不触发 VACUUM。
func (s *Store) migrateFieldEncryption(ctx context.Context) error {
	if s.keys == nil {
		return fmt.Errorf("字段加密密钥环未初始化")
	}
	stats, err := s.rewriteEncryptedColumns(ctx)
	if err != nil {
		return err
	}
	if stats.RowsUpdated == 0 {
		return nil
	}
	if err := s.cleanupEncryptionResidue(ctx); err != nil {
		return err
	}
	return nil
}

// rewriteEncryptedColumns 在单个事务内扫描并重写所有需加密列，返回写入统计。
func (s *Store) rewriteEncryptedColumns(ctx context.Context) (encryptMigrationStats, error) {
	var stats encryptMigrationStats
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return stats, fmt.Errorf("开始字段加密迁移事务失败: %w", err)
	}
	rollback := func(err error) (encryptMigrationStats, error) {
		_ = tx.Rollback()
		return encryptMigrationStats{}, err
	}
	for _, spec := range encryptedColumnSpecs {
		updates, err := s.collectEncryptionUpdates(ctx, tx, spec)
		if err != nil {
			return rollback(err)
		}
		for _, item := range updates {
			cols := make([]string, 0, len(item.values))
			args := make([]any, 0, len(item.values)+1)
			// 按固定列顺序构造 SET 片段，避免 map 遍历顺序导致 SQL 不稳定。
			for _, col := range spec.Columns {
				val, ok := item.values[col]
				if !ok {
					continue
				}
				cols = append(cols, col+" = ?")
				args = append(args, val)
			}
			if len(cols) == 0 {
				continue
			}
			args = append(args, item.id)
			query := fmt.Sprintf("UPDATE %s SET %s WHERE %s = ?",
				spec.Table, strings.Join(cols, ", "), spec.IDColumn)
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return rollback(fmt.Errorf("写入字段加密迁移失败（%s 记录 %d）: %w", spec.Table, item.id, err))
			}
			stats.RowsUpdated++
			stats.FieldsRewrote += len(cols)
		}
	}
	if err := tx.Commit(); err != nil {
		return encryptMigrationStats{}, fmt.Errorf("提交字段加密迁移失败: %w", err)
	}
	return stats, nil
}

type encryptionUpdate struct {
	id     int64
	values map[string]string
}

// collectEncryptionUpdates 读取一张表的全部加密列并计算需要重写的新值。
func (s *Store) collectEncryptionUpdates(ctx context.Context, tx *sql.Tx, spec encryptedColumnSpec) ([]encryptionUpdate, error) {
	quoted := make([]string, 0, len(spec.Columns))
	for _, col := range spec.Columns {
		quoted = append(quoted, col)
	}
	query := fmt.Sprintf("SELECT %s, %s FROM %s ORDER BY %s",
		spec.IDColumn, strings.Join(quoted, ", "), spec.Table, spec.IDColumn)
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("扫描加密表 %s 失败: %w", spec.Table, err)
	}
	updates := make([]encryptionUpdate, 0)
	for rows.Next() {
		var id int64
		raws := make([]sql.NullString, len(spec.Columns))
		dest := make([]any, 0, len(spec.Columns)+1)
		dest = append(dest, &id)
		for i := range raws {
			dest = append(dest, &raws[i])
		}
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			return nil, fmt.Errorf("读取加密表 %s 失败: %w", spec.Table, err)
		}
		changed := map[string]string{}
		for i, col := range spec.Columns {
			if !raws[i].Valid || raws[i].String == "" {
				continue
			}
			raw := raws[i].String
			aad := datacrypt.ColumnAAD(spec.Table, col, id)
			if datacrypt.IsEncrypted(raw) {
				next, rewritten, err := s.keys.Reencrypt(raw, aad)
				if err != nil {
					rows.Close()
					return nil, fmt.Errorf(
						"启动字段加密校验失败：%s.%s 记录 %d 的密文无法用当前主密钥 %s 或 config.json 的 masterKey 解密，旧主密钥 %s 亦无法解密，已拒绝启动（请恢复备份的 config.json/主密钥，切勿丢失或替换主密钥后覆盖数据）: %w",
						spec.Table, col, id, datacrypt.EnvMasterKey, datacrypt.EnvPreviousMasterKeys, err)
				}
				if rewritten {
					changed[col] = next
				}
				continue
			}
			next, err := s.keys.Encrypt(raw, aad)
			if err != nil {
				rows.Close()
				return nil, fmt.Errorf("加密 %s.%s 记录 %d 失败: %w", spec.Table, col, id, err)
			}
			changed[col] = next
		}
		if len(changed) > 0 {
			updates = append(updates, encryptionUpdate{id: id, values: changed})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("扫描加密表 %s 失败: %w", spec.Table, err)
	}
	rows.Close()
	return updates, nil
}

// cleanupEncryptionResidue 清理旧明文字段残留：开启 secure_delete，
// 截断 WAL 并执行 VACUUM 重建数据库文件。
func (s *Store) cleanupEncryptionResidue(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return fmt.Errorf("开启 secure_delete 失败: %w", err)
	}
	if err := s.checkpointTruncate(ctx); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("字段加密迁移后执行 VACUUM 失败: %w", err)
	}
	if err := s.checkpointTruncate(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) checkpointTruncate(ctx context.Context) error {
	var busy, logFrames, checkpointed int
	if err := s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		return fmt.Errorf("执行 WAL checkpoint(TRUNCATE) 失败: %w", err)
	}
	if busy != 0 {
		return fmt.Errorf("执行 WAL checkpoint(TRUNCATE) 时数据库仍被占用")
	}
	return nil
}
