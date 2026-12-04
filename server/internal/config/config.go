// Package config 负责从环境变量加载服务端配置。
package config

import (
	"os"
)

// Config 服务端配置。
type Config struct {
	Port        string // 监听端口
	DBPath      string // SQLite 数据库路径
	AdminUser   string // 管理后台 Basic 用户名
	AdminPass   string // 管理后台 Basic 密码（仅 env，不落库）
	QWeatherKey  string // 和风天气 Key
	QWeatherHost string // 和风天气 API Host（个人专属域名）
	FirmwareDir  string // 固件存储目录
	// AdminReadPublic 为 true 时，admin 读接口（GET）不强制 Basic。
	AdminReadPublic bool
}

// Load 从环境变量读取配置，缺省值兜底。
func Load() *Config {
	return &Config{
		Port:            getenv("PORT", "8080"),
		DBPath:          getenv("DB_PATH", "./data/epd.db"),
		AdminUser:       getenv("ADMIN_USER", "admin"),
		AdminPass:       getenv("ADMIN_PASS", ""),
		QWeatherKey:     getenv("QWEATHER_KEY", ""),
		QWeatherHost:    getenv("QWEATHER_HOST", ""),
		FirmwareDir:     getenv("FIRMWARE_DIR", "./data/firmware"),
		AdminReadPublic: getenv("ADMIN_READ_PUBLIC", "false") == "true",
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
