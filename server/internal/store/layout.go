package store

import (
	"database/sql"
	"time"
)

// Layout 对应 layouts 表。
type Layout struct {
	ID          string
	DeviceID    string
	Orientation string
	Payload     string
	UpdatedAt   string
}

// GetLayout 按 id 查询；不存在返回 ErrNotFound。
func (s *Store) GetLayout(id string) (*Layout, error) {
	row := s.db.QueryRow(`SELECT id, device_id, orientation, payload, updated_at FROM layouts WHERE id = ?`, id)
	l := &Layout{}
	var deviceID, orientation, updatedAt sql.NullString
	err := row.Scan(&l.ID, &deviceID, &orientation, &l.Payload, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	l.DeviceID = deviceID.String
	l.Orientation = orientation.String
	l.UpdatedAt = updatedAt.String
	return l, nil
}

// PutLayout 写入布局（UPSERT）。
func (s *Store) PutLayout(l *Layout) error {
	_, err := s.db.Exec(`INSERT INTO layouts (id, device_id, orientation, payload, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			device_id = excluded.device_id,
			orientation = excluded.orientation,
			payload = excluded.payload,
			updated_at = excluded.updated_at`,
		l.ID, l.DeviceID, l.Orientation, l.Payload, time.Now().UTC().Format(time.RFC3339))
	return err
}

// GetLayoutPayload 按 device_id + orientation 查询布局 payload。
// 优先设备专属布局，其次全局默认（device_id 为空）。
// 均无则返回 ErrNotFound。
func (s *Store) GetLayoutPayload(deviceID, orientation string) (string, error) {
	// 1) 设备专属布局
	var payload string
	err := s.db.QueryRow(`SELECT payload FROM layouts WHERE device_id = ? AND orientation = ?`, deviceID, orientation).Scan(&payload)
	if err == nil {
		return payload, nil
	}
	if err.Error() != "sql: no rows in result set" {
		return "", err
	}
	// 2) 全局默认布局
	err = s.db.QueryRow(`SELECT payload FROM layouts WHERE device_id = '' AND orientation = ?`, orientation).Scan(&payload)
	if err == nil {
		return payload, nil
	}
	if err.Error() == "sql: no rows in result set" {
		return "", ErrNotFound
	}
	return "", err
}
