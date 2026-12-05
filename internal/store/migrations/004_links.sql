-- 004_links.sql
CREATE TABLE IF NOT EXISTS links (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  domain_id     INTEGER NOT NULL REFERENCES domains(id),
  code          TEXT    NOT NULL,
  mode          TEXT    NOT NULL DEFAULT 'redirect'
                CHECK (mode IN ('redirect','image')),
  target_url    TEXT    NOT NULL DEFAULT '',
  media_id      INTEGER REFERENCES media(id),
  title         TEXT    NOT NULL DEFAULT '',
  status        INTEGER NOT NULL DEFAULT 1,
  expires_at    INTEGER,
  country_allow TEXT    NOT NULL DEFAULT '',
  hit_count     INTEGER NOT NULL DEFAULT 0,
  last_hit_at   INTEGER,
  created_by    INTEGER REFERENCES users(id),
  updated_by    INTEGER REFERENCES users(id),
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  UNIQUE (domain_id, code),
  CHECK (
    (mode='redirect' AND target_url <> '' AND media_id IS NULL) OR
    (mode='image'    AND media_id IS NOT NULL)
  )
);
CREATE INDEX IF NOT EXISTS idx_links_domain  ON links(domain_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_links_status  ON links(status);
CREATE INDEX IF NOT EXISTS idx_links_media   ON links(media_id);
