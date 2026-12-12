// Command corpus is a spike: it splits public domain comic pages into panels,
// proposes balloon seeds, renders every proposal, and writes a results sheet.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/jarrodb/yoububl/api/internal/legibility"
	"github.com/jarrodb/yoububl/api/internal/render"
)

type page struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Year    int    `json:"year"`
	PageURL string `json:"page"`
	Thumb   string `json:"thumb"`
}

type areaOut struct {
	Seed      [2]float64        `json:"seed"`
	Text      string            `json:"text"`
	Result    render.AreaResult `json:"result"`
	Residue   float64           `json:"residue"`
	Solidity  float64           `json:"solidity"`
	PhoneCap  float64           `json:"phone_cap"` // capital height on a phone, CSS pixels
	Contrast  float64           `json:"contrast"`  // ink on paper, WCAG ratio
	Illegible string            `json:"illegible,omitempty"`
	TextCov   float64           `json:"text_cover"`
	Status    string            `json:"status"`
}

type seedArea struct {
	Seed      [2]float64 `json:"seed"`
	Tolerance float64    `json:"tolerance"`
	Paper     string     `json:"paper"`
	Ink       string     `json:"ink"`
}

type seedSource struct {
	Ref       string     `json:"ref"`
	Title     string     `json:"title"`
	Artist    string     `json:"artist"`
	Year      int        `json:"year"`
	SourceURL string     `json:"source_url"`
	Image     string     `json:"image"`
	Thumb     string     `json:"thumb"`
	Width     int        `json:"width"`
	Height    int        `json:"height"`
	Areas     []seedArea `json:"areas"`
	Memes     []seedMeme `json:"memes,omitempty"`
}

type seedMeme struct {
	Ref   string   `json:"ref"`
	Texts []string `json:"texts"`
}

type panelOut struct {
	Seed *seedSource `json:"-"`
	// Leftover counts lettering the detector still finds in the cleared
	// panel: a balloon it missed the first time, or one that did not clear.
	Leftover int       `json:"leftover"`
	Missed   int       `json:"missed"`   // text blocks no clean area covers
	Residual int       `json:"residual"` // lettering left at the edge of a clean area
	ID       string    `json:"id"`
	Page     string    `json:"page"`
	Rect     [4]int    `json:"rect"`
	W        int       `json:"w"`
	H        int       `json:"h"`
	Millis   int64     `json:"ms"`
	Areas    []areaOut `json:"areas"`
	Err      string    `json:"err,omitempty"`
}

type pageOut struct {
	page
	W      int        `json:"w"`
	H      int        `json:"h"`
	Panels []panelOut `json:"panels"`
	Err    string     `json:"err,omitempty"`
}

var captions = []string{
	"Any experience with customer service?",
	"Define customer.",
	"This meeting could have been an email.",
	"I replied all. To the whole company.",
	"Who keeps changing the wifi password?",
	"Per my last message.",
	"It works on my machine.",
	"We need to talk about the group chat.",
	"Five more minutes.",
	"Is this the line for coffee?",
	"Nobody reads the docs.",
	"Not again!",
}

