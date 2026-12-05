-- 006_link_operations.sql
-- 链接增删改操作记录。link_id/domain_id 刻意不加外键：
-- 链接与域名删除后，审计记录仍需保留并可据此恢复。
CREATE TABLE IF NOT EXISTS link_operations (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  batch_id      TEXT    NOT NULL DEFAULT '',
  action        TEXT    NOT NULL CHECK (action IN ('create','update','delete','restore')),
  actor_id      INTEGER REFERENCES users(id),
  actor_name    TEXT    NOT NULL DEFAULT '',
  link_id       INTEGER,
  domain_id     INTEGER NOT NULL DEFAULT 0,
  domain_host   TEXT    NOT NULL DEFAULT '',
  code          TEXT    NOT NULL DEFAULT '',
  mode          TEXT    NOT NULL DEFAULT '',
  title         TEXT    NOT NULL DEFAULT '',
  target_url    TEXT    NOT NULL DEFAULT '',
  status        INTEGER NOT NULL DEFAULT 0,
  item_count    INTEGER NOT NULL DEFAULT 1,
  items_json    TEXT    NOT NULL DEFAULT '[]',
  before_json   TEXT    NOT NULL DEFAULT '',
  after_json    TEXT    NOT NULL DEFAULT '',
  source_id     INTEGER,
  restored_at   INTEGER,
  restore_op_id INTEGER,
  created_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_link_ops_created ON link_operations(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_link_ops_action  ON link_operations(action, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_link_ops_batch   ON link_operations(batch_id);
CREATE INDEX IF NOT EXISTS idx_link_ops_actor   ON link_operations(actor_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_link_ops_link    ON link_operations(link_id);

-- 为已存在的内置管理员角色补充新增权限；已有自定义权限保持不变。
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'link:audit')
WHERE code = 'admin'
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'link:audit');
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'link:restore')
WHERE code = 'admin'
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'link:restore');
