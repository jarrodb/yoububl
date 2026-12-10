// Package render clears the lettering from comic balloons and sets new text
// into them. It is deterministic: the same image and spec give the same pixels
// natively on amd64 and in WebAssembly.
package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

	"github.com/go-text/typesetting/font"
)

// Version identifies the pixel output; bump it on any change that alters pixels.
const Version = "0.4.0"

// Area is one balloon: a seed point normalized to the image, the fill
// tolerance in OKLab delta E x 100, and the text to set.
type Area struct {
	Seed      [2]float64 `json:"seed"`
	Tolerance float64    `json:"tolerance"`
	Text      string     `json:"text"`
}

type Spec struct {
	SourceID string `json:"source_id"`
	Areas    []Area `json:"areas"`
}

type AreaResult struct {
	Tolerance float64 `json:"tolerance"`
	Paper     string  `json:"paper"`
	Ink       string  `json:"ink"`
	Noise     float64 `json:"noise"`
	Flat      bool    `json:"flat"`
	Leak      bool    `json:"leak"`
	Pixels    int     `json:"pixels"`
	Size      float64 `json:"size"`
	// CapHeight is the lettering's capital height in image pixels: the
	// measure of how legible the bubble is at a given display width.
	CapHeight float64  `json:"cap_height"`
	Lines     []string `json:"lines"`
	Overflow  bool     `json:"overflow"`
}

type Result struct {
	Cleared  *image.RGBA
	Rendered *image.RGBA
	Masks    []*Mask
	Areas    []AreaResult
}

var (
	fontOnce sync.Once
	fontVal  *font.Font
	fontErr  error
)

func defaultFont() (*font.Font, error) {
	fontOnce.Do(func() { fontVal, fontErr = parseFont(comicNeueBold) })
	return fontVal, fontErr
}

// Prepared is a panel with its areas cleared, ready to letter any number of
// times. The browser builder prepares once per panel and letters on every
// keystroke.
type Prepared struct {
	t       *typeface
	img     *image.RGBA
	cleared *image.RGBA
	areas   []cleared
	seed    uint64
}

// Render clears every area of src and sets its text.
func Render(src image.Image, spec Spec) (*Result, error) {
	p, err := Prepare(src, spec)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(spec.Areas))
	for i, a := range spec.Areas {
		texts[i] = a.Text
	}
	return p.Letter(texts)
}

// Prepare clears every area of src. Area text is ignored.
func Prepare(src image.Image, spec Spec) (*Prepared, error) {
	f, err := defaultFont()
	if err != nil {
		return nil, fmt.Errorf("load font: %w", err)
	}
	b := src.Bounds()
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	w, h := b.Dx(), b.Dy()
	labs := make([]lab, w*h)
	for i := range labs {
		labs[i] = toLab(img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2])
	}

	p := &Prepared{t: newTypeface(f), img: img, seed: sourceSeed(spec.SourceID), cleared: image.NewRGBA(img.Bounds())}
	copy(p.cleared.Pix, img.Pix)
	p.areas = make([]cleared, len(spec.Areas))
	for i, a := range spec.Areas {
		pt := image.Pt(int(a.Seed[0]*float64(w)), int(a.Seed[1]*float64(h)))
		if !pt.In(img.Bounds()) {
			return nil, fmt.Errorf("area %d: seed outside image", i)
		}
		p.areas[i] = clearArea(img, labs, pt, a.Tolerance)
		if !p.areas[i].leak {
			p.areas[i].paint(p.cleared, img, mix(p.seed^uint64(i)))
		}
	}
	return p, nil
}

