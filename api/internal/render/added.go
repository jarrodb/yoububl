package render

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
)

// Added is a bubble a meme draws over the panel: it covers whatever is under
// it, original lettering included, and takes new text like any area.
//
// Box is x0, y0, x1, y1 normalized to the image. Tail is the tail tip,
// normalized, or nil; it is drawn for the balloon style only. Style "blend"
// paints the shape with the paper around it and no outline, so it reads as
// the panel with its lettering gone; "balloon" paints the panel's balloon
// paper inside an outline in the panel's ink, so it reads as drawn into the
// strip.
type Added struct {
	Kind  string      `json:"kind"`
	Box   [4]float64  `json:"box"`
	Tail  *[2]float64 `json:"tail,omitempty"`
	Style string      `json:"style"`
	Text  string      `json:"text"`
}

// Added kinds and styles.
const (
	KindOval     = "oval"
	KindBox      = "box"
	StyleBlend   = "blend"
	StyleBalloon = "balloon"
)

const (
	// MaxAdded is the most bubbles a meme may add.
	MaxAdded = 8
	// minAddedShare is the smallest side of an added bubble, as a share of
	// the image's shorter side.
	minAddedShare = 0.04
	supersample   = 4 // per axis, for shape coverage
	// ringShare sets how far outside a blend shape its paper is sampled, as
	// a share of the image's shorter side, clamped to ringMin..ringMax px.
	ringShare = 0.03
	ringMin   = 12
	ringMax   = 32
	// ringDelta is how far, in OKLab delta E x 100, a ring pixel may be from
	// the ring's median and still count as paper: lines and art are left out.
	ringDelta = 14
	// busyShare is the share of the ring that must be paper-like for a blend
	// to follow the local paper color.
	busyShare  = 0.5
	busySpread = 4.0
	// tailWidth is the tail's half width at its base, as a share of the
	// shorter radius; tailInset pulls the base inside the body so they join.
	tailWidth = 0.22
	tailInset = 0.82
	// boxRadius is a box's corner radius as a share of its shorter half side.
	boxRadius = 0.18
)

// ErrAdded is an added bubble the renderer refuses.
var ErrAdded = errors.New("bad added bubble")

// ValidateAdded reports why Compose would refuse added over an image of w by
// h pixels: more than MaxAdded bubbles, or one with an unknown kind or style,
// a box or tail outside the image, or a box that is too small. The error
// wraps ErrAdded.
func ValidateAdded(added []Added, w, h int) error {
	if len(added) > MaxAdded {
		return fmt.Errorf("%w: %d added bubbles, at most %d", ErrAdded, len(added), MaxAdded)
	}
	for i, a := range added {
		if err := validAdded(a, w, h); err != nil {
			return fmt.Errorf("added %d: %w", i, err)
		}
	}
	return nil
}

func validAdded(a Added, w, h int) error {
	switch a.Kind {
	case KindOval, KindBox:
	default:
		return fmt.Errorf("%w: kind %q", ErrAdded, a.Kind)
	}
	switch a.Style {
	case StyleBlend, StyleBalloon:
	default:
		return fmt.Errorf("%w: style %q", ErrAdded, a.Style)
	}
	for _, v := range a.Box {
		if !(v >= 0 && v <= 1) { // also refuses NaN
			return fmt.Errorf("%w: box outside the image", ErrAdded)
		}
	}
	short := float64(min(w, h))
	if (a.Box[2]-a.Box[0])*float64(w) < minAddedShare*short || (a.Box[3]-a.Box[1])*float64(h) < minAddedShare*short {
		return fmt.Errorf("%w: box too small", ErrAdded)
	}
	if a.Tail != nil {
		for _, v := range a.Tail {
			if !(v >= 0 && v <= 1) {
				return fmt.Errorf("%w: tail outside the image", ErrAdded)
			}
		}
	}
	return nil
}

// shape is an added bubble in pixels: its body and optional tail triangle.
type shape struct {
	kind           string
	cx, cy, rx, ry float64
	radius         float64 // box corners
	tail           bool
	tip, b1, b2    [2]float64
}

