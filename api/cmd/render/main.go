// Command render is the phase 0 prototype: it clears and letters one panel
// from a JSON spec and writes the cleared, rendered, and mask PNGs.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jarrodb/yoububl/api/internal/render"
)

type specFile struct {
	render.Spec
	Image string `json:"image"`
}

type summary struct {
	Spec    string              `json:"spec"`
	Version string              `json:"version"`
	Millis  int64               `json:"ms"`
	SHA256  string              `json:"sha256"`
	Areas   []render.AreaResult `json:"areas"`
}

func main() {
	out := flag.String("out", ".", "output directory")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: render [-out dir] spec.json...")
		os.Exit(2)
	}
	for _, p := range flag.Args() {
		if err := run(p, *out); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", p, err)
			os.Exit(1)
		}
	}
}

func run(path, out string) error {
	raw, err := os.ReadFile(path) //nolint:gosec // dev CLI reads the paths it is given
	if err != nil {
		return err
	}
	var sf specFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(filepath.Dir(path), sf.Image))
	if err != nil {
		return err
	}
	src, _, err := image.Decode(f)
	_ = f.Close() // read-only
	if err != nil {
		return err
	}
	start := time.Now()
	res, err := render.Render(src, sf.Spec)
	if err != nil {
		return err
	}
	ms := time.Since(start).Milliseconds()

	name := strings.TrimSuffix(filepath.Base(path), ".json")
	if err := writePNG(filepath.Join(out, name+".cleared.png"), res.Cleared); err != nil {
		return err
	}
	if err := writePNG(filepath.Join(out, name+".render.png"), res.Rendered); err != nil {
		return err
	}
	if err := writePNG(filepath.Join(out, name+".mask.png"), overlay(src, res.Masks)); err != nil {
		return err
	}
	sum := sha256.Sum256(res.Rendered.Pix)
	return json.NewEncoder(os.Stdout).Encode(summary{
		Spec: name, Version: render.Version, Millis: ms, SHA256: hex.EncodeToString(sum[:]), Areas: res.Areas,
	})
}

func overlay(src image.Image, masks []*render.Mask) *image.RGBA {
	b := src.Bounds()
	o := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.RGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			c.A = 255
			for _, m := range masks {
				if m.Pix[y*m.W+x] {
					c = color.RGBA{c.R/2 + 128, c.G / 2, c.B / 2, 255}
				}
			}
			o.SetRGBA(x, y, c)
		}
	}
	return o
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path) //nolint:gosec // dev CLI writes under -out
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
