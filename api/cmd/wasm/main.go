//go:build js && wasm

// Command wasm exposes the render package to the browser builder:
//
//	youbublPrepare(rgba, width, height, specJSON) -> {id, areas, ms} | {error}
//	youbublLetter(id, textsJSON[, addedJSON]) -> {rgba, areas, ms} | {error}
//	youbublRelease(id)
//
// Prepare clears the panel once; Letter fits and composites the texts, and
// paints any added bubbles, on every keystroke. Letter's areas list the
// panel's areas first, then the added bubbles. Areas from Prepare carry each balloon's normalized bounds
// and whether its fill leaked (a leaked area cannot be lettered).
package main

import (
	"encoding/json"
	"image"
	"syscall/js"
	"time"

	"github.com/jarrodb/yoububl/api/internal/render"
)

var (
	prepared = map[int]*render.Prepared{}
	nextID   = 1
)

func main() {
	js.Global().Set("youbublPrepare", js.FuncOf(prepare))
	js.Global().Set("youbublLetter", js.FuncOf(letter))
	js.Global().Set("youbublRelease", js.FuncOf(release))
	js.Global().Set("youbublVersion", render.Version)
	select {}
}

type areaBounds struct {
	Box  [4]float64 `json:"box"` // x0, y0, x1, y1, normalized
	Leak bool       `json:"leak"`
}

func fail(err error) any { return map[string]any{"error": err.Error()} }

func prepare(_ js.Value, args []js.Value) any {
	w, h := args[1].Int(), args[2].Int()
	// ImageData is straight alpha, as a decoded PNG is (NRGBA). Render
	// converts it exactly as it converts the native decoder's output.
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	js.CopyBytesToGo(img.Pix, args[0])
	var spec render.Spec
	if err := json.Unmarshal([]byte(args[3].String()), &spec); err != nil {
		return fail(err)
	}
	start := time.Now()
	p, err := render.Prepare(img, spec)
	if err != nil {
		return fail(err)
	}
	// Letter once with empty texts for the masks and leak flags.
	res, err := p.Letter(make([]string, len(spec.Areas)))
	if err != nil {
		return fail(err)
	}
	areas := make([]areaBounds, len(spec.Areas))
	for i, m := range res.Masks {
		b := m.Bounds()
		areas[i] = areaBounds{
			Box:  [4]float64{float64(b.Min.X) / float64(w), float64(b.Min.Y) / float64(h), float64(b.Max.X) / float64(w), float64(b.Max.Y) / float64(h)},
			Leak: res.Areas[i].Leak,
		}
	}
	raw, _ := json.Marshal(areas) //nolint:errchkjson // fixed struct
	id := nextID
	nextID++
	prepared[id] = p
	return map[string]any{"id": id, "areas": string(raw), "ms": time.Since(start).Milliseconds()}
}

func letter(_ js.Value, args []js.Value) any {
	p, ok := prepared[args[0].Int()]
	if !ok {
		return map[string]any{"error": "unknown panel"}
	}
	var texts []string
	if err := json.Unmarshal([]byte(args[1].String()), &texts); err != nil {
		return fail(err)
	}
	var added []render.Added
	if len(args) > 2 && args[2].Type() == js.TypeString {
		if err := json.Unmarshal([]byte(args[2].String()), &added); err != nil {
			return fail(err)
		}
	}
	start := time.Now()
	res, err := p.Compose(texts, added)
	if err != nil {
		return fail(err)
	}
	out := js.Global().Get("Uint8ClampedArray").New(len(res.Rendered.Pix))
	js.CopyBytesToJS(out, res.Rendered.Pix)
	raw, _ := json.Marshal(res.Areas) //nolint:errchkjson // fixed struct
	return map[string]any{"rgba": out, "areas": string(raw), "ms": time.Since(start).Milliseconds()}
}

func release(_ js.Value, args []js.Value) any {
	delete(prepared, args[0].Int())
	return nil
}
