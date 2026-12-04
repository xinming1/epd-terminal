// Package store 提供 SQLite 存取层。
// 使用 modernc.org/sqlite（纯 Go，无 CGO），适合 NAS 交叉编译。
package store

import (
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"
)

// Store 封装数据库连接与各表 DAO。
type Store struct {
	db   *sql.DB
	path string
}

// Open 打开（或创建）SQLite 数据库并执行迁移。
// dsn 为文件路径，例如 "./data/epd.db"。
func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// 启用 WAL 与 busy_timeout，避免并发写冲突；外键约束。
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("apply %s: %w", p, err)
		}
	}

	s := &Store{db: db, path: dsn}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Close 关闭数据库连接。
func (s *Store) Close() error {
	return s.db.Close()
}

// DB 返回底层 *sql.DB（供 DAO 与迁移使用）。
func (s *Store) DB() *sql.DB {
	return s.db
}

// Path 返回打开时的数据库文件路径。
func (s *Store) Path() string {
	return s.path
}

// ErrNotFound 表示查询结果不存在。
var ErrNotFound = errors.New("store: not found")
