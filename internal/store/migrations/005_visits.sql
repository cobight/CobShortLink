-- 005_visits.sql
CREATE TABLE IF NOT EXISTS visits (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  link_id      INTEGER NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  domain_id    INTEGER NOT NULL,
  visited_at   INTEGER NOT NULL,
  result       TEXT    NOT NULL,
  status_code  INTEGER NOT NULL,
  ip           TEXT    NOT NULL DEFAULT '',
  ip_source    TEXT    NOT NULL DEFAULT '',
  country      TEXT    NOT NULL DEFAULT '',
  country_code TEXT    NOT NULL DEFAULT '',
  ua           TEXT    NOT NULL DEFAULT '',
  referer      TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_visits_link_time   ON visits(link_id, visited_at DESC);
CREATE INDEX IF NOT EXISTS idx_visits_domain_time ON visits(domain_id, visited_at DESC);
CREATE INDEX IF NOT EXISTS idx_visits_time        ON visits(visited_at DESC);
CREATE INDEX IF NOT EXISTS idx_visits_ip          ON visits(ip);
CREATE INDEX IF NOT EXISTS idx_visits_country     ON visits(country_code);
