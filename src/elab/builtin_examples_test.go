package elab

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/lib/mips"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// Every built-in has an example, which mhdl chips shows on its "use" line,
// and the example is right: it elaborates with no error inside a chip that
// declares the signals it reads, at the widths of their pins.
func TestBuiltinExamples(t *testing.T) {
	for _, lib := range []*builtin.Library{core.Library, mips.Library} {
		for _, spec := range lib.Specs {
			if spec.Example == "" {
				t.Errorf("%s has no example", spec.Name)
				continue
			}
			src, err := exampleChip(spec)
			if err != nil {
				t.Errorf("%s: %v", spec.Name, err)
				continue
			}
			f, diags := parser.ParseFile(source.NewFile(spec.Name+".hdl", []byte(src)))
			d := New([]*ast.File{f}, Options{Libraries: []*builtin.Library{core.Library, mips.Library}})
			if _, err := d.Netlist("Example"); err != nil {
				t.Fatal(err)
			}
			if all := append(diags, d.Diagnostics()...); all.HasErrors() {
				t.Errorf("the example of %s:\n%s\n%s", spec.Name, src, render(all))
			}
		}
	}
}

// exampleChip writes a chip around the example of spec: an input for each
// signal it reads, as wide as the pin (or the slice) that reads it, and the
// clock when the chip has one.
func exampleChip(spec *builtin.Spec) (string, error) {
	f, diags := parser.ParseFile(source.NewFile("example", []byte("chip T { impl { "+spec.Example+" } }")))
	if diags.HasErrors() || len(f.Chips) != 1 || len(f.Chips[0].Body) != 1 {
		return "", fmt.Errorf("the example is not one instance: %v", diags)
	}
	inst, ok := f.Chips[0].Body[0].(*ast.InstanceStmt)
	if !ok || inst.Chip.Name != spec.Name {
		return "", fmt.Errorf("the example is not an instance of %s", spec.Name)
	}
	params := builtin.Params{}
	for _, p := range spec.Params {
		params[p.Name] = p.Default
	}
	none := func(string) (uint64, bool) { return 0, false }
	for i, a := range inst.Args {
		v, err := ast.Eval(a.Value, none)
		if err != nil {
			return "", fmt.Errorf("generic argument %d: %s", i+1, err.Msg)
		}
		if a.Name != nil {
			params[a.Name.Name] = v
		} else {
			params[spec.Params[i].Name] = v
		}
	}
	widths, err := spec.PinWidths(params)
	if err != nil {
		return "", err
	}
	width := map[string]int{}
	for i, p := range spec.Pins {
		width[p.Name] = widths[i]
	}
	declared := map[string]int{}
	var order []string
	clock := false
	for _, c := range inst.Conns {
		r, isRef := c.Signal.(*ast.Ref)
		switch {
		case c.Out || !isRef:
		case width[c.Pin.Name] == 0:
			return "", fmt.Errorf("no pin '%s'", c.Pin.Name)
		case c.Pin.Name == "clk":
			clock = true
		default:
			w := width[c.Pin.Name]
			if r.Hi != nil {
				hi, err := ast.Eval(r.Hi, none)
				if err != nil {
					return "", fmt.Errorf("%s: %s", r.At.Text(), err.Msg)
				}
				w = int(hi) + 1
			}
			if _, seen := declared[r.Name.Name]; !seen {
				order = append(order, r.Name.Name)
			}
			declared[r.Name.Name] = max(declared[r.Name.Name], w)
		}
	}
	var b strings.Builder
	b.WriteString("chip Example {\n")
	if clock {
		b.WriteString("    in clock clk;\n")
	}
	var ins []string
	for _, n := range order {
		ins = append(ins, fmt.Sprintf("%s[%d]", n, declared[n]))
	}
	if len(ins) > 0 {
		fmt.Fprintf(&b, "    in %s;\n", strings.Join(ins, ", "))
	}
	fmt.Fprintf(&b, "    out unused;\n    impl {\n        %s\n        unused <- false;\n    }\n}\n", spec.Example)
	return b.String(), nil
}
