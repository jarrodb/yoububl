package main

import (
	"image"
	"math"
	"sort"
)

// splitPanels cuts a page along light gutters, recursively, rows then columns.
func splitPanels(img *image.RGBA) []image.Rectangle {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ls := make([]float64, 0, w*h/16)
	for y := 0; y < h; y += 4 {
		for x := 0; x < w; x += 4 {
			ls = append(ls, lum(img, x, y))
		}
	}
	thr := percentile(ls, 0.9) * 0.8
	light := make([]bool, w*h)
	dark := make([]bool, w*h)
	for y := range h {
		for x := range w {
			v := lum(img, x, y)
			light[y*w+x] = v >= thr
			dark[y*w+x] = v < thr*0.55
		}
	}
	minGap := max(3, min(w, h)/250)
	var leaves []image.Rectangle
	var cut func(r image.Rectangle, depth int)
	cut = func(r image.Rectangle, depth int) {
		r = trim(light, dark, w, r)
		if r.Empty() {
			return
		}
		if depth < 6 {
			for _, horiz := range []bool{true, false} {
				parts := gutterSplit(light, dark, w, r, horiz, minGap)
				if len(parts) > 1 {
					for _, p := range parts {
						cut(p, depth+1)
					}
					return
				}
			}
		}
		leaves = append(leaves, r)
	}
	cut(b, 0)

	var out []image.Rectangle
	for _, r := range leaves {
		ar := float64(r.Dx()) / float64(r.Dy())
		if r.Dx() >= 120 && r.Dy() >= 120 && r.Dx()*r.Dy()*70 >= w*h && ar > 0.25 && ar < 4 {
			out = append(out, r)
		}
	}
	return out
}

// shares returns the light and dark share of one row (horiz) or column.
func shares(light, dark []bool, w int, r image.Rectangle, horiz bool, i int) (float64, float64) {
	nl, nd, n := 0, 0, 0
	if horiz {
		for x := r.Min.X; x < r.Max.X; x++ {
			n++
			if light[i*w+x] {
				nl++
			} else if dark[i*w+x] {
				nd++
			}
		}
	} else {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			n++
			if light[y*w+i] {
				nl++
			} else if dark[y*w+i] {
				nd++
			}
		}
	}
	return float64(nl) / float64(n), float64(nd) / float64(n)
}

const (
	gutterShare = 0.985 // a light row or column at least this share is gutter
	ruleShare   = 0.88  // a dark row or column at least this share is a border rule
)

func trim(light, dark []bool, w int, r image.Rectangle) image.Rectangle {
	isGutter := func(horiz bool, i int) bool {
		l, _ := shares(light, dark, w, r, horiz, i)
		return l >= gutterShare
	}
	for r.Min.Y < r.Max.Y && isGutter(true, r.Min.Y) {
		r.Min.Y++
	}
	for r.Max.Y > r.Min.Y && isGutter(true, r.Max.Y-1) {
		r.Max.Y--
	}
	for r.Min.X < r.Max.X && isGutter(false, r.Min.X) {
		r.Min.X++
	}
	for r.Max.X > r.Min.X && isGutter(false, r.Max.X-1) {
		r.Max.X--
	}
	return r
}

// gutterSplit cuts r across light gutters and across dark border rules that
// span it. A rule is cut down its middle so each side keeps its border.
func gutterSplit(light, dark []bool, w int, r image.Rectangle, horiz bool, minGap int) []image.Rectangle {
	lo, hi := r.Min.X, r.Max.X
	if horiz {
		lo, hi = r.Min.Y, r.Max.Y
	}
	var cuts [][2]int // [end of previous part, start of next part]
	gutter, rule := 0, 0
	for i := lo; i <= hi; i++ {
		l, d := 0.0, 0.0
		if i < hi {
			l, d = shares(light, dark, w, r, horiz, i)
		}
		if l >= gutterShare {
			gutter++
		} else {
			if gutter >= minGap && i-gutter > lo && i < hi {
				cuts = append(cuts, [2]int{i - gutter, i})
			}
			gutter = 0
		}
		if d >= ruleShare {
			rule++
		} else {
			if rule >= 1 && rule <= 12 && i-rule > lo+8 && i < hi-8 {
				mid := i - rule/2 - 1
				cuts = append(cuts, [2]int{mid + 1, mid})
			}
			rule = 0
		}
	}
	sort.Slice(cuts, func(a, b int) bool { return cuts[a][0] < cuts[b][0] })
	var parts []image.Rectangle
	start := lo
	emit := func(a, b int) {
		if b-a < 60 {
			return
		}
		if horiz {
			parts = append(parts, image.Rect(r.Min.X, a, r.Max.X, b))
		} else {
			parts = append(parts, image.Rect(a, r.Min.Y, b, r.Max.Y))
		}
	}
	for _, c := range cuts {
		if c[0] <= start {
			continue
		}
		emit(start, c[0])
		start = c[1]
	}
	emit(start, hi)
	if len(parts) == 1 && parts[0] == r {
		return nil
	}
	return parts
}

