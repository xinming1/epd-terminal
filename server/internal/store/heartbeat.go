package store

import (
	"database/sql"
	"time"
)

// Heartbeat 对应 heartbeats 表。
type Heartbeat struct {
	DeviceID string
	TS       string
	RSSI     *int64
	Battery  *int64
	IP       string
}

// PutHeartbeat 记录一次心跳。
func (s *Store) PutHeartbeat(h *Heartbeat) error {
	_, err := s.db.Exec(`INSERT INTO heartbeats (device_id, ts, rssi, battery, ip) VALUES (?, ?, ?, ?, ?)`,
		h.DeviceID, h.TS, h.RSSI, h.Battery, h.IP)
	return err
}

// LatestBattery 返回该设备最近一次心跳里的电量。没有记录时 battery 为 nil。
func (s *Store) LatestBattery(deviceID string) (*int64, error) {
	var b sql.NullInt64
	err := s.db.QueryRow(
		`SELECT battery FROM heartbeats WHERE device_id = ? ORDER BY ts DESC LIMIT 1`, deviceID,
	).Scan(&b)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if !b.Valid {
		return nil, nil
	}
	v := b.Int64
	return &v, nil
}

// NowUTC 返回当前 UTC 时间（RFC3339 字符串）。
func NowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}
