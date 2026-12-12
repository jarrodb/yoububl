package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/purge"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/storage"
	"github.com/jarrodb/yoububl/api/internal/testdb"
	"github.com/jarrodb/yoububl/api/internal/users"
	"github.com/jarrodb/yoububl/api/internal/wordfilter"
)

// memObjects is an in-memory bucket.
type memObjects struct {
	mu    sync.Mutex
	data  map[string][]byte
	types map[string]string
	gets  map[string]int
	// onGet, when set, runs before every Get returns; onPut before every Put
	// stores.
	onGet func(key string)
	onPut func(key string)
}

func newMemObjects() *memObjects {
	return &memObjects{data: map[string][]byte{}, types: map[string]string{}, gets: map[string]int{}}
}

func (o *memObjects) Get(_ context.Context, key string) (*storage.Object, error) {
	o.mu.Lock()
	hook := o.onGet
	o.gets[key]++
	b, ok := o.data[key]
	ct := o.types[key]
	o.mu.Unlock()
	if hook != nil {
		hook(key)
	}
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{Body: io.NopCloser(bytes.NewReader(b)), Size: int64(len(b)), ContentType: ct, ETag: fmt.Sprintf(`"%d"`, len(b))}, nil
}

func (o *memObjects) Put(_ context.Context, key, contentType string, body io.Reader, _ int64) error {
	o.mu.Lock()
	hook := o.onPut
	o.mu.Unlock()
	if hook != nil {
		hook(key)
	}
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.data[key], o.types[key] = b, contentType
	return nil
}

func (o *memObjects) Delete(_ context.Context, keys ...string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, k := range keys {
		delete(o.data, k)
		delete(o.types, k)
	}
	return nil
}

func (o *memObjects) has(key string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.data[key]
	return ok
}

func (o *memObjects) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.data)
}

func (o *memObjects) getCount(key string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.gets[key]
}

// panelPNG is a 400 x 300 panel of cream paper with a balloon outlined in
// dark ink at (40,30)-(240,130) and a little lettering in it.
func panelPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			img.Set(x, y, color.RGBA{236, 232, 220, 255})
		}
	}
	ink := color.RGBA{20, 20, 20, 255}
	for y := 30; y < 130; y++ {
		for x := 40; x < 240; x++ {
			if x < 43 || x >= 237 || y < 33 || y >= 127 {
				img.Set(x, y, ink)
			}
		}
	}
	for x := 70; x < 200; x += 14 {
		for y := 70; y < 80; y++ {
			for dx := range 6 {
				img.Set(x+dx, y, ink)
			}
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// widePNG is a 1000 x 500 gradient, wider than every width but the last.
func widePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	for y := range 500 {
		for x := range 1000 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

var saveTokens = fakeValidator{
	"alice":     {Issuer: testIssuer, Subject: "email|alice", Role: "user"},
	"bob":       {Issuer: testIssuer, Subject: "email|bob", Role: "user"},
	"carol":     {Issuer: testIssuer, Subject: "email|carol", Role: "user"},
	"dave":      {Issuer: testIssuer, Subject: "email|dave", Role: "user"},
	"moderator": {Issuer: testIssuer, Subject: "email|mod", Role: "moderator"},
	"mod2":      {Issuer: testIssuer, Subject: "email|mod2", Role: "moderator"},
	"admin":     {Issuer: testIssuer, Subject: "email|admin", Role: "admin"},
}

const publicURL = "https://yoububl.test"

// indexWith is the web app's index.html naming one build's script.
func indexWith(asset string) string {
	return `<!doctype html><html lang="en"><head><meta charset="UTF-8" /><meta name="description" content="the site" /><title>yoububl</title>` +
		`<script type="module" src="/assets/` + asset + `.js"></script></head><body><div id="root"></div></body></html>`
}

type saveEnv struct {
	h       http.Handler
	pool    *pgxpool.Pool
	objects *memObjects
	repo    *memes.Repo
	src     sources.Seeded
	// offset moves the memes repo's clock ahead of the wall clock.
	offset atomic.Int64
	// skew moves the clock signed URLs follow.
	skew atomic.Int64
	// web counts the index fetches, those it answered in full, and can be
	// made to fail. index is the page it serves; its ETag is the page's hash.
	webHits atomic.Int32
	webFull atomic.Int32
	webDown atomic.Bool
	index   atomic.Pointer[string]
}

type saveOptions struct {
	renderBudget int
	// filter is the word filter; nil is the shipped list.
	filter *wordfilter.Filter
	// purger receives the cache purges.
	purger purge.Purger
	// logTo, when set, receives the server's log.
	logTo io.Writer
	// wrapMemes wraps the memes store the server reads and writes through.
	wrapMemes func(*memes.Repo) server.MemeStore
}

func newSaveEnv(t *testing.T, opts saveOptions) *saveEnv {
	t.Helper()
	e := &saveEnv{objects: newMemObjects()}
	e.pool = testdb.New(t).Pool
	e.objects.data["originals/panel.png"] = panelPNG(t)
	src, err := sources.New(e.pool).UpsertSeed(context.Background(), sources.Seed{
		Ref: "panel", Title: "Mutt and Jeff", Artist: "Bud Fisher", Width: 400, Height: 300,
		Keys:  sources.Keys{Original: "originals/panel.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.3, 0.25}, Tolerance: 8}},
	})
	require.NoError(t, err)
	e.src = src
	e.repo = memes.New(e.pool).WithClock(func() time.Time { return time.Now().Add(time.Duration(e.offset.Load())) })

	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.webHits.Add(1)
		if e.webDown.Load() || r.URL.Path != "/index.html" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		page := *e.index.Load()
		etag := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(page)))
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		e.webFull.Add(1)
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Server", "nginx")
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, page)
	}))
	t.Cleanup(web.Close)
	first := indexWith("app-1")
	e.index.Store(&first)

	logOut := io.Discard
	if opts.logTo != nil {
		logOut = opts.logTo
	}
	log, err := logging.NewWriter(logOut, "")
	require.NoError(t, err)
	var store server.MemeStore = e.repo
	if opts.wrapMemes != nil {
		store = opts.wrapMemes(e.repo)
	}
	h, err := server.New(server.Deps{
		Log: log, DB: pingFunc(func(context.Context) error { return nil }),
		Sources: sources.New(e.pool), Memes: store, Boards: e.repo, ImageSigningKey: testSigningKey, Clock: e.clock, Objects: e.objects, Users: users.New(e.pool), Validator: saveTokens,
		WebOrigin: web.URL, PublicURL: publicURL, RenderBudget: opts.renderBudget, WordFilter: opts.filter, Purger: opts.purger,
	})
	require.NoError(t, err)
	e.h = h
	return e
}