// detectBalloons proposes one seed per enclosed light region that holds rows
// of similar-height dark marks.
type candidate struct {
	seed [2]float64
	text image.Rectangle
}

func detectBalloons(img *image.RGBA) []candidate {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ls := make([]float64, w*h)
	for y := range h {
		for x := range w {
			ls[y*w+x] = lum(img, x, y)
		}
	}
	thr := percentile(ls, 0.92) * 0.78
	light := make([]bool, w*h)
	for i, v := range ls {
		light[i] = v >= thr
	}
	labels, comps := label(light, w, h, false)

	var seeds []candidate
	for id, c := range comps {
		if c.edge || c.n < max(400, w*h/500) || c.n*10 > w*h*3 {
			continue
		}
		bb := c.box
		bw, bh := bb.Dx(), bb.Dy()
		// Fill holes: flood the outside from the padded box border.
		pw, ph := bw+2, bh+2
		outside := make([]bool, pw*ph)
		in := func(x, y int) bool { // padded coords
			gx, gy := bb.Min.X+x-1, bb.Min.Y+y-1
			return gx >= bb.Min.X && gx < bb.Max.X && gy >= bb.Min.Y && gy < bb.Max.Y && labels[gy*w+gx] == int32(id+1) //nolint:gosec // component count is bounded by the pixel count
		}
		stack := []int{0}
		outside[0] = true
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := p%pw, p/pw
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || ny < 0 || nx >= pw || ny >= ph {
					continue
				}
				q := ny*pw + nx
				if outside[q] || in(nx, ny) {
					continue
				}
				outside[q] = true
				stack = append(stack, q)
			}
		}
		holes := make([]bool, bw*bh)
		filled := 0
		for y := range bh {
			for x := range bw {
				if outside[(y+1)*pw+x+1] {
					continue
				}
				filled++
				if !in(x+1, y+1) {
					holes[y*bw+x] = true
				}
			}
		}
		holeN := filled - c.n
		if filled*100 < bw*bh*45 || holeN*100 < filled*3 || holeN*100 > filled*45 {
			continue
		}
		_, marks := label(holes, bw, bh, true)
		var hs []float64
		var glyphs []image.Rectangle
		for _, m := range marks {
			mh := m.box.Dy()
			if mh >= 4 && mh*6 < bh*5 && m.box.Dx()*2 < bw {
				hs = append(hs, float64(mh))
				glyphs = append(glyphs, m.box)
			}
		}
		if len(hs) < 4 {
			continue
		}
		sort.Float64s(hs)
		med := hs[len(hs)/2]
		if med < float64(h)*0.006 || med > float64(h)*0.08 {
			continue
		}
		similar := 0
		for _, v := range hs {
			if v >= med*0.5 && v <= med*1.8 {
				similar++
			}
		}
		if similar*10 < len(hs)*6 {
			continue
		}
		text, ok := textRows(glyphs, med)
		if !ok {
			continue
		}
		sx, sy := deepest(labels, w, bb, int32(id+1)) //nolint:gosec // component count is bounded by the pixel count
		seeds = append(seeds, candidate{
			seed: [2]float64{(float64(sx) + 0.5) / float64(w), (float64(sy) + 0.5) / float64(h)},
			text: text.Add(bb.Min),
		})
	}
	return seeds
}

type comp struct {
	n    int
	box  image.Rectangle
	edge bool
}

