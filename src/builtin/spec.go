package builtin

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/parser"
)

// Dir is the direction of a pin.
type Dir uint8

const (
	DirIn Dir = iota
	DirOut
)

// Pin declares one pin. Width is a compile-time expression in Mini-HDL
// syntax, so `mhdl chips` prints it as written and the elaborator evaluates
// it with the same code as a user chip's widths.
//
// A clock pin is connected in the design, as in 'clk <- clk', but it is
// never passed to Eval or Tick: there is one clock, and Tick is its edge.
type Pin struct {
	Name   string
	Dir    Dir
	Width  string // "N", "clog2(NREGS)", "1 << K"
	AtEdge bool   // an input read only by Tick, never by Eval
	Clock  bool   // the chip's clock: an input of 1 bit, left out of Eval and Tick
}

// In declares an input that Eval reads (a combinational input).
func In(name, width string) Pin { return Pin{Name: name, Dir: DirIn, Width: width} }

// InEdge declares an input that only Tick reads: it is sampled at the edge.
func InEdge(name, width string) Pin { return Pin{Name: name, Dir: DirIn, Width: width, AtEdge: true} }

// Clock declares the clock input of a chip whose state changes at the edge.
// The clock is not passed to Eval or Tick, so the inputs they receive are
// the other inputs, in pin order.
func Clock(name string) Pin { return Pin{Name: name, Dir: DirIn, Width: "1", Clock: true} }

// Out declares an output.
func Out(name, width string) Pin { return Pin{Name: name, Dir: DirOut, Width: width} }

// Param declares a generic parameter.
type Param struct {
	Name     string
	Default  uint64
	Required bool   // no default: a missing value is E050
	Min, Max uint64 // inclusive range; Max == 0 means no upper bound
}

// P declares a parameter with a default.
func P(name string, def uint64) Param { return Param{Name: name, Default: def} }

// Req declares a required parameter.
func Req(name string) Param { return Param{Name: name, Required: true} }

// Range limits the values of a parameter.
func (p Param) Range(lo, hi uint64) Param { p.Min, p.Max = lo, hi; return p }

// CheckRange reports whether v is inside the parameter's range.
func (p Param) CheckRange(v uint64) error {
	if v < p.Min || (p.Max != 0 && v > p.Max) {
		if p.Max == 0 {
			return fmt.Errorf("'%s' must be at least %d, got %d", p.Name, p.Min, v)
		}
		return fmt.Errorf("'%s' must be from %d to %d, got %d", p.Name, p.Min, p.Max, v)
	}
	return nil
}

// Params holds the values of a chip's parameters.
type Params map[string]uint64

// U64 returns the value of a parameter.
func (p Params) U64(name string) uint64 { return p[name] }

// Int returns the value of a parameter as an int.
func (p Params) Int(name string) int { return int(p[name]) }

// Spec describes a built-in chip. The elaborator and checker use everything
// but New; building a design calls New.
type Spec struct {
	Name     string
	Doc      string // one line for `mhdl chips`
	Example  string // an instance, as a design writes it, for `mhdl chips`: "Add<32> pcInc(a <- pc, ...);"
	Params   []Param
	Pins     []Pin
	Validate func(p Params) error                       // optional cross-parameter check (E050)
	New      func(p Params, env Env) (Component, error) // the result is the power-on state

	once   sync.Once
	err    error
	widths []ast.Expr
}

// Check reports whether the spec is well formed: names are unique, and
// every pin width parses and uses only declared parameters.
func (s *Spec) Check() error {
	s.once.Do(func() { s.err = s.prepare() })
	return s.err
}

