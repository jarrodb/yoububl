package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/migrations"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

type pingFunc func(context.Context) error

func (f pingFunc) Ping(ctx context.Context) error { return f(ctx) }

func newHandler(t *testing.T, pinger server.Pinger) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	log, err := logging.NewWriter(&logs, "")
	require.NoError(t, err)
	h, err := server.New(server.Deps{Log: log, DB: pinger})
	require.NoError(t, err)
	return h, &logs
}

func do(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))
	return rec
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) problem.Problem {
	t.Helper()
	assert.Equal(t, problem.ContentType, rec.Header().Get("Content-Type"))
	var p problem.Problem
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
	return p
}

func TestRoutes(t *testing.T) {
	t.Parallel()

	ok := pingFunc(func(context.Context) error { return nil })
	down := pingFunc(func(context.Context) error { return errors.New("connection refused") })
	boom := pingFunc(func(context.Context) error { panic("boom") })

	tests := []struct {
		name       string
		pinger     server.Pinger
		method     string
		path       string
		wantStatus int
		wantCode   string
	}{
		{name: "healthz", pinger: down, method: http.MethodGet, path: "/healthz", wantStatus: http.StatusNoContent},
		{name: "readyz up", pinger: ok, method: http.MethodGet, path: "/readyz", wantStatus: http.StatusNoContent},
		{name: "readyz down", pinger: down, method: http.MethodGet, path: "/readyz", wantStatus: http.StatusServiceUnavailable, wantCode: "not_ready"},
		{name: "panic is a 500", pinger: boom, method: http.MethodGet, path: "/readyz", wantStatus: http.StatusInternalServerError, wantCode: "internal_error"},
		{name: "unknown path", pinger: ok, method: http.MethodGet, path: "/nope", wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "wrong method", pinger: ok, method: http.MethodPost, path: "/healthz", wantStatus: http.StatusMethodNotAllowed, wantCode: "method_not_allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h, _ := newHandler(t, tt.pinger)
			rec := do(h, tt.method, tt.path)

			assert.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantCode == "" {
				assert.Empty(t, rec.Body.String())
				return
			}
			p := decodeProblem(t, rec)
			assert.Equal(t, tt.wantCode, p.Code)
			assert.Equal(t, tt.wantStatus, p.Status)
			assert.True(t, strings.HasPrefix(p.Instance, "urn:request:"), "instance %q carries the request id", p.Instance)
		})
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()

	h, _ := newHandler(t, pingFunc(func(context.Context) error { return nil }))
	rec := do(h, http.MethodGet, "/api/v1/version")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	var got server.Version
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, server.Version{Version: "dev", Commit: "none", Render: render.Version}, got)
}

func TestRequestLogging(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		path    string
		wantLog bool
	}{
		{name: "probe success is silent", path: "/healthz"},
		{name: "api request is logged", path: "/api/v1/version", wantLog: true},
		{name: "failures are logged even on probes", path: "/nope", wantLog: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h, logs := newHandler(t, pingFunc(func(context.Context) error { return nil }))
			do(h, http.MethodGet, tt.path)

			if !tt.wantLog {
				assert.Empty(t, logs.String())
				return
			}
			var entry map[string]any
			require.NoError(t, json.Unmarshal(logs.Bytes(), &entry))
			assert.Equal(t, "request", entry["msg"])
			assert.Equal(t, tt.path, entry["path"])
			assert.NotEmpty(t, entry["request_id"])
		})
	}
}

func TestServeShutsDownOnCancel(t *testing.T) {
	t.Parallel()

	h, _ := newHandler(t, pingFunc(func(context.Context) error { return nil }))
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, ln, h) }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ln.Addr().String()+"/healthz", http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)

	cancel()
	require.NoError(t, <-done)
}

func TestReadyzPostgres(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Start from an unmigrated database: the migrations run here, so the
	// probe is answered by the schema the binary ships.
	pool := testdb.NewEmpty(t)
	sqlDB := pool.Stdlib()
	_, err := migrations.Up(ctx, sqlDB)
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	var live server.Pinger = pool
	h, _ := newHandler(t, live)
	assert.Equal(t, http.StatusNoContent, do(h, http.MethodGet, "/readyz").Code)

	pool.Close()
	rec := do(h, http.MethodGet, "/readyz")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "not_ready", decodeProblem(t, rec).Code)
}

func TestOpenAPIFileCurrent(t *testing.T) {
	t.Parallel()

	want, err := server.OpenAPI()
	require.NoError(t, err)
	got, err := os.ReadFile("../../openapi.yaml")
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "api/openapi.yaml is stale; run: go run ./cmd/yoububl openapi -o openapi.yaml")
}
