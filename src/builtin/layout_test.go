package builtin

import "testing"

// Key and Lookup are each other's inverse for every cell, with and without
// names, whatever the addresses are.
func TestKeyLookup(t *testing.T) {
	for _, tt := range []struct {
		l    Layout
		i    int
		name string
		key  string
	}{
		{Layout{Width: 32, Depth: 32, Stride: 1}, 8, "", "8"},
		{Layout{Width: 32, Depth: 4, Stride: 1, Names: []string{"$zero", "", "$v0"}}, 2, "$v0", "$v0"},
		{Layout{Width: 32, Depth: 4, Stride: 1, Names: []string{"$zero", "", "$v0"}}, 1, "", "1"},
		{Layout{Width: 32, Depth: 4, Stride: 1, Names: []string{"$zero", "", "$v0"}}, 3, "", "3"}, // past the names
		{Layout{Width: 32, Depth: 1024, Base: 0x10010000, Stride: 4}, 1, "", "0x10010004"},
		{Layout{Width: 8, Depth: 2, Base: 16, Names: []string{"a"}}, 1, "", "0x00000011"},
		{Layout{Width: 8, Depth: 1}, 0, "", "0"},
	} {
		if name, key := tt.l.Name(tt.i), tt.l.Key(tt.i); name != tt.name || key != tt.key {
			t.Errorf("cell %d of %+v: name %q, key %q; want %q, %q", tt.i, tt.l, name, key, tt.name, tt.key)
		}
		for i := range tt.l.Depth {
			if j, err := tt.l.Lookup(tt.l.Key(i)); err != nil || j != i {
				t.Errorf("%+v: Lookup(%q) = %d, %v; want %d", tt.l, tt.l.Key(i), j, err, i)
			}
		}
	}
}
