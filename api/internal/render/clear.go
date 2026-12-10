package render

import (
	"image"
	"image/color"
	"math"
)

const (
	closeRadius   = 2  // bridges letters that touch the balloon outline
	minAreaPixels = 64 // a fill smaller than this is a failed seed
	maxAreaShare  = 4  // a fill over 1/maxAreaShare of the image is a leak
	gapRadius     = 2  // outline breaks narrower than 2*gapRadius+1 px hold the fill
	cleanInset    = 2  // fill pixels this close to a letter are not sampled as paper
	tileSize      = 8  // texture tiles, in source pixels
	flatNoise     = 1. // paper noise (100 x L stdev) below which the fill is flat
	defaultInkHex = 0x1a1a1a
	inkMinDelta   = 30   // letter pixels at least this far from the paper sample the ink
	inkPercentile = 0.15 // lettering color: the dark end of the letter pixels, past the soft edges
)

type cleared struct {
	mask, fill, holes, clean *Mask
	paper, ink               color.RGBA
	noise                    float64
	flat, leak               bool
	tiles                    []image.Point
	tol                      float64
}

// autoTolerances are tried tightest first when an area's tolerance is 0. The
// cleared area grows while the fill joins up the paper, settles at the
// balloon's size, then jumps when the fill escapes into the art. The last
// tolerance on that plateau wins and is reported so the fill replays.
var autoTolerances = []float64{4, 6, 8, 10, 13, 16, 20, 24}

const (
	plateauRatio = 1.10 // growth below this between steps means the area settled
	jumpRatio    = 1.25 // growth above this after settling means it escaped
)

// clearArea finds a balloon interior from a seed point and prepares the fill.
func clearArea(img *image.RGBA, labs []lab, seed image.Point, tol float64) cleared {
	if tol > 0 {
		return clearAt(img, labs, seed, tol)
	}
	var prev *cleared
	prevArea, settled := 0, false
	for _, t := range autoTolerances {
		c := clearAt(img, labs, seed, t)
		area := c.mask.Count()
		if c.leak {
			if prev == nil {
				return c
			}
			break
		}
		if prev != nil {
			ratio := float64(area) / float64(max(prevArea, 1))
			if settled && ratio > jumpRatio {
				break
			}
			settled = settled || ratio < plateauRatio
		}
		prev, prevArea = &c, area
	}
	return *prev
}

func clearAt(img *image.RGBA, labs []lab, seed image.Point, tol float64) cleared {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	ref := seedColor(img, seed)
	refLab := toLab(ref.R, ref.G, ref.B)

	near := newMask(w, h)
	for i := range near.Pix {
		near.Pix[i] = deltaE(labs[i], refLab) <= tol
	}
	fill := newMask(w, h)
	if start, ok := nearestSet(near, seed, 4); ok {
		floodInto(fill, near, start)
	}
	if leaked(fill) {
		// Hand-drawn outlines have breaks. Thicken everything outside tolerance
		// by gapRadius so the fill cannot pass a break narrower than
		// 2*gapRadius+1, then grow it back by the same radius inside tolerance.
		// Only used after a leak: in dense lettering the thickening also seals
		// the lanes between lines.
		open := erode(near, gapRadius)
		fill = newMask(w, h)
		if start, ok := nearestSet(open, seed, 2*gapRadius+4); ok {
			floodInto(fill, open, start)
			grown := dilate(fill, gapRadius)
			for i := range grown.Pix {
				fill.Pix[i] = grown.Pix[i] && near.Pix[i]
			}
		}
	}

	filled := fillHoles(fill)
	closed := erode(dilate(filled, closeRadius), closeRadius)
	mask := fillHoles(closed)
	holes := newMask(w, h)
	for i := range mask.Pix {
		holes.Pix[i] = mask.Pix[i] && !fill.Pix[i]
	}
	// The painted mask is checked as well as the fill: hole filling can turn a
	// thin escaped fill into a mask that covers the art it surrounds. An empty or
	// tiny fill is a failure too.
	c := cleared{mask: mask, fill: fill, holes: holes, tol: tol,
		leak: leaked(fill) || leaked(mask) || fill.Count() < minAreaPixels}

	c.clean = newMask(w, h)
	nearLetter := dilate(holes, cleanInset)
	for i := range fill.Pix {
		c.clean.Pix[i] = fill.Pix[i] && !nearLetter.Pix[i]
	}
	c.paper = medianColor(img, c.clean)
	if c.clean.Count() == 0 {
		c.paper = medianColor(img, fill)
	}
	paperLab := toLab(c.paper.R, c.paper.G, c.paper.B)

	inkPix := newMask(w, h)
	for i := range holes.Pix {
		inkPix.Pix[i] = holes.Pix[i] && deltaE(labs[i], paperLab) > inkMinDelta
	}
	c.ink = color.RGBA{defaultInkHex >> 16, defaultInkHex >> 8 & 0xff, defaultInkHex & 0xff, 255}
	if inkPix.Count() > 0 {
		c.ink = percentileColor(img, inkPix, inkPercentile)
	}

	c.noise = lightnessStdev(labs, c.clean)
	c.flat = c.noise < flatNoise
	if !c.flat {
		c.tiles = cleanTiles(c.clean)
		c.flat = len(c.tiles) == 0
	}
	return c
}