func newShape(a Added, w, h int) shape {
	x0, y0 := a.Box[0]*float64(w), a.Box[1]*float64(h)
	x1, y1 := a.Box[2]*float64(w), a.Box[3]*float64(h)
	s := shape{kind: a.Kind, cx: (x0 + x1) / 2, cy: (y0 + y1) / 2, rx: (x1 - x0) / 2, ry: (y1 - y0) / 2}
	s.radius = boxRadius * math.Min(s.rx, s.ry)
	if a.Tail == nil || a.Style != StyleBalloon {
		return s
	}
	tip := [2]float64{a.Tail[0] * float64(w), a.Tail[1] * float64(h)}
	if s.body(tip[0], tip[1]) {
		return s // a tip inside the body draws no tail
	}
	// The base sits on the body toward the tip, measured on the ellipse that
	// fits the box, and spans tailWidth of the shorter radius across the
	// direction to the tip. Only square roots: they round the same on every
	// target, unlike trigonometry.
	ux, uy := (tip[0]-s.cx)/s.rx, (tip[1]-s.cy)/s.ry
	n := math.Sqrt(float64(ux*ux) + float64(uy*uy))
	ux, uy = ux/n, uy/n
	base := [2]float64{s.cx + float64(s.rx*ux)*tailInset, s.cy + float64(s.ry*uy)*tailInset}
	dx, dy := tip[0]-base[0], tip[1]-base[1]
	d := math.Sqrt(float64(dx*dx) + float64(dy*dy))
	half := tailWidth * math.Min(s.rx, s.ry)
	px, py := -dy/d*half, dx/d*half
	s.tail, s.tip = true, tip
	s.b1 = [2]float64{base[0] + px, base[1] + py}
	s.b2 = [2]float64{base[0] - px, base[1] - py}
	return s
}

// body reports whether (x, y) is inside the body.
func (s shape) body(x, y float64) bool {
	dx, dy := x-s.cx, y-s.cy
	if s.kind == KindOval {
		nx, ny := dx/s.rx, dy/s.ry
		return float64(nx*nx)+float64(ny*ny) <= 1
	}
	ax, ay := math.Abs(dx), math.Abs(dy)
	if ax > s.rx || ay > s.ry {
		return false
	}
	kx, ky := ax-(s.rx-s.radius), ay-(s.ry-s.radius)
	if kx <= 0 || ky <= 0 {
		return true
	}
	return float64(kx*kx)+float64(ky*ky) <= float64(s.radius*s.radius)
}

func (s shape) inTail(x, y float64) bool {
	if !s.tail {
		return false
	}
	side := func(a, b [2]float64) float64 {
		return float64((b[0]-a[0])*(y-a[1])) - float64((b[1]-a[1])*(x-a[0]))
	}
	d1, d2, d3 := side(s.tip, s.b1), side(s.b1, s.b2), side(s.b2, s.tip)
	neg := d1 < 0 || d2 < 0 || d3 < 0
	pos := d1 > 0 || d2 > 0 || d3 > 0
	return !neg || !pos
}

func (s shape) inside(x, y float64) bool { return s.body(x, y) || s.inTail(x, y) }

// insideBy reports whether (x, y) is inside the shape with r pixels to spare
// in each of eight directions: inside the outline drawn r wide.
func (s shape) insideBy(x, y, r float64) bool {
	if !s.inside(x, y) {
		return false
	}
	d := r * 0.7071067811865476
	for _, o := range [8][2]float64{{r, 0}, {-r, 0}, {0, r}, {0, -r}, {d, d}, {d, -d}, {-d, d}, {-d, -d}} {
		if !s.inside(x+o[0], y+o[1]) {
			return false
		}
	}
	return true
}

func (s shape) bounds(w, h int) image.Rectangle {
	x0, y0, x1, y1 := s.cx-s.rx, s.cy-s.ry, s.cx+s.rx, s.cy+s.ry
	if s.tail {
		x0, x1 = math.Min(x0, s.tip[0]), math.Max(x1, s.tip[0])
		y0, y1 = math.Min(y0, s.tip[1]), math.Max(y1, s.tip[1])
	}
	r := image.Rect(int(math.Floor(x0))-1, int(math.Floor(y0))-1, int(math.Ceil(x1))+2, int(math.Ceil(y1))+2)
	return r.Intersect(image.Rect(0, 0, w, h))
}

// coverage samples the shape supersample x supersample times per pixel over
// its bounds: fill is the share inside the shape, line the share inside the
// shape but within stroke of its edge, both out of supersample squared.
func (s shape) coverage(w, h int, stroke float64) (b image.Rectangle, fill, line []uint8) {
	b = s.bounds(w, h)
	fill = make([]uint8, b.Dx()*b.Dy())
	line = make([]uint8, len(fill))
	const n = supersample
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			var f, l uint8
			for sy := range n {
				for sx := range n {
					px := float64(x) + (float64(sx)+0.5)/n
					py := float64(y) + (float64(sy)+0.5)/n
					if !s.inside(px, py) {
						continue
					}
					f++
					if stroke > 0 && !s.insideBy(px, py, stroke) {
						l++
					}
				}
			}
			i := (y-b.Min.Y)*b.Dx() + x - b.Min.X
			fill[i], line[i] = f, l
		}
	}
	return b, fill, line
}

