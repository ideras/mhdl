package testkit

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/builtin/state"
)

// Chips that break one contract each. Verify must catch every one.
func TestVerifyCatchesBrokenChips(t *testing.T) {
	pins := []builtin.Pin{builtin.In("a", "N"), builtin.InEdge("d", "N"), builtin.Out("y", "N")}
	clocked := append([]builtin.Pin{builtin.Clock("clk")}, pins...)
	params := []builtin.Param{builtin.P("N", 8).Range(1, 64)}
	tests := []struct {
		name string
		spec *builtin.Spec
		want string
	}{
		{"reads an edge input", &builtin.Spec{Name: "X", Params: params, Pins: pins,
			New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
				return builtin.Func(func(in, out []uint64) { out[0] = in[1] }), nil
			}}, "reads an input that is sampled at the edge"},
		{"skips an output", &builtin.Spec{Name: "X", Params: params, Pins: pins,
			New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
				return builtin.Func(func(in, out []uint64) {}), nil
			}}, "does not write output 0"},
		{"tick hides a change", &builtin.Spec{Name: "X", Params: params, Pins: clocked,
			New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
				a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 1}, env, 0)
				return &lying{a}, err
			}}, "Tick returned false, but the cells changed"},
		{"ignores every Poke", &builtin.Spec{Name: "X", Params: params, Pins: clocked,
			New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
				a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 4}, env, 0)
				return &stuck{lying{a}}, err
			}}, "Poke changes no cell"},
		{"clocked without a clock pin", &builtin.Spec{Name: "X", Params: params, Pins: pins,
			New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
				a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 1}, env, 0)
				return &stuck{lying{a}}, err
			}}, "the chip is Clocked, so it needs a clock pin"},
		{"names of its own", &builtin.Spec{Name: "X", Params: params, Pins: clocked,
			New: func(p builtin.Params, env builtin.Env) (builtin.Component, error) {
				a, err := state.New(builtin.Layout{Width: p.Int("N"), Depth: 2, Names: []string{"a", "b"}}, env, 0)
				return &lying{a}, err
			}}, "names come from the design"},
		{"a clock pin without state", &builtin.Spec{Name: "X", Params: params, Pins: clocked,
			New: func(builtin.Params, builtin.Env) (builtin.Component, error) {
				return builtin.Func(func(in, out []uint64) { out[0] = in[0] }), nil
			}}, "has a clock pin but is not Clocked"},
		{"two clock pins", &builtin.Spec{Name: "X", Params: params,
			Pins: append([]builtin.Pin{builtin.Clock("clk2")}, clocked...),
			New:  func(builtin.Params, builtin.Env) (builtin.Component, error) { return nil, nil }},
			"at most one clock pin"},
		{"bad width", &builtin.Spec{Name: "X", Params: params,
			Pins: []builtin.Pin{builtin.Out("y", "M")},
			New:  func(builtin.Params, builtin.Env) (builtin.Component, error) { return nil, nil }},
			"uses 'M', which is not a parameter"},
	}
	for _, tt := range tests {
		err := Verify(tt.spec)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Verify = %v, want an error containing %q", tt.name, err, tt.want)
		}
	}
}

// stuck is a memory whose Poke does nothing. Tick is honest, so only the
// Poke contract can catch it.
type stuck struct{ lying }

func (s *stuck) Poke(int, uint64)   {}
func (s *stuck) Tick([]uint64) bool { return false }

// lying writes its cell but always claims nothing changed.
type lying struct{ *state.Array }

func (l *lying) Eval(_, out []uint64) { out[0] = l.Read(0) }
func (l *lying) Tick(in []uint64) bool {
	l.Write(0, in[1])
	return false
}
