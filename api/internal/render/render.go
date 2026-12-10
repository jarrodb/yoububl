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
const Version = "0.1.1"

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
	Tolerance float64  `json:"tolerance"`
	Paper     string   `json:"paper"`
	Ink       string   `json:"ink"`
	Noise     float64  `json:"noise"`
	Flat      bool     `json:"flat"`
	Leak      bool     `json:"leak"`
	Pixels    int      `json:"pixels"`
	Size      float64  `json:"size"`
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

	// Lettering on a page is one size: every area takes the smallest size
	// that fits all of them.
	layouts := make([]layout, len(areas))
	regions := make([]region, len(areas))
	size := math.Inf(1)
	for i, text := range texts {
		if areas[i].leak {
			continue
		}
		regions[i] = newRegion(areas[i].mask)
		layouts[i] = fit(t, regions[i], text)
		if len(layouts[i].lines) > 0 && !layouts[i].overflow {
			size = math.Min(size, layouts[i].size)
		}
	}
	for i, text := range texts {
		if areas[i].leak || layouts[i].overflow || math.IsInf(size, 1) {
			continue
		}
		if l, ok := layoutAt(t, regions[i], shapeWords(t, text), size); ok {
			layouts[i] = l
		}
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
		if !c.flat {
			alpha = soften(alpha, c.noise, mix(seed^uint64(i)^0x5eed))
		}
		blend(res.Rendered, alpha, c.ink, c.paper)

		ar := AreaResult{
			Tolerance: c.tol,
			Paper:     hexColor(c.paper), Ink: hexColor(c.ink), Noise: math.Round(c.noise*100) / 100,
			Flat: c.flat, Leak: c.leak, Pixels: c.mask.Count(), Size: math.Round(l.size*100) / 100, Overflow: l.overflow,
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

// soften matches scanned lettering: a 3x3 binomial blur, then grain that
// thins the ink by up to a share set by the paper's noise.
func soften(a *image.Alpha, noise float64, seed uint64) *image.Alpha {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	out := image.NewAlpha(a.Bounds())
	kern := [3]int{1, 2, 1}
	for y := 0; y < h; y++ {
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
	g := min(int(noise*12), 96) // grain strength out of 256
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
