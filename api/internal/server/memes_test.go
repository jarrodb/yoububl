package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/server"
)

type fakeMemes map[string]memes.Meme

func (f fakeMemes) List(_ context.Context, cursor string, _ int) (memes.Page, error) {
	if cursor == "bad" {
		return memes.Page{}, memes.ErrBadCursor
	}
	var p memes.Page
	for _, m := range f {
		p.Items = append(p.Items, m)
	}
	return p, nil
}

func (f fakeMemes) ListMix(ctx context.Context, _ int64, cursor string, limit int) (memes.Page, error) {
	return f.List(ctx, cursor, limit)
}

func (f fakeMemes) Get(_ context.Context, id string) (memes.Meme, error) {
	m, ok := f[id]
	if !ok {
		return memes.Meme{}, memes.ErrNotFound
	}
	return m, nil
}

func TestMemes(t *testing.T) {
	t.Parallel()
	year := 1924
	ms := fakeMemes{"Meme0001": {
		ShortID: "Meme0001", Width: 400, Height: 300, ImageKey: "renders/a.png",
		Source: memes.SourceRef{ShortID: "Pnl_0001", Title: "Mutt and Jeff", Artist: "Bud Fisher", CircaYear: &year},
	}}
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)
	h, err := server.New(server.Deps{
		Log: log, DB: pingFunc(func(context.Context) error { return nil }),
		Memes: ms, Objects: fakeObjects{"renders/a.png": "PNGDATA"},
	})
	require.NoError(t, err)

	rec := do(h, http.MethodGet, "/api/v1/memes")
	require.Equal(t, http.StatusOK, rec.Code)
	var list server.MemeList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Items, 1)
	m := list.Items[0]
	assert.Equal(t, "Meme0001", m.ID)
	assert.Equal(t, "Pnl_0001", m.Source.ID)
	assert.Regexp(t, `^/api/v1/memes/Meme0001/image\?v=[0-9a-f]{12}$`, m.Image)

	rec = do(h, http.MethodGet, m.Image)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "PNGDATA", rec.Body.String())
	assert.Contains(t, rec.Header().Get("Cache-Control"), "immutable")

	for path, want := range map[string]int{
		"/api/v1/memes/Meme0001":                      http.StatusOK,
		"/api/v1/memes/nOsUcH00":                      http.StatusNotFound,
		"/api/v1/memes/Meme0001/image?v=0123456789ab": http.StatusNotFound,
		"/api/v1/memes?cursor=bad":                    http.StatusBadRequest,
	} {
		assert.Equal(t, want, do(h, http.MethodGet, path).Code, path)
	}
}