func (e *saveEnv) clock() time.Time { return time.Now().Add(time.Duration(e.skew.Load())) }

func (e *saveEnv) do(method, path, token string, body any) *httptest.ResponseRecorder {
	var rd io.Reader = http.NoBody
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			panic(err)
		}
		rd = bytes.NewReader(raw)
	}
	req := httptest.NewRequestWithContext(context.Background(), method, path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// content is a version 2 content with text in the panel's one balloon and
// the given added bubbles.
func (e *saveEnv) content(text string, added ...map[string]any) map[string]any {
	if added == nil {
		added = []map[string]any{}
	}
	return map[string]any{
		"version": 2,
		"areas":   []map[string]any{{"area_id": e.src.AreaIDs[0].String(), "text": text}},
		"added":   added,
	}
}

func (e *saveEnv) save(token string, content map[string]any, extra map[string]any) *httptest.ResponseRecorder {
	body := map[string]any{"source_id": e.src.ShortID, "content": content, "idempotency_key": uuid.NewString()}
	for k, v := range extra {
		body[k] = v
	}
	return e.do(http.MethodPost, "/api/v1/memes", token, body)
}

func (e *saveEnv) saved(t *testing.T, token, text string) server.MemeDetail {
	t.Helper()
	rec := e.save(token, e.content(text), nil)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return decodeDetail(t, rec)
}

func decodeDetail(t *testing.T, rec *httptest.ResponseRecorder) server.MemeDetail {
	t.Helper()
	var d server.MemeDetail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &d), rec.Body.String())
	return d
}

func (e *saveEnv) sql(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := e.pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

func bubble(text string) map[string]any {
	return map[string]any{"kind": "oval", "box": []float64{0.5, 0.5, 0.9, 0.9}, "style": "balloon", "text": text}
}

func TestSaveRequiresAnActiveUser(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})

	rec := e.save("", e.content("hi"), nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, "unauthorized", decodeProblem(t, rec).Code)

	e.do(http.MethodGet, "/api/v1/me", "dave", nil) // creates the account
	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|dave'`)
	rec = e.save("dave", e.content("hi"), nil)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "suspended", decodeProblem(t, rec).Code)
	assert.Equal(t, 1, e.objects.count(), "nothing was stored")
}

