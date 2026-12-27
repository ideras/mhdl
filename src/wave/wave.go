// Package wave reads the times of a run: the period of the clock, and
// waveforms, the values a top input takes over time.
//
// The simulator changes inputs only between cycles, so a waveform changes
// only at the start of a cycle. A time names that cycle: "20ns" is cycle 2
// with a period of 10 ns, and a plain number, "2", is the cycle itself.
package wave

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ideras/mhdl/builtin"
	"github.com/ideras/mhdl/diag"
)

// Time is a length of simulated time, in picoseconds.
type Time uint64

// The units of a time.
const (
	PS Time = 1
	NS      = 1000 * PS
	US      = 1000 * NS
	MS      = 1000 * US
)

// DefaultPeriod is the length of a cycle when a run gives none.
const DefaultPeriod = 10 * NS

var units = []struct {
	name string
	t    Time
}{{"ms", MS}, {"us", US}, {"ns", NS}, {"ps", PS}}

// ParseTime reads a time with a unit: "10ns", "2.5ns", "500ps", "1us",
// "1ms". It must be a whole number of picoseconds.
func ParseTime(s string) (Time, error) {
	text := strings.TrimSpace(s)
	for _, u := range units {
		num, ok := strings.CutSuffix(text, u.name)
		if !ok {
			continue
		}
		num = strings.TrimSpace(num)
		whole, frac, _ := strings.Cut(num, ".")
		if whole == "" || strings.ContainsAny(whole+frac, "+-_") {
			return 0, fmt.Errorf("'%s' is not a time", s)
		}
		w, err := strconv.ParseUint(whole, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("'%s' is not a time", s)
		}
		t := Time(w) * u.t
		if Time(w) != t/u.t {
			return 0, fmt.Errorf("'%s' is too long", s)
		}
		if frac = strings.TrimRight(frac, "0"); frac != "" {
			// u.t is a power of ten: it has room for this many digits.
			room := len(strconv.FormatUint(uint64(u.t), 10)) - 1
			if len(frac) > room {
				return 0, fmt.Errorf("'%s' is not a whole number of picoseconds", s)
			}
			f, err := strconv.ParseUint(frac+strings.Repeat("0", room-len(frac)), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("'%s' is not a time", s)
			}
			t += Time(f)
		}
		return t, nil
	}
	if _, err := strconv.ParseUint(text, 10, 64); err == nil {
		return 0, fmt.Errorf("'%s' has no unit: write it as %sns, or with ps, us or ms", s, text)
	}
	return 0, fmt.Errorf("'%s' is not a time: write a number and a unit, ps, ns, us or ms, as in 10ns", s)
}

// ParsePeriod reads the length of a cycle. The clock falls in the middle of
// a cycle, so a cycle is at least 2 ps.
func ParsePeriod(s string) (Time, error) {
	t, err := ParseTime(s)
	if err != nil {
		return 0, err
	}
	if t < 2*PS {
		return 0, fmt.Errorf("a period of '%s' is too short: a cycle is at least 2ps", s)
	}
	return t, nil
}

// String writes a time in the largest unit it fills, as the tool reads it:
// "120ns", "2.5ns", "500ps".
func (t Time) String() string {
	if t == 0 {
		return "0ns"
	}
	for _, u := range units {
		if t >= u.t {
			whole := strconv.FormatUint(uint64(t/u.t), 10)
			if rest := t % u.t; rest != 0 {
				digits := len(strconv.FormatUint(uint64(u.t), 10)) - 1
				frac := fmt.Sprintf("%0*d", digits, uint64(rest))
				whole += "." + strings.TrimRight(frac, "0")
			}
			return whole + u.name
		}
	}
	return "0ns" // not reached: every t > 0 is at least 1ps
}

// Text writes a time for prose: "120 ns".
func (t Time) Text() string {
	s := t.String()
	return s[:len(s)-2] + " " + s[len(s)-2:]
}

