-- 009_form_notifications.sql
-- 表单企业微信机器人通知配置与发送记录。
-- 配置按表单唯一；webhook_url 与 secret 只在后端使用，管理接口只返回掩码/是否已配置。
CREATE TABLE IF NOT EXISTS form_notifications (
  form_id            INTEGER PRIMARY KEY REFERENCES forms(id) ON DELETE CASCADE,
  enabled            INTEGER NOT NULL DEFAULT 0,
  wecom_webhook_url  TEXT    NOT NULL DEFAULT '',
  wecom_secret       TEXT    NOT NULL DEFAULT '',
  notify_on_create   INTEGER NOT NULL DEFAULT 1,
  mask_sensitive     INTEGER NOT NULL DEFAULT 1,
  hide_location      INTEGER NOT NULL DEFAULT 0,
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL
);

-- 每条新增提交最多一条发送记录；异步发送失败与手动重试都复用并累加 attempts。
CREATE TABLE IF NOT EXISTS form_notification_deliveries (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  form_id        INTEGER NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
  submission_id  INTEGER NOT NULL UNIQUE REFERENCES form_submissions(id) ON DELETE CASCADE,
  status         TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'success', 'failed')),
  attempts       INTEGER NOT NULL DEFAULT 0,
  last_error     TEXT    NOT NULL DEFAULT '',
  response_code  INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_form_notification_deliveries_form
  ON form_notification_deliveries(form_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_form_notification_deliveries_status
  ON form_notification_deliveries(status, updated_at DESC);
