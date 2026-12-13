// Package model 定义接口与上报的数据结构。
// 字段名、JSON tag、类型严格对齐需求文档第四章。
package model

// CalculateResponse 是 POST /api/calculate 的响应体。
// 注意：需求文档明确 username / uuid / md5 仅上报、不出现在响应里。
type CalculateResponse struct {
	ReqStart   int64             `json:"req_start"`
	ReqEnd     int64             `json:"req_end"`
	Details    map[string]string `json:"details"`
	SumList    string            `json:"sum_list"`
	TotalCount int               `json:"total_count"`
	ResultFile string            `json:"result_file"`
}

// ReportPayload 是远程上报的数据结构，与需求文档 6.2 完全一致。
// 时间戳单位按文档 4.2 与全部示例取「毫秒」。
type ReportPayload struct {
	Username   string `json:"username"`
	UUID       string `json:"uuid"`
	ReqStart   int    `json:"req_start"` // 请求开始时间戳（毫秒）
	ReqEnd     int    `json:"req_end"`   // 请求结束时间戳（毫秒）
	Details    string `json:"details"`   // JSON 字符串形式
	SumList    string `json:"sum_list"`
	TotalCount int    `json:"total_count"`
	MD5        string `json:"md5"`
}

// ResultListResponse 是 GET /api/result/list 的响应体。
type ResultListResponse struct {
	Files []string `json:"files"`
}

// ErrorResponse 是全站统一错误结构，形如 {"error": "..."}。
type ErrorResponse struct {
	Error string `json:"error"`
}
