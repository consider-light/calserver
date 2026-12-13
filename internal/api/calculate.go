package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"calcgateway/internal/service"
)

// Calculate 处理 POST /api/calculate。
//
// 错误映射严格按需求文档第八章：
//   - 缺少 username / uuid      → 400 {"error": "username and uuid are required"}
//   - 未上传文件                → 400 {"error": "no files uploaded"}
//   - 文件解析失败              → 400 {"error": "invalid expression in file: xxx.txt"}
func (h *Handler) Calculate(c *gin.Context) {
	// 请求开始时间取「进入处理器」的第一时刻
	reqStart := time.Now().UnixMilli()

	username := strings.TrimSpace(c.PostForm("username"))
	uuid := strings.TrimSpace(c.PostForm("uuid"))
	if username == "" || uuid == "" {
		abortWithError(c, http.StatusBadRequest, "username and uuid are required")
		return
	}

	form, err := c.MultipartForm()
	if err != nil {
		// 表单本身损坏（非 multipart、边界缺失等）
		abortWithError(c, http.StatusBadRequest, "no files uploaded")
		return
	}

	headers := form.File["files"]
	if len(headers) == 0 {
		abortWithError(c, http.StatusBadRequest, "no files uploaded")
		return
	}

	files := make([]service.InputFile, 0, len(headers))
	for _, fh := range headers {
		name := sanitizeFilename(fh.Filename)
		// 需求文档只接受 .txt；非 .txt 的状态码未定义，这里统一按 400 拒绝
		if !strings.EqualFold(filepath.Ext(name), ".txt") {
			abortWithError(c, http.StatusBadRequest, "only .txt files are allowed")
			return
		}

		src, err := fh.Open()
		if err != nil {
			slog.Error("open_upload_failed", "request_id", c.GetString(ctxRequestID), "file", name, "error", err.Error())
			abortWithError(c, http.StatusBadRequest, "invalid expression in file: "+name)
			return
		}
		data, readErr := io.ReadAll(src)
		_ = src.Close()
		if readErr != nil {
			slog.Error("read_upload_failed", "request_id", c.GetString(ctxRequestID), "file", name, "error", readErr.Error())
			abortWithError(c, http.StatusBadRequest, "invalid expression in file: "+name)
			return
		}
		files = append(files, service.InputFile{Name: name, Data: data})
	}

	resp, err := h.svc.Calculate(c.Request.Context(), username, uuid, files, reqStart)
	if err != nil {
		var invalid *service.InvalidExpressionError
		var duplicate *service.DuplicateNameError
		switch {
		case errors.As(err, &invalid):
			abortWithError(c, http.StatusBadRequest, invalid.Error())
		case errors.As(err, &duplicate):
			abortWithError(c, http.StatusBadRequest, duplicate.Error())
		default:
			slog.Error("calculate_failed", "request_id", c.GetString(ctxRequestID), "error", err.Error())
			abortWithError(c, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	c.PureJSON(http.StatusOK, resp)
}

// sanitizeFilename 只保留 basename，防止客户端提交带路径的文件名污染落盘逻辑。
func sanitizeFilename(raw string) string {
	name := strings.ReplaceAll(raw, "\\", "/")
	name = filepath.Base(name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" {
		return "unnamed.txt"
	}
	return name
}
