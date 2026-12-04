// 墨水屏信息终端 · 服务端入口。
package main

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"esp-epd-server/internal/api"
	"esp-epd-server/internal/config"
	"esp-epd-server/internal/observability"
	"esp-epd-server/internal/store"
	"esp-epd-server/internal/words"
)

func main() {
	cfg := config.Load()

	// 安全兜底：管理后台密码为空时生成随机密码并打印，避免写接口裸奔（SDS §3.5）。
	if cfg.AdminPass == "" {
		cfg.AdminPass = randomPassword()
		slog.Warn("ADMIN_PASS 未设置，已生成随机密码（请登录后尽快修改）",
			"admin_user", cfg.AdminUser, "admin_pass", cfg.AdminPass)
	}

	// 结构化日志：JSON handler（Docker 采集）。
	observability.Init(slog.LevelInfo)

	// 打开数据库。
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		slog.Error("open store failed", "err", err)
		os.Exit(1)
	}
	defer st.Close()
	if err := st.SeedDefaults(); err != nil {
		slog.Error("seed defaults failed", "err", err)
		os.Exit(1)
	}
	// 用内置四级表补齐空的例句和英文释义。overwrite=false，不覆盖已有释义或用户改过的例句。
	if entries, err := words.CET4(); err != nil {
		slog.Error("load cet4 lexicon failed", "err", err)
		os.Exit(1)
	} else if n, err := st.ImportWords(words.ToStore(entries, "cet4"), false); err != nil {
		slog.Error("fill cet4 lexicon failed", "err", err)
		os.Exit(1)
	} else {
		slog.Info("cet4 lexicon ready", "rows", n)
	}

	// 天气配置兜底：env 非空且 settings 未设置时写入 settings 表，
	// 使 .env 配置也能生效（实际天气拉取读 settings 的 qweather_key/qweather_host）。
	for _, kv := range []struct{ env, key string }{
		{cfg.QWeatherKey, "qweather_key"},
		{cfg.QWeatherHost, "qweather_host"},
	} {
		if kv.env == "" {
			continue
		}
		if _, err := st.GetSetting(kv.key); err == store.ErrNotFound {
			if err := st.PutSetting(kv.key, kv.env); err != nil {
				slog.Warn("seed setting failed", "key", kv.key, "err", err)
			}
		}
	}

	router := api.NewRouter(st, cfg)

	// 启动心跳离线检测（后台，每 10 分钟扫描一次）。
	watcher := observability.NewHeartbeatWatcher(st)
	stopWatch := make(chan struct{})
	go watcher.Run(10*time.Minute, stopWatch)
	defer close(stopWatch)

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	// 优雅退出。
	go func() {
		slog.Info("server listening",
			"addr", srv.Addr,
			"db", cfg.DBPath,
			"auth", "Basic(admin) + Bearer(device) ready")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("listen failed", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("shutting down...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("graceful shutdown failed", "err", err)
	}
	slog.Info("server exited")
}

// randomPassword 生成 16 位随机字母数字密码（用于 ADMIN_PASS 未设置时的兜底）。
func randomPassword() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// 随机源失败时返回固定回退值（仍优于空密码）
		return "epd-random-fallback"
	}
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}
