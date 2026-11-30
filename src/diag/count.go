package diag

import "fmt"

// Count writes n and a noun, singular for 1: "1 bit", "8 bits", "0 bits".
// The noun must make its plural with a plain s, as bit, cycle and cell do.
func Count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Holds writes the values n bits hold, with the verb agreeing: "1 bit holds
// 0 to 1", "8 bits hold 0 to 255".
func Holds(n int) string {
	max := ^uint64(0)
	if n < 64 {
		max >>= 64 - n
	}
	verb := "hold"
	if n == 1 {
		verb = "holds"
	}
	return fmt.Sprintf("%s %s 0 to %d", Count(n, "bit"), verb, max)
}