func TestSaveValidation(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	area := e.src.AreaIDs[0].String()
	long := strings.Repeat("x", 2001)
	hugeButFits := strings.Repeat("blah ", 300)

	tests := []struct {
		name       string
		body       map[string]any
		wantStatus int
		wantCode   string
		wantArea   *int
	}{
		{name: "no such panel", body: map[string]any{"source_id": "nOsUcH00"}, wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "panel id with the wrong shape", body: map[string]any{"source_id": "x"}, wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "idempotency key not a uuid", body: map[string]any{"idempotency_key": "nope"}, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "version 0", body: map[string]any{"content": map[string]any{"version": 0, "areas": []map[string]any{{"area_id": area, "text": "a"}}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_version"},
		{name: "version 3", body: map[string]any{"content": map[string]any{"version": 3, "areas": []map[string]any{{"area_id": area, "text": "a"}}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_version"},
		{name: "area missing", body: map[string]any{"content": map[string]any{"version": 2, "areas": []any{}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_areas"},
		{name: "area unknown", body: map[string]any{"content": map[string]any{"version": 2, "areas": []map[string]any{{"area_id": uuid.NewString(), "text": "a"}}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_areas"},
		{name: "area not a uuid", body: map[string]any{"content": map[string]any{"version": 2, "areas": []map[string]any{{"area_id": "x", "text": "a"}}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_areas"},
		{name: "area twice", body: map[string]any{"content": map[string]any{"version": 2, "areas": []map[string]any{{"area_id": area, "text": "a"}, {"area_id": area, "text": "b"}}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_areas"},
		{name: "extra area", body: map[string]any{"content": map[string]any{"version": 2, "areas": []map[string]any{{"area_id": area, "text": "a"}, {"area_id": uuid.NewString(), "text": "b"}}, "added": []any{}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_areas"},
		{name: "text too long", body: map[string]any{"content": e.content(long)}, wantStatus: http.StatusUnprocessableEntity, wantCode: "text_too_long"},
		{name: "added text too long", body: map[string]any{"content": e.content("a", bubble(long))}, wantStatus: http.StatusUnprocessableEntity, wantCode: "text_too_long"},
		{name: "text with NUL", body: map[string]any{"content": e.content("a\x00b")}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_text"},
		{name: "added text with NUL", body: map[string]any{"content": e.content("a", bubble("x\x00"))}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_text"},
		{name: "added kind unknown", body: map[string]any{"content": e.content("a", map[string]any{"kind": "star", "box": []float64{0.5, 0.5, 0.9, 0.9}, "style": "balloon", "text": ""})}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_added"},
		{name: "added box too small", body: map[string]any{"content": e.content("a", map[string]any{"kind": "box", "box": []float64{0.5, 0.5, 0.51, 0.51}, "style": "blend", "text": ""})}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_added"},
		{name: "added box outside", body: map[string]any{"content": e.content("a", map[string]any{"kind": "box", "box": []float64{0.5, 0.5, 1.5, 0.9}, "style": "blend", "text": ""})}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_added"},
		{name: "added box with three numbers", body: map[string]any{"content": e.content("a", map[string]any{"kind": "box", "box": []float64{0.5, 0.5, 0.9}, "style": "blend", "text": ""})}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_added"},
		{name: "too many added", body: map[string]any{"content": e.content("a", bubble(""), bubble(""), bubble(""), bubble(""), bubble(""), bubble(""), bubble(""), bubble(""), bubble(""))}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_added"},
		{name: "version 1 has no added", body: map[string]any{"content": map[string]any{"version": 1, "areas": []map[string]any{{"area_id": area, "text": "a"}}, "added": []map[string]any{bubble("")}}}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_added"},
		{name: "all blank", body: map[string]any{"content": e.content("  \n ")}, wantStatus: http.StatusUnprocessableEntity, wantCode: "empty"},
		{name: "parent not a meme", body: map[string]any{"content": e.content("a"), "parent_id": "nOsUcH00"}, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_parent"},
		{name: "text does not fit", body: map[string]any{"content": e.content(hugeButFits)}, wantStatus: http.StatusUnprocessableEntity, wantCode: "text_overflow", wantArea: ptr(0)},
		{name: "added text does not fit", body: map[string]any{"content": e.content("ok", map[string]any{"kind": "oval", "box": []float64{0.6, 0.6, 0.66, 0.68}, "style": "balloon", "text": hugeButFits})}, wantStatus: http.StatusUnprocessableEntity, wantCode: "text_overflow", wantArea: ptr(1)},
	}
	for _, tt := range tests {
		// Not parallel: one user has one save at a time.
		t.Run(tt.name, func(t *testing.T) {
			body := map[string]any{"source_id": e.src.ShortID, "content": e.content("a"), "idempotency_key": uuid.NewString()}
			for k, v := range tt.body {
				body[k] = v
			}
			rec := e.do(http.MethodPost, "/api/v1/memes", "alice", body)

			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			p := decodeProblem(t, rec)
			assert.Equal(t, tt.wantCode, p.Code)
			assert.Equal(t, tt.wantArea, p.Area)
		})
	}
	var n int
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT count(*) FROM memes WHERE author_id IS NOT NULL AND seed_ref IS NULL`).Scan(&n))
	assert.Zero(t, n, "a refused save stores no meme")
	assert.Equal(t, 1, e.objects.count(), "and no image")
}

func ptr[T any](v T) *T { return &v }

func TestSaveShowsThePageAndImage(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	rec := e.do(http.MethodPut, "/api/v1/me/handle", "alice", `{"handle":"maker"}`)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = e.save("alice", e.content("HELLO WORLD", bubble("me too")), nil)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	d := decodeDetail(t, rec)
	assert.Regexp(t, `^[A-Za-z0-9_-]{8}$`, d.ID)
	assert.True(t, d.Mine)
	assert.False(t, d.Featured, "a saved meme is not in Funnies")
	assert.Equal(t, "published", d.Status)
	assert.Nil(t, d.HiddenReason)
	assert.Nil(t, d.ParentID)
	require.NotNil(t, d.Author.Handle)
	assert.Equal(t, "maker", *d.Author.Handle)
	assert.Equal(t, e.src.ShortID, d.Source.ID)
	assert.Equal(t, "HELLO WORLD", d.Content.Areas[0].Text)
	require.Len(t, d.Content.Added, 1)
	assert.Equal(t, "me too", d.Content.Added[0].Text)
	assert.Equal(t, 400, d.Width)
	assert.Equal(t, 300, d.Height)
	assert.WithinDuration(t, time.Now(), d.CreatedAt, time.Minute)

	// The stored PNG is what the renderer draws for that content.
	rec = e.do(http.MethodGet, d.Image, "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
	got, err := png.Decode(rec.Body)
	require.NoError(t, err)
	src, err := png.Decode(bytes.NewReader(e.objects.data["originals/panel.png"]))
	require.NoError(t, err)
	want, err := render.Render(src, render.Spec{
		SourceID: e.src.ShortID,
		Areas:    []render.Area{{Seed: [2]float64{0.3, 0.25}, Tolerance: 8, Text: "HELLO WORLD"}},
		Added:    []render.Added{{Kind: "oval", Box: [4]float64{0.5, 0.5, 0.9, 0.9}, Style: "balloon", Text: "me too"}},
	})
	require.NoError(t, err)
	gotRGBA := image.NewRGBA(got.Bounds())
	for y := range got.Bounds().Dy() {
		for x := range got.Bounds().Dx() {
			gotRGBA.Set(x, y, got.At(x, y))
		}
	}
	assert.Equal(t, want.Rendered.Pix, gotRGBA.Pix, "the server renders with render.Render and the source's short ID")

	// Anyone with the link reads it.
	rec = e.do(http.MethodGet, "/api/v1/memes/"+d.ID, "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	anon := decodeDetail(t, rec)
	assert.False(t, anon.Mine)
	assert.Nil(t, anon.HiddenReason)
	rec = e.do(http.MethodGet, "/api/v1/memes/"+d.ID, "bob", nil)
	assert.False(t, decodeDetail(t, rec).Mine)
	rec = e.do(http.MethodGet, "/api/v1/memes/"+d.ID, "alice", nil)
	assert.True(t, decodeDetail(t, rec).Mine)

	// The feed is Funnies: a saved meme is not in it.
	rec = e.do(http.MethodGet, "/api/v1/memes", "", nil)
	var list server.MemeList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	assert.Empty(t, list.Items)

	// A version that is not the current one is gone.
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+d.ID+"/image?v=000000000000", "", nil).Code)
}

func TestSaveIsIdempotent(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	body := map[string]any{"source_id": e.src.ShortID, "content": e.content("one"), "idempotency_key": uuid.NewString()}

	first := e.do(http.MethodPost, "/api/v1/memes", "alice", body)
	require.Equal(t, http.StatusCreated, first.Code)
	objects := e.objects.count()

	again := e.do(http.MethodPost, "/api/v1/memes", "alice", body)
	require.Equal(t, http.StatusOK, again.Code, "the same key returns the first meme")
	assert.Equal(t, decodeDetail(t, first).ID, decodeDetail(t, again).ID)
	assert.Equal(t, objects, e.objects.count())

	// Even when the retry could not be saved now: the key answers first.
	e.sql(t, `UPDATE sources SET status = 'withdrawn'`)
	assert.Equal(t, http.StatusOK, e.do(http.MethodPost, "/api/v1/memes", "alice", body).Code)

	// Another user's key is their own.
	other := e.do(http.MethodPost, "/api/v1/memes", "bob", body)
	assert.Equal(t, http.StatusNotFound, other.Code, "and the panel is gone for a new save")
}

func TestSaveQuotaIsRefusedBeforeRendering(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	rec := e.do(http.MethodGet, "/api/v1/me", "alice", nil)
	var me server.Me
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
	e.sql(t, `INSERT INTO meme_saves (author_id) SELECT $1 FROM generate_series(1, $2::int)`, me.ID, memes.SaveQuota)
	objects := e.objects.count()

	rec = e.save("alice", e.content("one"), nil)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "save_quota", decodeProblem(t, rec).Code)
	assert.Equal(t, objects, e.objects.count())

	// 24 hours on, the saves have left the window.
	e.offset.Store(int64(25 * time.Hour))
	assert.Equal(t, http.StatusCreated, e.save("alice", e.content("two"), nil).Code)
}

func TestSaveInFlightAndBusy(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{renderBudget: 1})
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	e.objects.onGet = func(key string) {
		if key == "originals/panel.png" {
			once.Do(func() {
				close(entered)
				<-release
			})
		}
	}

	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- e.save("alice", e.content("slow"), nil) }()
	<-entered

	rec := e.save("alice", e.content("again"), nil)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "save_in_flight", decodeProblem(t, rec).Code)

	rec = e.save("bob", e.content("me too"), nil)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "busy", decodeProblem(t, rec).Code)
	assert.Equal(t, "2", rec.Header().Get("Retry-After"))

	close(release)
	require.Equal(t, http.StatusCreated, (<-first).Code)

	// The slots are free again.
	assert.Equal(t, http.StatusCreated, e.save("alice", e.content("after"), nil).Code)
	assert.Equal(t, http.StatusCreated, e.save("bob", e.content("after"), nil).Code)
}

func TestRemixParent(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	parent := e.saved(t, "alice", "original")

	rec := e.save("bob", e.content("remix"), map[string]any{"parent_id": parent.ID})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	child := decodeDetail(t, rec)
	require.NotNil(t, child.ParentID)
	assert.Equal(t, parent.ID, *child.ParentID)

	e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, parent.ID)
	rec = e.save("bob", e.content("remix"), map[string]any{"parent_id": parent.ID})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "bad_parent", decodeProblem(t, rec).Code, "a meme the user may not view cannot be remixed")
	rec = e.save("alice", e.content("my own"), map[string]any{"parent_id": parent.ID})
	assert.Equal(t, http.StatusCreated, rec.Code, "its author still may")

	rec = e.do(http.MethodGet, "/api/v1/memes/"+child.ID, "bob", nil)
	assert.Nil(t, decodeDetail(t, rec).ParentID, "a parent that is not published is not shown")
}

func TestHiddenMemeVisibility(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.offset.Store(int64(25 * time.Hour))
	m := e.saved(t, "alice", "reported")
	e.do(http.MethodGet, "/api/v1/me", "bob", nil)

	rec := e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "moderator", `{"reason":"spam"}`)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	rec = e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	d := decodeDetail(t, rec)
	assert.Equal(t, "hidden", d.Status)
	require.NotNil(t, d.HiddenReason)
	assert.Equal(t, "reports", *d.HiddenReason)
	assert.True(t, d.Mine)

	for _, token := range []string{"", "bob"} {
		rec = e.do(http.MethodGet, "/api/v1/memes/"+m.ID, token, nil)
		assert.Equal(t, http.StatusNotFound, rec.Code, "token %q", token)
	}
	for _, token := range []string{"", "bob", "alice"} {
		rec = e.do(http.MethodGet, m.Image, token, nil)
		assert.Equal(t, http.StatusNotFound, rec.Code, "the image is 404 to everyone, token %q", token)
	}

	rec = e.do(http.MethodGet, "/api/v1/me/memes", "alice", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var mine server.MemeDetailList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &mine))
	require.Len(t, mine.Items, 1)
	assert.Equal(t, "hidden", mine.Items[0].Status)
	require.NotNil(t, mine.Items[0].HiddenReason)

	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodGet, "/api/v1/me/memes", "", nil).Code)
}

func TestMyMemesPages(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	var ids []string
	for i := range 3 {
		ids = append(ids, e.saved(t, "alice", fmt.Sprintf("meme %d", i)).ID)
	}
	e.saved(t, "bob", "not alice's")

	var got []string
	cursor := ""
	for {
		path := "/api/v1/me/memes?limit=2"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		rec := e.do(http.MethodGet, path, "alice", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		var page server.MemeDetailList
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
		for _, m := range page.Items {
			got = append(got, m.ID)
			assert.True(t, m.Mine)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	assert.Equal(t, []string{ids[2], ids[1], ids[0]}, got)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/me/memes?cursor=%25%25", "alice", nil).Code)
}

func TestDeleteMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "to delete")
	other := e.saved(t, "alice", "to delete")
	var key, otherKey string
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, m.ID).Scan(&key))
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, other.ID).Scan(&otherKey))
	assert.NotEqual(t, key, otherKey, "two identical saves get an image each")
	assert.True(t, e.objects.has(key))
	// A width made earlier goes with the image.
	rec := e.do(http.MethodGet, m.Image+"&w=480", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, e.objects.has(strings.TrimSuffix(key, ".png")+"-w480.jpg"))

	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodDelete, "/api/v1/memes/"+m.ID, "", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, "/api/v1/memes/"+m.ID, "bob", nil).Code, "not the author's")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, "/api/v1/memes/nOsUcH00", "alice", nil).Code)

	assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+m.ID, "alice", nil).Code)
	assert.False(t, e.objects.has(key))
	assert.False(t, e.objects.has(strings.TrimSuffix(key, ".png")+"-w480.jpg"))
	assert.True(t, e.objects.has(otherKey), "the other meme keeps its image")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, m.Image, "", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil).Code)
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, other.Image, "", nil).Code)
}

func TestSuspendedUserCanDeleteTheirMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "dave", "mine")
	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|dave'`)

	rec := e.save("dave", e.content("again"), nil)
	require.Equal(t, http.StatusForbidden, rec.Code, "a suspended user cannot save")
	assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+m.ID, "dave", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil).Code)
}

func TestDeleteAccountDeletesMemesImagesAndReports(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.offset.Store(int64(25 * time.Hour))
	a := e.saved(t, "alice", "alice's")
	b := e.saved(t, "bob", "bob's")
	var aliceKey string
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, a.ID).Scan(&aliceKey))
	require.Equal(t, http.StatusOK, e.do(http.MethodGet, a.Image+"&w=960", "", nil).Code)
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+b.ID+"/reports", "alice", `{"reason":"spam"}`).Code)
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+a.ID+"/reports", "bob", `{"reason":"spam"}`).Code)

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/me", "alice", nil).Code)

	assert.False(t, e.objects.has(aliceKey), "the image goes")
	assert.False(t, e.objects.has(strings.TrimSuffix(aliceKey, ".png")+"-w960.jpg"), "and its widths")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+a.ID, "", nil).Code)
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, "/api/v1/memes/"+b.ID, "", nil).Code)
	var reports int
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT count(*) FROM reports`).Scan(&reports))
	assert.Zero(t, reports, "reports by the user and about their memes go")
}

func TestReportMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "reportable")
	path := "/api/v1/memes/" + m.ID + "/reports"
	for _, token := range []string{"bob", "carol"} {
		e.do(http.MethodGet, "/api/v1/me", token, nil)
	}

	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodPost, path, "", `{"reason":"spam"}`).Code)

	// New accounts are refused, by the repo's clock.
	rec := e.do(http.MethodPost, path, "bob", `{"reason":"spam"}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "account_too_new", decodeProblem(t, rec).Code)

	e.offset.Store(int64(25 * time.Hour))
	tests := []struct {
		name       string
		token      string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "reported", token: "bob", path: path, body: `{"reason":"hateful"}`, wantStatus: http.StatusNoContent},
		{name: "a second report", token: "bob", path: path, body: `{"reason":"spam"}`, wantStatus: http.StatusConflict, wantCode: "already_reported"},
		{name: "own meme", token: "alice", path: path, body: `{"reason":"spam"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "own_meme"},
		{name: "other without a note", token: "carol", path: path, body: `{"reason":"other"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "note_required"},
		{name: "other with a blank note", token: "carol", path: path, body: `{"reason":"other","note":"  "}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "note_required"},
		{name: "note too long", token: "carol", path: path, body: fmt.Sprintf(`{"reason":"spam","note":%q}`, strings.Repeat("x", 501)), wantStatus: http.StatusUnprocessableEntity, wantCode: "note_too_long"},
		{name: "note with NUL", token: "carol", path: path, body: `{"reason":"other","note":"bad\u0000note"}`, wantStatus: http.StatusUnprocessableEntity, wantCode: "bad_note"},
		{name: "unknown reason", token: "carol", path: path, body: `{"reason":"boring"}`, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "no body", token: "carol", path: path, body: ``, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "no such meme", token: "carol", path: "/api/v1/memes/nOsUcH00/reports", body: `{"reason":"spam"}`, wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "other with a note", token: "carol", path: path, body: `{"reason":"other","note":"nope"}`, wantStatus: http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.do(http.MethodPost, tt.path, tt.token, tt.body)
			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			if tt.wantCode != "" {
				assert.Equal(t, tt.wantCode, decodeProblem(t, rec).Code)
			}
		})
	}
	// Weight 1 + 1 so far; the moderator's 3 hides it.
	assert.Equal(t, "published", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil)).Status)
	assert.Equal(t, http.StatusNoContent, e.do(http.MethodPost, path, "moderator", `{"reason":"sexual"}`).Code)
	assert.Equal(t, "hidden", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil)).Status)
}

func TestMemeImageWidths(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.objects.data["renders/seed/wide.png"] = widePNG(t)
	short, err := e.repo.UpsertSeed(context.Background(), memes.Seed{
		Ref: "wide", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "renders/seed/wide.png", Width: 1000, Height: 500,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "wide"}}},
	})
	require.NoError(t, err)
	d := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+short, "", nil))
	assert.True(t, d.Featured, "a seed meme is in Funnies")
	assert.Equal(t, "yoububl", *d.Author.Handle)

	tests := []struct {
		query    string
		wantW    int
		wantH    int
		wantCode int
	}{
		{query: "&w=480", wantW: 480, wantH: 240},
		{query: "&w=960", wantW: 960, wantH: 480},
		{query: "&w=1200", wantW: 1000, wantH: 500},
		{query: "&w=100", wantCode: http.StatusBadRequest},
		{query: "&w=abc", wantCode: http.StatusBadRequest},
		{query: "", wantCode: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run("w"+tt.query, func(t *testing.T) {
			rec := e.do(http.MethodGet, d.Image+tt.query, "", nil)
			if tt.wantW == 0 {
				assert.Equal(t, tt.wantCode, rec.Code)
				return
			}
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
			assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
			img, err := jpeg.Decode(rec.Body)
			require.NoError(t, err)
			assert.Equal(t, image.Pt(tt.wantW, tt.wantH), img.Bounds().Size())
		})
	}
	assert.True(t, e.objects.has("renders/seed/wide-w480.jpg"), "the width is stored beside the PNG")
	before := e.objects.getCount("renders/seed/wide.png")
	e.do(http.MethodGet, d.Image+"&w=480", "", nil)
	assert.Equal(t, before, e.objects.getCount("renders/seed/wide.png"), "the second request reads the stored width")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+short+"/image?v=000000000000&w=480", "", nil).Code)
}

func TestSharePage(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.do(http.MethodPut, "/api/v1/me/handle", "alice", `{"handle":"maker"}`)
	m := e.saved(t, "alice", `<script>alert("x")</script> & "q" 'z'`)

	get := func(path string) (*httptest.ResponseRecorder, string) {
		rec := e.do(http.MethodGet, path, "", nil)
		return rec, rec.Body.String()
	}

	rec, body := get("/m/" + m.ID)
	require.Equal(t, http.StatusOK, rec.Code, body)
	assert.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"), "browsers and CDNs revalidate")
	assert.Equal(t, "default-src 'self'", rec.Header().Get("Content-Security-Policy"), "the web app's security headers pass through")
	assert.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
	assert.Empty(t, rec.Header().Get("Server"), "and only those")

	assert.NotContains(t, body, `<script>alert`, "text is escaped")
	assert.Contains(t, body, `&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; &amp; &#34;q&#34; &#39;z&#39;`)
	assert.Equal(t, 1, strings.Count(body, "<title>"), "the page's own title is replaced")
	assert.Contains(t, body, `<title>Meme by @maker · yoububl</title>`)
	assert.Equal(t, 1, strings.Count(body, `name="description"`), "and its description")
	assert.NotContains(t, body, "the site")
	assert.Contains(t, body, `<meta name="robots" content="noindex">`, "a meme that is not featured is not indexed")
	assert.Contains(t, body, `<meta property="og:type" content="website">`)
	assert.Contains(t, body, `<meta property="og:title" content="Meme by @maker · yoububl">`)
	assert.Contains(t, body, `<meta property="og:url" content="`+publicURL+`/m/`+m.ID+`">`)
	assert.Regexp(t, `<meta property="og:image" content="https://yoububl\.test/api/v1/memes/`+m.ID+`/image\?v=[0-9a-f]{12}&amp;w=1200">`, body)
	assert.Contains(t, body, `<meta property="og:image:width" content="400">`)
	assert.Contains(t, body, `<meta property="og:image:height" content="300">`)
	assert.Contains(t, body, `og:image:alt`)
	assert.Contains(t, body, `<meta name="twitter:card" content="summary_large_image">`)
	assert.Contains(t, body, `<div id="root">`, "the web app's page is the body")
	assert.Less(t, strings.Index(body, "og:title"), strings.Index(body, "</head>"))

	t.Run("featured memes are indexed", func(t *testing.T) {
		e.sql(t, `UPDATE memes SET featured_at = now() WHERE short_id = $1`, m.ID)
		_, body := get("/m/" + m.ID)
		assert.NotContains(t, body, "noindex")
	})

	t.Run("no text falls back to the credit", func(t *testing.T) {
		rec := e.save("bob", e.content("", bubble("")), nil)
		require.Equal(t, http.StatusCreated, rec.Code)
		_, body := get("/m/" + decodeDetail(t, rec).ID)
		assert.Contains(t, body, `<meta name="description" content="Mutt and Jeff, Bud Fisher">`)
		assert.Contains(t, body, `<title>A meme · yoububl</title>`, "an author with no handle")
	})

	t.Run("the description is cut at 200 characters", func(t *testing.T) {
		rec := e.save("bob", e.content("short"), nil)
		require.Equal(t, http.StatusCreated, rec.Code)
		id := decodeDetail(t, rec).ID
		e.sql(t, `UPDATE memes SET content = jsonb_set(content, '{areas,0,text}', to_jsonb(repeat('ab ', 100))) WHERE short_id = $1`, id)
		_, body := get("/m/" + id)
		_, after, _ := strings.Cut(body, `<meta name="description" content="`)
		desc, _, _ := strings.Cut(after, `"`)
		assert.Len(t, []rune(desc), 200)
	})

	notFound := []struct {
		name string
		path string
		prep func()
	}{
		{name: "unknown", path: "/m/nOsUcH00"},
		{name: "not an id", path: "/m/x"},
		{name: "hidden", path: "/m/" + m.ID, prep: func() { e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, m.ID) }},
		{name: "removed", path: "/m/" + m.ID, prep: func() { e.sql(t, `UPDATE memes SET status = 'removed' WHERE short_id = $1`, m.ID) }},
	}
	for _, tt := range notFound {
		t.Run("404 "+tt.name, func(t *testing.T) {
			if tt.prep != nil {
				tt.prep()
			}
			rec, body := get(tt.path)
			require.Equal(t, http.StatusNotFound, rec.Code)
			assert.Contains(t, body, `<title>Not found · yoububl</title>`)
			assert.Contains(t, body, `content="noindex"`)
			assert.NotContains(t, body, "og:image")
			assert.NotContains(t, body, "maker")
			assert.Contains(t, body, `<div id="root">`, "the app renders its own not found")
			assert.Equal(t, "default-src 'self'", rec.Header().Get("Content-Security-Policy"))
			assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"), "browsers and CDNs revalidate")
		})
	}

	t.Run("HEAD", func(t *testing.T) {
		other := e.saved(t, "bob", "head")
		rec := e.do(http.MethodHead, "/m/"+other.ID, "", nil)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, rec.Body.String())
	})
}

func TestSharePageRevalidatesTheIndex(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "cached")
	get := func() *httptest.ResponseRecorder { return e.do(http.MethodGet, "/m/"+m.ID, "", nil) }

	rec := get()
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `/assets/app-1.js`)
	assert.Equal(t, int32(1), e.webFull.Load())

	for range 3 {
		assert.Contains(t, get().Body.String(), `/assets/app-1.js`)
	}
	assert.Equal(t, int32(4), e.webHits.Load(), "the web app is asked on every request")
	assert.Equal(t, int32(1), e.webFull.Load(), "and answers 304 while nothing changed, so the copy is reused")

	// A deploy: the next request already shows the new build's assets.
	next := indexWith("app-2")
	e.index.Store(&next)
	rec = get()
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `/assets/app-2.js`)
	assert.NotContains(t, rec.Body.String(), `/assets/app-1.js`)
	assert.Contains(t, rec.Body.String(), "og:image", "with the meme's tags")
	assert.Equal(t, int32(2), e.webFull.Load())

	e.webDown.Store(true)
	rec = get()
	assert.Equal(t, http.StatusOK, rec.Code, "the last good copy serves while the web app is down")
	assert.Contains(t, rec.Body.String(), `/assets/app-2.js`)
	assert.Contains(t, rec.Body.String(), "og:image")
}

func TestSharePageWithoutIndex(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.webDown.Store(true)
	rec := e.do(http.MethodGet, "/m/nOsUcH00", "", nil)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
}

func TestSharePageNeedsPublicURL(t *testing.T) {
	t.Parallel()
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)
	_, err = server.New(server.Deps{Log: log, WebOrigin: "http://web:8080"})
	require.Error(t, err)
}

func TestPreparedPanelIsCached(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	panel := e.objects.data["originals/panel.png"]
	delete(e.objects.data, "originals/panel.png")

	rec := e.save("alice", e.content("no panel yet"), nil)
	require.Equal(t, http.StatusInternalServerError, rec.Code, "a panel the bucket lacks is a server error")
	assert.Equal(t, "internal_error", decodeProblem(t, rec).Code)

	e.objects.data["originals/panel.png"] = panel
	require.Equal(t, http.StatusCreated, e.save("alice", e.content("one"), nil).Code, "a failed load is not cached")
	reads := e.objects.getCount("originals/panel.png")
	require.Equal(t, http.StatusCreated, e.save("bob", e.content("two"), nil).Code)
	assert.Equal(t, reads, e.objects.getCount("originals/panel.png"), "the cleared panel is reused")
}

func TestSharePagePreloadsTheImage(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.objects.data["renders/seed/wide.png"] = widePNG(t)
	wide, err := e.repo.UpsertSeed(context.Background(), memes.Seed{
		Ref: "wide", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "renders/seed/wide.png", Width: 1000, Height: 500,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "wide"}}},
	})
	require.NoError(t, err)
	narrow := e.saved(t, "alice", "narrow")
	v := func(id string) string {
		d := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+id, "", nil))
		_, version, _ := strings.Cut(d.Image, "?v=")
		return version
	}

	tests := []struct {
		name string
		id   string
		want string
	}{
		{
			name: "a wide meme lists each width, the last capped at the image's own",
			id:   wide,
			want: fmt.Sprintf(`imagesrcset="/api/v1/memes/%[1]s/image?v=%[2]s&amp;w=480 480w, /api/v1/memes/%[1]s/image?v=%[2]s&amp;w=960 960w, /api/v1/memes/%[1]s/image?v=%[2]s&amp;w=1200 1000w"`, wide, v(wide)),
		},
		{
			name: "a narrow meme lists its own width once",
			id:   narrow.ID,
			want: fmt.Sprintf(`imagesrcset="/api/v1/memes/%[1]s/image?v=%[2]s&amp;w=480 400w"`, narrow.ID, v(narrow.ID)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.do(http.MethodGet, "/m/"+tt.id, "", nil)
			require.Equal(t, http.StatusOK, rec.Code)
			body := rec.Body.String()
			assert.Equal(t, 1, strings.Count(body, `<link rel="preload"`))
			assert.Contains(t, body, `<link rel="preload" as="image" fetchpriority="high" `+tt.want+` imagesizes="(min-width: 752px) 720px, calc(100vw - 32px)">`)
			assert.Less(t, strings.Index(body, "rel=\"preload\""), strings.Index(body, "</head>"))
		})
	}

	t.Run("not for a meme that is not there", func(t *testing.T) {
		rec := e.do(http.MethodGet, "/m/nOsUcH00", "", nil)
		require.Equal(t, http.StatusNotFound, rec.Code)
		assert.NotContains(t, rec.Body.String(), "preload")
	})
}

func TestNarrowPanelWidthIsItsOwn(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "narrow")
	// The panel is 400 wide: w=480 is a JPEG at 400, not upscaled.
	rec := e.do(http.MethodGet, m.Image+"&w=480", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	img, err := jpeg.Decode(rec.Body)
	require.NoError(t, err)
	assert.Equal(t, image.Pt(400, 300), img.Bounds().Size())
}

func TestResizedImageIsRemovedWhenTheMemeIsDeletedMeanwhile(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.objects.data["renders/seed/wide.png"] = widePNG(t)
	short, err := e.repo.UpsertSeed(context.Background(), memes.Seed{
		Ref: "wide", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "renders/seed/wide.png", Width: 1000, Height: 500,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "wide"}}},
	})
	require.NoError(t, err)
	image := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+short, "", nil)).Image

	// The meme goes while its PNG is being read for the resize.
	e.objects.onGet = func(key string) {
		if key == "renders/seed/wide.png" {
			e.sql(t, `DELETE FROM memes WHERE short_id = $1`, short)
		}
	}
	rec := e.do(http.MethodGet, image+"&w=480", "", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.False(t, e.objects.has("renders/seed/wide-w480.jpg"), "no resized copy is left behind")
}

func TestEveryRenderHasItsOwnObject(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	body := map[string]any{"source_id": e.src.ShortID, "content": e.content("same"), "idempotency_key": uuid.NewString()}
	imageKey := func(id string) string {
		var key string
		require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, id).Scan(&key))
		return key
	}

	first := decodeDetail(t, e.do(http.MethodPost, "/api/v1/memes", "alice", body))
	firstKey := imageKey(first.ID)
	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+first.ID, "alice", nil).Code)

	// The same content under the same key, after the delete: a new meme with
	// an object of its own, which the first delete's cleanup cannot touch.
	rec := e.do(http.MethodPost, "/api/v1/memes", "alice", body)
	require.Equal(t, http.StatusCreated, rec.Code)
	second := decodeDetail(t, rec)
	assert.NotEqual(t, first.ID, second.ID)
	secondKey := imageKey(second.ID)
	assert.NotEqual(t, firstKey, secondKey)
	assert.False(t, e.objects.has(firstKey))
	assert.True(t, e.objects.has(secondKey))
	// The cleanup of the first meme, run late, leaves the second's image.
	require.NoError(t, e.objects.Delete(context.Background(), firstKey))
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, second.Image, "", nil).Code)
}

