// Package api 是 HTTP 层（控制器）：只做参数解析、调用 service、格式化响应与错误，
// 不包含任何计算或存储逻辑。
package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"calcgateway/internal/model"
	"calcgateway/internal/service"
	"calcgateway/internal/store"
)

// Handler 持有下层依赖。
type Handler struct {
	svc   *service.Service
	store *store.Store
}

// NewRouter 组装路由与中间件。
// 中间件顺序：请求 ID → 访问日志 → 恢复（panic 兜底）→ 业务处理。
func NewRouter(svc *service.Service, st *store.Store) *gin.Engine {
	h := &Handler{svc: svc, store: st}

	r := gin.New()
	r.Use(requestID(), accessLog(), recovery())
	r.HandleMethodNotAllowed = true

	r.GET("/health", h.Health)

	api := r.Group("/api")
	{
		api.POST("/calculate", h.Calculate)
		api.GET("/result/list", h.ListResults)
		api.GET("/result/detail", h.DetailResult)
	}

	r.NoRoute(func(c *gin.Context) {
		abortWithError(c, http.StatusNotFound, "route not found")
	})
	r.NoMethod(func(c *gin.Context) {
		abortWithError(c, http.StatusMethodNotAllowed, "method not allowed")
	})
	return r
}

// Health 供冒烟测试与探活使用。
func (h *Handler) Health(c *gin.Context) {
	c.PureJSON(http.StatusOK, gin.H{"status": "ok"})
}

// abortWithError 统一输出 {"error": "..."} 并中止后续处理。
func abortWithError(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, model.ErrorResponse{Error: message})
}

// requestID 为每个请求分配唯一 ID，贯穿日志便于排查。
func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if id == "" {
			id = newRequestID()
		}
		c.Set(ctxRequestID, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

// accessLog 输出结构化 JSON 访问日志，不含任何敏感字段。
func accessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		slog.Info("http_request",
			"request_id", c.GetString(ctxRequestID),
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
			"client_ip", c.ClientIP(),
			"error", c.Errors.String(),
		)
	}
}

// recovery 捕获 panic，返回规范化 500，不向客户端泄露堆栈。
func recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic_recovered", "request_id", c.GetString(ctxRequestID), "panic", rec)
				abortWithError(c, http.StatusInternalServerError, "internal server error")
			}
		}()
		c.Next()
	}
}
