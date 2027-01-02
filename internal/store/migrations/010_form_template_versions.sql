-- 010_form_template_versions.sql
-- 表单模板版本历史：form_templates.version 记录当前版本号，
-- form_template_versions 保存每个版本的完整快照（含名称/描述/规则/设置/状态/版本说明/保存人）。
-- fields_json 与 form_templates.fields_json 保持相同的完整包装结构；
-- settings_json 为从规则中提取的 settings 对象，便于后续查询与审计。
ALTER TABLE form_templates ADD COLUMN version INTEGER NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS form_template_versions (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id   INTEGER NOT NULL REFERENCES form_templates(id) ON DELETE CASCADE,
  version       INTEGER NOT NULL,
  name          TEXT    NOT NULL,
  description   TEXT    NOT NULL DEFAULT '',
  fields_json   TEXT    NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  settings_json TEXT    NOT NULL DEFAULT '{}',
  status        INTEGER NOT NULL DEFAULT 1,
  change_note   TEXT    NOT NULL DEFAULT '',
  created_by    INTEGER REFERENCES users(id),
  created_at    INTEGER NOT NULL,
  UNIQUE(template_id, version)
);
CREATE INDEX IF NOT EXISTS idx_form_template_versions_template
  ON form_template_versions(template_id, version DESC);

-- 回填已有模板：每个旧模板补写 v1 快照，当前版本号保持 1。
INSERT OR IGNORE INTO form_template_versions
  (template_id, version, name, description, fields_json, settings_json, status, change_note, created_by, created_at)
SELECT
  t.id,
  1,
  t.name,
  t.description,
  t.fields_json,
  CASE
    WHEN json_valid(t.fields_json) THEN
      CASE
        WHEN json_type(t.fields_json, '$.settings') = 'object'
          THEN json_extract(t.fields_json, '$.settings')
        ELSE '{}'
      END
    ELSE '{}'
  END,
  t.status,
  '初始版本',
  COALESCE(t.created_by, t.updated_by),
  t.created_at
FROM form_templates t
WHERE NOT EXISTS (
  SELECT 1 FROM form_template_versions v
  WHERE v.template_id = t.id AND v.version = 1
);
