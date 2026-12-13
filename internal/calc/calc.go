// Package calc 负责单个 .txt 文件的表达式解析与求值。
// 该层是纯函数、无 IO 依赖，便于并发安全地调用与单元测试。
package calc

import (
	"bufio"
	"bytes"
	"errors"
	"strconv"
	"strings"
)

// ErrInvalidExpression 表示某一行不满足「操作数1运算符操作数2」的语法。
var ErrInvalidExpression = errors.New("invalid expression")

// Line 是一行有效的计算结果。
type Line struct {
	Expression string // 原始表达式（已 trim）
	Result     int64  // 计算结果
}

// SkippedLine 是被跳过的非法行，仅用于日志排查，不进入响应与结果文件。
type SkippedLine struct {
	Number int    // 原始行号（从 1 开始）
	Raw    string // 原始内容（已 trim）
}

// FileResult 是单个文件的计算结果。
type FileResult struct {
	Name     string        // 文件名（basename）
	Lines    []Line        // 有效表达式及结果，保持文件内原始行序
	Sum      int64         // 有效结果的算术和
	Skipped  []SkippedLine // 被跳过的非法行
	NonBlank int           // 非空行总数，用于判定「整文件非法」
}

// Count 返回本文件的算式个数（仅统计有效行）。
func (r *FileResult) Count() int { return len(r.Lines) }

// SkippedCount 返回被跳过的非法行数。
func (r *FileResult) SkippedCount() int { return len(r.Skipped) }

// Evaluate 解析并计算一个文件的全部表达式。
//
// 规则（与需求文档第三章一致，括号内为文档未定义处的取舍）：
//   - 每行一个二元表达式，格式为 操作数1运算符操作数2，无空格；
//   - 运算符仅支持 +、-、*；
//   - 操作数必须是十进制整数，允许负数；
//   - 空行与仅空白字符的行被忽略，不计入任何统计；
//   - 非法行（1+2+3 这类多运算符、含字母、含空格、运算符缺失等）自动跳过，
//     记入 Skipped 供日志排查，同一文件里的其余合法行照常计算；
//   - 负号并入操作数解析：5*-3 => 5*(-3)，1--2 => 1-(-2)，-5+3 => (-5)+3；
//   - 整个文件没有表达式（全空）视为合法，结果为空。
//
// 返回 error 仅代表文件读取层面的失败（如单行超长导致 Scanner 报错）；
// 「全部非空行都非法」由调用方依据 Count()==0 && NonBlank>0 判定为解析失败。
func Evaluate(name string, data []byte) (*FileResult, error) {
	res := &FileResult{Name: name}
	// 逐行扫描：默认 Scanner 上限 64KB，按行长度视为普通数据足够；
	// 这里显式放大缓冲，避免超长行被误判。
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		expr := strings.TrimSpace(scanner.Text())
		if expr == "" {
			continue
		}
		res.NonBlank++
		value, err := evalOne(expr)
		if err != nil {
			// 坏行跳过，继续处理后续行
			res.Skipped = append(res.Skipped, SkippedLine{Number: lineNo, Raw: expr})
			continue
		}
		res.Lines = append(res.Lines, Line{Expression: expr, Result: value})
		res.Sum += value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return res, nil
}

// evalOne 计算单行表达式。
//
// 解析策略：从左到右尝试每一个可能的运算符切分点，取第一个能切成两个合法整数的位置。
// 这样既能处理负号（-5+3 的第一个 '-' 因为左侧为空而被跳过），
// 也能让 5*-3 中的 '*' 成为真正的运算符，同时天然拒绝 1+2+3。
func evalOne(expr string) (int64, error) {
	for i := 0; i < len(expr); i++ {
		op := expr[i]
		if op != '+' && op != '-' && op != '*' {
			continue
		}
		left, right := expr[:i], expr[i+1:]
		if left == "" || right == "" {
			continue
		}
		a, errA := strconv.ParseInt(left, 10, 64)
		if errA != nil {
			continue
		}
		b, errB := strconv.ParseInt(right, 10, 64)
		if errB != nil {
			continue
		}
		switch op {
		case '+':
			return a + b, nil
		case '-':
			return a - b, nil
		case '*':
			return a * b, nil
		}
	}
	return 0, ErrInvalidExpression
}
