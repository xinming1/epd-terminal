package store

import (
	"database/sql"
	"time"
)

// Memo 对应 memos 表（多条备忘列表）。
type Memo struct {
	ID        string
	DeviceID  string
	Text      string
	CreatedAt string
	UpdatedAt string
}

// GetMemo 按 id 查询；不存在返回 ErrNotFound。
func (s *Store) GetMemo(id string) (*Memo, error) {
	row := s.db.QueryRow(`SELECT id, device_id, text, created_at, updated_at FROM memos WHERE id = ?`, id)
	m := &Memo{}
	var deviceID, createdAt, updatedAt sql.NullString
	err := row.Scan(&m.ID, &deviceID, &m.Text, &createdAt, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m.DeviceID = deviceID.String
	m.CreatedAt = createdAt.String
	m.UpdatedAt = updatedAt.String
	return m, nil
}

// ListMemos 列出备忘（按 device_id 过滤，空则全部），按 created_at 降序。
func (s *Store) ListMemos(deviceID string) ([]*Memo, error) {
	query := `SELECT id, device_id, text, created_at, updated_at FROM memos`
	var args []interface{}
	if deviceID != "" {
		query += ` WHERE device_id = ? OR device_id = ''`
		args = append(args, deviceID)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Memo
	for rows.Next() {
		m := &Memo{}
		var deviceID, createdAt, updatedAt sql.NullString
		if err := rows.Scan(&m.ID, &deviceID, &m.Text, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		m.DeviceID = deviceID.String
		m.CreatedAt = createdAt.String
		m.UpdatedAt = updatedAt.String
		out = append(out, m)
	}
	return out, rows.Err()
}

// PutMemo 写入/更新备忘（UPSERT）。
func (s *Store) PutMemo(m *Memo) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if m.CreatedAt == "" {
		m.CreatedAt = now
	}
	m.UpdatedAt = now
	_, err := s.db.Exec(`INSERT INTO memos (id, device_id, text, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			device_id = excluded.device_id,
			text = excluded.text,
			updated_at = excluded.updated_at`,
		m.ID, m.DeviceID, m.Text, m.CreatedAt, m.UpdatedAt)
	return err
}

// DeleteMemo 删除备忘。
func (s *Store) DeleteMemo(id string) error {
	_, err := s.db.Exec(`DELETE FROM memos WHERE id = ?`, id)
	return err
}

// LatestMemo 返回最新一条备忘（用于 memo 模块展示）。
// 无备忘返回 ErrNotFound。
func (s *Store) LatestMemo(deviceID string) (*Memo, error) {
	row := s.db.QueryRow(`SELECT id, device_id, text, created_at, updated_at FROM memos
		WHERE device_id = ? OR device_id = ''
		ORDER BY created_at DESC LIMIT 1`, deviceID)
	m := &Memo{}
	var deviceIDv, createdAt, updatedAt sql.NullString
	err := row.Scan(&m.ID, &deviceIDv, &m.Text, &createdAt, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m.DeviceID = deviceIDv.String
	m.CreatedAt = createdAt.String
	m.UpdatedAt = updatedAt.String
	return m, nil
}