// panelLook is what added balloons borrow from the panel's own balloons.
type panelLook struct {
	paper, ink color.RGBA
	noise      float64
	clean      *Mask // clean balloon paper of every area that cleared
	letterH    float64
	outline    float64 // the balloons' outline weight in pixels; 0 if unknown
}

func (p *Prepared) look() panelLook {
	w, h := p.img.Bounds().Dx(), p.img.Bounds().Dy()
	clean := newMask(w, h)
	var heights []float64
	var inkR, inkG, inkB []int
	for _, c := range p.areas {
		if c.leak {
			continue
		}
		for i, v := range c.clean.Pix {
			if v {
				clean.Pix[i] = true
			}
		}
		if c.letterH > 0 {
			heights = append(heights, c.letterH)
		}
		inkR, inkG, inkB = append(inkR, int(c.ink.R)), append(inkG, int(c.ink.G)), append(inkB, int(c.ink.B))
	}
	l := panelLook{
		clean: clean,
		paper: color.RGBA{0xfb, 0xf9, 0xf2, 255},
		ink:   color.RGBA{defaultInkHex >> 16, defaultInkHex >> 8 & 0xff, defaultInkHex & 0xff, 255},
	}
	if clean.Count() > 0 {
		l.paper = medianColor(p.img, clean)
		l.noise = lightnessStdev(labsOf(p.img, clean), clean)
	}
	if len(inkR) > 0 {
		l.ink = color.RGBA{uint8(medianInt(inkR)), uint8(medianInt(inkG)), uint8(medianInt(inkB)), 255} //nolint:gosec // bytes
	}
	if len(heights) > 0 {
		l.letterH = medianFloat(heights)
	}
	l.outline = p.outlineWidth()
	return l
}

// labsOf converts the masked pixels to OKLab; other entries stay zero.
func labsOf(img *image.RGBA, m *Mask) []lab {
	out := make([]lab, len(m.Pix))
	for i, v := range m.Pix {
		if v {
			out[i] = toLab(img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2])
		}
	}
	return out
}

