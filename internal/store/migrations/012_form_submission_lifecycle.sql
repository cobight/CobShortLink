-- 012_form_submission_lifecycle.sql
-- 提交记录逻辑删除/恢复、来源与创建人，以及提交操作日志表。
-- form_submissions 的 source 取值为 public/manual；deleted_at=0 表示未删除。
ALTER TABLE form_submissions ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE form_submissions ADD COLUMN deleted_by INTEGER REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE form_submissions ADD COLUMN source TEXT NOT NULL DEFAULT 'public';
ALTER TABLE form_submissions ADD COLUMN created_by INTEGER REFERENCES users(id) ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS form_submission_logs (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  form_id       INTEGER NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
  submission_id INTEGER NOT NULL REFERENCES form_submissions(id) ON DELETE CASCADE,
  action        TEXT    NOT NULL CHECK (action IN ('create', 'update', 'delete', 'restore')),
  actor_type    TEXT    NOT NULL CHECK (actor_type IN ('admin', 'public')),
  actor_id      INTEGER,
  actor_name    TEXT    NOT NULL DEFAULT '',
  summary       TEXT    NOT NULL DEFAULT '',
  detail_json   TEXT    NOT NULL DEFAULT '',
  created_at    INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_form_submission_logs_submission
  ON form_submission_logs(submission_id, created_at, id);
CREATE INDEX IF NOT EXISTS idx_form_submission_logs_form
  ON form_submission_logs(form_id, created_at, id);
CREATE INDEX IF NOT EXISTS idx_form_submissions_form_deleted
  ON form_submissions(form_id, deleted_at, created_at DESC);
