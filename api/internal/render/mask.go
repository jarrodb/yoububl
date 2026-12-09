package render

import "image"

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
// border without crossing the mask. It returns the filled mask and the holes.
func fillHoles(m *Mask) (filled, holes *Mask) {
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
	filled, holes = m.clone(), newMask(m.W, m.H)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := y*m.W + x
			if !m.Pix[i] && !outside.Pix[i] {
				filled.Pix[i] = true
				holes.Pix[i] = true
			}
		}
	}
	return filled, holes
}
