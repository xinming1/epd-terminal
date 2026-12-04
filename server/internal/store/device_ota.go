package store

import "database/sql"

// DeviceOTA 对应 device_ota 表，一台设备一行。
type DeviceOTA struct {
	DeviceID      string
	RunningSHA256 string
	TargetVersion string
	Stage         string
	Error         string
	UpdatedAt     string
}

// UpsertDeviceOTARunning 记录设备上报的运行槽 SHA-256，不改动阶段字段。
func (s *Store) UpsertDeviceOTARunning(deviceID, sha string) error {
	_, err := s.db.Exec(`INSERT INTO device_ota
		(device_id, running_sha256, target_version, stage, error, updated_at)
		VALUES (?, ?, '', '', '', ?)
		ON CONFLICT(device_id) DO UPDATE SET
			running_sha256 = excluded.running_sha256,
			updated_at = excluded.updated_at`,
		deviceID, sha, NowUTC())
	return err
}

// UpsertDeviceOTAResult 记录设备上报的升级阶段。不改动 running_sha256。
func (s *Store) UpsertDeviceOTAResult(deviceID, version, stage, errMsg string) error {
	_, err := s.db.Exec(`INSERT INTO device_ota
		(device_id, running_sha256, target_version, stage, error, updated_at)
		VALUES (?, '', ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			target_version = excluded.target_version,
			stage = excluded.stage,
			error = excluded.error,
			updated_at = excluded.updated_at`,
		deviceID, version, stage, errMsg, NowUTC())
	return err
}

// GetDeviceOTA 按设备查询升级状态。不存在返回 ErrNotFound。
func (s *Store) GetDeviceOTA(deviceID string) (*DeviceOTA, error) {
	row := s.db.QueryRow(`SELECT device_id, running_sha256, target_version, stage, error, updated_at
		FROM device_ota WHERE device_id = ?`, deviceID)
	o := &DeviceOTA{}
	var sha, target, stage, errMsg, updated sql.NullString
	err := row.Scan(&o.DeviceID, &sha, &target, &stage, &errMsg, &updated)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	o.RunningSHA256 = sha.String
	o.TargetVersion = target.String
	o.Stage = stage.String
	o.Error = errMsg.String
	o.UpdatedAt = updated.String
	return o, nil
}
