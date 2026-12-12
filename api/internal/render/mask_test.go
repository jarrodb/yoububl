package render

import (
	"strings"
	"testing"
)

func parseMask(rows ...string) *Mask {
	m := newMask(len(rows[0]), len(rows))
	for y, r := range rows {
		for x, c := range r {
			m.Pix[y*m.W+x] = c == '#'
		}
	}
	return m
}

func (m *Mask) String() string {
	var b strings.Builder
	for y := 0; y < m.H; y++ {
		for x := 0; x < m.W; x++ {
			if m.Pix[y*m.W+x] {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestMaskOps(t *testing.T) {
	tests := []struct {
		name string
		in   *Mask
		op   func(*Mask) *Mask
		want *Mask
	}{
		{
			name: "dilate point",
			in:   parseMask(".....", ".....", "..#..", ".....", "....."),
			op:   func(m *Mask) *Mask { return dilate(m, 1) },
			want: parseMask(".....", ".###.", ".###.", ".###.", "....."),
		},
		{
			name: "erode square",
			in:   parseMask(".....", ".###.", ".###.", ".###.", "....."),
			op:   func(m *Mask) *Mask { return erode(m, 1) },
			want: parseMask(".....", ".....", "..#..", ".....", "....."),
		},
		{
			name: "fill ring hole",
			in:   parseMask(".....", ".###.", ".#.#.", ".###.", "....."),
			op:   fillHoles,
			want: parseMask(".....", ".###.", ".###.", ".###.", "....."),
		},
		{
			name: "open ring keeps gap",
			in:   parseMask(".....", ".###.", ".#...", ".###.", "....."),
			op:   fillHoles,
			want: parseMask(".....", ".###.", ".#...", ".###.", "....."),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.op(tt.in); got.String() != tt.want.String() {
				t.Errorf("got\n%swant\n%s", got, tt.want)
			}
		})
	}
}

func TestLeaked(t *testing.T) {
	tests := []struct {
		name string
		m    *Mask
		want bool
	}{
		{"interior", parseMask("........", "..##....", "..##....", "........"), false},
		{"large", parseMask("........", ".######.", ".######.", "........"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := leaked(tt.m); got != tt.want {
				t.Errorf("leaked = %v, want %v", got, tt.want)
			}
		})
	}
}

// leaked judges shape only from minAreaPixels up, so these masks are
// large: a 40x40 image with areas well under a quarter of it.
func TestLeakedShape(t *testing.T) {
	rect := func(x0, y0, x1, y1 int) *Mask {
		m := newMask(40, 40)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				m.Pix[y*40+x] = true
			}
		}
		return m
	}
	union := func(ms ...*Mask) *Mask {
		out := newMask(40, 40)
		for _, m := range ms {
			for i, v := range m.Pix {
				out.Pix[i] = out.Pix[i] || v
			}
		}
		return out
	}
	tests := []struct {
		name string
		m    *Mask
		want bool
	}{
		{"convex interior", rect(10, 10, 20, 20), false},
		{"convex at the edge", rect(0, 5, 12, 15), false},
		{"escaped L shape", union(rect(10, 10, 14, 30), rect(10, 26, 30, 30)), true},
		{"ragged at the edge", union(rect(0, 0, 4, 20), rect(0, 16, 20, 20)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := leaked(tt.m); got != tt.want {
				t.Errorf("leaked = %v (solidity %.2f), want %v", got, solidity(tt.m), tt.want)
			}
		})
	}
}
