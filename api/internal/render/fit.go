package render

import (
	"math"
	"strings"
)

const (
	marginRatio  = 0.07 // inset from the cleared area, as a share of its shorter side
	leading      = 1.02 // line pitch, in ems
	minSize      = 9.0  // pixels
	maxSize      = 400.0
	offsetWeight = 4.0 // cost of moving the text block off the centroid, per squared share of the region's height
)

type line struct {
	words    []word
	x        float64 // left, pixels
	width    float64 // pixels
	baseline float64
}

type layout struct {
	size     float64
	lines    []line
	overflow bool
}

// region holds, per row, the run of the inset area that the text may use.
type region struct {
	left, right []int // -1 when the row has no run
	cx, cy      float64
	top, bottom int // rows with a run
}

func newRegion(m *Mask) region {
	b := m.Bounds()
	inset := int(math.Round(marginRatio * float64(min(b.Dx(), b.Dy()))))
	e := erode(m, max(inset, 2))
	r := region{left: make([]int, m.H), right: make([]int, m.H)}
	var sx, sy, n float64
	for i, v := range e.Pix {
		if v {
			sx += float64(i % m.W)
			sy += float64(i / m.W)
			n++
		}
	}
	if n == 0 {
		for y := range r.left {
			r.left[y], r.right[y] = -1, -1
		}
		return r
	}
	r.cx, r.cy = sx/n, sy/n
	b2 := e.Bounds()
	r.top, r.bottom = b2.Min.Y, b2.Max.Y-1
	cx := int(r.cx)
	for y := 0; y < m.H; y++ {
		r.left[y], r.right[y] = -1, -1
		best := 0
		for x := 0; x < m.W; {
			if !e.Pix[y*m.W+x] {
				x++
				continue
			}
			s := x
			for x < m.W && e.Pix[y*m.W+x] {
				x++
			}
			// Prefer the run under the centroid, else the longest.
			score := x - s
			if s <= cx && cx < x {
				score += m.W
			}
			if score > best {
				best, r.left[y], r.right[y] = score, s, x
			}
		}
	}
	return r
}

// band is the span available to every row in [top, bottom], symmetric about
// the region's center axis so all lines share one axis, as letterers center them.
func (r region) band(top, bottom float64) (l, rt float64, ok bool) {
	y0, y1 := int(math.Floor(top)), int(math.Ceil(bottom))
	if y0 < 0 || y1 >= len(r.left) {
		return 0, 0, false
	}
	l, rt = math.Inf(-1), math.Inf(1)
	for y := y0; y <= y1; y++ {
		if r.left[y] < 0 {
			return 0, 0, false
		}
		l, rt = math.Max(l, float64(r.left[y])), math.Min(rt, float64(r.right[y]))
	}
	half := math.Min(r.cx-l, rt-r.cx)
	return r.cx - half, r.cx + half, half > 0
}

func shapeWords(t *typeface, text string) []word {
	var words []word
	for _, s := range strings.Fields(strings.ToUpper(text)) {
		words = append(words, t.shape(s))
	}
	return words
}

// layoutAt breaks the words into the best-balanced line count at a fixed size.
// Lines reserve the words' actual ink extent above and below the baseline (at
// least the cap height), so accents and descenders stay inside the region.
func layoutAt(t *typeface, r region, words []word, size float64) (layout, bool) {
	k := size / t.upem
	asc, desc := t.capH, 0.0
	prefix := make([]float64, len(words)+1) // cumulative advances, font units
	for i, w := range words {
		asc, desc = math.Max(asc, w.ascent), math.Max(desc, w.descent)
		prefix[i+1] = prefix[i] + w.adv
	}
	g := geometry{prefix: prefix, space: t.shape(" ").adv, k: k, pitch: leading * size, asc: asc * k, desc: desc * k}
	best, bestCost, found := layout{size: size}, math.Inf(1), false
	span := float64(r.bottom - r.top)
	maxLines := min(len(words), int((span-g.asc-g.desc)/g.pitch)+1)
	for n := 1; n <= maxLines; n++ {
		height := float64(n-1)*g.pitch + g.asc + g.desc
		// Slide the block down the region in 2 px steps; the penalty keeps it
		// near the centroid unless a wider part of the balloon fits better.
		for top := float64(r.top); top+height <= float64(r.bottom); top += 2 {
			lines, cost, ok := breakLines(words, g, n, top, r)
			if !ok {
				continue
			}
			off := (top + height/2 - r.cy) / span
			if cost += offsetWeight * float64(off*off); cost < bestCost {
				best, bestCost, found = layout{size: size, lines: lines}, cost, true
			}
		}
	}
	return best, found
}

type geometry struct {
	prefix           []float64 // cumulative word advances, font units
	space, k         float64   // space advance in font units; pixels per font unit
	pitch, asc, desc float64   // pixels
}

// width of words[a:b] in pixels.
func (g geometry) width(a, b int) float64 {
	return (g.prefix[b] - g.prefix[a] + float64(b-a-1)*g.space) * g.k
}

// fit finds the largest size at which the words break into balanced lines
// that each fit the region's width at their height.
func fit(t *typeface, r region, text string) layout {
	words := shapeWords(t, text)
	if len(words) == 0 {
		return layout{}
	}
	lo, hi := minSize, maxSize
	best, ok := layoutAt(t, r, words, lo)
	if !ok {
		best.overflow = true
		return best
	}
	for hi-lo > 0.25 {
		mid := (lo + hi) / 2
		if l, ok := layoutAt(t, r, words, mid); ok {
			best, lo = l, mid
		} else {
			hi = mid
		}
	}
	return best
}

// breakLines places n lines from top and splits the words with
// dynamic programming to minimize the summed squared share of unused width.
func breakLines(words []word, g geometry, n int, top float64, r region) ([]line, float64, bool) {
	type span struct{ l, r float64 }
	spans := make([]span, n)
	for i := range n {
		base := top + g.asc + float64(i)*g.pitch
		l, rt, ok := r.band(base-g.asc, base+g.desc)
		if !ok {
			return nil, 0, false
		}
		spans[i] = span{l, rt}
	}
	width := g.width
	m := len(words)
	inf := math.Inf(1)
	cost := make([][]float64, n+1)
	from := make([][]int, n+1)
	for j := range cost {
		cost[j] = make([]float64, m+1)
		from[j] = make([]int, m+1)
		for i := range cost[j] {
			cost[j][i] = inf
		}
	}
	cost[0][0] = 0
	for j := 1; j <= n; j++ {
		avail := spans[j-1].r - spans[j-1].l
		for i := j; i <= m; i++ {
			for a := j - 1; a < i; a++ {
				if cost[j-1][a] == inf {
					continue
				}
				w := width(a, i)
				if w > avail {
					continue
				}
				s := (avail - w) / avail
				if c := cost[j-1][a] + float64(s*s); c < cost[j][i] {
					cost[j][i], from[j][i] = c, a
				}
			}
		}
	}
	if cost[n][m] == inf {
		return nil, 0, false
	}
	lines := make([]line, n)
	for j, i := n, m; j > 0; j-- {
		a := from[j][i]
		w := width(a, i)
		sp := spans[j-1]
		base := top + g.asc + float64(j-1)*g.pitch
		lines[j-1] = line{words: words[a:i], x: (sp.l+sp.r)/2 - w/2, width: w, baseline: base}
		i = a
	}
	return lines, cost[n][m] / float64(n), true
}
