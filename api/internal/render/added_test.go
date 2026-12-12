package render

import (
	"errors"
	"image"
	"image/color"
	"math"
	"testing"
)

// paperPanel is a w x h panel of slightly noisy paper with a balloon outlined
// outlinePx wide around a rectangle of lettering-like dark blocks.
func paperPanel(w, h, outlinePx int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			n := uint8(mix(uint64(y*w+x)) % 6) //nolint:gosec // small
			img.Set(x, y, color.RGBA{236 + n, 232 + n, 220 + n, 255})
		}
	}
	// balloon: outline box from (20,20) to (180,100)
	for y := 20; y < 100; y++ {
		for x := 20; x < 180; x++ {
			if x < 20+outlinePx || x >= 180-outlinePx || y < 20+outlinePx || y >= 100-outlinePx {
				img.Set(x, y, color.RGBA{20, 20, 20, 255})
			}
		}
	}
	// lettering: blocks 6 x 10 inside the balloon
	for x := 50; x < 150; x += 12 {
		for y := 50; y < 60; y++ {
			for dx := range 6 {
				img.Set(x+dx, y, color.RGBA{25, 25, 25, 255})
			}
		}
	}
	// lettering on open paper, for a blend to cover: rows at y 150..160
	for x := 40; x < 160; x += 12 {
		for y := 150; y < 160; y++ {
			for dx := range 6 {
				img.Set(x+dx, y, color.RGBA{25, 25, 25, 255})
			}
		}
	}
	return img
}

func TestAddedValidation(t *testing.T) {
	img := paperPanel(200, 200, 3)
	p, err := Prepare(img, Spec{SourceID: "v"})
	if err != nil {
		t.Fatal(err)
	}
	tail := [2]float64{2, 0.5}
	ok := Added{Kind: KindOval, Box: [4]float64{0.1, 0.1, 0.5, 0.5}, Style: StyleBalloon}
	tests := []struct {
		name  string
		added []Added
		ok    bool
	}{
		{"valid", []Added{ok}, true},
		{"bad kind", []Added{{Kind: "star", Box: ok.Box, Style: StyleBlend}}, false},
		{"bad style", []Added{{Kind: KindBox, Box: ok.Box, Style: "neon"}}, false},
		{"outside", []Added{{Kind: KindBox, Box: [4]float64{-0.1, 0.1, 0.5, 0.5}, Style: StyleBlend}}, false},
		{"nan", []Added{{Kind: KindBox, Box: [4]float64{math.NaN(), 0.1, 0.5, 0.5}, Style: StyleBlend}}, false},
		{"inverted", []Added{{Kind: KindBox, Box: [4]float64{0.5, 0.5, 0.1, 0.1}, Style: StyleBlend}}, false},
		{"too small", []Added{{Kind: KindBox, Box: [4]float64{0.1, 0.1, 0.11, 0.5}, Style: StyleBlend}}, false},
		{"tail outside", []Added{{Kind: KindOval, Box: ok.Box, Style: StyleBalloon, Tail: &tail}}, false},
		{"too many", make9(ok), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := p.Compose(nil, tt.added)
			if tt.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrAdded) {
				t.Fatalf("want ErrAdded, got %v", err)
			}
		})
	}
}

func make9(a Added) []Added {
	out := make([]Added, MaxAdded+1)
	for i := range out {
		out[i] = a
	}
	return out
}

func TestShapeGeometry(t *testing.T) {
	oval := newShape(Added{Kind: KindOval, Box: [4]float64{0, 0, 1, 0.5}, Style: StyleBlend}, 100, 100)
	box := newShape(Added{Kind: KindBox, Box: [4]float64{0, 0, 1, 0.5}, Style: StyleBlend}, 100, 100)
	tip := [2]float64{0.5, 0.9}
	tailed := newShape(Added{Kind: KindOval, Box: [4]float64{0, 0, 1, 0.5}, Style: StyleBalloon, Tail: &tip}, 100, 100)
	inner := [2]float64{0.5, 0.25}
	noTail := newShape(Added{Kind: KindOval, Box: [4]float64{0, 0, 1, 0.5}, Style: StyleBalloon, Tail: &inner}, 100, 100)
	blendTail := newShape(Added{Kind: KindOval, Box: [4]float64{0, 0, 1, 0.5}, Style: StyleBlend, Tail: &tip}, 100, 100)
	tests := []struct {
		name string
		s    shape
		x, y float64
		want bool
	}{
		{"oval center", oval, 50, 25, true},
		{"oval corner", oval, 2, 2, false},
		{"box corner rounded off", box, 0.5, 0.5, false},
		{"box edge middle", box, 1, 25, true},
		{"tail near tip", tailed, 50, 85, true},
		{"beside tail", tailed, 30, 85, false},
		{"tip inside body draws no tail", noTail, 50, 60, false},
		{"blend has no tail", blendTail, 50, 85, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.s.inside(tt.x, tt.y); got != tt.want {
				t.Fatalf("inside(%v,%v) = %v", tt.x, tt.y, got)
			}
		})
	}
}

