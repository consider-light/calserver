// 分布式计算网关：接收多个 .txt 算式文件，并发计算后落盘、上报并返回 JSON。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"calcgateway/internal/api"
	"calcgateway/internal/config"
	"calcgateway/internal/report"
	"calcgateway/internal/service"
	"calcgateway/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	gin.SetMode(gin.ReleaseMode)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config_invalid", "error", err.Error())
		os.Exit(1)
	}

	st, err := store.New(cfg.ResultsDir)
	if err != nil {
		slog.Error("store_init_failed", "error", err.Error())
		os.Exit(1)
	}

	reporter := report.New(cfg.ReportURL, cfg.ReportTimeout)
	svc := service.New(cfg, st, reporter)
	router := api.NewRouter(svc, st)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server_stopped", "error", err.Error())
			os.Exit(1)
		}
	}()

	slog.Info("server_started",
		"port", cfg.Port,
		"results_dir", cfg.ResultsDir,
		"report_enabled", reporter.Enabled(),
	)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("server_shutting_down")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("graceful_shutdown_failed", "error", err.Error())
	}
}