// label finds connected components of set pixels; eight selects 8-connectivity.
func label(set []bool, w, h int, eight bool) ([]int32, []comp) {
	labels := make([]int32, w*h)
	var comps []comp
	dirs := [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	if eight {
		dirs = append(dirs, [2]int{1, 1}, [2]int{-1, -1}, [2]int{1, -1}, [2]int{-1, 1})
	}
	var stack []int
	for i, s := range set {
		if !s || labels[i] != 0 {
			continue
		}
		id := int32(len(comps) + 1) //nolint:gosec // component count is bounded by the pixel count
		c := comp{box: image.Rect(i%w, i/w, i%w+1, i/w+1)}
		labels[i] = id
		stack = append(stack[:0], i)
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := p%w, p/w
			c.n++
			c.box = c.box.Union(image.Rect(x, y, x+1, y+1))
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				c.edge = true
			}
			for _, d := range dirs {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || ny < 0 || nx >= w || ny >= h {
					continue
				}
				q := ny*w + nx
				if set[q] && labels[q] == 0 {
					labels[q] = id
					stack = append(stack, q)
				}
			}
		}
		comps = append(comps, c)
	}
	return labels, comps
}

// deepest returns the component pixel farthest from any other pixel, by a
// two-pass chamfer distance inside the box.
func deepest(labels []int32, w int, bb image.Rectangle, id int32) (int, int) {
	bw, bh := bb.Dx(), bb.Dy()
	d := make([]float64, bw*bh)
	for y := range bh {
		for x := range bw {
			if labels[(bb.Min.Y+y)*w+bb.Min.X+x] == id {
				d[y*bw+x] = math.Inf(1)
			}
		}
	}
	at := func(x, y int) float64 {
		if x < 0 || y < 0 || x >= bw || y >= bh {
			return 0
		}
		return d[y*bw+x]
	}
	for y := range bh {
		for x := range bw {
			if v := d[y*bw+x]; v > 0 {
				d[y*bw+x] = math.Min(v, math.Min(math.Min(at(x-1, y)+1, at(x, y-1)+1), math.Min(at(x-1, y-1)+1.414, at(x+1, y-1)+1.414)))
			}
		}
	}
	bx, by, best := 0, 0, -1.0
	for y := bh - 1; y >= 0; y-- {
		for x := bw - 1; x >= 0; x-- {
			if v := d[y*bw+x]; v > 0 {
				v = math.Min(v, math.Min(math.Min(at(x+1, y)+1, at(x, y+1)+1), math.Min(at(x+1, y+1)+1.414, at(x-1, y+1)+1.414)))
				d[y*bw+x] = v
				if v > best {
					bx, by, best = x, y, v
				}
			}
		}
	}
	return bb.Min.X + bx, bb.Min.Y + by
}

// textRows groups glyph boxes into lines by vertical center and accepts the
// region as lettering when a line holds at least three glyphs that sit side
// by side. It returns the box around every glyph on an accepted line.
func textRows(glyphs []image.Rectangle, med float64) (image.Rectangle, bool) {
	sort.Slice(glyphs, func(i, j int) bool {
		ci, cj := glyphs[i].Min.Y+glyphs[i].Max.Y, glyphs[j].Min.Y+glyphs[j].Max.Y
		if ci != cj {
			return ci < cj
		}
		return glyphs[i].Min.X < glyphs[j].Min.X
	})
	var text image.Rectangle
	found := false
	for i := 0; i < len(glyphs); {
		cy := float64(glyphs[i].Min.Y+glyphs[i].Max.Y) / 2
		j := i
		var row []image.Rectangle
		for j < len(glyphs) && float64(glyphs[j].Min.Y+glyphs[j].Max.Y)/2-cy <= med*0.6 {
			if g := glyphs[j]; float64(g.Dy()) >= med*0.5 && float64(g.Dy()) <= med*1.8 {
				row = append(row, g)
			}
			j++
		}
		i = j
		sort.Slice(row, func(a, b int) bool { return row[a].Min.X < row[b].Min.X })
		run, best := 1, 1
		for k := 1; k < len(row); k++ {
			if float64(row[k].Min.X-row[k-1].Max.X) <= med*1.2 {
				run++
				best = max(best, run)
			} else {
				run = 1
			}
		}
		if best >= 3 {
			for _, g := range row {
				text = text.Union(g)
			}
			found = true
		}
	}
	return text, found
}