// Of returns the time that n cycles take.
func (t Time) Of(cycles int) Time { return t * Time(cycles) }

// Change is the value an input takes from the start of a cycle on.
type Change struct {
	Cycle int
	Value uint64
}

// Point is one entry of a waveform as written: a time or a cycle number,
// and a value.
type Point struct {
	Key   string // "10ns", "2"
	Value builtin.Literal
}

// Waveform is the list of changes of one input, in increasing cycles.
type Waveform []Change

// Last returns the cycle of the last change.
func (w Waveform) Last() int {
	if len(w) == 0 {
		return 0
	}
	return w[len(w)-1].Cycle
}

// Cycle returns the cycle a key names: a plain number is a cycle, and a
// time with a unit must be the start of one.
func Cycle(key string, period Time) (int, error) {
	text := strings.TrimSpace(key)
	if n, err := strconv.ParseUint(text, 10, 31); err == nil {
		return int(n), nil
	}
	t, err := ParseTime(text)
	if err != nil {
		if _, numErr := strconv.ParseUint(text, 10, 64); numErr == nil {
			return 0, fmt.Errorf("cycle '%s' is too large", key)
		}
		return 0, fmt.Errorf("'%s' is neither a cycle number nor a time such as 20ns", key)
	}
	c := t / period
	if c > 1<<31-1 {
		return 0, fmt.Errorf("'%s' is too late", key)
	}
	if t%period != 0 {
		return 0, fmt.Errorf("'%s' is inside cycle %d, which runs from %s to %s: a change happens at the start of a cycle, so write %s or %s",
			key, c, period.Of(int(c)).Text(), period.Of(int(c)+1).Text(), period.Of(int(c)), period.Of(int(c)+1))
	}
	return int(c), nil
}

// New builds the waveform of an input that is width bits wide from its
// points, in the order they are written: their cycles must increase. The
// caller turns the names among the values into numbers first.
func New(points []Point, period Time, width int) (Waveform, error) {
	var w Waveform
	keys := map[int]string{}
	for _, p := range points {
		c, err := Cycle(p.Key, period)
		if err != nil {
			return nil, err
		}
		if prev, ok := keys[c]; ok {
			return nil, fmt.Errorf("'%s' and '%s' are both cycle %d", prev, p.Key, c)
		}
		if n := len(w); n > 0 && c < w[n-1].Cycle {
			return nil, fmt.Errorf("'%s' (cycle %d) comes after '%s' (cycle %d): write the changes in the order they happen",
				p.Key, c, keys[w[n-1].Cycle], w[n-1].Cycle)
		}
		if !builtin.Fits(p.Value.N, width) {
			return nil, fmt.Errorf("at '%s': %d does not fit in %s", p.Key, p.Value.N, diag.Count(width, "bit"))
		}
		keys[c] = p.Key
		w = append(w, Change{Cycle: c, Value: p.Value.N})
	}
	return w, nil
}

// ParseFlag reads --drive NAME=TIME:VALUE, TIME:VALUE, ... into the input's
// name and its points.
func ParseFlag(s string) (name string, points []Point, err error) {
	name, list, ok := strings.Cut(s, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" || strings.TrimSpace(list) == "" {
		return "", nil, fmt.Errorf("needs NAME=TIME:VALUE, ..., such as 'rst=0ns:1, 10ns:0'; got '%s'", s)
	}
	for _, part := range strings.Split(list, ",") {
		key, val, ok := strings.Cut(strings.TrimSpace(part), ":")
		if !ok {
			return "", nil, fmt.Errorf("'%s' needs TIME:VALUE, such as 10ns:0", strings.TrimSpace(part))
		}
		v, err := builtin.ParseLiteral(strings.TrimSpace(val))
		if err != nil {
			return "", nil, fmt.Errorf("at '%s': %v", strings.TrimSpace(key), err)
		}
		points = append(points, Point{Key: strings.TrimSpace(key), Value: v})
	}
	return name, points, nil
}