func TestLosingDuplicateRemovesItsObject(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	var me server.Me
	require.NoError(t, json.Unmarshal(e.do(http.MethodGet, "/api/v1/me", "alice", nil).Body.Bytes(), &me))
	author := uuid.MustParse(me.ID)
	key := uuid.New()
	body := map[string]any{"source_id": e.src.ShortID, "content": e.content("race"), "idempotency_key": key.String()}

	// The request is rendering when a duplicate with its key commits.
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	e.objects.onGet = func(k string) {
		if k == "originals/panel.png" {
			once.Do(func() {
				close(entered)
				<-release
			})
		}
	}
	slow := make(chan *httptest.ResponseRecorder, 1)
	go func() { slow <- e.do(http.MethodPost, "/api/v1/memes", "alice", body) }()
	<-entered
	winner, created, err := e.repo.Create(context.Background(), memes.NewMeme{
		AuthorID: author, SourceID: e.src.ID, IdempotencyKey: key, RenderVersion: render.Version,
		ImageKey: "renders/memes/winner.png", Width: 400, Height: 300,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "race"}}},
	})
	require.NoError(t, err)
	require.True(t, created)
	e.objects.data["renders/memes/winner.png"] = []byte("winner")
	before := e.objects.count()
	close(release)

	rec := <-slow
	require.Equal(t, http.StatusOK, rec.Code, "the loser answers with the winner's meme")
	assert.Equal(t, winner.ShortID, decodeDetail(t, rec).ID)
	assert.Equal(t, before, e.objects.count(), "the object it rendered is gone")
	assert.True(t, e.objects.has("renders/memes/winner.png"))
}

