package service

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"calcgateway/internal/config"
	"calcgateway/internal/model"
	"calcgateway/internal/report"
	"calcgateway/internal/store"
)

// 需求文档 4.3 的 details 基准串（紧凑、key 升序、无空格）
const wantDetails = `{"a.txt":"3,12,4","b.txt":"100,200"}`

func newService(t *testing.T, reportURL string) (*Service, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.New(dir)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	cfg := &config.Config{ResultsDir: dir, ReportURL: reportURL, ReportTimeout: 2 * time.Second}
	return New(cfg, st, report.New(reportURL, cfg.ReportTimeout)), st
}

func TestCalculateDocExample(t *testing.T) {
	var payload model.ReportPayload
	var hit int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit++
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc, _ := newService(t, srv.URL)
	reqStart := time.Now().UnixMilli()

	resp, err := svc.Calculate(context.Background(), "zhangsan", "550e8400-e29b-41d4-a716-446655440000", []InputFile{
		{Name: "a.txt", Data: []byte("1+2\n3*4\n5-1\n")},
		{Name: "b.txt", Data: []byte("10+90\n50*4\n")},
	}, reqStart)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}

	// 响应字段
	if resp.ReqStart != reqStart {
		t.Errorf("req_start = %d, want %d", resp.ReqStart, reqStart)
	}
	if resp.ReqEnd < resp.ReqStart {
		t.Errorf("req_end = %d, want >= req_start %d", resp.ReqEnd, resp.ReqStart)
	}
	if resp.Details["a.txt"] != "3,12,4" || resp.Details["b.txt"] != "100,200" {
		t.Errorf("details = %v", resp.Details)
	}
	if resp.SumList != "19,300" {
		t.Errorf("sum_list = %q, want \"19,300\"", resp.SumList)
	}
	if resp.TotalCount != 5 {
		t.Errorf("total_count = %d, want 5", resp.TotalCount)
	}
	if want := "result_" + strconv.FormatInt(reqStart, 10) + ".txt"; resp.ResultFile != want {
		t.Errorf("result_file = %q, want %q", resp.ResultFile, want)
	}

	// 上报载荷
	if hit != 1 {
		t.Fatalf("report called %d times, want 1", hit)
	}
	if payload.Details != wantDetails {
		t.Errorf("report details = %q, want %q", payload.Details, wantDetails)
	}
	sum := md5.Sum([]byte(wantDetails))
	if want := hex.EncodeToString(sum[:]); payload.MD5 != want {
		t.Errorf("report md5 = %q, want %q", payload.MD5, want)
	}
	if payload.SumList != "19,300" || payload.TotalCount != 5 {
		t.Errorf("report sum_list/total_count = %q/%d", payload.SumList, payload.TotalCount)
	}
	if payload.Username != "zhangsan" || payload.UUID != "550e8400-e29b-41d4-a716-446655440000" {
		t.Errorf("report identity = %q/%q", payload.Username, payload.UUID)
	}
	if payload.ReqStart != int(reqStart) || payload.ReqEnd != int(resp.ReqEnd) {
		t.Errorf("report timestamps = %d/%d", payload.ReqStart, payload.ReqEnd)
	}
}

func TestCalculateResultFileContent(t *testing.T) {
	svc, st := newService(t, "")
	resp, err := svc.Calculate(context.Background(), "u", "u", []InputFile{
		{Name: "b.txt", Data: []byte("10+90\n50*4\n")}, // 故意乱序上传
		{Name: "a.txt", Data: []byte("1+2\n3*4\n5-1\n")},
	}, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}

	path, err := st.Resolve(resp.ResultFile)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read result file: %v", err)
	}
	want := "1+2=3\n3*4=12\n5-1=4\n10+90=100\n50*4=200\n"
	if string(got) != want {
		t.Errorf("result file content = %q, want %q", string(got), want)
	}
}

// 整个文件没有一条合法表达式 → 按文档第八章判为「文件解析失败」
func TestCalculateAllLinesInvalid(t *testing.T) {
	svc, _ := newService(t, "")
	_, err := svc.Calculate(context.Background(), "u", "u", []InputFile{
		{Name: "a.txt", Data: []byte("1+2\n")},
		{Name: "bad.txt", Data: []byte("1+2+3\ncaik\ni-\n")},
	}, time.Now().UnixMilli())

	var invalid *InvalidExpressionError
	if !errors.As(err, &invalid) {
		t.Fatalf("want InvalidExpressionError, got %v", err)
	}
	if want := "invalid expression in file: bad.txt"; invalid.Error() != want {
		t.Errorf("error = %q, want %q", invalid.Error(), want)
	}
}

// 个别坏行被跳过，其余照常计算并上报
func TestCalculateSkipsInvalidLines(t *testing.T) {
	var payload model.ReportPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc, st := newService(t, srv.URL)
	resp, err := svc.Calculate(context.Background(), "u", "u", []InputFile{
		{Name: "a.txt", Data: []byte("1+2\n1+2+3\n7*8\n")},
		{Name: "b.txt", Data: []byte("caik\n5-1\n")},
	}, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}

	if resp.Details["a.txt"] != "3,56" {
		t.Errorf("details[a.txt] = %q, want \"3,56\"", resp.Details["a.txt"])
	}
	if resp.Details["b.txt"] != "4" {
		t.Errorf("details[b.txt] = %q, want \"4\"", resp.Details["b.txt"])
	}
	if resp.TotalCount != 3 {
		t.Errorf("total_count = %d, want 3", resp.TotalCount)
	}
	if resp.SumList != "59,4" {
		t.Errorf("sum_list = %q, want \"59,4\"", resp.SumList)
	}

	// 结果文件里不能出现坏行
	path, err := st.Resolve(resp.ResultFile)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read result file: %v", err)
	}
	if want := "1+2=3\n7*8=56\n5-1=4\n"; string(content) != want {
		t.Errorf("result file = %q, want %q", string(content), want)
	}

	// 上报的 details 同样不含坏行
	if payload.Details != `{"a.txt":"3,56","b.txt":"4"}` {
		t.Errorf("report details = %q", payload.Details)
	}
}

func TestCalculateDuplicateNames(t *testing.T) {
	svc, _ := newService(t, "")
	_, err := svc.Calculate(context.Background(), "u", "u", []InputFile{
		{Name: "a.txt", Data: []byte("1+2\n")},
		{Name: "a.txt", Data: []byte("3+4\n")},
	}, time.Now().UnixMilli())

	var dup *DuplicateNameError
	if !errors.As(err, &dup) {
		t.Fatalf("want DuplicateNameError, got %v", err)
	}
}

// 上报失败不能影响主流程（文档 6.3）
func TestCalculateReportFailureIsNonFatal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	svc, _ := newService(t, srv.URL)
	resp, err := svc.Calculate(context.Background(), "u", "u", []InputFile{
		{Name: "a.txt", Data: []byte("1+2\n")},
	}, time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("Calculate must succeed even if report fails: %v", err)
	}
	if resp.TotalCount != 1 {
		t.Errorf("total_count = %d, want 1", resp.TotalCount)
	}
	if resp.ResultFile == "" {
		t.Error("result_file is empty")
	}
}