func medianInt(v []int) int {
	s := append([]int(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}

func medianFloat(v []float64) float64 {
	s := append([]float64(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[(len(s)-1)/2]
}

// outlineWidth measures the pen weight of the panel's balloon outlines:
// from each row's and column's outermost mask pixels, the run of dark pixels
// (farther than inkMinDelta from the balloon's paper) before paper or art
// resumes. The median run wins; 0 when no balloon has a measurable outline.
func (p *Prepared) outlineWidth() float64 {
	w, h := p.img.Bounds().Dx(), p.img.Bounds().Dy()
	var runs []int
	for _, c := range p.areas {
		if c.leak {
			continue
		}
		paper := toLab(c.paper.R, c.paper.G, c.paper.B)
		dark := func(x, y int) bool {
			o := (y*w + x) * 4
			return deltaE(toLab(p.img.Pix[o], p.img.Pix[o+1], p.img.Pix[o+2]), paper) > inkMinDelta
		}
		walk := func(x, y, dx, dy int) {
			n := 0
			for {
				x, y = x+dx, y+dy
				if x < 0 || y < 0 || x >= w || y >= h || n > maxOutline {
					return
				}
				if !dark(x, y) {
					break
				}
				n++
			}
			if n > 0 {
				runs = append(runs, n)
			}
		}
		b := c.mask.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			l, r := -1, -1
			for x := b.Min.X; x < b.Max.X; x++ {
				if c.mask.Pix[y*w+x] {
					if l < 0 {
						l = x
					}
					r = x
				}
			}
			if l >= 0 {
				walk(l, y, -1, 0)
				walk(r, y, 1, 0)
			}
		}
		for x := b.Min.X; x < b.Max.X; x++ {
			t, bt := -1, -1
			for y := b.Min.Y; y < b.Max.Y; y++ {
				if c.mask.Pix[y*w+x] {
					if t < 0 {
						t = y
					}
					bt = y
				}
			}
			if t >= 0 {
				walk(x, t, 0, -1)
				walk(x, bt, 0, 1)
			}
		}
	}
	if len(runs) == 0 {
		return 0
	}
	return float64(medianInt(runs))
}

// maxOutline is the longest dark run, in pixels, counted as outline; longer
// runs are art.
const maxOutline = 12

// strokeWidth is an added balloon's outline width in pixels: the panel's own
// outline weight, or a share of the image when it has none to measure.
func strokeWidth(outline float64, w, h int) float64 {
	s := outline
	if s <= 0 {
		s = math.Round(float64(min(w, h)) * 0.004)
	}
	return math.Max(1.5, math.Min(8, s))
}

// addedArea paints one added bubble onto dst and returns the area to letter
// into it. src is the panel the paper is sampled from: the original, so an
// earlier added bubble does not feed a later one's color.
func (p *Prepared) addedArea(dst *image.RGBA, a Added, idx int, look panelLook) (cleared, bool) {
	src := p.img
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	s := newShape(a, w, h)
	stroke := 0.0
	if a.Style == StyleBalloon {
		stroke = strokeWidth(look.outline, w, h)
	}
	b, fill, line := s.coverage(w, h, stroke)
	const full = supersample * supersample

	mask := newMask(w, h)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if fill[(y-b.Min.Y)*b.Dx()+x-b.Min.X] > 0 {
				mask.Pix[y*w+x] = true
			}
		}
	}

	c := cleared{mask: mask, letterH: look.letterH}
	busy := false
	if a.Style == StyleBalloon {
		c.paper, c.ink, c.noise, c.clean = look.paper, look.ink, look.noise, look.clean
	} else {
		short := float64(min(w, h))
		r := int(math.Max(ringMin, math.Min(ringMax, math.Round(ringShare*short))))
		near := dilate(mask, 1)
		far := dilate(mask, r)
		ring := newMask(w, h)
		for i := range ring.Pix {
			ring.Pix[i] = far.Pix[i] && !near.Pix[i]
		}
		labs := labsOf(src, ring)
		med := medianColor(src, ring)
		medLab := toLab(med.R, med.G, med.B)
		c.clean = newMask(w, h)
		for i, v := range ring.Pix {
			c.clean.Pix[i] = v && deltaE(labs[i], medLab) <= ringDelta
		}
		// Busy surroundings get one paper color with grain: a local blend of
		// disagreeing colors reads as a smear. Busy is a ring whose paper-like
		// pixels still spread (mean delta E from the median over busySpread),
		// or one that is under busyShare paper-like.
		var spread float64
		for i, v := range c.clean.Pix {
			if v {
				spread += deltaE(labs[i], medLab)
			}
		}
		spread /= float64(max(c.clean.Count(), 1))
		busy = spread > busySpread || c.clean.Count() < int(busyShare*float64(ring.Count()))
		c.uniform = busy
		if c.clean.Count() == 0 {
			c.clean = ring
		}
		c.paper = medianColor(src, c.clean)
		c.noise = lightnessStdev(labs, c.clean)
		// The panel's ink, unless it would not read on this paper: dark paper
		// takes light lettering, and light paper under a panel lettered light
		// (dark balloons) takes the default dark ink.
		c.ink = look.ink
		switch {
		case lum(c.paper) < darkPaper:
			c.ink = color.RGBA{0xf6, 0xf3, 0xea, 255}
		case lum(c.paper)-lum(c.ink) < minInkContrast:
			c.ink = color.RGBA{defaultInkHex >> 16, defaultInkHex >> 8 & 0xff, defaultInkHex & 0xff, 255}
		}
	}
	c.flat = c.noise < flatNoise
	if !c.flat {
		c.tiles = cleanTiles(c.clean)
		c.flat = len(c.tiles) == 0
	}

	// Paint the fill on a scratch copy, then lay it over dst by coverage so
	// the edge is antialiased.
	painted := image.NewRGBA(dst.Bounds())
	copy(painted.Pix, dst.Pix)
	c.paint(painted, src, mix(p.seed^0xadd^uint64(idx))) //nolint:gosec // idx is small and non-negative
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			k := (y-b.Min.Y)*b.Dx() + x - b.Min.X
			f, l := int(fill[k]), int(line[k])
			if f == 0 {
				continue
			}
			o := (y*w + x) * 4
			d, q := dst.Pix[o:o+4], painted.Pix[o:o+4]
			ink := [3]uint8{c.ink.R, c.ink.G, c.ink.B}
			if a.Style == StyleBalloon {
				ink = [3]uint8{look.ink.R, look.ink.G, look.ink.B}
			}
			for ch := range 3 {
				// fill share of paper, line share of ink, the rest stays.
				v := (int(d[ch])*(full-f) + int(q[ch])*(f-l) + int(ink[ch])*l) / full
				d[ch] = uint8(v) //nolint:gosec // weighted mean of bytes
			}
			d[3] = 255
		}
	}

	// The text sits in the body, inside the outline: the tail and the stroke
	// are not room for letters.
	room := newMask(w, h)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			room.Pix[y*w+x] = s.body(px, py) && (stroke == 0 || s.insideBy(px, py, stroke*2))
		}
	}
	c.mask = room
	return c, busy
}

// darkPaper is the luminance (lum's scale, 0 to 2550000) below which paper
// takes light lettering.
const darkPaper = 1150000

// minInkContrast is the least luminance (lum's scale) light paper must have
// over the ink for blend lettering to keep the panel's ink.
const minInkContrast = 1000000

func lum(c color.RGBA) int { return 2126*int(c.R) + 7152*int(c.G) + 722*int(c.B) }
