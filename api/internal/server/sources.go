package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/storage"
)

const (
	defaultPageSize = 24
	maxPageSize     = 100
	// immutable is the cache policy for content that never changes at its
	// URL: a source image requested by its content version.
	immutable = "public, max-age=31536000, immutable"
	// revalidate caches but checks the ETag on every use: an unversioned
	// image, and the renderer files, which a new Go toolchain can change
	// under the same render version.
	revalidate = "public, no-cache"
)

// SourceStore is what the handlers read sources from. *sources.Repo
// satisfies it.
type SourceStore interface {
	List(ctx context.Context, cursor string, limit int) (sources.Page, error)
	Get(ctx context.Context, shortID string) (sources.Source, error)
	Keys(ctx context.Context, shortID string) (sources.Keys, error)
}

// ObjectStore reads and writes objects in the image bucket. *storage.Store
// satisfies it.
type ObjectStore interface {
	Get(ctx context.Context, key string) (*storage.Object, error)
	Put(ctx context.Context, key, contentType string, body io.Reader, size int64) error
	Delete(ctx context.Context, keys ...string) error
}

// SourceList is one page of approved sources, newest first.
type SourceList struct {
	Items      []SourceView `json:"items" required:"true"`
	NextCursor *string      `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// SourceView is a public panel and its balloons.
type SourceView struct {
	ID        string     `json:"id" required:"true" description:"Short public ID; the panel's page is /make/{id}."`
	Title     string     `json:"title" required:"true" description:"The publication or strip and date."`
	Artist    string     `json:"artist" required:"true"`
	CircaYear *int       `json:"circa_year"`
	Rights    string     `json:"rights" required:"true" enum:"public_domain,creative_commons,own_work,fair_use"`
	License   *string    `json:"license"`
	SourceURL string     `json:"source_url" required:"true" description:"Where the scan came from; empty when unknown."`
	Width     int        `json:"width" required:"true" description:"Intrinsic width in pixels."`
	Height    int        `json:"height" required:"true" description:"Intrinsic height in pixels."`
	Image     string     `json:"image" required:"true" description:"Path of the canonical image (PNG)."`
	Thumb     string     `json:"thumb" required:"true" description:"Path of a JPEG preview at most 480 pixels wide."`
	Areas     []AreaView `json:"areas" required:"true"`
}

// AreaView is one balloon: the fill the renderer replays.
type AreaView struct {
	ID        string    `json:"id" required:"true" format:"uuid"`
	Order     int       `json:"order" required:"true" description:"Reading order within the panel."`
	Kind      string    `json:"kind" required:"true" enum:"speech,thought,caption,free"`
	Seed      []float64 `json:"seed" required:"true" minItems:"2" maxItems:"2" description:"The normalized point the fill starts from: x then y, from 0 to 1."`
	Tolerance float64   `json:"tolerance" required:"true" description:"Fill tolerance, OKLab delta E x 100."`
}

type listSourcesQuery struct {
	Cursor *string `query:"cursor" description:"A next_cursor from the previous page."`
	Limit  *int    `query:"limit" minimum:"1" maximum:"100" description:"Page size, 24 when absent."`
}

type sourcePath struct {
	ID string `path:"id" pattern:"^[A-Za-z0-9_-]{8}$" description:"Short public ID."`
}

// imageQuery is the cache key the image URLs carry. It changes whenever the
// stored object does, so the image can be cached as immutable.
type imageQuery struct {
	V *string `query:"v" description:"Content version from the image or thumb URL; changes when the image does."`
}

type rendererPath struct {
	Version string `path:"version" description:"The render package version (see getVersion)."`
	File    string `path:"file" enum:"render.wasm,wasm_exec.js"`
}

func (h *handlers) listSources(ctx context.Context, q listSourcesQuery) (SourceList, error) {
	limit := defaultPageSize
	if q.Limit != nil {
		limit = min(max(*q.Limit, 1), maxPageSize)
	}
	cursor := ""
	if q.Cursor != nil {
		cursor = *q.Cursor
	}
	page, err := h.sources.List(ctx, cursor, limit)
	if errors.Is(err, sources.ErrBadCursor) {
		return SourceList{}, problem.BadRequest("The cursor is not one this API issued.")
	}
	if err != nil {
		return SourceList{}, err
	}
	out := SourceList{Items: make([]SourceView, 0, len(page.Items))}
	for _, s := range page.Items {
		out.Items = append(out.Items, sourceView(s))
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

func (h *handlers) getSource(ctx context.Context, p sourcePath) (SourceView, error) {
	s, err := h.sources.Get(ctx, p.ID)
	if errors.Is(err, sources.ErrNotFound) {
		return SourceView{}, problem.NotFound()
	}
	if err != nil {
		return SourceView{}, err
	}
	return sourceView(s), nil
}

func (h *handlers) getSourceImage(ctx context.Context, p sourcePath, q imageQuery) (apispec.Blob, error) {
	return h.sourceObject(ctx, p.ID, q.V, func(k sources.Keys) string { return k.Original })
}

func (h *handlers) getSourceThumb(ctx context.Context, p sourcePath, q imageQuery) (apispec.Blob, error) {
	return h.sourceObject(ctx, p.ID, q.V, func(k sources.Keys) string {
		if k.Thumb != "" {
			return k.Thumb
		}
		return k.Original
	})
}

// sourceObject serves one of a source's objects. A versioned request is
// cached as immutable and must name the current version: an old version is
// gone (404), never answered with new pixels. An unversioned request is
// revalidated on every use.
func (h *handlers) sourceObject(ctx context.Context, id string, version *string, pick func(sources.Keys) string) (apispec.Blob, error) {
	keys, err := h.sources.Keys(ctx, id)
	if errors.Is(err, sources.ErrNotFound) {
		return apispec.Blob{}, problem.NotFound()
	}
	if err != nil {
		return apispec.Blob{}, err
	}
	key := pick(keys)
	cache := revalidate
	if version != nil {
		if *version != keyVersion(key) {
			return apispec.Blob{}, problem.NotFound()
		}
		cache = immutable
	}
	obj, err := h.objects.Get(ctx, key)
	if err != nil {
		return apispec.Blob{}, fmt.Errorf("source %s: %w", id, err)
	}
	return apispec.Blob{ContentType: obj.ContentType, Size: obj.Size, ETag: obj.ETag, CacheControl: cache, Body: obj.Body}, nil
}

// getRenderer serves the WebAssembly build of the render package and Go's
// loader for it. Only the running version is served, so a client never
// previews with a renderer the server would not use.
func (h *handlers) getRenderer(_ context.Context, p rendererPath) (apispec.Blob, error) {
	types := map[string]string{"render.wasm": "application/wasm", "wasm_exec.js": "text/javascript"}
	ct, ok := types[p.File]
	if !ok || p.Version != render.Version || h.wasmDir == "" {
		return apispec.Blob{}, problem.NotFound()
	}
	f, err := os.Open(filepath.Join(h.wasmDir, p.File)) //nolint:gosec // file is one of two fixed names
	if errors.Is(err, os.ErrNotExist) {
		return apispec.Blob{}, problem.NotFound()
	}
	if err != nil {
		return apispec.Blob{}, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return apispec.Blob{}, err
	}
	return apispec.Blob{
		ContentType: ct, Size: st.Size(), CacheControl: revalidate, Body: f,
		ETag: fmt.Sprintf(`"%s-%d"`, render.Version, st.ModTime().UTC().Truncate(time.Second).Unix()),
	}, nil
}

func sourceView(s sources.Source) SourceView {
	v := SourceView{
		ID: s.ShortID, Title: s.Title, Artist: s.Artist, CircaYear: s.CircaYear,
		Rights: s.Rights, License: s.License, SourceURL: s.SourceURL, Width: s.Width, Height: s.Height,
		Image: "/api/v1/sources/" + s.ShortID + "/image?v=" + keyVersion(s.Keys.Original),
		Thumb: "/api/v1/sources/" + s.ShortID + "/thumb?v=" + keyVersion(cmp.Or(s.Keys.Thumb, s.Keys.Original)),
		Areas: make([]AreaView, 0, len(s.Areas)),
	}
	for _, a := range s.Areas {
		if a.Seed == nil {
			continue
		}
		v.Areas = append(v.Areas, AreaView{ID: a.ID.String(), Order: a.Order, Kind: a.Kind, Seed: a.Seed[:], Tolerance: a.Tolerance})
	}
	return v
}

// keyVersion is a short, stable token for an object key. Keys change when
// their content does (seed keys carry a content hash; upload keys are never
// rewritten), so the token versions the URL.
func keyVersion(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:6])
}
