-- 008_forms.sql
-- 表单模块基础表：模板、表单实例与提交记录。
-- forms.fields_json 存 form-create 规则 JSON 包装结构：
-- {"version":1,"rules":[...],"settings":{...}}。
CREATE TABLE IF NOT EXISTS form_templates (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT    NOT NULL,
  description  TEXT    NOT NULL DEFAULT '',
  fields_json  TEXT    NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  status       INTEGER NOT NULL DEFAULT 1,
  created_by   INTEGER REFERENCES users(id),
  updated_by   INTEGER REFERENCES users(id),
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_form_templates_status ON form_templates(status, updated_at DESC);

CREATE TABLE IF NOT EXISTS forms (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id      INTEGER REFERENCES form_templates(id) ON DELETE SET NULL,
  name             TEXT    NOT NULL,
  description      TEXT    NOT NULL DEFAULT '',
  public_id        TEXT    NOT NULL UNIQUE,
  fields_json      TEXT    NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  version          INTEGER NOT NULL DEFAULT 1,
  status           INTEGER NOT NULL DEFAULT 0,
  password_hash    TEXT    NOT NULL DEFAULT '',
  password_version INTEGER NOT NULL DEFAULT 1,
  allow_edit       INTEGER NOT NULL DEFAULT 1,
  domain_id        INTEGER REFERENCES domains(id) ON DELETE SET NULL,
  link_id          INTEGER REFERENCES links(id) ON DELETE SET NULL,
  created_by       INTEGER REFERENCES users(id),
  updated_by       INTEGER REFERENCES users(id),
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_forms_status   ON forms(status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_forms_template ON forms(template_id);
CREATE INDEX IF NOT EXISTS idx_forms_creator  ON forms(created_by, created_at DESC);

CREATE TABLE IF NOT EXISTS form_submissions (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  form_id          INTEGER NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
  form_version     INTEGER NOT NULL DEFAULT 1,
  schema_json      TEXT    NOT NULL DEFAULT '{"version":1,"rules":[],"settings":{}}',
  data_json        TEXT    NOT NULL DEFAULT '{}',
  edit_token_hash  TEXT    NOT NULL,
  revision         INTEGER NOT NULL DEFAULT 1,
  ip               TEXT    NOT NULL DEFAULT '',
  ua               TEXT    NOT NULL DEFAULT '',
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_form_submissions_form_created ON form_submissions(form_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_form_submissions_form_updated ON form_submissions(form_id, updated_at DESC);

-- 为已有内置角色补充表单权限；自定义角色权限保持不变。
-- super_admin 使用通配符 "*"，无需补行。
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'form:template:read')
WHERE code IN ('admin', 'operator', 'viewer')
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'form:template:read');
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'form:template:write')
WHERE code = 'admin'
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'form:template:write');
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'form:read')
WHERE code IN ('admin', 'operator', 'viewer')
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'form:read');
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'form:write')
WHERE code IN ('admin', 'operator')
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'form:write');
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'form:submission:read')
WHERE code IN ('admin', 'operator')
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'form:submission:read');
UPDATE roles
SET permissions = json_insert(permissions, '$[#]', 'form:submission:delete')
WHERE code = 'admin'
  AND NOT EXISTS (SELECT 1 FROM json_each(roles.permissions) WHERE value = 'form:submission:delete');
