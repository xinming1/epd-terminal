package store

import (
	"database/sql"
	"time"
)

// Firmware 对应 firmware 表。
type Firmware struct {
	Version   string
	Path      string
	Size      int64
	SHA256    string
	Forced    int64
	Status    string
	CreatedAt string
}

// GetFirmware 按版本号查询；不存在返回 ErrNotFound。
func (s *Store) GetFirmware(version string) (*Firmware, error) {
	row := s.db.QueryRow(`SELECT version, path, size, sha256, forced, status, created_at FROM firmware WHERE version = ?`, version)
	f := &Firmware{}
	var path, sha256, status, createdAt sql.NullString
	var size, forced sql.NullInt64
	err := row.Scan(&f.Version, &path, &size, &sha256, &forced, &status, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	f.Path = path.String
	f.Size = size.Int64
	f.SHA256 = sha256.String
	f.Forced = forced.Int64
	f.Status = status.String
	f.CreatedAt = createdAt.String
	return f, nil
}

// PutFirmware 写入固件元数据（UPSERT）。
func (s *Store) PutFirmware(f *Firmware) error {
	_, err := s.db.Exec(`INSERT INTO firmware (version, path, size, sha256, forced, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(version) DO UPDATE SET
			path = excluded.path,
			size = excluded.size,
			sha256 = excluded.sha256,
			forced = excluded.forced,
			status = excluded.status`,
		f.Version, f.Path, f.Size, f.SHA256, f.Forced, f.Status, time.Now().UTC().Format(time.RFC3339))
	return err
}

// ListFirmware 列出所有固件版本。
func (s *Store) ListFirmware() ([]*Firmware, error) {
	rows, err := s.db.Query(`SELECT version, path, size, sha256, forced, status, created_at FROM firmware`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Firmware
	for rows.Next() {
		f := &Firmware{}
		var path, sha256, status, createdAt sql.NullString
		var size, forced sql.NullInt64
		if err := rows.Scan(&f.Version, &path, &size, &sha256, &forced, &status, &createdAt); err != nil {
			return nil, err
		}
		f.Path = path.String
		f.Size = size.Int64
		f.SHA256 = sha256.String
		f.Forced = forced.Int64
		f.Status = status.String
		f.CreatedAt = createdAt.String
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetLatestAvailableFirmware 返回最新可用的固件（status='available'，按 created_at 倒序）。
// 无可用固件返回 ErrNotFound。
func (s *Store) GetLatestAvailableFirmware() (*Firmware, error) {
	row := s.db.QueryRow(`SELECT version, path, size, sha256, forced, status, created_at
		FROM firmware WHERE status = 'available' ORDER BY created_at DESC LIMIT 1`)
	f := &Firmware{}
	var path, sha256, status, createdAt sql.NullString
	var size, forced sql.NullInt64
	err := row.Scan(&f.Version, &path, &size, &sha256, &forced, &status, &createdAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	f.Path = path.String
	f.Size = size.Int64
	f.SHA256 = sha256.String
	f.Forced = forced.Int64
	f.Status = status.String
	f.CreatedAt = createdAt.String
	return f, nil
}

// UpdateFirmwareStatus 更新固件状态（available/disabled）与强制标记（forced）。
func (s *Store) UpdateFirmwareStatus(version, status string, forced int64) error {
	_, err := s.db.Exec(`UPDATE firmware SET status = ?, forced = ? WHERE version = ?`, status, forced, version)
	return err
}

// DisableOtherFirmware 把除 keep 以外、当前为 available 的固件全部停用。
func (s *Store) DisableOtherFirmware(keep string) error {
	_, err := s.db.Exec(`UPDATE firmware SET status = 'disabled' WHERE version != ? AND status = 'available'`, keep)
	return err
}

// DeleteFirmware 删除固件元数据。不存在返回 ErrNotFound。
func (s *Store) DeleteFirmware(version string) error {
	res, err := s.db.Exec(`DELETE FROM firmware WHERE version = ?`, version)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
