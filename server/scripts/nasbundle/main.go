// 从正在使用的 SQLite 打一份一致快照，并把 Windows 路径改成容器内相对路径。
// 不打印设置值（和风 Key 等只写入调用方指定的 env 片段文件）。
package main

import (
	"database/sql"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

func main() {
	src := flag.String("src", "data/epd.db", "源数据库")
	dst := flag.String("dst", "", "快照输出路径")
	dataDir := flag.String("data", "", "已复制的数据目录，用于核对图片和固件文件是否存在")
	envOut := flag.String("env-out", "", "把 qweather_key/host 写成 dotenv 片段的路径")
	flag.Parse()
	if *dst == "" {
		fmt.Fprintln(os.Stderr, "缺少 -dst")
		os.Exit(2)
	}
	if err := os.MkdirAll(filepath.Dir(*dst), 0o755); err != nil {
		fatal(err)
	}
	_ = os.Remove(*dst)

	srcDB, err := sql.Open("sqlite", sqliteURI(*src, false))
	if err != nil {
		fatal(err)
	}
	absDst, err := filepath.Abs(*dst)
	if err != nil {
		fatal(err)
	}
	into := strings.ReplaceAll(filepath.ToSlash(absDst), "'", "''")
	if _, err := srcDB.Exec(`VACUUM INTO '` + into + `'`); err != nil {
		srcDB.Close()
		fatal(fmt.Errorf("VACUUM INTO: %w", err))
	}
	srcDB.Close()

	dstDB, err := sql.Open("sqlite", sqliteURI(*dst, false))
	if err != nil {
		fatal(err)
	}
	defer dstDB.Close()

	nImg, err := rewriteColumn(dstDB, "images", "id", "orig_path", "images")
	if err != nil {
		fatal(err)
	}
	nBmp, err := rewriteColumn(dstDB, "images", "id", "bitmap_path", "images")
	if err != nil {
		fatal(err)
	}
	nFw, err := rewriteColumn(dstDB, "firmware", "version", "path", "firmware")
	if err != nil {
		fatal(err)
	}

	if *envOut != "" {
		if err := writeWeatherEnv(dstDB, *envOut); err != nil {
			fatal(err)
		}
	}
	if *dataDir != "" {
		if err := checkFiles(dstDB, *dataDir); err != nil {
			fatal(err)
		}
	}

	words := scalar(dstDB, `SELECT COUNT(*) FROM words`)
	withExample := scalar(dstDB, `SELECT COUNT(*) FROM words WHERE example_en IS NOT NULL AND example_en != ''`)
	fmt.Printf("words=%d\n", words)
	fmt.Printf("words_with_example=%d\n", withExample)
	fmt.Printf("devices=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM devices`))
	fmt.Printf("layouts=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM layouts`))
	fmt.Printf("memos=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM memos`))
	fmt.Printf("images=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM images`))
	fmt.Printf("firmware=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM firmware`))
	fmt.Printf("word_daily=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM word_daily`))
	fmt.Printf("review=%d\n", scalar(dstDB, `SELECT COUNT(*) FROM review_progress`))
	fmt.Printf("paths_rewritten=%d\n", nImg+nBmp+nFw)
	printSettings(dstDB)
}

func sqliteURI(p string, readOnly bool) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	u := "file:///" + filepath.ToSlash(abs) + "?_pragma=busy_timeout(10000)"
	if readOnly {
		u += "&mode=ro"
	}
	return u
}

// rewriteColumn 把 Windows 绝对路径或反斜杠路径收成 data/<kind>/<文件名>。
func rewriteColumn(db *sql.DB, table, keyCol, pathCol, kind string) (int, error) {
	q := fmt.Sprintf(`SELECT %s, %s FROM %s`, keyCol, pathCol, table)
	rows, err := db.Query(q)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type pair struct{ key, val string }
	var items []pair
	for rows.Next() {
		var key string
		var val sql.NullString
		if err := rows.Scan(&key, &val); err != nil {
			return 0, err
		}
		if !val.Valid || strings.TrimSpace(val.String) == "" {
			continue
		}
		slash := strings.ReplaceAll(val.String, `\`, `/`)
		base := path.Base(slash)
		next := "data/" + kind + "/" + base
		// 与原始字符串比较：data\images\a.bin 在 Linux 容器里不是合法相对路径。
		if next == val.String {
			continue
		}
		items = append(items, pair{key, next})
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	upd := fmt.Sprintf(`UPDATE %s SET %s = ? WHERE %s = ?`, table, pathCol, keyCol)
	for _, it := range items {
		if _, err := db.Exec(upd, it.val, it.key); err != nil {
			return 0, err
		}
	}
	return len(items), nil
}

func writeWeatherEnv(db *sql.DB, outPath string) error {
	lines := []string{}
	for _, spec := range []struct{ key, env string }{
		{"qweather_key", "QWEATHER_KEY"},
		{"qweather_host", "QWEATHER_HOST"},
	} {
		var v sql.NullString
		err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, spec.key).Scan(&v)
		if err == sql.ErrNoRows || !v.Valid || v.String == "" {
			continue
		}
		if err != nil {
			return err
		}
		lines = append(lines, spec.env+"="+dotenvQuote(v.String))
	}
	return os.WriteFile(outPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

func dotenvQuote(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return `"` + v + `"`
}

func checkFiles(db *sql.DB, dataDir string) error {
	missing := 0
	for _, spec := range []struct{ table, col string }{
		{"images", "orig_path"},
		{"images", "bitmap_path"},
		{"firmware", "path"},
	} {
		q := fmt.Sprintf(`SELECT %s FROM %s`, spec.col, spec.table)
		rows, err := db.Query(q)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p sql.NullString
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return err
			}
			if !p.Valid || p.String == "" {
				continue
			}
			full := filepath.Join(dataDir, filepath.FromSlash(strings.TrimPrefix(p.String, "data/")))
			if _, err := os.Stat(full); err != nil {
				fmt.Printf("MISSING %s\n", p.String)
				missing++
			}
		}
		rows.Close()
	}
	fmt.Printf("missing_files=%d\n", missing)
	if missing > 0 {
		return fmt.Errorf("%d 个数据库引用的文件在数据目录中不存在", missing)
	}
	return nil
}

func printSettings(db *sql.DB) {
	rows, err := db.Query(`SELECT key, value FROM settings ORDER BY key`)
	if err != nil {
		fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			fatal(err)
		}
		state := "empty"
		if v.Valid && strings.TrimSpace(v.String) != "" {
			state = "set"
		}
		fmt.Printf("setting %s=%s\n", k, state)
	}
}

func scalar(db *sql.DB, q string) int {
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		fatal(err)
	}
	return n
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
