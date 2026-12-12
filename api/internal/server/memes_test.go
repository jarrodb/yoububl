package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/server"
)

// fakeMemes serves the public reads from a map; anything else panics on the
// nil embedded store.
type fakeMemes struct {
	server.MemeStore
	byID map[string]memes.Meme
}

func (f fakeMemes) List(_ context.Context, _ *uuid.UUID, cursor string, _ int) (memes.Page, error) {
	if cursor == "bad" {
		return memes.Page{}, memes.ErrBadCursor
	}
	var p memes.Page
	for _, m := range f.byID {
		p.Items = append(p.Items, m)
	}
	return p, nil
}

func (f fakeMemes) ListMix(ctx context.Context, viewer *uuid.UUID, _ int64, cursor string, limit int) (memes.Page, error) {
	return f.List(ctx, viewer, cursor, limit)
}

func (f fakeMemes) Get(_ context.Context, id string) (memes.Meme, error) {
	m, ok := f.byID[id]
	if !ok {
		return memes.Meme{}, memes.ErrNotFound
	}
	return m, nil
}

func (f fakeMemes) GetForImage(ctx context.Context, id string) (memes.Meme, memes.ImageAccess, error) {
	m, err := f.Get(ctx, id)
	if err == nil && m.Board != nil {
		return m, memes.ImageSigned, nil
	}
	return m, memes.ImagePublic, err
}

func (f fakeMemes) GetDetail(ctx context.Context, id string, _ *uuid.UUID) (memes.Detail, error) {
	m, err := f.Get(ctx, id)
	if err != nil {
		return memes.Detail{}, err
	}
	return memes.Detail{Meme: m, Status: memes.StatusPublished, Available: true}, nil
}

// stubBoards stands in where no board is used; any call panics.
type stubBoards struct{ server.BoardStore }

var testSigningKey = bytes.Repeat([]byte("k"), 32)

func TestMemes(t *testing.T) {
	t.Parallel()
	year := 1924
	ms := fakeMemes{byID: map[string]memes.Meme{"Meme0001": {
		ShortID: "Meme0001", Width: 400, Height: 300, ImageKey: "renders/a.png",
		Source: memes.SourceRef{ShortID: "Pnl_0001", Title: "Mutt and Jeff", Artist: "Bud Fisher", CircaYear: &year},
	}}}
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)
	h, err := server.New(server.Deps{
		Log: log, DB: pingFunc(func(context.Context) error { return nil }),
		Memes: ms, Boards: stubBoards{}, ImageSigningKey: testSigningKey, Objects: fakeObjects{"renders/a.png": "PNGDATA"},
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
	assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"), "an hour, never immutable: a hidden meme must stop showing")

	for path, want := range map[string]int{
		"/api/v1/memes/Meme0001":                      http.StatusOK,
		"/api/v1/memes/nOsUcH00":                      http.StatusNotFound,
		"/api/v1/memes/Meme0001/image?v=0123456789ab": http.StatusNotFound,
		"/api/v1/memes?cursor=bad":                    http.StatusBadRequest,
	} {
		assert.Equal(t, want, do(h, http.MethodGet, path).Code, path)
	}
}
