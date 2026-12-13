package api

import (
	"crypto/rand"
	"encoding/hex"
)

const ctxRequestID = "request_id"

// newRequestID 生成 16 字节随机 ID（32 位十六进制）。
func newRequestID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(buf)
}