// Letter sets texts, one per area in order, into the cleared panel.
func (p *Prepared) Letter(texts []string) (*Result, error) {
	if len(texts) != len(p.areas) {
		return nil, fmt.Errorf("letter: %d texts for %d areas", len(texts), len(p.areas))
	}
	t, img, areas, seed := p.t, p.img, p.areas, p.seed
	res := &Result{Cleared: p.cleared}
	for i := range areas {
		res.Masks = append(res.Masks, areas[i].mask)
	}

	res.Rendered = image.NewRGBA(img.Bounds())
	copy(res.Rendered.Pix, res.Cleared.Pix)

	// Each area takes its own size: the largest that fits, but no larger
	// than the size at which capitals stand as tall as the original
	// lettering (matchSlack over it), so a short line does not balloon and a
	// small neighbour does not shrink everyone else.
	layouts := make([]layout, len(areas))
	for i, text := range texts {
		if areas[i].leak {
			continue
		}
		reg := newRegion(areas[i].mask)
		l := fit(t, reg, text)
		if match := matchSize(t, areas[i].letterH); match > 0 && !l.overflow && l.size > match {
			if m, ok := layoutAt(t, reg, shapeWords(t, text), match); ok {
				l = m
			}
		}
		layouts[i] = l
	}

	for i := range areas {
		c := &areas[i]
		l := layouts[i]
		alpha := image.NewAlpha(img.Bounds())
		for _, ln := range l.lines {
			x := ln.x
			for wi, wd := range ln.words {
				if wi > 0 {
					x += t.shape(" ").adv * l.size / t.upem
				}
				k := l.size / t.upem
				for _, g := range wd.glyphs {
					t.drawGlyph(alpha, g.id, x+float64(g.x*k), ln.baseline-float64(g.y*k), l.size)
				}
				x += wd.adv * k
			}
		}
		capPx := l.size * t.capH / t.upem
		if !c.flat {
			alpha = soften(alpha, c.noise, capPx, mix(seed^uint64(i)^0x5eed))
		}
		blend(res.Rendered, alpha, c.ink, c.paper)

		ar := AreaResult{
			Tolerance: c.tol,
			Paper:     hexColor(c.paper), Ink: hexColor(c.ink), Noise: math.Round(c.noise*100) / 100,
			Flat: c.flat, Leak: c.leak, Pixels: c.mask.Count(), Size: math.Round(l.size*100) / 100, Overflow: l.overflow,
			CapHeight: math.Round(capPx*100) / 100,
		}
		for _, ln := range l.lines {
			var ws []string
			for _, wd := range ln.words {
				ws = append(ws, wd.text)
			}
			ar.Lines = append(ar.Lines, strings.Join(ws, " "))
		}
		res.Areas = append(res.Areas, ar)
	}
	return res, nil
}

// matchSlack lets new lettering run larger than the original's capitals
// when the bubble has room. The bubble is blank now, and old strips lettered
// small for the width of a newspaper page: at the original size, lettering
// shown on a phone is too small to read.
const matchSlack = 1.6

// matchSize is the em size at which t's capitals are letterH pixels tall,
// times matchSlack; 0 when letterH is unknown.
func matchSize(t *typeface, letterH float64) float64 {
	if letterH <= 0 || t.capH <= 0 {
		return 0
	}
	return math.Max(minSize, letterH*t.upem/t.capH*matchSlack)
}

const (
	// softenCap is the cap height, in pixels, from which lettering gets the
	// scan-matching blur; smaller lettering stays sharp, since a blur of a
	// pixel or two eats a stroke that size.
	softenCap = 16.0
	// maxGrain is the most grain thins the ink, out of 256, reached at a cap
	// height of grainCap and up.
	maxGrain = 48
	grainCap = 24.0
)

// soften matches scanned lettering without costing legibility: a 3x3
// binomial blur for lettering at least softenCap tall, then grain that thins
// the ink by a share set by the paper's noise and scaled down for small
// lettering.
func soften(a *image.Alpha, noise, capPx float64, seed uint64) *image.Alpha {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	out := image.NewAlpha(a.Bounds())
	if capPx < softenCap {
		copy(out.Pix, a.Pix)
	}
	kern := [3]int{1, 2, 1}
	for y := 0; y < h && capPx >= softenCap; y++ {
		for x := 0; x < w; x++ {
			s := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					xx, yy := min(max(x+dx, 0), w-1), min(max(y+dy, 0), h-1)
					s += int(a.Pix[yy*a.Stride+xx]) * kern[dx+1] * kern[dy+1]
				}
			}
			out.Pix[y*out.Stride+x] = uint8(s / 16)
		}
	}
	g := int(math.Min(noise*12, maxGrain) * math.Min(1, capPx/grainCap)) // grain strength out of 256
	for i, v := range out.Pix {
		if v == 0 {
			continue
		}
		n := int(mix(seed^uint64(i)) & 0xff)
		out.Pix[i] = uint8(int(v) * (256 - g*n/256) / 256) //nolint:gosec // at most v
	}
	return out
}

// blend multiplies the ink onto the paper so texture shows through. Light ink
// on darker paper is drawn with normal alpha instead.
func blend(dst *image.RGBA, a *image.Alpha, ink, paper color.RGBA) {
	lum := func(c color.RGBA) int { return 2126*int(c.R) + 7152*int(c.G) + 722*int(c.B) }
	multiply := lum(ink) <= lum(paper)
	in := [3]int{int(ink.R), int(ink.G), int(ink.B)}
	for i, v := range a.Pix {
		if v == 0 {
			continue
		}
		av := int(v)
		p := dst.Pix[i*4 : i*4+3]
		for c := range 3 {
			d := int(p[c])
			if multiply {
				p[c] = uint8(d * (65025 - av*(255-in[c])) / 65025) //nolint:gosec // at most d
			} else {
				p[c] = uint8((d*(255-av) + in[c]*av) / 255) //nolint:gosec // weighted mean of two bytes
			}
		}
	}
}

func hexColor(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
