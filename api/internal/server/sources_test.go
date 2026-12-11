package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/storage"
)

type fakeSources struct {
	byID map[string]sources.Source
	keys map[string]sources.Keys
}

func (f fakeSources) List(_ context.Context, cursor string, limit int) (sources.Page, error) {
	if cursor == "bad" {
		return sources.Page{}, sources.ErrBadCursor
	}
	var p sources.Page
	for _, s := range f.byID {
		p.Items = append(p.Items, s)
	}
	if len(p.Items) > limit {
		p.Items, p.Next = p.Items[:limit], "next"
	}
	return p, nil
}

func (f fakeSources) Get(_ context.Context, id string) (sources.Source, error) {
	s, ok := f.byID[id]
	if !ok {
		return sources.Source{}, sources.ErrNotFound
	}
	return s, nil
}

func (f fakeSources) Keys(_ context.Context, id string) (sources.Keys, error) {
	k, ok := f.keys[id]
	if !ok {
		return sources.Keys{}, sources.ErrNotFound
	}
	return k, nil
}

type fakeObjects map[string]string

func (f fakeObjects) Put(context.Context, string, string, io.Reader, int64) error {
	return errors.New("fakeObjects is read-only")
}

func (f fakeObjects) Delete(context.Context, ...string) error {
	return errors.New("fakeObjects is read-only")
}

func (f fakeObjects) Get(_ context.Context, key string) (*storage.Object, error) {
	body, ok := f[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{Body: io.NopCloser(strings.NewReader(body)), Size: int64(len(body)), ContentType: "image/png", ETag: `"e1"`}, nil
}

func newSourcesHandler(t *testing.T, wasmDir string) (http.Handler, string) {
	t.Helper()
	id := "Pnl_0001"
	year := 1922
	src := fakeSources{
		byID: map[string]sources.Source{id: {
			ID: uuid.New(), ShortID: id, Title: "Mutt and Jeff", Artist: "Bud Fisher", CircaYear: &year, Rights: "public_domain",
			Width: 640, Height: 480, Keys: sources.Keys{Original: "originals/a.png"},
			Areas: []sources.Area{
				{ID: uuid.New(), Order: 0, Kind: "speech", Seed: &[2]float64{0.25, 0.3}, Tolerance: 8},
				{ID: uuid.New(), Order: 1, Kind: "speech"}, // drawn area: no seed, not served yet
			},
		}},
		keys: map[string]sources.Keys{id: {Original: "originals/a.png"}},
	}
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)
	h, err := server.New(server.Deps{
		Log: log, DB: pingFunc(func(context.Context) error { return nil }),
		Sources: src, Objects: fakeObjects{"originals/a.png": "PNGDATA"}, WasmDir: wasmDir,
	})
	require.NoError(t, err)
	return h, id
}

func TestSources(t *testing.T) {
	t.Parallel()
	h, id := newSourcesHandler(t, "")

	rec := do(h, http.MethodGet, "/api/v1/sources?limit=5")
	require.Equal(t, http.StatusOK, rec.Code)
	var list server.SourceList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Items, 1)
	assert.Nil(t, list.NextCursor)
	got := list.Items[0]
	assert.Equal(t, id, got.ID)
	assert.Regexp(t, `^/api/v1/sources/`+id+`/image\?v=[0-9a-f]{12}$`, got.Image)
	require.Len(t, got.Areas, 1, "only seeded areas are served")
	assert.Equal(t, []float64{0.25, 0.3}, got.Areas[0].Seed)

	rec = do(h, http.MethodGet, "/api/v1/sources/"+id)
	require.Equal(t, http.StatusOK, rec.Code)

	tests := []struct {
		name, path string
		status     int
		code       string
	}{
		{"bad cursor", "/api/v1/sources?cursor=bad", http.StatusBadRequest, "bad_request"},
		{"bad limit", "/api/v1/sources?limit=x", http.StatusBadRequest, "bad_request"},
		{"unknown id", "/api/v1/sources/nOsUcH00", http.StatusNotFound, "not_found"},
		{"unknown image", "/api/v1/sources/nOsUcH00/image", http.StatusNotFound, "not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := do(h, http.MethodGet, tt.path)
			require.Equal(t, tt.status, rec.Code)
			assert.Equal(t, tt.code, decodeProblem(t, rec).Code)
		})
	}
}

func TestSourceImage(t *testing.T) {
	t.Parallel()
	h, id := newSourcesHandler(t, "")

	var view server.SourceView
	require.NoError(t, json.Unmarshal(do(h, http.MethodGet, "/api/v1/sources/"+id).Body.Bytes(), &view))

	// The versioned URL a panel carries: immutable.
	rec := do(h, http.MethodGet, view.Image)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "PNGDATA", rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "7", rec.Header().Get("Content-Length"))
	assert.Contains(t, rec.Header().Get("Cache-Control"), "immutable")

	// Another version is gone, never new pixels under an old URL.
	rec = do(h, http.MethodGet, "/api/v1/sources/"+id+"/image?v=000000000000")
	require.Equal(t, http.StatusNotFound, rec.Code)

	// No version: served, but revalidated.
	rec = do(h, http.MethodGet, "/api/v1/sources/"+id+"/image")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "public, no-cache", rec.Header().Get("Cache-Control"))

	// No thumb stored: the thumb falls back to the original.
	rec = do(h, http.MethodGet, "/api/v1/sources/"+id+"/thumb")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "PNGDATA", rec.Body.String())

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/sources/"+id+"/image", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("If-None-Match", `"e1"`)
	rec2 := serve(h, req)
	assert.Equal(t, http.StatusNotModified, rec2.Code)
	assert.Empty(t, rec2.Body.String())
}

func TestRenderer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "render.wasm"), []byte("\x00asm"), 0o600))
	h, _ := newSourcesHandler(t, dir)

	rec := do(h, http.MethodGet, "/api/v1/render/"+render.Version+"/render.wasm")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/wasm", rec.Header().Get("Content-Type"))
	assert.Equal(t, "\x00asm", rec.Body.String())

	for _, path := range []string{
		"/api/v1/render/0.0.0/render.wasm",                   // another version
		"/api/v1/render/" + render.Version + "/main.go",      // not served
		"/api/v1/render/" + render.Version + "/wasm_exec.js", // missing on disk
	} {
		assert.Equal(t, http.StatusNotFound, do(h, http.MethodGet, path).Code, path)
	}
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestImageURLFollowsKey(t *testing.T) {
	t.Parallel()
	view := func(original string) string {
		id := "Pnl_0002"
		src := fakeSources{byID: map[string]sources.Source{id: {ID: uuid.New(), ShortID: id, Keys: sources.Keys{Original: original}}}}
		log, err := logging.NewWriter(io.Discard, "")
		require.NoError(t, err)
		h, err := server.New(server.Deps{Log: log, DB: pingFunc(func(context.Context) error { return nil }), Sources: src, Objects: fakeObjects{}})
		require.NoError(t, err)
		var v server.SourceView
		require.NoError(t, json.Unmarshal(do(h, http.MethodGet, "/api/v1/sources/"+id).Body.Bytes(), &v))
		_, q, _ := strings.Cut(v.Image, "?")
		return q
	}
	assert.Equal(t, view("originals/seed/a-1111.png"), view("originals/seed/a-1111.png"))
	assert.NotEqual(t, view("originals/seed/a-1111.png"), view("originals/seed/a-2222.png"), "new content, new URL")
}
