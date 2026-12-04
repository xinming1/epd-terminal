-- 墨水屏信息终端 · SQLite schema（与 SDS §6.2 一致 + memos 补充）
-- 10 张表：devices / words / word_daily / review_progress / layouts / images / settings / heartbeats / firmware / memos

CREATE TABLE IF NOT EXISTS devices (
  id            TEXT PRIMARY KEY,          -- UUID
  token         TEXT NOT NULL,             -- 设备 token（鉴权）
  name          TEXT,                      -- 设备别名
  version       INTEGER NOT NULL DEFAULT 0,-- 该设备刷新版本号（GAP-05）
  orientation   TEXT NOT NULL DEFAULT 'landscape', -- 当前朝向
  last_seen_at  TEXT,                      -- 最后心跳时间（告警用）
  created_at    TEXT
);

CREATE TABLE IF NOT EXISTS words (
  id          INTEGER PRIMARY KEY,
  word        TEXT NOT NULL,
  phonetic    TEXT,
  pos         TEXT,
  meaning_zh  TEXT,                        -- 中文释义
  meaning_en  TEXT,                        -- 英文释义
  example_en  TEXT,
  example_zh  TEXT,
  source      TEXT,                        -- 词库 / dictionaryapi.dev
  UNIQUE(word)
);

CREATE TABLE IF NOT EXISTS word_daily (
  date        TEXT NOT NULL,               -- YYYY-MM-DD
  period      TEXT NOT NULL,               -- 'am' | 'pm'
  word_id     INTEGER NOT NULL,            -- 关联 words.id
  PRIMARY KEY (date, period)
);

CREATE TABLE IF NOT EXISTS review_progress (
  word_id         INTEGER PRIMARY KEY,
  first_learned   TEXT,                    -- 首次学习日期
  review_count    INTEGER NOT NULL DEFAULT 0, -- 已复习次数
  next_review_at  TEXT,                    -- 下次复习日
  last_reviewed   TEXT
);
-- 索引：next_review_at（按日期抽选当日复习词）
CREATE INDEX IF NOT EXISTS idx_review_progress_next_review_at
  ON review_progress (next_review_at);

CREATE TABLE IF NOT EXISTS layouts (
  id          TEXT PRIMARY KEY,
  device_id   TEXT,                        -- 为空=全局默认
  orientation TEXT,                        -- landscape/portrait
  payload     TEXT,                        -- JSON（布局+刷新计划）
  updated_at  TEXT
);

CREATE TABLE IF NOT EXISTS images (
  id           TEXT PRIMARY KEY,
  content_hash TEXT,                       -- MD5，幂等去重
  orig_path    TEXT,                       -- 原始图
  bitmap_path  TEXT,                       -- 预处理三色位图
  width        INTEGER,
  height       INTEGER,
  created_at   TEXT
);

CREATE TABLE IF NOT EXISTS settings (
  key   TEXT PRIMARY KEY,
  value TEXT
);

CREATE TABLE IF NOT EXISTS heartbeats (
  device_id   TEXT,
  ts          TEXT,
  rssi        INTEGER,                     -- 信号强度
  battery     INTEGER,                     -- 电量（若接入）
  ip          TEXT
);
-- 索引：device_id, ts
CREATE INDEX IF NOT EXISTS idx_heartbeats_device_ts
  ON heartbeats (device_id, ts);

CREATE TABLE IF NOT EXISTS firmware (
  version    TEXT PRIMARY KEY,
  path       TEXT,
  size       INTEGER,
  sha256     TEXT,
  forced     INTEGER NOT NULL DEFAULT 0,
  status     TEXT,                         -- available / disabled
  created_at TEXT
);

-- 备忘（多条列表，T10 补充；用户确认「多条备忘列表」语义）
CREATE TABLE IF NOT EXISTS memos (
  id          TEXT PRIMARY KEY,            -- UUID
  device_id   TEXT,                        -- 关联设备；为空=全局
  text        TEXT NOT NULL,
  created_at  TEXT,
  updated_at  TEXT
);
CREATE INDEX IF NOT EXISTS idx_memos_device ON memos (device_id, created_at);