func (s *Spec) prepare() error {
	params := map[string]bool{}
	for _, p := range s.Params {
		if params[p.Name] {
			return fmt.Errorf("%s: parameter '%s' declared twice", s.Name, p.Name)
		}
		params[p.Name] = true
	}
	pins := map[string]bool{}
	clocks := 0
	for _, pin := range s.Pins {
		if pins[pin.Name] {
			return fmt.Errorf("%s: pin '%s' declared twice", s.Name, pin.Name)
		}
		pins[pin.Name] = true
		if pin.AtEdge && pin.Dir == DirOut {
			return fmt.Errorf("%s: output pin '%s' cannot be sampled at the edge", s.Name, pin.Name)
		}
		if pin.Clock {
			clocks++
			if pin.Dir != DirIn || pin.Width != "1" || pin.AtEdge {
				return fmt.Errorf("%s: clock pin '%s' must be an input of 1 bit, declared with builtin.Clock", s.Name, pin.Name)
			}
		}
		if clocks > 1 {
			return fmt.Errorf("%s: a chip has at most one clock pin", s.Name)
		}
		e, diags := parser.ParseExpr(s.Name+"."+pin.Name, pin.Width)
		if len(diags) > 0 {
			return fmt.Errorf("%s: width of pin '%s': %v", s.Name, pin.Name, diags[0])
		}
		for _, id := range ast.Names(e) {
			if !params[id.Name] {
				return fmt.Errorf("%s: width of pin '%s' uses '%s', which is not a parameter", s.Name, pin.Name, id.Name)
			}
		}
		s.widths = append(s.widths, e)
	}
	if s.New == nil {
		return fmt.Errorf("%s: no New function", s.Name)
	}
	return nil
}

// PinWidths returns the width of every pin, in the order of Pins.
func (s *Spec) PinWidths(p Params) ([]int, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	scope := func(name string) (uint64, bool) { v, ok := p[name]; return v, ok }
	widths := make([]int, len(s.Pins))
	for i, e := range s.widths {
		w, err := ast.Eval(e, scope)
		if err != nil {
			return nil, fmt.Errorf("width of pin '%s': %s", s.Pins[i].Name, err.Msg)
		}
		if w < 1 || w > 64 {
			return nil, fmt.Errorf("pin '%s' would be %d bits wide, but a signal has 1 to 64 bits", s.Pins[i].Name, w)
		}
		widths[i] = int(w)
	}
	return widths, nil
}

// ClockPin returns the name of the chip's clock pin, if it has one.
func (s *Spec) ClockPin() (string, bool) {
	for _, p := range s.Pins {
		if p.Clock {
			return p.Name, true
		}
	}
	return "", false
}

// Pin returns the pin called name.
func (s *Spec) Pin(name string) (Pin, bool) {
	for _, p := range s.Pins {
		if p.Name == name {
			return p, true
		}
	}
	return Pin{}, false
}

// Signature returns the chip as `mhdl chips` shows it: "Mux<N = 1>".
func (s *Spec) Signature() string {
	if len(s.Params) == 0 {
		return s.Name
	}
	var ps []string
	for _, p := range s.Params {
		if p.Required {
			ps = append(ps, p.Name)
		} else {
			ps = append(ps, fmt.Sprintf("%s = %d", p.Name, p.Default))
		}
	}
	return s.Name + "<" + strings.Join(ps, ", ") + ">"
}

// Func turns a function into a stateless Component, like http.HandlerFunc.
type Func func(in, out []uint64)

// Eval calls f.
func (f Func) Eval(in, out []uint64) { f(in, out) }

// Library is a named set of built-in chips. Views of values, such as a
// disassembly, are not part of a library: they are programs given with
// --view, so the tool stays free of any one instruction set.
type Library struct {
	Name  string
	Specs []*Spec

	byName map[string]*Spec
}

// NewLibrary returns a library of the given chips. It panics if two chips
// share a name or a spec is ill formed, since that is a bug in mhdl itself;
// the conformance tests run it for every library.
func NewLibrary(name string, specs ...*Spec) *Library {
	l := &Library{Name: name, Specs: specs, byName: map[string]*Spec{}}
	for _, s := range specs {
		if _, dup := l.byName[s.Name]; dup {
			panic(fmt.Sprintf("library %s: chip %s defined twice", name, s.Name))
		}
		if err := s.Check(); err != nil {
			panic(fmt.Sprintf("library %s: %v", name, err))
		}
		l.byName[s.Name] = s
	}
	return l
}

// Lookup returns the chip called name, or nil.
func (l *Library) Lookup(name string) *Spec { return l.byName[name] }

// Names returns the chip names of the library, sorted.
func (l *Library) Names() []string {
	var names []string
	for n := range l.byName {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