func main() {
	meta := flag.String("meta", "", "pages.json")
	raw := flag.String("raw", "", "directory of page images named <id>.<ext>")
	out := flag.String("out", "", "output directory")
	limit := flag.Int("limit", 0, "pages to process, 0 for all")
	workers := flag.Int("workers", max(1, runtime.NumCPU()/2), "pages rendered at once; each holds a page and its panels in memory")
	flag.BoolVar(&strictSeeds, "strict", true, "seed only panels whose every proposed balloon cleared cleanly")
	curatedPath := flag.String("curated", "", "curated.json: seed only these refs, each with its example memes (one text per balloon)")
	flag.Parse()

	var pages []page
	b, err := os.ReadFile(*meta) //nolint:gosec // spike reads the path it is given
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(b, &pages); err != nil {
		log.Fatal(err)
	}
	if *curatedPath != "" {
		cb, err := os.ReadFile(*curatedPath) //nolint:gosec // spike reads the path it is given
		if err != nil {
			log.Fatal(err)
		}
		if err := json.Unmarshal(cb, &curated); err != nil {
			log.Fatal(err)
		}
	}
	if *limit > 0 && *limit < len(pages) {
		pages = pages[:*limit]
	}
	for _, d := range []string{"img", "seed"} {
		if err := os.MkdirAll(filepath.Join(*out, d), 0o750); err != nil {
			log.Fatal(err)
		}
	}

	results := make([]pageOut, len(pages))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range max(1, *workers) {
		wg.Go(func() {
			for i := range jobs {
				results[i] = process(pages[i], *raw, *out)
				log.Printf("%s: %d panels", pages[i].ID, len(results[i].Panels))
			}
		})
	}
	for i := range pages {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	var bundle struct {
		Sources []seedSource `json:"sources"`
	}
	for _, po := range results {
		for _, pn := range po.Panels {
			if pn.Seed != nil {
				bundle.Sources = append(bundle.Sources, *pn.Seed)
			}
		}
	}
	mb, err := json.MarshalIndent(bundle, "", " ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*out, "seed", "manifest.json"), mb, 0o600); err != nil {
		log.Fatal(err)
	}
	log.Printf("seed bundle: %d panels", len(bundle.Sources))

	f, err := os.Create(filepath.Join(*out, "results.json")) //nolint:gosec // spike output
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(f)
	if err := enc.Encode(map[string]any{"version": render.Version, "pages": results}); err != nil {
		log.Fatal(err)
	}
	_ = f.Close()
}

func process(p page, rawDir, out string) pageOut {
	po := pageOut{page: p}
	matches, _ := filepath.Glob(filepath.Join(rawDir, p.ID+".*"))
	if len(matches) == 0 {
		po.Err = "missing image"
		return po
	}
	f, err := os.Open(matches[0])
	if err != nil {
		po.Err = err.Error()
		return po
	}
	src, _, err := image.Decode(f)
	_ = f.Close()
	if err != nil {
		po.Err = err.Error()
		return po
	}
	img := toRGBA(src)
	po.W, po.H = img.Bounds().Dx(), img.Bounds().Dy()

	for k, r := range splitPanels(img) {
		panel := upscale(toRGBA(img.SubImage(r)))
		pid := fmt.Sprintf("%s-p%d", p.ID, k+1)
		pn := panelOut{ID: pid, Page: p.ID, Rect: [4]int{r.Min.X, r.Min.Y, r.Max.X, r.Max.Y}, W: r.Dx(), H: r.Dy()}
		seeds := detectBalloons(panel)
		// Lettering the light-region search missed gets a seed of its own.
		blocks, blockH := textBlocks(panel, 5)
		for i, bl := range blocks {
			seen := false
			for _, c := range seeds {
				if in := bl.Intersect(c.text); in.Dx()*in.Dy()*2 >= bl.Dx()*bl.Dy() {
					seen = true
					break
				}
			}
			if seen {
				continue
			}
			if pt, ok := blockSeed(panel, bl, blockH[i]); ok {
				seeds = append(seeds, candidate{
					seed: [2]float64{(float64(pt.X) + 0.5) / float64(panel.Bounds().Dx()), (float64(pt.Y) + 0.5) / float64(panel.Bounds().Dy())},
					text: bl,
				})
			}
		}
		if len(seeds) == 0 {
			po.Panels = append(po.Panels, pn)
			continue
		}
		spec := render.Spec{SourceID: pid}
		for i, s := range seeds {
			spec.Areas = append(spec.Areas, render.Area{Seed: s.seed, Text: captions[(len(po.Panels)+i)%len(captions)]})
		}
		start := time.Now()
		res, err := render.Render(panel, spec)
		pn.Millis = time.Since(start).Milliseconds()
		if err != nil {
			pn.Err = err.Error()
			po.Panels = append(po.Panels, pn)
			continue
		}
		for i, a := range spec.Areas {
			ao := areaOut{Seed: a.Seed, Text: a.Text, Result: res.Areas[i]}
			switch {
			case ao.Result.Leak:
				ao.Status = "leak"
			default:
				ao.Residue = residue(res.Cleared, res.Masks[i], ao.Result.Paper)
				ao.PhoneCap = math.Round(legibility.PhoneCap(ao.Result.CapHeight, panel.Bounds().Dx())*10) / 10
				ao.Contrast, _ = legibility.Contrast(ao.Result.Ink, ao.Result.Paper)
				ao.Contrast = math.Round(ao.Contrast*10) / 10
				ao.Illegible = legibility.Check(ao.Result.CapHeight, panel.Bounds().Dx(), ao.Result.Ink, ao.Result.Paper, ao.Result.Overflow)
				ao.Solidity = solidity(res.Masks[i])
				mb := res.Masks[i].Bounds()
				ao.TextCov = math.Round(float64(area(seeds[i].text.Intersect(mb)))/float64(max(1, area(mb)))*1000) / 1000
				switch {
				case ao.Solidity < 0.8 || ao.TextCov < 0.12:
					ao.Status = "escaped"
				case ao.Residue > 0.01:
					ao.Status = "residue"
				case ao.Result.Overflow:
					ao.Status = "overflow"
				default:
					ao.Status = "ok"
				}
			}
			pn.Areas = append(pn.Areas, ao)
		}
		writeJPEG(filepath.Join(out, "img", pid+".jpg"), sideBySide(overlay(panel, res, pn.Areas), res.Rendered, 520))
		// Lettering of the original panel that no cleanly cleared area covers.
		var clean []*render.Mask
		for i, a := range pn.Areas {
			if a.Status == "ok" {
				clean = append(clean, res.Masks[i])
			}
		}
		pn.Missed = len(uncovered(blocks, clean))
		pn.Residual = residualLettering(res.Cleared, clean)
		pn.Leftover = pn.Missed + pn.Residual
		if pn.Leftover == 0 {
			pn.Seed = exportSeed(p, pid, panel, pn.Areas, out)
		}
		po.Panels = append(po.Panels, pn)
	}
	return po
}

func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func lum(img *image.RGBA, x, y int) float64 {
	i := img.PixOffset(x, y)
	return 0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2])
}

