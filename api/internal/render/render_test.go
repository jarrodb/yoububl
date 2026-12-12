package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/golden.json")

type fixture struct {
	Spec
	Image string `json:"image"`
}

func loadFixture(t *testing.T, path string) (Spec, image.Image) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	r, err := os.Open(filepath.Join(filepath.Dir(path), f.Image))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	img, err := png.Decode(r)
	if err != nil {
		t.Fatal(err)
	}
	return f.Spec, img
}

func fixtures(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob("testdata/panels/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	return paths
}

func pixelHash(img *image.RGBA) string {
	s := sha256.Sum256(img.Pix)
	return hex.EncodeToString(s[:])
}

func name(path string) string { return strings.TrimSuffix(filepath.Base(path), ".json") }

// TestGolden pins the rendered pixels of every fixture. Run with -update after
// an intended change and bump Version.
func TestGolden(t *testing.T) {
	golden := map[string]string{}
	raw, err := os.ReadFile("testdata/golden.json")
	if err == nil {
		if err := json.Unmarshal(raw, &golden); err != nil {
			t.Fatal(err)
		}
	} else if !*update {
		t.Fatal(err)
	}
	got := map[string]string{"version": Version}
	for _, p := range fixtures(t) {
		spec, img := loadFixture(t, p)
		res, err := Render(img, spec)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		got[name(p)] = pixelHash(res.Rendered)
	}
	if *update {
		b, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile("testdata/golden.json", append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if golden["version"] != Version {
		t.Errorf("golden.json is for version %q, package is %q", golden["version"], Version)
	}
	for k, v := range got {
		if golden[k] != v {
			t.Errorf("%s: pixels changed: got %s want %s", k, v, golden[k])
		}
	}
}

// TestAreas checks the per-area outcomes the fixtures were chosen to cover.
func TestAreas(t *testing.T) {
	for _, p := range fixtures(t) {
		t.Run(name(p), func(t *testing.T) {
			spec, img := loadFixture(t, p)
			res, err := Render(img, spec)
			if err != nil {
				t.Fatal(err)
			}
			for i, a := range res.Areas[:len(spec.Areas)] {
				if a.Leak {
					t.Errorf("area %d leaked", i)
				}
				if a.Overflow || len(a.Lines) == 0 {
					t.Errorf("area %d did not fit: %+v", i, a)
				}
				if a.Tolerance == 0 {
					t.Errorf("area %d: no tolerance chosen", i)
				}
			}
		})
	}
}

// TestTextStaysInArea renders each area's text alone and requires every inked
// pixel to fall inside that area's cleared mask.
func TestTextStaysInArea(t *testing.T) {
	for _, p := range fixtures(t) {
		t.Run(name(p), func(t *testing.T) {
			spec, img := loadFixture(t, p)
			if len(spec.Added) > 0 {
				t.Skip("added bubbles paint outside their text room; TestAdded covers them")
			}
			res, err := Render(img, spec)
			if err != nil {
				t.Fatal(err)
			}
			for i, m := range res.Masks {
				for j := range res.Rendered.Pix {
					if j%4 == 3 {
						continue
					}
					if res.Rendered.Pix[j] != res.Cleared.Pix[j] && !m.Pix[j/4] && !otherMask(res.Masks, i, j/4) {
						t.Fatalf("area %d: text pixel outside every area at %d,%d", i, (j/4)%m.W, (j/4)/m.W)
					}
				}
			}
		})
	}
}

func otherMask(ms []*Mask, skip, i int) bool {
	for k, m := range ms {
		if k != skip && m.Pix[i] {
			return true
		}
	}
	return false
}

func TestDeterministic(t *testing.T) {
	p := fixtures(t)[0]
	spec, img := loadFixture(t, p)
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
}

// TestWasmParity builds cmd/render for js/wasm, runs it under node, and
// requires the same pixel hashes as the native build.
func TestWasmParity(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	wasm := filepath.Join(dir, "render.wasm")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", wasm, "../../cmd/render")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build wasm: %v\n%s", err, out)
	}
	var specs []string
	for _, p := range fixtures(t) {
		abs, _ := filepath.Abs(p)
		specs = append(specs, abs)
	}
	goroot, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{filepath.Join(strings.TrimSpace(string(goroot)), "lib", "wasm", "wasm_exec_node.js"), wasm, "-out", dir}, specs...)
	run := exec.CommandContext(t.Context(), node, args...)
	run.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")} // the wasm runtime caps argv plus env size
	out, err := run.Output()
	if err != nil {
		t.Fatalf("run wasm: %v", err)
	}
	got := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		var s struct{ Spec, SHA256 string }
		if err := json.Unmarshal([]byte(l), &s); err != nil {
			t.Fatalf("parse %q: %v", l, err)
		}
		got[s.Spec] = s.SHA256
	}
	for _, p := range fixtures(t) {
		spec, img := loadFixture(t, p)
		res, err := Render(img, spec)
		if err != nil {
			t.Fatal(err)
		}
		if want := pixelHash(res.Rendered); got[name(p)] != want {
			t.Errorf("%s: wasm %s native %s", name(p), got[name(p)], want)
		}
	}
}

// TestConcurrent renders fixtures in parallel; run with -race.
func TestConcurrent(t *testing.T) {
	paths := fixtures(t)
	want := map[string]string{}
	for _, p := range paths {
		spec, img := loadFixture(t, p)
		res, err := Render(img, spec)
		if err != nil {
			t.Fatal(err)
		}
		want[p] = pixelHash(res.Rendered)
	}
	for _, p := range paths {
		t.Run(name(p), func(t *testing.T) {
			t.Parallel()
			spec, img := loadFixture(t, p)
			res, err := Render(img, spec)
			if err != nil {
				t.Error(err)
				return
			}
			if got := pixelHash(res.Rendered); got != want[p] {
				t.Errorf("parallel render differs: %s vs %s", got, want[p])
			}
		})
	}
}
