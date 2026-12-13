// Package store 是结果文件的仓储层：只负责落盘、枚举与读取，不含业务判断。
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrNotFound 表示请求的结果文件不存在，或文件名非法（统一按 404 处理，避免暴露目录结构）。
var ErrNotFound = errors.New("file not found")

const (
	namePrefix = "result_"
	nameSuffix = ".txt"
)

// Store 管理 ./results 目录下的结果文件。
type Store struct {
	dir string
	mu  sync.Mutex // 串行化「探测空闲文件名 + 写入」，避免同毫秒内的并发请求互相覆盖
}

// New 创建仓储并确保目录存在。
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create results dir %q: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// Save 以 reqStart 为基准生成结果文件名 result_<毫秒>.txt 并写入内容。
//
// 文件名基准取「请求开始时间戳」，与需求文档 4.3 / 5.1 示例一致
// （示例中 result_file 与 req_start 同为 1712345678000）。
// 需求文档未定义「同一毫秒内多次请求」的冲突处理：这里在锁内向后探测
// 第一个不存在的毫秒值，保证绝不覆盖已有结果文件。
func (s *Store) Save(content string, reqStart int64) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	base := reqStart
	if base <= 0 {
		base = time.Now().UnixMilli()
	}
	for offset := int64(0); offset < 10000; offset++ {
		name := fmt.Sprintf("%s%d%s", namePrefix, base+offset, nameSuffix)
		full := filepath.Join(s.dir, name)
		if _, err := os.Stat(full); err == nil {
			continue // 已被占用，试下一个毫秒
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("stat result file: %w", err)
		}
		// 先写临时文件再 rename，保证读端不会看到半截内容
		tmp := full + ".tmp"
		if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
			return "", fmt.Errorf("write result file: %w", err)
		}
		if err := os.Rename(tmp, full); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("commit result file: %w", err)
		}
		return name, nil
	}
	return "", errors.New("cannot allocate result file name")
}

// List 返回按文件名升序排列的结果文件列表（仅 result_*.txt）。
func (s *Store) List() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read results dir: %w", err)
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, namePrefix) && strings.HasSuffix(name, nameSuffix) {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	return files, nil
}

// Resolve 校验文件名并把结果文件解析为绝对路径。
// 拒绝路径分隔符与 .. ，防止目录穿越。
func (s *Store) Resolve(fileID string) (string, error) {
	if fileID == "" {
		return "", ErrNotFound
	}
	if fileID != filepath.Base(fileID) || strings.ContainsAny(fileID, `/\`) || strings.Contains(fileID, "..") {
		return "", ErrNotFound
	}
	// 只允许读取符合命名规范的结果文件
	if !strings.HasPrefix(fileID, namePrefix) || !strings.HasSuffix(fileID, nameSuffix) {
		return "", ErrNotFound
	}
	full := filepath.Join(s.dir, fileID)
	info, err := os.Stat(full)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("stat result file: %w", err)
	}
	if info.IsDir() {
		return "", ErrNotFound
	}
	return full, nil
}
