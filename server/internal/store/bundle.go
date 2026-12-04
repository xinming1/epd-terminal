package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ReplaceTablesFrom 用另一份已迁移的 SQLite 覆盖当前库的全部业务表。
// 在一个写事务里完成；失败时当前库保持原样。不关闭现有连接。
func (s *Store) ReplaceTablesFrom(srcPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `PRAGMA busy_timeout = 10000`); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS src`, srcPath); err != nil {
		return fmt.Errorf("打开数据包: %w", err)
	}
	defer conn.ExecContext(context.Background(), `DETACH DATABASE src`)

	tables, err := bundleTables(ctx, conn)
	if err != nil {
		return err
	}
	if len(tables) == 0 {
		return fmt.Errorf("数据包里没有可导入的表")
	}

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	for _, table := range tables {
		q, err := QuoteIdent(table)
		if err != nil {
			conn.ExecContext(ctx, `ROLLBACK`)
			return err
		}
		if err := sameColumns(ctx, conn, table); err != nil {
			conn.ExecContext(ctx, `ROLLBACK`)
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM `+q); err != nil {
			conn.ExecContext(ctx, `ROLLBACK`)
			return fmt.Errorf("清空 %s: %w", table, err)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO `+q+` SELECT * FROM src.`+q); err != nil {
			conn.ExecContext(ctx, `ROLLBACK`)
			return fmt.Errorf("写入 %s: %w", table, err)
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		conn.ExecContext(ctx, `ROLLBACK`)
		return err
	}
	return nil
}

func bundleTables(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT name FROM src.sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
		ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if _, err := QuoteIdent(name); err != nil {
			return nil, err
		}
		var n int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, fmt.Errorf("当前服务没有表 %s，请先升级到与数据包相同的版本", name)
		}
		tables = append(tables, name)
	}
	return tables, rows.Err()
}

func sameColumns(ctx context.Context, conn *sql.Conn, table string) error {
	q, err := QuoteIdent(table)
	if err != nil {
		return err
	}
	dst, err := columnList(ctx, conn, `SELECT name FROM pragma_table_info(`+q+`) ORDER BY cid`)
	if err != nil {
		return err
	}
	src, err := columnList(ctx, conn, `SELECT name FROM src.pragma_table_info(`+q+`) ORDER BY cid`)
	if err != nil {
		return err
	}
	if strings.Join(dst, ",") != strings.Join(src, ",") {
		return fmt.Errorf("表 %s 的字段与当前服务不一致", table)
	}
	return nil
}

func columnList(ctx context.Context, conn *sql.Conn, query string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// QuoteIdent 校验并引用 SQL 标识符。
func QuoteIdent(name string) (string, error) {
	if !identRe.MatchString(name) {
		return "", fmt.Errorf("非法表名 %q", name)
	}
	return `"` + name + `"`, nil
}