func TestAccountDeletedDuringRenderLeavesNoObject(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.do(http.MethodGet, "/api/v1/me", "alice", nil)
	before := e.objects.count()
	var once sync.Once
	e.objects.onGet = func(key string) {
		if key == "originals/panel.png" {
			once.Do(func() { e.sql(t, `DELETE FROM users WHERE subject = 'email|alice'`) })
		}
	}

	rec := e.save("alice", e.content("gone"), nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code, "the account is gone")
	assert.Equal(t, before, e.objects.count(), "the render is not left in the bucket")
}

// gateResizes blocks every read of a seed PNG until a token arrives on
// release, and records how many are blocked at once.
type gateResizes struct {
	active, peak atomic.Int32
	release      chan struct{}
}

func (g *gateResizes) hook(key string) {
	if !strings.HasPrefix(key, "renders/seed/") || !strings.HasSuffix(key, ".png") {
		return
	}
	n := g.active.Add(1)
	for {
		p := g.peak.Load()
		if n <= p || g.peak.CompareAndSwap(p, n) {
			break
		}
	}
	<-g.release
	g.active.Add(-1)
}

func TestResizesAreLimited(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	g := &gateResizes{release: make(chan struct{})}
	images := make([]string, 3)
	for i := range images {
		key := fmt.Sprintf("renders/seed/img%d.png", i)
		e.objects.data[key] = widePNG(t)
		short, err := e.repo.UpsertSeed(context.Background(), memes.Seed{
			Ref: fmt.Sprintf("img%d", i), SourceID: e.src.ID, RenderVersion: "v", ImageKey: key, Width: 1000, Height: 500,
			Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "x"}}},
		})
		require.NoError(t, err)
		images[i] = decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+short, "", nil)).Image
	}
	e.objects.onGet = g.hook

	codes := make(chan int, len(images))
	for _, img := range images {
		go func() { codes <- e.do(http.MethodGet, img+"&w=480", "", nil).Code }()
	}
	require.Eventually(t, func() bool { return g.active.Load() == resizeBudgetForTest }, 10*time.Second, time.Millisecond)
	// All three requests are in; the third has looked for its width and is
	// waiting for a slot, not reading its PNG.
	require.Eventually(t, func() bool {
		n := 0
		for i := range images {
			n += e.objects.getCount(fmt.Sprintf("renders/seed/img%d-w480.jpg", i))
		}
		return n == len(images)
	}, 10*time.Second, time.Millisecond)
	assert.Equal(t, int32(resizeBudgetForTest), g.active.Load())

	close(g.release)
	for range images {
		assert.Equal(t, http.StatusOK, <-codes)
	}
	assert.Equal(t, int32(resizeBudgetForTest), g.peak.Load(), "no more than two resizes ran at once")
}