func percentile(vals []float64, pct float64) float64 {
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	return s[min(len(s)-1, int(pct*float64(len(s))))]
}

func parseHex(h string) color.RGBA {
	var r, g, b uint8
	_, _ = fmt.Sscanf(strings.TrimPrefix(h, "#"), "%02x%02x%02x", &r, &g, &b)
	return color.RGBA{r, g, b, 255}
}

// residue is the share of the cleared mask still darker than the paper by a
// margin that reads as ink.
func residue(img *image.RGBA, m *render.Mask, paperHex string) float64 {
	pc := parseHex(paperHex)
	pl := 0.299*float64(pc.R) + 0.587*float64(pc.G) + 0.114*float64(pc.B)
	n, dark := 0, 0
	for y := range m.H {
		for x := range m.W {
			if !m.Pix[y*m.W+x] {
				continue
			}
			n++
			if lum(img, x, y) < pl-70 {
				dark++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return math.Round(float64(dark)/float64(n)*10000) / 10000
}

func overlay(panel *image.RGBA, res *render.Result, areas []areaOut) *image.RGBA {
	dst := image.NewRGBA(panel.Bounds())
	copy(dst.Pix, panel.Pix)
	for i, a := range areas {
		c := color.RGBA{0, 108, 226, 255}
		switch a.Status {
		case "leak":
			c = color.RGBA{214, 40, 40, 255}
		case "escaped":
			c = color.RGBA{150, 60, 200, 255}
		case "residue", "overflow":
			c = color.RGBA{230, 150, 0, 255}
		}
		m := res.Masks[i]
		for y := range m.H {
			for x := range m.W {
				if m.Pix[y*m.W+x] {
					o := dst.PixOffset(x, y)
					dst.Pix[o] = dst.Pix[o]/2 + c.R/2
					dst.Pix[o+1] = dst.Pix[o+1]/2 + c.G/2
					dst.Pix[o+2] = dst.Pix[o+2]/2 + c.B/2
				}
			}
		}
		sx, sy := int(a.Seed[0]*float64(m.W)), int(a.Seed[1]*float64(m.H))
		r := max(3, m.W/150)
		for y := sy - r; y <= sy+r; y++ {
			for x := sx - r; x <= sx+r; x++ {
				if image.Pt(x, y).In(dst.Bounds()) && (x-sx)*(x-sx)+(y-sy)*(y-sy) <= r*r {
					dst.SetRGBA(x, y, color.RGBA{c.R, c.G, c.B, 255})
				}
			}
		}
	}
	return dst
}

func shrink(img *image.RGBA, maxW int) image.Image {
	b := img.Bounds()
	if b.Dx() <= maxW {
		return img
	}
	h := b.Dy() * maxW / b.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, maxW, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst
}

func writeJPEG(path string, img image.Image) {
	f, err := os.Create(path) //nolint:gosec // spike output
	if err != nil {
		log.Print(err)
		return
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 78}); err != nil {
		log.Print(err)
	}
	_ = f.Close()
}

func area(r image.Rectangle) int { return r.Dx() * r.Dy() }

// solidity is the mask's area over the area of its convex hull. Balloons are
// close to convex; a fill that escaped into the art is not.
func solidity(m *render.Mask) float64 {
	var pts [][2]float64
	n := 0
	for y := range m.H {
		l, r := -1, -1
		for x := range m.W {
			if m.Pix[y*m.W+x] {
				n++
				if l < 0 {
					l = x
				}
				r = x
			}
		}
		if l >= 0 {
			pts = append(pts, [2]float64{float64(l), float64(y)}, [2]float64{float64(r + 1), float64(y)},
				[2]float64{float64(l), float64(y + 1)}, [2]float64{float64(r + 1), float64(y + 1)})
		}
	}
	if len(pts) < 3 {
		return 0
	}
	sort.Slice(pts, func(i, j int) bool {
		if pts[i][0] != pts[j][0] {
			return pts[i][0] < pts[j][0]
		}
		return pts[i][1] < pts[j][1]
	})
	cross := func(o, a, b [2]float64) float64 { return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0]) }
	var hull [][2]float64
	for _, p := range pts {
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], p) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, p)
	}
	lower := len(hull) + 1
	for i := len(pts) - 2; i >= 0; i-- {
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], pts[i]) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, pts[i])
	}
	a := 0.0
	for i := range len(hull) - 1 {
		a += hull[i][0]*hull[i+1][1] - hull[i+1][0]*hull[i][1]
	}
	return math.Round(float64(n)/math.Abs(a/2)*1000) / 1000
}

