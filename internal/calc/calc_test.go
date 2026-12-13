package calc

import "testing"

func TestEvaluate(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		want        []int64
		wantSkipped []SkippedLine
	}{
		{name: "doc example a.txt", input: "1+2\n3*4\n5-1\n", want: []int64{3, 12, 4}},
		{name: "doc example b.txt", input: "10+90\n50*4\n", want: []int64{100, 200}},
		{name: "negative first operand", input: "-5+3\n", want: []int64{-2}},
		{name: "negative second operand", input: "5*-3\n", want: []int64{-15}},
		{name: "double minus", input: "1--2\n", want: []int64{3}},
		{name: "blank lines skipped", input: "\n1+1\n\n  \n", want: []int64{2}},
		{name: "empty file is legal", input: "\n\n", want: []int64{}},
		// 坏行一律跳过，合法行照常计算
		{name: "multi operator skipped", input: "1+2+3\n", want: []int64{},
			wantSkipped: []SkippedLine{{Number: 1, Raw: "1+2+3"}}},
		{name: "missing operand skipped", input: "1+\n", want: []int64{},
			wantSkipped: []SkippedLine{{Number: 1, Raw: "1+"}}},
		{name: "no operator skipped", input: "42\n", want: []int64{},
			wantSkipped: []SkippedLine{{Number: 1, Raw: "42"}}},
		{name: "space inside skipped", input: "1 + 2\n", want: []int64{},
			wantSkipped: []SkippedLine{{Number: 1, Raw: "1 + 2"}}},
		{name: "division skipped", input: "6/2\n", want: []int64{},
			wantSkipped: []SkippedLine{{Number: 1, Raw: "6/2"}}},
		{name: "float skipped", input: "1.5+2\n", want: []int64{},
			wantSkipped: []SkippedLine{{Number: 1, Raw: "1.5+2"}}},
		// 混合：坏行跳过，好行保留，行号准确
		{name: "mixed good and bad", input: "1+2\n1+2+3\n7*8\ncaik\n\n5-1\n",
			want: []int64{3, 56, 4},
			wantSkipped: []SkippedLine{
				{Number: 2, Raw: "1+2+3"},
				{Number: 4, Raw: "caik"},
			}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Evaluate("x.txt", []byte(tc.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(res.Lines) != len(tc.want) {
				t.Fatalf("valid line count = %d, want %d", len(res.Lines), len(tc.want))
			}
			var sum int64
			for i, line := range res.Lines {
				if line.Result != tc.want[i] {
					t.Fatalf("line %d result = %d, want %d", i, line.Result, tc.want[i])
				}
				sum += line.Result
			}
			if res.Sum != sum {
				t.Fatalf("sum = %d, want %d", res.Sum, sum)
			}
			if len(res.Skipped) != len(tc.wantSkipped) {
				t.Fatalf("skipped count = %d, want %d (%v)", len(res.Skipped), len(tc.wantSkipped), res.Skipped)
			}
			for i, s := range res.Skipped {
				if s != tc.wantSkipped[i] {
					t.Fatalf("skipped[%d] = %+v, want %+v", i, s, tc.wantSkipped[i])
				}
			}
		})
	}
}