const resizeBudgetForTest = 2

func TestLeakingAreaRefusesText(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	// A balloon seeded on open paper: the fill runs out of any balloon.
	leaky, err := sources.New(e.pool).UpsertSeed(context.Background(), sources.Seed{
		Ref: "leaky", Title: "Leaky", Width: 400, Height: 300,
		Keys:  sources.Keys{Original: "originals/panel.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.3, 0.25}, Tolerance: 8}, {Seed: &[2]float64{0.9, 0.9}, Tolerance: 8}},
	})
	require.NoError(t, err)
	content := func(first, second string) map[string]any {
		return map[string]any{"version": 2, "added": []any{}, "areas": []map[string]any{
			{"area_id": leaky.AreaIDs[0].String(), "text": first},
			{"area_id": leaky.AreaIDs[1].String(), "text": second},
		}}
	}
	post := func(c map[string]any) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/memes", "alice",
			map[string]any{"source_id": leaky.ShortID, "content": c, "idempotency_key": uuid.NewString()})
	}
	before := e.objects.count()

	rec := post(content("fine", "text in the leak"))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	p := decodeProblem(t, rec)
	assert.Equal(t, "area_unusable", p.Code)
	assert.Equal(t, ptr(1), p.Area)
	assert.Equal(t, before, e.objects.count(), "nothing is stored")

	rec = post(content("fine", "   "))
	assert.Equal(t, http.StatusCreated, rec.Code, "a leaking area with no text is no problem")
}

