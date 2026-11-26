// Package testkit checks built-in chips against the contracts of the
// component model, so that a new chip is tested as soon as it is added to a
// library:
//
//	func TestLibraries(t *testing.T) { testkit.Check(t, core.Library) }
//
// For every chip, with its defaults and with random parameter values, it
// checks that the spec is well formed; that Eval writes every output, is
// deterministic, ignores inputs sampled at the edge and changes no state;
// that Tick reports exactly the changes it makes, through its result and
// through Env.Wrote; and that Poke and Peek agree.
package testkit

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/ideras/mhdl/builtin"
)

// Check runs the contracts against every chip of every library.
func Check(t *testing.T, libs ...*builtin.Library) {
	for _, lib := range libs {
		for _, s := range lib.Specs {
			t.Run(lib.Name+"/"+s.Name, func(t *testing.T) { CheckSpec(t, s) })
		}
	}
}

// CheckSpec runs the contracts against one chip.
func CheckSpec(t *testing.T, s *builtin.Spec) {
	t.Helper()
	if err := Verify(s); err != nil {
		t.Fatal(err)
	}
}

// Verify runs the contracts against one chip and returns the first broken
// one.
func Verify(s *builtin.Spec) error {
	if err := s.Check(); err != nil {
		return err
	}
	rng := rand.New(rand.NewSource(1))
	sets := paramSets(s, rng)
	if len(sets) == 0 {
		return fmt.Errorf("%s: no parameter values pass Validate and give valid pin widths", s.Name)
	}
	for _, p := range sets {
		if err := checkInstance(s, p, rng); err != nil {
			return err
		}
	}
	return nil
}

// paramSets returns the defaults (the minimum for a required parameter) and
// up to 30 random combinations of interesting values, keeping only those
// that the chip accepts.
func paramSets(s *builtin.Spec, rng *rand.Rand) []builtin.Params {
	values := make([][]uint64, len(s.Params))
	base := builtin.Params{}
	for i, p := range s.Params {
		b := p.Default
		if p.Required {
			b = max(p.Min, 1)
		}
		base[p.Name] = b
		values[i] = []uint64{b}
		for _, v := range []uint64{0, 1, 2, 3, 4, 5, 7, 8, 16, 31, 32, 33, 63, 64} {
			if p.CheckRange(v) == nil && !slices.Contains(values[i], v) {
				values[i] = append(values[i], v)
			}
		}
	}
	candidates := []builtin.Params{base}
	for range 30 {
		p := builtin.Params{}
		for i, prm := range s.Params {
			p[prm.Name] = values[i][rng.Intn(len(values[i]))]
		}
		candidates = append(candidates, p)
	}
	var out []builtin.Params
	seen := map[string]bool{}
	for _, p := range candidates {
		key := fmt.Sprint(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		if s.Validate != nil && s.Validate(p) != nil {
			continue
		}
		if _, err := s.PinWidths(p); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

func checkInstance(s *builtin.Spec, p builtin.Params, rng *rand.Rand) error {
	name := fmt.Sprintf("%s %v", s.Name, p)
	widths, _ := s.PinWidths(p)
	var inW, outW []int
	var edge []bool
	for i, pin := range s.Pins {
		if pin.Dir == builtin.DirIn {
			inW = append(inW, widths[i])
			edge = append(edge, pin.AtEdge)
		} else {
			outW = append(outW, widths[i])
		}
	}
	env := &Env{}
	c, err := s.New(p, env)
	if err != nil {
		return fmt.Errorf("%s: New: %v", name, err)
	}
	mem, _ := c.(builtin.Memory)
	if mem != nil {
		if l := mem.Layout(); l.Width < 1 || l.Width > 64 || l.Depth < 1 {
			return fmt.Errorf("%s: bad layout %+v", name, l)
		}
	}

	for trial := range 25 {
		in := randomValues(rng, inW)
		before := peekAll(mem)
		out1 := run(c, in, len(outW), 0x5555555555555555, outW)
		out2 := run(c, in, len(outW), 0xAAAAAAAAAAAAAAAA, outW)
		for i := range out1 {
			if out1[i] != out2[i] {
				return fmt.Errorf("%s: Eval does not write output %d, or is not deterministic", name, i)
			}
		}
		if !slices.Equal(before, peekAll(mem)) {
			return fmt.Errorf("%s: Eval changed the chip's state", name)
		}
		// Inputs sampled at the edge must not change what Eval computes.
		in2 := slices.Clone(in)
		for i := range in2 {
			if edge[i] {
				in2[i] = rng.Uint64() & builtin.Mask(inW[i])
			}
		}
		if out3 := run(c, in2, len(outW), 0, outW); !slices.Equal(out1, out3) {
			return fmt.Errorf("%s: Eval reads an input that is sampled at the edge", name)
		}

		if clk, ok := c.(builtin.Clocked); ok {
			env.Writes = nil
			changed := clk.Tick(in)
			if mem != nil {
				after := peekAll(mem)
				diff := !slices.Equal(before, after)
				if changed != diff {
					return fmt.Errorf("%s: Tick returned %v, but the cells changed: %v", name, changed, diff)
				}
				for i := range after {
					if after[i] != before[i] && !slices.Contains(env.Writes, Write{i, before[i], after[i]}) {
						return fmt.Errorf("%s: Tick changed cell %d without calling Env.Wrote", name, i)
					}
				}
			}
		}
		if l, ok := c.(builtin.Loadable); ok && trial%5 == 0 {
			layout := l.Layout()
			i := rng.Intn(layout.Depth)
			v := rng.Uint64()
			l.Poke(i, v)
			if got := l.Peek(i); got != v&builtin.Mask(layout.Width) {
				return fmt.Errorf("%s: Poke(%d, %#x) then Peek gives %#x", name, i, v, got)
			}
		}
	}
	return nil
}

func run(c builtin.Component, in []uint64, n int, fill uint64, widths []int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = fill
	}
	c.Eval(slices.Clone(in), out)
	for i := range out {
		out[i] &= builtin.Mask(widths[i])
	}
	return out
}

func randomValues(rng *rand.Rand, widths []int) []uint64 {
	v := make([]uint64, len(widths))
	for i, w := range widths {
		switch rng.Intn(4) {
		case 0:
			v[i] = 0
		case 1:
			v[i] = builtin.Mask(w)
		default:
			v[i] = rng.Uint64() & builtin.Mask(w)
		}
	}
	return v
}

func peekAll(m builtin.Memory) []uint64 {
	if m == nil {
		return nil
	}
	out := make([]uint64, m.Layout().Depth)
	for i := range out {
		out[i] = m.Peek(i)
	}
	return out
}

// Write is one call of Env.Wrote.
type Write struct {
	Cell       int
	Prev, Next uint64
}

// Env is an Env for tests: strict, with a budget of 4,194,304 cells, and a
// record of faults and writes.
type Env struct {
	Name   string
	Cells  int
	Faults []string
	Writes []Write
}

func (e *Env) Path() string { return e.Name }
func (e *Env) Strict() bool { return true }
func (e *Env) Reserve(cells int) error {
	if e.Cells+cells > 1<<22 {
		return fmt.Errorf("memories need more than 4,194,304 cells")
	}
	e.Cells += cells
	return nil
}
func (e *Env) Fault(format string, args ...any) {
	e.Faults = append(e.Faults, fmt.Sprintf(format, args...))
}
func (e *Env) Wrote(i int, prev, next uint64) { e.Writes = append(e.Writes, Write{i, prev, next}) }
