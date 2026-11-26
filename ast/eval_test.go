package ast_test

import (
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/parser"
)

func eval(t *testing.T, src string) (uint64, *ast.EvalError) {
	t.Helper()
	e, diags := parser.ParseExpr("e", src)
	if len(diags) > 0 {
		t.Fatalf("%q: %v", src, diags)
	}
	scope := map[string]uint64{"N": 32, "K": 5, "ZERO": 0}
	return ast.Eval(e, func(name string) (uint64, bool) { v, ok := scope[name]; return v, ok })
}

func TestEval(t *testing.T) {
	tests := []struct {
		src  string
		want uint64
	}{
		{"N - 1", 31},
		{"N / 2 + N % 5", 18},
		{"1 << K", 32},
		{"N >> 1", 16},
		{"N >> 64", 0},
		{"(N > 2) + (N >= 32) + (N < 2) + (N <= 31)", 2},
		{"N == 32 && K != 4", 1},
		{"ZERO && 10 / ZERO", 0}, // the right side is not evaluated
		{"1 || 10 / ZERO", 1},
		{"clog2(N)", 5},
		{"clog2(33)", 6},
		{"clog2(1) + clog2(0)", 0},
		{"clog2(18446744073709551615)", 64},
		{"0 << 100", 0},
		{"18446744073709551615 * 1", 1<<64 - 1},
	}
	for _, tt := range tests {
		got, err := eval(t, tt.src)
		if err != nil || got != tt.want {
			t.Errorf("%s = %d, %v; want %d", tt.src, got, err, tt.want)
		}
	}
}

func TestEvalErrors(t *testing.T) {
	tests := []struct{ src, code, msg string }{
		{"M + 1", "E032", "unknown name 'M'"},
		{"K - N", "E052", "'K - N' is negative (5 - 32), but compile-time values are unsigned"},
		{"N / ZERO", "E052", "division by zero in 'N / ZERO'"},
		{"N % ZERO", "E052", "division by zero in 'N % ZERO'"},
		{"18446744073709551615 + 1", "E052", "'18446744073709551615 + 1' does not fit in 64 bits"},
		{"4294967296 * 4294967296", "E052", "'4294967296 * 4294967296' does not fit in 64 bits"},
		{"1 << 64", "E052", "'1 << 64' does not fit in 64 bits"},
		{"3 << 63", "E052", "'3 << 63' does not fit in 64 bits"},
		{"max(1, 2)", "E052", "unknown function 'max'; the only compile-time function is clog2"},
		{"clog2(1, 2)", "E052", "clog2 takes one argument, got 2"},
	}
	for _, tt := range tests {
		_, err := eval(t, tt.src)
		if err == nil || err.Code != tt.code || err.Msg != tt.msg {
			t.Errorf("%s: got %v, want %s %q", tt.src, err, tt.code, tt.msg)
		}
	}
}

func TestNames(t *testing.T) {
	e, _ := parser.ParseExpr("e", "clog2(NREGS) + N * (M - 1)")
	var got []string
	for _, id := range ast.Names(e) {
		got = append(got, id.Name)
	}
	if len(got) != 3 || got[0] != "NREGS" || got[1] != "N" || got[2] != "M" {
		t.Errorf("Names = %v", got)
	}
}
