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
			op:   func(m *Mask) *Mask { f, _ := fillHoles(m); return f },
			want: parseMask(".....", ".###.", ".###.", ".###.", "....."),
		},
		{
			name: "open ring keeps gap",
			in:   parseMask(".....", ".###.", ".#...", ".###.", "....."),
			op:   func(m *Mask) *Mask { f, _ := fillHoles(m); return f },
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
		{"edge", parseMask("##......", "........", "........", "........"), true},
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
