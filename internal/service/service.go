// Package service 承载计算网关的业务编排：
// 并发计算各文件 → 合并（排序、求和、总数、MD5）→ 落盘 → 上报 → 产出响应。
// 本层不依赖 gin 的 Context / ResponseWriter，只接收纯数据，便于单测与复用。
package service

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"calcgateway/internal/calc"
	"calcgateway/internal/config"
	"calcgateway/internal/model"
	"calcgateway/internal/report"
	"calcgateway/internal/store"
)

// InvalidExpressionError 对应需求文档第八章「文件解析失败」。
type InvalidExpressionError struct {
	File string
}

func (e *InvalidExpressionError) Error() string {
	return "invalid expression in file: " + e.File
}

// DuplicateNameError 表示上传列表里出现了同名文件（文档未定义，这里显式拒绝以免结果互相覆盖）。
type DuplicateNameError struct {
	File string
}

func (e *DuplicateNameError) Error() string {
	return "duplicate file name: " + e.File
}

// InputFile 是一个上传文件的内存副本。
type InputFile struct {
	Name string
	Data []byte
}

// Service 是计算网关的业务入口。
type Service struct {
	cfg      *config.Config
	store    *store.Store
	reporter *report.Reporter
}

// New 构造业务服务。
func New(cfg *config.Config, st *store.Store, reporter *report.Reporter) *Service {
	return &Service{cfg: cfg, store: st, reporter: reporter}
}

// Calculate 执行一次完整的计算请求。
// reqStart 由调用方在进入处理器时取值，保证它反映真实的请求到达时间。
func (s *Service) Calculate(ctx context.Context, username, uuid string, files []InputFile, reqStart int64) (*model.CalculateResponse, error) {
	if err := checkDuplicateNames(files); err != nil {
		return nil, err
	}

	// 一个文件一个 goroutine，结果按原下标回填，避免加锁。
	results := make([]*calc.FileResult, len(files))
	errs := make([]error, len(files))
	var wg sync.WaitGroup
	for i := range files {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = calc.Evaluate(files[i].Name, files[i].Data)
		}(i)
	}
	wg.Wait()

	// 按文件顺序做两类判定，保证错误信息可复现：
	//   1) 文件读取失败（Scanner 报错）；
	//   2) 文件所有非空行都非法（0 条有效），按文档第八章判为「文件解析失败」。
	// 个别坏行不算失败，已在 calc 层跳过并留痕。
	for i, err := range errs {
		if err != nil {
			return nil, &InvalidExpressionError{File: files[i].Name}
		}
		res := results[i]
		if res != nil && res.Count() == 0 && res.NonBlank > 0 {
			return nil, &InvalidExpressionError{File: files[i].Name}
		}
	}

	for _, res := range results {
		if res != nil && res.SkippedCount() > 0 {
			slog.Warn("invalid_lines_skipped",
				"file", res.Name,
				"skipped", res.SkippedCount(),
				"valid", res.Count(),
				"first_skipped", describeSkipped(res, 3),
			)
		}
	}

	// 合并：统一按文件名升序（字节序）排列，三处输出共用同一顺序
	sort.SliceStable(results, func(i, j int) bool { return results[i].Name < results[j].Name })

	details := make(map[string]string, len(results))
	sums := make([]string, 0, len(results))
	var totalCount int
	var content strings.Builder

	for _, res := range results {
		values := make([]string, 0, len(res.Lines))
		for _, line := range res.Lines {
			values = append(values, strconv.FormatInt(line.Result, 10))
			content.WriteString(line.Expression)
			content.WriteByte('=')
			content.WriteString(strconv.FormatInt(line.Result, 10))
			content.WriteByte('\n')
		}
		details[res.Name] = strings.Join(values, ",")
		sums = append(sums, strconv.FormatInt(res.Sum, 10))
		totalCount += res.Count()
	}

	detailsJSON, err := marshalDetails(details)
	if err != nil {
		return nil, err
	}
	sumMD5 := md5.Sum([]byte(detailsJSON))

	reqEnd := time.Now().UnixMilli()

	resultFile, err := s.store.Save(content.String(), reqStart)
	if err != nil {
		return nil, fmt.Errorf("save result file: %w", err)
	}

	resp := &model.CalculateResponse{
		ReqStart:   reqStart,
		ReqEnd:     reqEnd,
		Details:    details,
		SumList:    strings.Join(sums, ","),
		TotalCount: totalCount,
		ResultFile: resultFile,
	}

	// 上报：失败只记日志，不影响响应（文档 6.3）
	payload := model.ReportPayload{
		Username:   username,
		UUID:       uuid,
		ReqStart:   int(reqStart),
		ReqEnd:     int(reqEnd),
		Details:    detailsJSON,
		SumList:    resp.SumList,
		TotalCount: totalCount,
		MD5:        hex.EncodeToString(sumMD5[:]),
	}
	s.report(payload)

	return resp, nil
}

// report 用独立 context 上报，避免客户端提前断开导致上报被取消。
func (s *Service) report(payload model.ReportPayload) {
	if !s.reporter.Enabled() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.ReportTimeout)
	defer cancel()
	if err := s.reporter.Report(ctx, payload); err != nil {
		slog.Error("report_failed", "error", err.Error(), "result_file_uuid", payload.UUID)
	}
}

// marshalDetails 产出 details 的 JSON 字符串：
// key 由 encoding/json 按字典序升序输出、紧凑无空格、关闭 HTML 转义。
// 响应里的 details 对象与上报的 details 字符串、MD5 基准串三者逐字节一致。
func marshalDetails(details map[string]string) (string, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(details); err != nil {
		return "", fmt.Errorf("marshal details: %w", err)
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// describeSkipped 生成「行号:内容」的摘要，用于日志定位坏行。
func describeSkipped(res *calc.FileResult, limit int) []string {
	out := make([]string, 0, limit)
	for i, s := range res.Skipped {
		if i >= limit {
			break
		}
		out = append(out, fmt.Sprintf("%d:%s", s.Number, s.Raw))
	}
	return out
}

func checkDuplicateNames(files []InputFile) error {
	seen := make(map[string]struct{}, len(files))
	for _, f := range files {
		if _, ok := seen[f.Name]; ok {
			return &DuplicateNameError{File: f.Name}
		}
		seen[f.Name] = struct{}{}
	}
	return nil
}
