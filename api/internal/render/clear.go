package render

import (
	"image"
	"image/color"
	"math"
)

const (
	closeRadius = 2 // bridges letters that touch the balloon outline
	// Letters that touch the outline leave notches in the fill. A second,
	// wider closing reaches them: its radius is this share of the letter
	// height, up to maxLetterClose, and it only adds pixels near other
	// letters, so it does not fill the corner where a tail meets the body.
	letterCloseShare = 0.45
	maxLetterClose   = 10
	// A balloon is close to convex. A fill below minSolidity escaped into
	// the art; one that reaches the image edge must be at least edgeSolidity
	// (a balloon cut by the panel border is still balloon-shaped).
	minSolidity   = 0.75
	edgeSolidity  = 0.88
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
	letterH                  float64 // median height of the original glyphs, pixels; 0 if none
	// uniform paints one paper color under the grain instead of the local
	// paper color around each pixel: for added bubbles over busy art, where
	// the nearby clean pixels disagree.
	uniform bool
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
	var last cleared
	prevArea, settled := 0, false
	for _, t := range autoTolerances {
		c := clearAt(img, labs, seed, t)
		last = c
		area := c.mask.Count()
		if c.leak {
			// Before the area settles, a leak is usually a patchy fill on
			// halftone or grain that has not joined up yet: try the next
			// tolerance. After it settles, the fill escaped: keep the last
			// good one.
			if !settled {
				continue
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
	if prev == nil {
		return last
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
	if leaked(fillHoles(fill)) {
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
	letterH := letterHeight(holes, mask.Bounds().Dy())
	if r := min(int(math.Round(letterCloseShare*letterH)), maxLetterClose); r > closeRadius {
		wide := erode(dilate(filled, r), r)
		nearLetters := dilate(holes, r)
		for i := range wide.Pix {
			if wide.Pix[i] && nearLetters.Pix[i] {
				closed.Pix[i] = true
			}
		}
		mask = fillHoles(closed)
		for i := range mask.Pix {
			holes.Pix[i] = mask.Pix[i] && !fill.Pix[i]
		}
	}
	// The painted mask is checked as well as the fill: hole filling can turn a
	// thin escaped fill into a mask that covers the art it surrounds. An empty or
	// tiny fill is a failure too.
	c := cleared{mask: mask, fill: fill, holes: holes, tol: tol, letterH: letterH,
		leak: leaked(filled) || leaked(mask) || fill.Count() < minAreaPixels}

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

// leaked reports a filled area that escaped its balloon: it covers more than
// maxAreaShare of the image, or it is far from convex, or it reaches the
// image edge without being balloon-shaped. Pass the area with holes filled:
// the letters inside a balloon are holes in its fill and would lower its
// solidity.
func leaked(m *Mask) bool {
	n := m.Count()
	if n*maxAreaShare > m.W*m.H {
		return true
	}
	if n < minAreaPixels {
		return false
	}
	s := solidity(m)
	return s < minSolidity || (m.touchesEdge() && s < edgeSolidity)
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

// smoothRadii are the box radii, in pixels, tried in turn for the local
// paper color under a painted pixel: the smallest window that holds clean
// paper wins.
var smoothRadii = []int{12, 24, 48}

// paint replaces the masked pixels with flat paper, or with paper grain on a
// smooth paper color. Grain comes from mirrored clean tiles chosen by a
// sequence seeded from the source and the area's order, minus each tile's own
// mean; the color comes from the clean paper around the pixel. Copying tiles
// whole would carry their brightness with them, and aged paper drifts across
// a balloon, so whole tiles show as a patchwork.
func (c *cleared) paint(dst, src *image.RGBA, seed uint64) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	if c.flat {
		for i, v := range c.mask.Pix {
			if v {
				p := dst.Pix[i*4 : i*4+4]
				p[0], p[1], p[2], p[3] = c.paper.R, c.paper.G, c.paper.B, 255
			}
		}
		return
	}

	// Summed-area tables of clean paper over the area's box, grown by the
	// largest radius: count and the sum of each channel.
	maxR := smoothRadii[len(smoothRadii)-1]
	box := c.mask.Bounds().Inset(-maxR).Intersect(image.Rect(0, 0, w, h))
	bw, bh := box.Dx(), box.Dy()
	stride := bw + 1
	cnt := make([]int64, stride*(bh+1))
	sum := [3][]int64{make([]int64, len(cnt)), make([]int64, len(cnt)), make([]int64, len(cnt))}
	for y := range bh {
		var rc int64
		var rs [3]int64
		for x := range bw {
			gi := (box.Min.Y+y)*w + box.Min.X + x
			if c.clean.Pix[gi] {
				rc++
				for ch := range 3 {
					rs[ch] += int64(src.Pix[gi*4+ch])
				}
			}
			o := (y+1)*stride + x + 1
			cnt[o] = cnt[y*stride+x+1] + rc
			for ch := range 3 {
				sum[ch][o] = sum[ch][y*stride+x+1] + rs[ch]
			}
		}
	}
	rect := func(t []int64, x0, y0, x1, y1 int) int64 {
		return t[y1*stride+x1] - t[y0*stride+x1] - t[y1*stride+x0] + t[y0*stride+x0]
	}
	local := func(x, y int) (r, g, b float64) {
		if c.uniform {
			return float64(c.paper.R), float64(c.paper.G), float64(c.paper.B)
		}
		lx, ly := x-box.Min.X, y-box.Min.Y
		for _, rad := range smoothRadii {
			x0, y0 := max(lx-rad, 0), max(ly-rad, 0)
			x1, y1 := min(lx+rad+1, bw), min(ly+rad+1, bh)
			if n := rect(cnt, x0, y0, x1, y1); n > 0 {
				return float64(rect(sum[0], x0, y0, x1, y1)) / float64(n),
					float64(rect(sum[1], x0, y0, x1, y1)) / float64(n),
					float64(rect(sum[2], x0, y0, x1, y1)) / float64(n)
			}
		}
		return float64(c.paper.R), float64(c.paper.G), float64(c.paper.B)
	}

	// Each tile's mean, to take its brightness out of its grain.
	means := make([][3]float64, len(c.tiles))
	for k, t := range c.tiles {
		var acc [3]int
		for oy := range tileSize {
			for ox := range tileSize {
				j := ((t.Y+oy)*w + t.X + ox) * 4
				for ch := range 3 {
					acc[ch] += int(src.Pix[j+ch])
				}
			}
		}
		for ch := range 3 {
			means[k][ch] = float64(acc[ch]) / (tileSize * tileSize)
		}
	}

	clamp := func(v float64) uint8 { return uint8(math.Max(0, math.Min(255, math.Round(v)))) }
	for i, v := range c.mask.Pix {
		if !v {
			continue
		}
		x, y := i%w, i/w
		tx, ty := x/tileSize, y/tileSize
		r := mix(seed ^ mix(uint64(tx)<<32|uint64(ty))) //nolint:gosec // tile indices are non-negative
		k := r % uint64(len(c.tiles))
		t := c.tiles[k]
		ox, oy := x%tileSize, y%tileSize
		if r>>32&1 == 1 {
			ox = tileSize - 1 - ox
		}
		if r>>33&1 == 1 {
			oy = tileSize - 1 - oy
		}
		j := ((t.Y+oy)*w + t.X + ox) * 4
		lr, lg, lb := local(x, y)
		p := dst.Pix[i*4 : i*4+4]
		p[0] = clamp(lr + float64(src.Pix[j]) - means[k][0])
		p[1] = clamp(lg + float64(src.Pix[j+1]) - means[k][1])
		p[2] = clamp(lb + float64(src.Pix[j+2]) - means[k][2])
		p[3] = 255
	}
}
