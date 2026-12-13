// Package config 集中管理运行时配置。
// 所有配置项来自环境变量（可由 .env 文件注入），启动时一次性校验，校验失败立即退出。
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

// Config 是进程级的只读配置。
type Config struct {
	Port          string        // HTTP 监听端口
	ResultsDir    string        // 结果文件目录
	ReportURL     string        // 远程上报地址，为空时上报功能关闭
	ReportTimeout time.Duration // 上报超时时间
}

// Load 读取 .env 与环境变量并校验。
// .env 不存在时不算错误（允许纯环境变量部署）。
func Load() (*Config, error) {
	if _, err := os.Stat(".env"); err == nil {
		if err := godotenv.Load(".env"); err != nil {
			return nil, fmt.Errorf("load .env: %w", err)
		}
	}

	cfg := &Config{
		Port:          getenv("PORT", "8080"),
		ResultsDir:    getenv("RESULTS_DIR", "./results"),
		ReportURL:     os.Getenv("REPORT_URL"),
		ReportTimeout: 5 * time.Second,
	}

	if _, err := strconv.Atoi(cfg.Port); err != nil {
		return nil, fmt.Errorf("invalid PORT %q: must be a number", cfg.Port)
	}

	if raw := os.Getenv("REPORT_TIMEOUT_SECONDS"); raw != "" {
		sec, err := strconv.Atoi(raw)
		if err != nil || sec <= 0 {
			return nil, fmt.Errorf("invalid REPORT_TIMEOUT_SECONDS %q: must be a positive integer", raw)
		}
		cfg.ReportTimeout = time.Duration(sec) * time.Second
	}

	if cfg.ReportURL == "" {
		slog.Warn("REPORT_URL is not configured, remote reporting is disabled")
	}

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
