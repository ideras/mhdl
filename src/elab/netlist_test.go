package elab

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ideras/mhdl/ast"
	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/lib/core"
	"github.com/ideras/mhdl/parser"
	"github.com/ideras/mhdl/source"
)

// A built-in node lists its pins in the order its chip declares them, each
// with what it is connected to; a copy has none.
func TestNodePins(t *testing.T) {
	f, diags := parser.ParseFile(source.NewFile("t.hdl", []byte(`chip T { in clock clk; in a[2]; out q[2]; impl {
	wire s[2];
	Add<2> inc(a <- q, b <- a, cin <- false, sum -> s, cout -> _);
	Reg<2> r(clk <- clk, d <- s, we <- true, q -> q);
} }`)))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	d := New([]*ast.File{f}, Options{Libraries: []*builtin.Library{core.Library}})
	nl, err := d.Netlist("T")
	if nl == nil {
		t.Fatal(err, d.Diagnostics())
	}
	want := map[string]string{
		"top.inc": "a=q b=a cin=0 sum=s cout=_",
		"top.r":   "clk=clk d=s we=1 q=q",
	}
	for _, n := range nl.Nodes {
		if n.Spec == nil {
			if n.Pins != nil {
				t.Errorf("a copy has pins: %v", n.Pins)
			}
			continue
		}
		var got []string
		for _, p := range n.Pins {
			to := "_"
			switch {
			case p.Op.Sig >= 0:
				to = nl.Signals[p.Op.Sig].Name
			case p.Dir == builtin.DirIn:
				to = fmt.Sprint(p.Op.Const)
			}
			got = append(got, p.Name+"="+to)
			if p.Discarded() != (to == "_") {
				t.Errorf("%s.%s: Discarded() = %v", n.Path, p.Name, p.Discarded())
			}
		}
		if s := strings.Join(got, " "); s != want[n.Path] {
			t.Errorf("%s: %s; want %s", n.Path, s, want[n.Path])
		}
		delete(want, n.Path)
	}
	if len(want) > 0 {
		t.Errorf("no node for %v", want)
	}
	if p, ok := nl.Pin("inc.cout"); !ok || !p.Discarded() {
		t.Errorf("Pin(inc.cout) = %+v, %v", p, ok)
	}
}
