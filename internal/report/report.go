// Package report 是远程上报模块：把 ReportPayload POST 到 .env 中配置的 REPORT_URL。
// 该模块的失败不影响主流程（需求文档 6.3：仅记录日志，正常返回结果）。
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"calcgateway/internal/model"
)

// Reporter 是远程上报客户端。
type Reporter struct {
	url    string
	client *http.Client
}

// New 构造上报客户端；url 为空表示上报未配置（Enabled() 返回 false）。
func New(url string, timeout time.Duration) *Reporter {
	return &Reporter{
		url:    url,
		client: &http.Client{Timeout: timeout},
	}
}

// Enabled 表示是否配置了上报地址。
func (r *Reporter) Enabled() bool { return r.url != "" }

// Report 同步上报一次结果。返回的 error 只用于记日志，不向客户端暴露。
func (r *Reporter) Report(ctx context.Context, payload model.ReportPayload) error {
	if !r.Enabled() {
		return nil
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal report payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build report request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("post report: %w", err)
	}
	defer resp.Body.Close()
	// 读取并丢弃响应体，便于连接复用
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("report returned status %d: %s", resp.StatusCode, truncate(string(respBody), 512))
	}
	slog.Info("report_succeeded", "status", resp.StatusCode)
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
