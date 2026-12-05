package store

// DeviceLogEntry 是设备上报的一条日志。
type DeviceLogEntry struct {
	Seq      uint32
	BootID   uint32
	Level    string
	Tag      string
	Message  string
	UptimeMs uint32
	Epoch    uint32
}

// DeviceLog 是管理后台看到的一条日志。
type DeviceLog struct {
	ID         int64  `json:"id"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	BootID     int64  `json:"boot_id"`
	Seq        int64  `json:"seq"`
	Level      string `json:"level"`
	Tag        string `json:"tag"`
	Message    string `json:"message"`
	UptimeMs   int64  `json:"uptime_ms"`
	Epoch      int64  `json:"epoch"`
	ReceivedAt string `json:"received_at"`
}

// PutDeviceLogs 写入一批日志。同一 boot_nonce + seq 重复上传不新增。
// 返回本次新写入的条数。每个设备只保留最近 400 条。
func (s *Store) PutDeviceLogs(deviceID string, bootNonce uint32, entries []DeviceLogEntry) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO device_logs
		(device_id, boot_nonce, seq, boot_id, level, tag, message, uptime_ms, epoch, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	now := NowUTC()
	accepted := 0
	for _, e := range entries {
		res, err := stmt.Exec(deviceID, bootNonce, e.Seq, e.BootID, e.Level, e.Tag, e.Message, e.UptimeMs, e.Epoch, now)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		accepted += int(n)
	}
	if _, err := tx.Exec(`DELETE FROM device_logs WHERE device_id = ? AND id NOT IN (
		SELECT id FROM device_logs WHERE device_id = ? ORDER BY id DESC LIMIT 400
	)`, deviceID, deviceID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return accepted, nil
}

// ListDeviceLogs 按写入顺序倒序返回最近的日志。limit 上限 200。
func (s *Store) ListDeviceLogs(limit int) ([]DeviceLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	rows, err := s.db.Query(`
		SELECT l.id, l.device_id, COALESCE(d.name, ''), l.boot_id, l.seq, l.level, l.tag,
		       l.message, l.uptime_ms, l.epoch, l.received_at
		FROM device_logs l
		LEFT JOIN devices d ON d.id = l.device_id
		ORDER BY l.id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DeviceLog, 0)
	for rows.Next() {
		var row DeviceLog
		if err := rows.Scan(&row.ID, &row.DeviceID, &row.DeviceName, &row.BootID, &row.Seq,
			&row.Level, &row.Tag, &row.Message, &row.UptimeMs, &row.Epoch, &row.ReceivedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