// leaked reports a fill that reached the image edge or covers more than
// maxAreaShare of the image; either means it escaped the balloon.
func leaked(m *Mask) bool {
	return m.touchesEdge() || m.Count()*maxAreaShare > m.W*m.H
}

// floodInto sets every pixel 4-connected to start through allowed.
func floodInto(dst, allowed *Mask, start image.Point) {
	w, h := dst.W, dst.H
	q := []int{start.Y*w + start.X}
	dst.Pix[q[0]] = true
	for len(q) > 0 {
		i := q[len(q)-1]
		q = q[:len(q)-1]
		x, y := i%w, i/w
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			nx, ny := x+d[0], y+d[1]
			if nx < 0 || ny < 0 || nx >= w || ny >= h {
				continue
			}
			j := ny*w + nx
			if !dst.Pix[j] && allowed.Pix[j] {
				dst.Pix[j] = true
				q = append(q, j)
			}
		}
	}
}

// nearestSet finds the set pixel closest to p within radius r, scanning in a
// fixed order so ties resolve the same way everywhere.
func nearestSet(m *Mask, p image.Point, r int) (image.Point, bool) {
	best, bestD := image.Point{}, -1
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if d := dx*dx + dy*dy; m.at(p.X+dx, p.Y+dy) && (bestD < 0 || d < bestD) {
				best, bestD = image.Pt(p.X+dx, p.Y+dy), d
			}
		}
	}
	return best, bestD >= 0
}

func seedColor(img *image.RGBA, p image.Point) color.RGBA {
	b := image.Rect(p.X-1, p.Y-1, p.X+2, p.Y+2).Intersect(img.Bounds())
	m := newMask(img.Bounds().Dx(), img.Bounds().Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			m.Pix[y*m.W+x] = true
		}
	}
	return medianColor(img, m)
}

func medianColor(img *image.RGBA, m *Mask) color.RGBA { return percentileColor(img, m, 0.5) }

// percentileColor takes a per-channel percentile of the masked pixels.
func percentileColor(img *image.RGBA, m *Mask, pct float64) color.RGBA {
	var hist [3][256]int
	n := 0
	for i, v := range m.Pix {
		if !v {
			continue
		}
		p := img.Pix[i*4 : i*4+3]
		hist[0][p[0]]++
		hist[1][p[1]]++
		hist[2][p[2]]++
		n++
	}
	var out [3]uint8
	for c := range 3 {
		acc := 0
		for v := range 256 {
			acc += hist[c][v]
			if float64(acc) >= pct*float64(n) {
				out[c] = uint8(v)
				break
			}
		}
	}
	return color.RGBA{out[0], out[1], out[2], 255}
}

func lightnessStdev(labs []lab, m *Mask) float64 {
	var sum, sq float64
	n := 0
	for i, v := range m.Pix {
		if v {
			l := labs[i].L * 100
			sum += l
			sq += float64(l * l)
			n++
		}
	}
	if n < 2 {
		return 0
	}
	mean := sum / float64(n)
	return math.Sqrt(math.Max(sq/float64(n)-float64(mean*mean), 0))
}

// cleanTiles lists tile origins whose pixels are all clean paper.
func cleanTiles(clean *Mask) []image.Point {
	w, h := clean.W, clean.H
	sat := make([]int32, (w+1)*(h+1))
	for y := 0; y < h; y++ {
		var row int32
		for x := 0; x < w; x++ {
			if clean.Pix[y*w+x] {
				row++
			}
			sat[(y+1)*(w+1)+x+1] = sat[y*(w+1)+x+1] + row
		}
	}
	b := clean.Bounds()
	var tiles []image.Point
	const full = tileSize * tileSize
	for y := b.Min.Y; y+tileSize <= b.Max.Y; y += tileSize / 2 {
		for x := b.Min.X; x+tileSize <= b.Max.X; x += tileSize / 2 {
			s := sat[(y+tileSize)*(w+1)+x+tileSize] - sat[y*(w+1)+x+tileSize] - sat[(y+tileSize)*(w+1)+x] + sat[y*(w+1)+x]
			if s == full {
				tiles = append(tiles, image.Pt(x, y))
			}
		}
	}
	return tiles
}

// paint replaces the masked pixels with flat paper or mirrored clean tiles
// chosen by a sequence seeded from the source and the area's order.
func (c *cleared) paint(dst, src *image.RGBA, seed uint64) {
	w := dst.Bounds().Dx()
	for i, v := range c.mask.Pix {
		if !v {
			continue
		}
		x, y := i%w, i/w
		p := dst.Pix[i*4 : i*4+4]
		if c.flat {
			p[0], p[1], p[2], p[3] = c.paper.R, c.paper.G, c.paper.B, 255
			continue
		}
		tx, ty := x/tileSize, y/tileSize
		r := mix(seed ^ mix(uint64(tx)<<32|uint64(ty))) //nolint:gosec // tile indices are non-negative
		t := c.tiles[r%uint64(len(c.tiles))]
		ox, oy := x%tileSize, y%tileSize
		if r>>32&1 == 1 {
			ox = tileSize - 1 - ox
		}
		if r>>33&1 == 1 {
			oy = tileSize - 1 - oy
		}
		j := ((t.Y+oy)*w + t.X + ox) * 4
		copy(p, src.Pix[j:j+4])
	}
}
