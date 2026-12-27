package elab

import (
	"strings"
	"testing"
)

// The width of each kind of value: its own, which a wire driven in its
// declaration takes, or none.
func TestWidths(t *testing.T) {
	const chip = `enum Light[2] { Green = 0, Red = 2 }
chip A { in clock clk; in a[8], one, sel[2]; in Light lt; out y; reg ra[4][8]; impl {
	const K = 5; wire arr[4][8]; for i = 0 .. 3 { arr[i] <- a; }
	wire q <- VALUE;
	y <- one;
	on rising clk { ra[sel] <- a; }
} }`
	for value, want := range map[string]int{ // 0: no width of its own
		"a": 8, "a[3]": 1, "a[7..4]": 4, "a[{one, sel}]": 1, "lt": 2,
		"arr[1]": 8, "arr[sel]": 8, "arr[1][3..1]": 3, "arr[sel][{one, sel}]": 1, "ra[sel]": 8,
		"4'd9": 4, "true": 1, "${K:4}": 4, "$Light.Red": 2,
		"'0": 0, "'1": 0, "'d1": 0, "$K": 0,
		"{a, sel}": 10, "{2{sel}}": 4, "~a": 8, "~'0": 0,
		"a + 'd1": 8, "'d1 + a": 8, "'d1 + 'd2": 0, "a == 'd1": 1,
		"select one { 0: 'd1, 1: a }": 8, "select one { 0: 'd1, 1: 'd2 }": 0,
	} {
		nl, diags := elabSrc(t, strings.Replace(chip, "VALUE", value, 1), "A")
		if want == 0 {
			if len(diags) == 0 || diags[0].Code != "E020" || !strings.Contains(diags[0].Message, "cannot tell the width of") {
				t.Errorf("%s: want no width, got %s", value, render(diags))
			}
			continue
		}
		if diags.HasErrors() {
			t.Errorf("%s: %s", value, render(diags))
			continue
		}
		for _, s := range nl.Signals {
			if s.Path == "top.q" && s.Width != want {
				t.Errorf("%s has %d bits, want %d", value, s.Width, want)
			}
		}
	}
}