// TestAddedBlendCovers puts a blend box over lettering on open paper and
// requires every covered pixel to be paper again, close to the paper around it.
func TestAddedBlendCovers(t *testing.T) {
	img := paperPanel(200, 200, 3)
	p, err := Prepare(img, Spec{SourceID: "blend"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Compose(nil, []Added{{Kind: KindBox, Box: [4]float64{0.15, 0.7, 0.85, 0.85}, Style: StyleBlend}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Areas[0].Busy {
		t.Fatal("plain paper reported busy")
	}
	paper := toLab(239, 235, 223)
	for y := 150; y < 160; y++ {
		for x := 40; x < 160; x++ {
			o := (y*200 + x) * 4
			if d := deltaE(toLab(res.Rendered.Pix[o], res.Rendered.Pix[o+1], res.Rendered.Pix[o+2]), paper); d > 4 {
				t.Fatalf("pixel %d,%d is %.1f from paper", x, y, d)
			}
		}
	}
	// Outside the shape nothing changes.
	if res.Rendered.Pix[(10*200+10)*4] != img.Pix[(10*200+10)*4] {
		t.Fatal("pixel outside the shape changed")
	}
}

func TestAddedBalloonTakesPanelLook(t *testing.T) {
	for _, outline := range []int{2, 4} {
		img := paperPanel(300, 300, outline)
		p, err := Prepare(img, Spec{SourceID: "look", Areas: []Area{{Seed: [2]float64{100.0 / 300, 70.0 / 300}}}})
		if err != nil {
			t.Fatal(err)
		}
		if p.areas[0].leak {
			t.Fatal("test balloon leaked")
		}
		if got := p.outlineWidth(); got != float64(outline) {
			t.Fatalf("outline %d: measured %v", outline, got)
		}
	}
	// No balloons to measure: a share of the image, at least 1.5.
	if got := strokeWidth(0, 200, 200); got != 1.5 {
		t.Fatalf("fallback stroke %v", got)
	}
}

func TestAddedBusy(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			c := color.RGBA{220, 60, 60, 255}
			switch (x/7 + y/5) % 3 {
			case 1:
				c = color.RGBA{60, 90, 220, 255}
			case 2:
				c = color.RGBA{240, 200, 40, 255}
			}
			img.Set(x, y, c)
		}
	}
	p, err := Prepare(img, Spec{SourceID: "busy"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Compose(nil, []Added{{Kind: KindBox, Box: [4]float64{0.3, 0.3, 0.7, 0.7}, Style: StyleBlend, Text: "HI"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Areas[0].Busy {
		t.Fatal("striped art not reported busy")
	}
}

func TestAddedDeterministicAndLetterUnchanged(t *testing.T) {
	spec, img := loadFixture(t, "testdata/panels/mutt-jeff-added.json")
	a, err := Render(img, spec)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(img, spec)
	if err != nil {
		t.Fatal(err)
	}
	if pixelHash(a.Rendered) != pixelHash(b.Rendered) {
		t.Fatal("two renders differ")
	}
	if len(a.Areas) != len(spec.Areas)+len(spec.Added) || len(a.Masks) != len(a.Areas) {
		t.Fatalf("got %d areas %d masks", len(a.Areas), len(a.Masks))
	}
	for i, ar := range a.Areas[len(spec.Areas):] {
		if spec.Added[i].Text != "" && (ar.Overflow || len(ar.Lines) == 0) {
			t.Errorf("added %d did not fit: %+v", i, ar)
		}
	}
	// Without added bubbles, Compose is Letter.
	p, err := Prepare(img, spec)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, len(spec.Areas))
	l, _ := p.Letter(texts)
	c, _ := p.Compose(texts, nil)
	if pixelHash(l.Rendered) != pixelHash(c.Rendered) {
		t.Fatal("Compose without added differs from Letter")
	}
}

// A panel lettered light on dark balloons must not letter a blend over light
// paper in that light ink.
func TestAddedBlendInkContrast(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	for y := range 300 {
		for x := range 300 {
			img.Set(x, y, color.RGBA{238, 234, 222, 255})
		}
	}
	// A dark balloon with a light outline and light lettering.
	for y := 20; y < 100; y++ {
		for x := 20; x < 180; x++ {
			c := color.RGBA{30, 30, 40, 255}
			if x < 23 || x >= 177 || y < 23 || y >= 97 || (y >= 50 && y < 60 && (x-50)%12 < 6 && x >= 50 && x < 150) {
				c = color.RGBA{245, 245, 245, 255}
			}
			img.Set(x, y, c)
		}
	}
	p, err := Prepare(img, Spec{SourceID: "ink", Areas: []Area{{Seed: [2]float64{100.0 / 300, 70.0 / 300}}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.areas[0].leak {
		t.Fatal("test balloon leaked")
	}
	res, err := p.Compose([]string{""}, []Added{{Kind: KindBox, Box: [4]float64{0.1, 0.6, 0.9, 0.9}, Style: StyleBlend, Text: "HELLO"}})
	if err != nil {
		t.Fatal(err)
	}
	ar := res.Areas[1]
	if ar.Ink != "#1a1a1a" {
		t.Fatalf("blend over light paper lettered in %s, paper %s", ar.Ink, ar.Paper)
	}
}
