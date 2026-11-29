// Package testkit checks built-in chips against the contracts of the
// component model, so that a new chip is tested as soon as it is added to a
// library:
//
//	func TestLibraries(t *testing.T) { testkit.Check(t, core.Library) }
//
// For every chip, with its defaults and with random parameter values, it
// checks that the spec is well formed; that a chip has a clock pin exactly
// when its state changes at the edge; that Eval writes every output, is
// deterministic, ignores inputs sampled at the edge and changes no state;
// that Tick reports exactly the changes it makes, through its result and
// through Env.Wrote; that Poke and Peek agree; that a memory names no cells
// of its own and takes the names a design gives; and that every memory the
// tool can load round-trips through every memfile format.
package testkit

import (
	"bytes"
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/memfile"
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
		switch {
		case pin.Clock: // never passed to Eval or Tick
		case pin.Dir == builtin.DirIn:
			inW = append(inW, widths[i])
			edge = append(edge, pin.AtEdge)
		default:
			outW = append(outW, widths[i])
		}
	}
	env := &Env{}
	c, err := s.New(p, env)
	if err != nil {
		return fmt.Errorf("%s: New: %v", name, err)
	}
	_, clocked := c.(builtin.Clocked)
	if _, hasClock := s.ClockPin(); clocked != hasClock {
		if clocked {
			return fmt.Errorf("%s: the chip is Clocked, so it needs a clock pin (builtin.Clock)", name)
		}
		return fmt.Errorf("%s: the chip has a clock pin but is not Clocked", name)
	}
	mem, _ := c.(builtin.Memory)
	if mem != nil {
		if l := mem.Layout(); l.Width < 1 || l.Width > 64 || l.Depth < 1 {
			return fmt.Errorf("%s: bad layout %+v", name, l)
		}
		if mem.Layout().HasNames() {
			return fmt.Errorf("%s: the memory names its cells, but names come from the design (a names statement)", name)
		}
	}

	for range 25 {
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
	}
	if l, ok := c.(builtin.Loadable); ok {
		if err := checkPoke(name, l, rng); err != nil {
			return err
		}
		if err := checkRoundTrip(name, l, rng); err != nil {
			return err
		}
	}
	if n, ok := c.(builtin.Nameable); ok {
		if err := checkNames(name, n); err != nil {
			return err
		}
	}
	return nil
}

// checkNames checks that the names SetNames gives reach the layout, where
// dumps, paths and specs find them.
func checkNames(name string, n builtin.Nameable) error {
	depth := n.Layout().Depth
	names := make([]string, depth)
	names[depth-1] = "last"
	n.SetNames(names)
	if i, err := n.Layout().Lookup("last"); err != nil || i != depth-1 {
		return fmt.Errorf("%s: after SetNames, 'last' is cell %d (%v), want %d", name, i, err, depth-1)
	}
	return nil
}

// checkPoke checks that Peek returns what Poke stored, masked to the cell
// width. A cell may be hardwired, as register 0 of a MIPS register file is,
// but then it must ignore every Poke, and some other cell must take them.
func checkPoke(name string, l builtin.Loadable, rng *rand.Rand) error {
	layout := l.Layout()
	mask := builtin.Mask(layout.Width)
	took := false
	for _, i := range []int{0, layout.Depth - 1, rng.Intn(layout.Depth), rng.Intn(layout.Depth)} {
		before := l.Peek(i)
		v := rng.Uint64()
		if v&mask == before {
			v ^= 1
		}
		l.Poke(i, v)
		switch got := l.Peek(i); got {
		case v & mask:
			took = true
		case before: // a hardwired cell: another value must not change it either
			if l.Poke(i, ^v); l.Peek(i) != before {
				return fmt.Errorf("%s: cell %d ignored one Poke but not another", name, i)
			}
		default:
			return fmt.Errorf("%s: Poke(%d, %#x) then Peek gives %#x", name, i, v, got)
		}
	}
	if !took {
		return fmt.Errorf("%s: Poke changes no cell", name)
	}
	return nil
}

// checkRoundTrip checks that every cell survives an export and an import in
// every memfile format, in both byte orders.
func checkRoundTrip(name string, l builtin.Loadable, rng *rand.Rand) error {
	layout := l.Layout()
	for i := range layout.Depth {
		l.Poke(i, rng.Uint64())
	}
	want := peekAll(l)
	img, err := memfile.Snapshot(l, layout.Base, 0)
	if err != nil {
		return fmt.Errorf("%s: Snapshot: %v", name, err)
	}
	for _, ext := range memfile.Extensions() {
		f, _ := memfile.ForPath("x" + ext)
		for _, opt := range []memfile.Options{{}, {BigEndian: true}} {
			var buf bytes.Buffer
			if err := f.Encode(&buf, img, layout, opt); err != nil {
				return fmt.Errorf("%s: %s Encode: %v", name, ext, err)
			}
			back, err := f.Decode(&buf, layout, opt)
			if err != nil {
				return fmt.Errorf("%s: %s Decode of its own Encode: %v", name, ext, err)
			}
			for i := range layout.Depth {
				l.Poke(i, 0)
			}
			if err := memfile.Load(l, back); err != nil {
				return fmt.Errorf("%s: %s Load: %v", name, ext, err)
			}
			if got := peekAll(l); !slices.Equal(got, want) {
				return fmt.Errorf("%s: the cells changed in a %s round trip", name, ext)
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
	if cells < 0 || cells > 1<<22-e.Cells {
		return fmt.Errorf("memories need more than 4,194,304 cells")
	}
	e.Cells += cells
	return nil
}
func (e *Env) Fault(format string, args ...any) {
	e.Faults = append(e.Faults, fmt.Sprintf(format, args...))
}
func (e *Env) Wrote(i int, prev, next uint64) { e.Writes = append(e.Writes, Write{i, prev, next}) }
