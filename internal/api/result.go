package api

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"calcgateway/internal/model"
	"calcgateway/internal/store"
)

// ListResults 处理 GET /api/result/list，返回 {"files": [...]}。
func (h *Handler) ListResults(c *gin.Context) {
	files, err := h.store.List()
	if err != nil {
		slog.Error("list_results_failed", "request_id", c.GetString(ctxRequestID), "error", err.Error())
		abortWithError(c, http.StatusInternalServerError, "internal server error")
		return
	}
	c.PureJSON(http.StatusOK, model.ResultListResponse{Files: files})
}

// DetailResult 处理 GET /api/result/detail。
//   - fileid 缺失     → 400 {"error": "fileid is required"}
//   - 文件不存在      → 404 {"error": "file not found"}
//   - download=1      → 以附件下载
//   - 其他            → 直接返回文本内容（text/plain）
func (h *Handler) DetailResult(c *gin.Context) {
	fileID := strings.TrimSpace(c.Query("fileid"))
	if fileID == "" {
		abortWithError(c, http.StatusBadRequest, "fileid is required")
		return
	}

	full, err := h.store.Resolve(fileID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			abortWithError(c, http.StatusNotFound, "file not found")
			return
		}
		slog.Error("resolve_result_failed", "request_id", c.GetString(ctxRequestID), "file", fileID, "error", err.Error())
		abortWithError(c, http.StatusInternalServerError, "internal server error")
		return
	}

	content, err := os.ReadFile(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			abortWithError(c, http.StatusNotFound, "file not found")
			return
		}
		slog.Error("read_result_failed", "request_id", c.GetString(ctxRequestID), "file", fileID, "error", err.Error())
		abortWithError(c, http.StatusInternalServerError, "internal server error")
		return
	}

	if c.Query("download") == "1" {
		c.Header("Content-Disposition", `attachment; filename="`+fileID+`"`)
		c.Data(http.StatusOK, "application/octet-stream", content)
		return
	}

	c.Data(http.StatusOK, "text/plain; charset=utf-8", content)
}