func TestAvailableTellsAWithdrawnPanelFromAHiddenMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "mine")
	assert.True(t, m.Available)
	assert.True(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil)).Available)

	e.sql(t, `UPDATE sources SET status = 'withdrawn'`)

	d := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	assert.Equal(t, "published", d.Status, "the author still reads it")
	assert.False(t, d.Available, "but no one else can open it")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, m.Image, "alice", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/m/"+m.ID, "alice", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "bob", nil).Code)

	var mine server.MemeDetailList
	require.NoError(t, json.Unmarshal(e.do(http.MethodGet, "/api/v1/me/memes", "alice", nil).Body.Bytes(), &mine))
	require.Len(t, mine.Items, 1)
	assert.False(t, mine.Items[0].Available)

	e.sql(t, `UPDATE sources SET status = 'approved'`)
	e.sql(t, `UPDATE memes SET status = 'hidden'`)
	d = decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	assert.False(t, d.Available, "a hidden meme is not available either")
}

// midSave runs hook before the first RecentSaves of a request.
type midSave struct {
	server.MemeStore
	once sync.Once
	hook func()
}

func (s *midSave) RecentSaves(ctx context.Context, author uuid.UUID) (int, error) {
	s.once.Do(s.hook)
	return s.MemeStore.RecentSaves(ctx, author)
}

