-- 007_user_media.sql
-- 图片资源与用户解耦：media 表全局按 SHA-256 去重，
-- user_media 记录“哪个用户拥有/可见哪张图片”，删除时只做逻辑删除。
CREATE TABLE IF NOT EXISTS user_media (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL REFERENCES users(id),
  media_id   INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  deleted_at INTEGER,
  UNIQUE (user_id, media_id)
);
CREATE INDEX IF NOT EXISTS idx_user_media_user  ON user_media(user_id, deleted_at, id DESC);
CREATE INDEX IF NOT EXISTS idx_user_media_media ON user_media(media_id, deleted_at);

-- 回填历史数据：上传时已把上传人记录在 media.created_by。
INSERT OR IGNORE INTO user_media(user_id, media_id, created_at)
SELECT created_by, id, created_at FROM media WHERE created_by IS NOT NULL;
