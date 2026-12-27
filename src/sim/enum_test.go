package sim

import (
	"strings"
	"testing"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/wave"
)

// A child whose ports have the enum, wired to signals that do not, and the
// other way round.
const lights = `
enum Light[2] { Green = 0, Yellow = 1, Red = 2 }
chip Next { in Light now; out Light next; impl { next <- select now { $Light.Green: $Light.Yellow, $Light.Yellow: $Light.Red, _: $Light.Green }; } }
chip Top { in clock clk; in Light first; in load; out bits[2]; reg Light state; reg rom[2][2]; impl {
	wire raw[2];
	Next n(now <- state, next -> raw);
	on rising clk { state <- select load { 1: first, 0: raw }; }
	bits <- state;
	init rom { $Light.Red, $Light.Yellow }
	wire Light r <- rom[0];
	probe r;
} }`

func TestEnumNames(t *testing.T) {
	s := build(t, lights, "Top")
	red := builtin.Literal{Name: "Red"}
	l := s.Settings()
	for path, want := range map[string]string{"first": "", "state": "", "load": "'Red' is not a number, and 'load' has no enum"} {
		if err := l.Path(path, red); want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("Path(%s, Red): %v; want %q", path, err, want)
		}
	}
	if err := l.Path("top.rom[0]", red); err == nil {
		t.Error("a cell of an array of bits took a name")
	}
	if err := s.Settings().Path("first", builtin.Literal{Name: "Blue"}); err == nil || err.Error() != "Light has no value named 'Blue': its values are Green, Yellow, Red" {
		t.Errorf("Blue: %v", err)
	}
	s.Settle()
	only := func(path string) Watch {
		ws, err := s.Resolve(path)
		if err != nil || len(ws) != 1 {
			t.Fatalf("%s: %d watches, %v", path, len(ws), err)
		}
		return ws[0]
	}
	for path, want := range map[string]string{"state": "Red", "n.now": "Red", "n.next": "Green", "raw": "0x0", "bits": "0x2", "r": "Red", "first": "Red"} {
		w := only(path)
		if got := s.Text(w, s.Value(w), true); got != want {
			t.Errorf("%s shows %s, want %s", path, got, want)
		}
		if got := s.Text(w, s.Value(w), false); !strings.HasPrefix(got, "0x") {
			t.Errorf("%s shows %s as a number", path, got)
		}
	}
	w := only("state")
	if got := s.Text(w, 3, true); got != "0x3" {
		t.Errorf("a value with no name shows %s", got)
	}
	e, err := s.Expect("state", builtin.Literal{Name: "Green"})
	if err != nil {
		t.Fatal(err)
	}
	if want, got := e.Texts(true); e.Holds() || want != "Green" || got != "Red" {
		t.Errorf("expected %s, got %s", want, got)
	}
	in, err := s.Drive(nil, "first", []wave.Point{{Key: "0", Value: red}, {Key: "1", Value: builtin.Number(1)}}, wave.DefaultPeriod, 5)
	if err != nil || len(in) != 1 {
		t.Fatalf("Drive: %v", err)
	}
	if _, err := s.Drive(nil, "first", []wave.Point{{Key: "0", Value: builtin.Literal{Name: "Blue"}}}, wave.DefaultPeriod, 5); err == nil ||
		!strings.Contains(err.Error(), "at '0': Light has no value named 'Blue'") {
		t.Errorf("Drive Blue: %v", err)
	}
}
