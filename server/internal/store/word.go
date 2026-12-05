package store

import (
	"database/sql"
)

// Word 对应 words 表。
type Word struct {
	ID        int64
	Word      string
	Phonetic  string
	Pos       string
	MeaningZh string
	MeaningEn string
	ExampleEn string
	ExampleZh string
	Source    string
}

// GetWord 按词面查询；不存在返回 ErrNotFound。
func (s *Store) GetWord(word string) (*Word, error) {
	row := s.db.QueryRow(`SELECT id, word, phonetic, pos, meaning_zh, meaning_en, example_en, example_zh, source
		FROM words WHERE word = ?`, word)
	w := &Word{}
	var phonetic, pos, meaningZh, meaningEn, exampleEn, exampleZh, source sql.NullString
	err := row.Scan(&w.ID, &w.Word, &phonetic, &pos, &meaningZh, &meaningEn, &exampleEn, &exampleZh, &source)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	w.Phonetic = phonetic.String
	w.Pos = pos.String
	w.MeaningZh = meaningZh.String
	w.MeaningEn = meaningEn.String
	w.ExampleEn = exampleEn.String
	w.ExampleZh = exampleZh.String
	w.Source = source.String
	return w, nil
}

// PutWord 插入词条；若 word 已存在则更新（UPSERT）。
func (s *Store) PutWord(w *Word) (int64, error) {
	_, err := s.db.Exec(`INSERT INTO words (word, phonetic, pos, meaning_zh, meaning_en, example_en, example_zh, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(word) DO UPDATE SET
			phonetic = excluded.phonetic,
			pos = excluded.pos,
			meaning_zh = excluded.meaning_zh,
			meaning_en = excluded.meaning_en,
			example_en = excluded.example_en,
			example_zh = excluded.example_zh,
			source = excluded.source`,
		w.Word, w.Phonetic, w.Pos, w.MeaningZh, w.MeaningEn, w.ExampleEn, w.ExampleZh, w.Source)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM words WHERE word = ?`, w.Word).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// GetDailyWord 按日期+时段查询每日词；不存在返回 ErrNotFound。
func (s *Store) GetDailyWord(date, period string) (int64, error) {
	var wordID int64
	err := s.db.QueryRow(`SELECT word_id FROM word_daily WHERE date = ? AND period = ?`, date, period).Scan(&wordID)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return wordID, nil
}

// WordDoneIDs 返回某一天已在后台标记为「学完、今天不再展示」的词 id。
func (s *Store) WordDoneIDs(date string) (map[int64]bool, error) {
	rows, err := s.db.Query(`SELECT word_id FROM word_done WHERE date = ?`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// MarkWordDone 把词记入某一天的「已学完」名单。重复标记无效果。
func (s *Store) MarkWordDone(date string, wordID int64) error {
	_, err := s.db.Exec(`INSERT INTO word_done (date, word_id) VALUES (?, ?)
		ON CONFLICT(date, word_id) DO NOTHING`, date, wordID)
	return err
}

// PutDailyWord 写入每日词（date+period 主键，UPSERT）。
func (s *Store) PutDailyWord(date, period string, wordID int64) error {
	_, err := s.db.Exec(`INSERT INTO word_daily (date, period, word_id) VALUES (?, ?, ?)
		ON CONFLICT(date, period) DO UPDATE SET word_id = excluded.word_id`,
		date, period, wordID)
	return err
}

// CountWords 返回词库词条总数。
func (s *Store) CountWords() (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT COUNT(*) FROM words`).Scan(&n)
	return n, err
}

// GetWordByID 按主键 id 查询词条；不存在返回 ErrNotFound。
func (s *Store) GetWordByID(id int64) (*Word, error) {
	row := s.db.QueryRow(`SELECT id, word, phonetic, pos, meaning_zh, meaning_en, example_en, example_zh, source
		FROM words WHERE id = ?`, id)
	w := &Word{}
	var phonetic, pos, meaningZh, meaningEn, exampleEn, exampleZh, source sql.NullString
	err := row.Scan(&w.ID, &w.Word, &phonetic, &pos, &meaningZh, &meaningEn, &exampleEn, &exampleZh, &source)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	w.Phonetic = phonetic.String
	w.Pos = pos.String
	w.MeaningZh = meaningZh.String
	w.MeaningEn = meaningEn.String
	w.ExampleEn = exampleEn.String
	w.ExampleZh = exampleZh.String
	w.Source = source.String
	return w, nil
}

// WordIDAt 返回按 id 升序排序的第 idx 个词的 id（idx 从 0 开始）。
// 供确定性取词按种子哈希映射词库下标使用。
func (s *Store) WordIDAt(idx int64) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM words ORDER BY id ASC LIMIT 1 OFFSET ?`, idx).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// CountUnseenWords 返回还没进入复习计划的词数。
func (s *Store) CountUnseenWords() (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT COUNT(*) FROM words w
		WHERE NOT EXISTS (SELECT 1 FROM review_progress r WHERE r.word_id = w.id)`).Scan(&n)
	return n, err
}

// UnseenWordIDAt 返回按 id 升序的第 idx 个未学词（idx 从 0 开始）。
func (s *Store) UnseenWordIDAt(idx int64) (int64, error) {
	var id int64
	err := s.db.QueryRow(`SELECT w.id FROM words w
		WHERE NOT EXISTS (SELECT 1 FROM review_progress r WHERE r.word_id = w.id)
		ORDER BY w.id ASC LIMIT 1 OFFSET ?`, idx).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ImportWords 在单个事务内批量导入词条，返回成功写入条数。
//   - overwrite=true：同词面已存在时整条覆盖（等价 PutWord，用于用户自定义上传）；
//   - overwrite=false：同词面已存在时仅补齐空字段，保留已有的释义/例句（用于内置词库，
//     避免覆盖用户手工导入或兜底补全的更丰富数据）。
//
// 词面为空的条目会被跳过。
func (s *Store) ImportWords(ws []Word, overwrite bool) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var q string
	if overwrite {
		q = `INSERT INTO words (word, phonetic, pos, meaning_zh, meaning_en, example_en, example_zh, source)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(word) DO UPDATE SET
				phonetic = excluded.phonetic,
				pos = excluded.pos,
				meaning_zh = excluded.meaning_zh,
				meaning_en = excluded.meaning_en,
				example_en = excluded.example_en,
				example_zh = excluded.example_zh,
				source = excluded.source`
	} else {
		fill := func(col string) string {
			return col + ` = CASE WHEN words.` + col + ` IS NULL OR words.` + col + ` = '' THEN excluded.` + col + ` ELSE words.` + col + ` END`
		}
		q = `INSERT INTO words (word, phonetic, pos, meaning_zh, meaning_en, example_en, example_zh, source)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(word) DO UPDATE SET ` +
			fill("phonetic") + `, ` + fill("pos") + `, ` + fill("meaning_zh") + `, ` +
			fill("meaning_en") + `, ` + fill("example_en") + `, ` + fill("example_zh")
	}
	stmt, err := tx.Prepare(q)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	n := 0
	for _, w := range ws {
		if w.Word == "" {
			continue
		}
		if _, err := stmt.Exec(w.Word, w.Phonetic, w.Pos, w.MeaningZh, w.MeaningEn, w.ExampleEn, w.ExampleZh, w.Source); err != nil {
			return n, err
		}
		n++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}
