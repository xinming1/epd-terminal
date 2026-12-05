package store

import (
	"database/sql"
	"time"
)

// Device 对应 devices 表。
type Device struct {
	ID          string
	Token       string
	Name        string
	Version     int64
	Orientation string
	LastSeenAt  *string
	CreatedAt   *string
}

// GetDevice 按 id 查询设备；不存在返回 ErrNotFound。
func (s *Store) GetDevice(id string) (*Device, error) {
	row := s.db.QueryRow(`SELECT id, token, name, version, orientation, last_seen_at, created_at
		FROM devices WHERE id = ?`, id)
	d := &Device{}
	var lastSeen, createdAt sql.NullString
	err := row.Scan(&d.ID, &d.Token, &d.Name, &d.Version, &d.Orientation, &lastSeen, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if lastSeen.Valid {
		d.LastSeenAt = &lastSeen.String
	}
	if createdAt.Valid {
		d.CreatedAt = &createdAt.String
	}
	return d, nil
}

// GetDeviceByToken 按 token 查询设备；不存在返回 ErrNotFound。
func (s *Store) GetDeviceByToken(token string) (*Device, error) {
	row := s.db.QueryRow(`SELECT id, token, name, version, orientation, last_seen_at, created_at
		FROM devices WHERE token = ?`, token)
	d := &Device{}
	var lastSeen, createdAt sql.NullString
	err := row.Scan(&d.ID, &d.Token, &d.Name, &d.Version, &d.Orientation, &lastSeen, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if lastSeen.Valid {
		d.LastSeenAt = &lastSeen.String
	}
	if createdAt.Valid {
		d.CreatedAt = &createdAt.String
	}
	return d, nil
}

// PutDevice 插入设备；若已存在则更新（UPSERT）。
func (s *Store) PutDevice(d *Device) error {
	_, err := s.db.Exec(`INSERT INTO devices (id, token, name, version, orientation, last_seen_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			token = excluded.token,
			name = excluded.name,
			version = excluded.version,
			orientation = excluded.orientation,
			last_seen_at = excluded.last_seen_at`,
		d.ID, d.Token, d.Name, d.Version, d.Orientation, d.LastSeenAt, d.CreatedAt)
	return err
}

// DeleteDevice 删除设备（= 吊销 token）。
func (s *Store) DeleteDevice(id string) error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE id = ?`, id)
	return err
}

// BumpVersion 将该设备 version +1（单调递增），返回新 version。
func (s *Store) BumpVersion(id string) (int64, error) {
	if _, err := s.db.Exec(`UPDATE devices SET version = version + 1 WHERE id = ?`, id); err != nil {
		return 0, err
	}
	var v int64
	if err := s.db.QueryRow(`SELECT version FROM devices WHERE id = ?`, id).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

// TouchLastSeen 更新设备最后心跳时间。
func (s *Store) TouchLastSeen(id string, ts time.Time) error {
	_, err := s.db.Exec(`UPDATE devices SET last_seen_at = ? WHERE id = ?`, ts.UTC().Format(time.RFC3339), id)
	return err
}

// FirstDeviceID 返回 id 最小的一台设备。没有设备时返回空字符串。
func (s *Store) FirstDeviceID() (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM devices ORDER BY id ASC LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

// ListDevices 列出所有设备。
func (s *Store) ListDevices() ([]*Device, error) {
	rows, err := s.db.Query(`SELECT id, token, name, version, orientation, last_seen_at, created_at FROM devices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Device
	for rows.Next() {
		d := &Device{}
		var lastSeen, createdAt sql.NullString
		if err := rows.Scan(&d.ID, &d.Token, &d.Name, &d.Version, &d.Orientation, &lastSeen, &createdAt); err != nil {
			return nil, err
		}
		if lastSeen.Valid {
			d.LastSeenAt = &lastSeen.String
		}
		if createdAt.Valid {
			d.CreatedAt = &createdAt.String
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
