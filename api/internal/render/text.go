package render

import (
	"bytes"
	_ "embed"
	"image"
	"math"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

//go:embed fonts/ComicNeue-Bold.ttf
var comicNeueBold []byte

// typeface wraps a font.Face and its shaper. Faces and shapers keep caches
// and are not safe for concurrent use, so each Render builds its own from the
// shared, immutable font.Font.
type typeface struct {
	face   *font.Face
	shaper shaping.HarfbuzzShaper
	upem   float64
	capH   float64 // font units
}

func parseFont(data []byte) (*font.Font, error) {
	face, err := font.ParseTTF(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return face.Font, nil
}

func newTypeface(f *font.Font) *typeface {
	face := font.NewFace(f)
	return &typeface{face: face, upem: float64(face.Upem()), capH: float64(face.LineMetric(font.CapHeight))}
}

type glyph struct {
	id   font.GID
	x, y float64 // font units from the word origin
}

type word struct {
	text            string
	glyphs          []glyph
	adv             float64 // font units
	ascent, descent float64 // ink extent above and below the baseline, font units
}

// shape runs HarfBuzz at a size of one em per unit so results scale linearly.
func (t *typeface) shape(s string) word {
	runes := []rune(s)
	out := t.shaper.Shape(shaping.Input{
		Text: runes, RunEnd: len(runes), Direction: di.DirectionLTR, Face: t.face,
		Size: fixed.I(int(t.upem)), Script: language.Latin, Language: language.NewLanguage("en"),
	})
	w := word{text: s, ascent: fx(out.GlyphBounds.Ascent), descent: -fx(out.GlyphBounds.Descent)}
	pen := 0.0
	for _, g := range out.Glyphs {
		w.glyphs = append(w.glyphs, glyph{id: g.GlyphID, x: pen + fx(g.XOffset), y: fx(g.YOffset)})
		pen += fx(g.Advance)
	}
	w.adv = pen
	return w
}

func fx(v fixed.Int26_6) float64 { return float64(v) / 64 }

// drawGlyph rasterizes one glyph at baseline origin (ox, oy) in pixels into dst
// (max blend). Each glyph gets its own small rasterizer so the rasterizer stays
// on its integer path, which is identical on every target.
func (t *typeface) drawGlyph(dst *image.Alpha, id font.GID, ox, oy, size float64) {
	outline, ok := t.face.GlyphDataOutline(id)
	if !ok || len(outline.Segments) == 0 {
		return
	}
	k := size / t.upem
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range outline.Segments {
		for _, p := range s.ArgsSlice() {
			x, y := ox+float64(float64(p.X)*k), oy-float64(float64(p.Y)*k)
			minX, minY, maxX, maxY = math.Min(minX, x), math.Min(minY, y), math.Max(maxX, x), math.Max(maxY, y)
		}
	}
	bx, by := int(math.Floor(minX))-1, int(math.Floor(minY))-1
	gw, gh := int(math.Ceil(maxX))-bx+2, int(math.Ceil(maxY))-by+2
	z := vector.NewRasterizer(gw, gh)
	pt := func(p font.SegmentPoint) (float32, float32) {
		return float32(ox + float64(float64(p.X)*k) - float64(bx)), float32(oy - float64(float64(p.Y)*k) - float64(by))
	}
	started := false
	for _, s := range outline.Segments {
		a := s.Args
		switch s.Op {
		case ot.SegmentOpMoveTo:
			if started {
				z.ClosePath()
			}
			started = true
			z.MoveTo(pt(a[0]))
		case ot.SegmentOpLineTo:
			z.LineTo(pt(a[0]))
		case ot.SegmentOpQuadTo:
			x1, y1 := pt(a[0])
			x2, y2 := pt(a[1])
			z.QuadTo(x1, y1, x2, y2)
		case ot.SegmentOpCubeTo:
			x1, y1 := pt(a[0])
			x2, y2 := pt(a[1])
			x3, y3 := pt(a[2])
			z.CubeTo(x1, y1, x2, y2, x3, y3)
		}
	}
	z.ClosePath()
	g := image.NewAlpha(image.Rect(0, 0, gw, gh))
	z.Draw(g, g.Bounds(), image.Opaque, image.Point{})
	db := dst.Bounds()
	for y := 0; y < gh; y++ {
		for x := 0; x < gw; x++ {
			dx, dy := bx+x, by+y
			if dx < db.Min.X || dy < db.Min.Y || dx >= db.Max.X || dy >= db.Max.Y {
				continue
			}
			v := g.Pix[y*g.Stride+x]
			i := dy*dst.Stride + dx
			if v > dst.Pix[i] {
				dst.Pix[i] = v
			}
		}
	}
}