// sideBySide places a and b next to each other, each scaled to width w.
func sideBySide(a, b *image.RGBA, w int) image.Image {
	sa, sb := shrink(a, w), shrink(b, w)
	gap := 8
	dst := image.NewRGBA(image.Rect(0, 0, sa.Bounds().Dx()+gap+sb.Bounds().Dx(), sa.Bounds().Dy()))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(dst, sa.Bounds(), sa, image.Point{}, draw.Src)
	draw.Draw(dst, sb.Bounds().Add(image.Pt(sa.Bounds().Dx()+gap, 0)), sb, image.Point{}, draw.Src)
	return dst
}

// strictSeeds keeps original lettering out of the library: a panel is seeded
// only when every balloon the detector proposed cleared cleanly.
var strictSeeds = true

// curated, when set, is the only refs to seed, each with its example memes.
var curated map[string][][]string

var unsafeRef = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// exportSeed writes a panel with at least one clean balloon into the seed
// bundle: the panel as PNG, a JPEG preview, and only its clean balloons with
// the tolerance the fill settled on, so the fill replays exactly.
func exportSeed(p page, pid string, panel *image.RGBA, areas []areaOut, out string) *seedSource {
	var keep []seedArea
	for _, a := range areas {
		if strictSeeds && a.Status != "ok" {
			return nil
		}
		if a.Status == "ok" {
			keep = append(keep, seedArea{Seed: a.Seed, Tolerance: a.Result.Tolerance, Paper: a.Result.Paper, Ink: a.Result.Ink})
		}
	}
	// Panels this large are almost always pages the splitter could not cut;
	// this small, strips too low-resolution to caption.
	b := panel.Bounds()
	if len(keep) == 0 || max(b.Dx(), b.Dy()) > maxPanelSide || min(b.Dx(), b.Dy()) < 280 {
		return nil
	}
	ref := unsafeRef.ReplaceAllString(pid, "_")
	if len(ref) > 120 {
		sum := sha256.Sum256([]byte(ref))
		ref = ref[:110] + "-" + hex.EncodeToString(sum[:4])
	}
	var memes []seedMeme
	if curated != nil {
		examples, ok := curated[ref]
		if !ok {
			return nil
		}
		for i, texts := range examples {
			if len(texts) != len(keep) {
				log.Printf("%s: example %d has %d texts for %d balloons; skipped", ref, i, len(texts), len(keep))
				continue
			}
			memes = append(memes, seedMeme{Ref: fmt.Sprintf("%s-m%d", ref, i+1), Texts: texts})
		}
	}
	f, err := os.Create(filepath.Join(out, "seed", ref+".png")) //nolint:gosec // spike output
	if err != nil {
		log.Print(err)
		return nil
	}
	err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, panel)
	_ = f.Close()
	if err != nil {
		log.Print(err)
		return nil
	}
	writeJPEG(filepath.Join(out, "seed", ref+".thumb.jpg"), shrink(panel, 480))
	title := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(p.Title, "File:"), "-"), filepath.Ext(p.Title))
	return &seedSource{
		Ref: ref, Title: strings.TrimSpace(title), Artist: strings.TrimSpace(p.Artist), Year: p.Year, SourceURL: p.PageURL,
		Image: ref + ".png", Thumb: ref + ".thumb.jpg",
		Width: panel.Bounds().Dx(), Height: panel.Bounds().Dy(), Areas: keep, Memes: memes,
	}
}

// upscaleBelow is the panel size under which panels are doubled before
// anything else. Scans are often 400 to 600 pixels across and shown wider
// than that; at their own size, new lettering would be drawn with too few
// pixels and stretched by the browser. Doubled with Catmull-Rom, the art
// stays smooth and the lettering is drawn at the size it is shown.
const upscaleBelow = 900

// maxPanelSide is the longest panel side the seed export takes; doubling
// never pushes a panel past it.
const maxPanelSide = 1600

func upscale(p *image.RGBA) *image.RGBA {
	b := p.Bounds()
	if b.Dx() >= upscaleBelow || b.Dy() >= upscaleBelow {
		return p
	}
	k := min(2, float64(maxPanelSide)/float64(max(b.Dx(), b.Dy())))
	if k <= 1 {
		return p
	}
	dst := image.NewRGBA(image.Rect(0, 0, int(float64(b.Dx())*k), int(float64(b.Dy())*k)))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), p, b, xdraw.Src, nil)
	return dst
}