func TestEarlyQuotaRefusalReturnsASaveThatLanded(t *testing.T) {
	t.Parallel()
	var env *saveEnv
	var author uuid.UUID
	key := uuid.New()
	var winner memes.Detail
	wrap := &midSave{}
	wrap.hook = func() {
		// Between this request's first look at the key and its quota check,
		// another request with the key commits and spends the last of the quota.
		ctx := context.Background()
		_, err := env.pool.Exec(ctx, `INSERT INTO meme_saves (author_id) SELECT $1 FROM generate_series(1, $2::int)`, author, memes.SaveQuota-1)
		require.NoError(t, err)
		winner, _, err = env.repo.Create(ctx, memes.NewMeme{
			AuthorID: author, SourceID: env.src.ID, IdempotencyKey: key, RenderVersion: render.Version,
			ImageKey: "renders/memes/winner.png", Width: 400, Height: 300,
			Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: env.src.AreaIDs[0], Text: "first"}}},
		})
		require.NoError(t, err)
	}
	env = newSaveEnv(t, saveOptions{wrapMemes: func(r *memes.Repo) server.MemeStore { wrap.MemeStore = r; return wrap }})
	var me server.Me
	require.NoError(t, json.Unmarshal(env.do(http.MethodGet, "/api/v1/me", "alice", nil).Body.Bytes(), &me))
	author = uuid.MustParse(me.ID)

	rec := env.do(http.MethodPost, "/api/v1/memes", "alice",
		map[string]any{"source_id": env.src.ShortID, "content": env.content("first"), "idempotency_key": key.String()})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, winner.ShortID, decodeDetail(t, rec).ID, "the meme the key already made, not a quota refusal")

	// Another key is refused as before.
	rec = env.save("alice", env.content("second"), nil)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "save_quota", decodeProblem(t, rec).Code)
}

// failsReadBack saves the meme, then fails as a read-back of it would: with
// a database error, after the commit.
type failsReadBack struct{ server.MemeStore }

func (f failsReadBack) Create(ctx context.Context, n memes.NewMeme) (memes.Detail, bool, error) {
	if _, _, err := f.MemeStore.Create(ctx, n); err != nil {
		return memes.Detail{}, false, err
	}
	return memes.Detail{}, true, fmt.Errorf("%w: %w", memes.ErrCommitted, &pgconn.PgError{Code: "57014", Message: "canceling statement due to statement timeout"})
}

func TestFailedReadBackAfterCommitKeepsTheImage(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{wrapMemes: func(r *memes.Repo) server.MemeStore { return failsReadBack{r} }})
	before := e.objects.count()

	rec := e.save("alice", e.content("saved anyway"), nil)
	require.Equal(t, http.StatusInternalServerError, rec.Code)

	var key string
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE author_id IS NOT NULL AND seed_ref IS NULL`).Scan(&key))
	assert.True(t, e.objects.has(key), "the committed meme still has its image")
	assert.Equal(t, before+1, e.objects.count())
}

func TestAnswersThatDependOnTheCallerAreNotCached(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	rec := e.save("alice", e.content("mine"), nil)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	m := decodeDetail(t, rec)

	for _, token := range []string{"", "alice", "bob"} {
		rec := e.do(http.MethodGet, "/api/v1/memes/"+m.ID, token, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "200 for token %q", token)
	}
	rec = e.do(http.MethodGet, "/api/v1/memes/nOsUcH00", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "and the 404")
	e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, m.ID)
	rec = e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "bob", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "a hidden meme's 404 too")

	rec = e.do(http.MethodGet, "/api/v1/me/memes", "alice", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

	// Funnies carries the caller's likes, so it is not cached either.
	rec = e.do(http.MethodGet, "/api/v1/memes", "", nil)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
}
