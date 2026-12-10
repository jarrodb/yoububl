package render

import (
	"cmp"
	"image"
	"math"
	"slices"
)

// Mask is a binary image the size of the source.
type Mask struct {
	W, H int
	Pix  []bool
}

func newMask(w, h int) *Mask { return &Mask{W: w, H: h, Pix: make([]bool, w*h)} }

func (m *Mask) at(x, y int) bool {
	return x >= 0 && y >= 0 && x < m.W && y < m.H && m.Pix[y*m.W+x]
}

func (m *Mask) clone() *Mask {
	c := newMask(m.W, m.H)
	copy(c.Pix, m.Pix)
	return c
}

// Count returns the number of set pixels.
func (m *Mask) Count() int {
	n := 0
	for _, v := range m.Pix {
		if v {
			n++
		}
	}
	return n
}

// Bounds returns the smallest rectangle holding every set pixel.
func (m *Mask) Bounds() image.Rectangle {
	r := image.Rectangle{Min: image.Pt(m.W, m.H)}
	for y := 0; y < m.H; y++ {
		for x := 0; x < m.W; x++ {
			if m.Pix[y*m.W+x] {
				r.Min.X, r.Min.Y = min(r.Min.X, x), min(r.Min.Y, y)
				r.Max.X, r.Max.Y = max(r.Max.X, x+1), max(r.Max.Y, y+1)
			}
		}
	}
	if r.Empty() {
		return image.Rectangle{}
	}
	return r
}

func (m *Mask) touchesEdge() bool {
	for x := 0; x < m.W; x++ {
		if m.Pix[x] || m.Pix[(m.H-1)*m.W+x] {
			return true
		}
	}
	for y := 0; y < m.H; y++ {
		if m.Pix[y*m.W] || m.Pix[y*m.W+m.W-1] {
			return true
		}
	}
	return false
}

func (m *Mask) invert() *Mask {
	c := newMask(m.W, m.H)
	for i, v := range m.Pix {
		c.Pix[i] = !v
	}
	return c
}

// dilate grows the mask by a square of radius r, separably with running counts.
func dilate(m *Mask, r int) *Mask {
	if r <= 0 {
		return m.clone()
	}
	h := newMask(m.W, m.H)
	for y := 0; y < m.H; y++ {
		row := m.Pix[y*m.W : (y+1)*m.W]
		n := 0
		for x := 0; x < r && x < m.W; x++ {
			if row[x] {
				n++
			}
		}
		for x := 0; x < m.W; x++ {
			if a := x + r; a < m.W && row[a] {
				n++
			}
			if b := x - r - 1; b >= 0 && row[b] {
				n--
			}
			h.Pix[y*m.W+x] = n > 0
		}
	}
	v := newMask(m.W, m.H)
	for x := 0; x < m.W; x++ {
		n := 0
		for y := 0; y < r && y < m.H; y++ {
			if h.Pix[y*m.W+x] {
				n++
			}
		}
		for y := 0; y < m.H; y++ {
			if a := y + r; a < m.H && h.Pix[a*m.W+x] {
				n++
			}
			if b := y - r - 1; b >= 0 && h.Pix[b*m.W+x] {
				n--
			}
			v.Pix[y*m.W+x] = n > 0
		}
	}
	return v
}

func erode(m *Mask, r int) *Mask { return dilate(m.invert(), r).invert() }

// fillHoles adds every unset pixel that cannot reach the mask's bounding box
// border without crossing the mask.
func fillHoles(m *Mask) *Mask {
	b := m.Bounds().Inset(-1).Intersect(image.Rect(0, 0, m.W, m.H))
	outside := newMask(m.W, m.H)
	var q []int
	push := func(x, y int) {
		if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
			return
		}
		i := y*m.W + x
		if m.Pix[i] || outside.Pix[i] {
			return
		}
		outside.Pix[i] = true
		q = append(q, i)
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		push(x, b.Min.Y)
		push(x, b.Max.Y-1)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		push(b.Min.X, y)
		push(b.Max.X-1, y)
	}
	for len(q) > 0 {
		i := q[len(q)-1]
		q = q[:len(q)-1]
		x, y := i%m.W, i/m.W
		push(x+1, y)
		push(x-1, y)
		push(x, y+1)
		push(x, y-1)
	}
	filled := m.clone()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := y*m.W + x
			if !m.Pix[i] && !outside.Pix[i] {
				filled.Pix[i] = true
			}
		}
	}
	return filled
}

// solidity is the mask's area over the area of its convex hull, from the
// leftmost and rightmost pixel of each row. A balloon is close to convex
// (0.85 and up, tail included); a fill that escaped into the art is not.
// An empty mask has solidity 0.
func solidity(m *Mask) float64 {
	type pt struct{ x, y float64 }
	var pts []pt
	n := 0
	for y := range m.H {
		l, r := -1, -1
		row := m.Pix[y*m.W : (y+1)*m.W]
		for x, v := range row {
			if v {
				n++
				if l < 0 {
					l = x
				}
				r = x
			}
		}
		if l >= 0 {
			// Pixel corners, so a one-pixel row still has area.
			pts = append(pts, pt{float64(l), float64(y)}, pt{float64(r + 1), float64(y)},
				pt{float64(l), float64(y + 1)}, pt{float64(r + 1), float64(y + 1)})
		}
	}
	if n == 0 {
		return 0
	}
	slices.SortFunc(pts, func(a, b pt) int {
		if a.x != b.x {
			return cmp.Compare(a.x, b.x)
		}
		return cmp.Compare(a.y, b.y)
	})
	cross := func(o, a, b pt) float64 { return (a.x-o.x)*(b.y-o.y) - (a.y-o.y)*(b.x-o.x) }
	var hull []pt
	for _, p := range pts {
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	lower := len(hull) + 1
	for i := len(pts) - 2; i >= 0; i-- {
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], pts[i]) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, pts[i])
	}
	area := 0.0
	for i := range len(hull) - 1 {
		area += hull[i].x*hull[i+1].y - hull[i+1].x*hull[i].y
	}
	area = math.Abs(area) / 2
	if area == 0 {
		return 0
	}
	return float64(n) / area
}

// letterHeight is the height of the lettering's glyphs: the 75th percentile
// of the 8-connected components of holes that are glyph-sized (at least 3
// pixels and under half the area's height). Above the median, so commas,
// dashes and apostrophes do not pull it under the letters. 0 when there are
// none.
func letterHeight(holes *Mask, areaHeight int) float64 {
	seen := make([]bool, len(holes.Pix))
	var heights []int
	var stack []int
	for i, v := range holes.Pix {
		if !v || seen[i] {
			continue
		}
		seen[i] = true
		stack = append(stack[:0], i)
		top, bottom := i/holes.W, i/holes.W
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := p%holes.W, p/holes.W
			top, bottom = min(top, y), max(bottom, y)
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= holes.W || ny >= holes.H {
						continue
					}
					q := ny*holes.W + nx
					if holes.Pix[q] && !seen[q] {
						seen[q] = true
						stack = append(stack, q)
					}
				}
			}
		}
		if h := bottom - top + 1; h >= 3 && h*2 < areaHeight {
			heights = append(heights, h)
		}
	}
	if len(heights) == 0 {
		return 0
	}
	slices.Sort(heights)
	return float64(heights[len(heights)*3/4])
}
