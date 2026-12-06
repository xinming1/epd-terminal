package store

import (
	_ "embed"
	"fmt"
	"sort"
)

//go:embed schema.sql
var schemaSQL string

// migrations 为顺序执行的有序迁移列表。
// 每个迁移是一个完整的 SQL 语句块；按序号升序执行，幂等可重跑。
// 初始版本即 schema.sql 全文（9 表 + 索引），后续 schema 变更追加新条目。
type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{version: 1, name: "init_schema", sql: schemaSQL},
	{version: 2, name: "device_ota", sql: `
CREATE TABLE IF NOT EXISTS device_ota (
  device_id       TEXT PRIMARY KEY,
  running_sha256  TEXT,
  target_version  TEXT,
  stage           TEXT,
  error           TEXT,
  updated_at      TEXT
);
`},
	{version: 3, name: "device_logs", sql: `
CREATE TABLE IF NOT EXISTS device_logs (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id   TEXT NOT NULL,
  boot_nonce  INTEGER NOT NULL,
  seq         INTEGER NOT NULL,
  boot_id     INTEGER NOT NULL DEFAULT 0,
  level       TEXT NOT NULL,
  tag         TEXT NOT NULL,
  message     TEXT NOT NULL,
  uptime_ms   INTEGER NOT NULL DEFAULT 0,
  epoch       INTEGER NOT NULL DEFAULT 0,
  received_at TEXT NOT NULL,
  UNIQUE (device_id, boot_nonce, seq)
);
CREATE INDEX IF NOT EXISTS idx_device_logs_device ON device_logs (device_id, id);
`},
	{version: 4, name: "word_done", sql: `
CREATE TABLE IF NOT EXISTS word_done (
  date    TEXT NOT NULL,
  word_id INTEGER NOT NULL,
  PRIMARY KEY (date, word_id)
);
`},
	{version: 5, name: "quotes", sql: `
CREATE TABLE IF NOT EXISTS quotes (
  id          TEXT PRIMARY KEY,
  text        TEXT NOT NULL,
  source      TEXT NOT NULL DEFAULT '',
  author      TEXT NOT NULL DEFAULT '',
  fetched_on  TEXT NOT NULL,
  hidden      INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_quotes_fetched ON quotes (fetched_on);
`},
}

// migrate 创建 schema_version 表并顺序执行未应用的迁移，保证幂等。
func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (
		version INTEGER PRIMARY KEY,
		name    TEXT NOT NULL,
		applied_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		return fmt.Errorf("create schema_version: %w", err)
	}

	// 按 version 升序执行（依赖顺序）。
	sorted := make([]migration, len(migrations))
	copy(sorted, migrations)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].version < sorted[j].version })

	for _, m := range sorted {
		applied, err := s.isApplied(m.version)
		if err != nil {
			return err
		}
		if applied {
			continue
		}
		if err := s.apply(m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) isApplied(version int) (bool, error) {
	var v int
	err := s.db.QueryRow(`SELECT version FROM schema_version WHERE version = ?`, version).Scan(&v)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) apply(m migration) error {
	if _, err := s.db.Exec(m.sql); err != nil {
		return fmt.Errorf("apply migration %d (%s): %w", m.version, m.name, err)
	}
	if _, err := s.db.Exec(`INSERT INTO schema_version (version, name) VALUES (?, ?)`,
		m.version, m.name); err != nil {
		return fmt.Errorf("record migration %d: %w", m.version, err)
	}
	return nil
}

// SeedDefaults 写入必要的种子数据（settings 默认项等）。
// 幂等：已存在的 key 不覆盖。
func (s *Store) SeedDefaults() error {
	defaults := map[string]string{
		"tz_name":       "Asia/Shanghai",
		"tz_offset_min": "480",
		"show_lunar":    "true",
		"holiday":       "true",
	}
	for k, v := range defaults {
		var existing string
		err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, k).Scan(&existing)
		if err == nil {
			continue // 已存在，不覆盖
		}
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return fmt.Errorf("seed settings %s: %w", k, err)
		}
	}
	return nil
}
