-- 011_global_settings_geofence.sql
-- 全局集成配置（单一配置行，存高德 Web 端 JS API Key/安全密钥与 S3 桶配置，供后续表单文件上传使用）
-- 以及表单位置范围门禁（geofence）审计字段。
CREATE TABLE IF NOT EXISTS app_settings (
  id                       INTEGER PRIMARY KEY CHECK (id = 1),
  amap_js_api_key          TEXT    NOT NULL DEFAULT '',
  amap_security_js_code    TEXT    NOT NULL DEFAULT '',
  s3_endpoint              TEXT    NOT NULL DEFAULT '',
  s3_region                TEXT    NOT NULL DEFAULT '',
  s3_bucket                TEXT    NOT NULL DEFAULT '',
  s3_access_key_id         TEXT    NOT NULL DEFAULT '',
  s3_secret_access_key     TEXT    NOT NULL DEFAULT '',
  s3_path_prefix           TEXT    NOT NULL DEFAULT '',
  s3_public_base_url       TEXT    NOT NULL DEFAULT '',
  updated_by               INTEGER REFERENCES users(id) ON DELETE SET NULL,
  updated_at               INTEGER NOT NULL DEFAULT 0
);

INSERT OR IGNORE INTO app_settings(id, updated_at) VALUES (1, 0);

-- 表单保存/更新时递增，用于使旧位置验证凭证在配置变更与重存表单后自动失效。
ALTER TABLE forms ADD COLUMN geofence_revision INTEGER NOT NULL DEFAULT 0;

-- 提交记录保存通过位置门禁时的坐标/精度/距离/时间等审计信息（JSON，可为空）。
ALTER TABLE form_submissions ADD COLUMN location_verification_json TEXT NOT NULL DEFAULT '';

-- 内置管理员角色补齐全局集成配置写权限；operator/viewer 与自定义角色保持不变。
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'settings:write')
WHERE code = 'admin'
  AND is_system = 1
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'settings:write');
