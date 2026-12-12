package apispec_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/apispec"
)

type pong struct {
	Name  string  `json:"name" required:"true"`
	Count int     `json:"count" required:"true"`
	Note  *string `json:"note,omitempty"`
}

func sample() apispec.Spec {
	return apispec.Spec{Ops: []apispec.Op{
		apispec.Get(apispec.Op{ID: "zeta", Method: http.MethodGet, Path: "/z", Summary: "Z"},
			http.StatusOK, func(context.Context) (pong, error) { return pong{Name: "z", Count: 2}, nil }),
		apispec.Get(apispec.Op{ID: "alpha", Method: http.MethodGet, Path: "/a", Summary: "A", Returns: "Nothing."},
			http.StatusNoContent, func(context.Context) (apispec.NoContent, error) { return apispec.NoContent{}, nil }),
		apispec.Get(apispec.Op{ID: "fail", Method: http.MethodGet, Path: "/f", Summary: "F"},
			http.StatusOK, func(context.Context) (pong, error) { return pong{}, errors.New("nope") }),
	}}
}

func TestMount(t *testing.T) {
	t.Parallel()

	r := chi.NewRouter()
	var failed error
	require.NoError(t, apispec.Mount(r, sample(), apispec.MountOptions{
		WriteError: func(w http.ResponseWriter, _ *http.Request, err error) {
			failed = err
			w.WriteHeader(http.StatusTeapot)
		},
	}))

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantType   string
		wantBody   string
	}{
		{name: "json body", path: "/z", wantStatus: http.StatusOK, wantType: "application/json", wantBody: `{"name":"z","count":2}` + "\n"},
		{name: "no content", path: "/a", wantStatus: http.StatusNoContent},
		{name: "handler error goes to WriteError", path: "/f", wantStatus: http.StatusTeapot},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, tt.path, http.NoBody))

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantType, rec.Header().Get("Content-Type"))
			assert.Equal(t, tt.wantBody, rec.Body.String())
		})
	}
	require.EqualError(t, failed, "nope")
}

func TestMountRefusesUnboundOperation(t *testing.T) {
	t.Parallel()

	err := apispec.Mount(chi.NewRouter(), apispec.Spec{Ops: []apispec.Op{{ID: "x", Method: http.MethodGet, Path: "/x"}}}, apispec.MountOptions{})
	assert.ErrorContains(t, err, "has no binding")
}

func TestYAMLDeterministicAndSorted(t *testing.T) {
	t.Parallel()

	info := apispec.DocInfo{Title: "t", Version: "1"}
	first, err := sample().YAML(info)
	require.NoError(t, err)
	second, err := sample().YAML(info)
	require.NoError(t, err)
	assert.Equal(t, string(first), string(second))

	doc := string(first)
	assert.Contains(t, doc, "openapi: 3.1.0")
	assert.Less(t, strings.Index(doc, "  /a:"), strings.Index(doc, "  /z:"), "paths are sorted")
	assert.Contains(t, doc, "operationId: zeta")
	assert.NotContains(t, doc, "null", "an omitted pointer field is not nullable")
	assert.NotContains(t, doc, "e+", "whole numbers are not written with an exponent")
}

type greeting struct {
	Name string `json:"name" required:"true"`
}

func bodySpec() apispec.Spec {
	return apispec.Spec{Ops: []apispec.Op{
		apispec.Body(apispec.Op{ID: "greet", Method: http.MethodPut, Path: "/g", Summary: "G", Bearer: true},
			http.StatusOK, func(_ context.Context, b greeting) (greeting, error) { return greeting{Name: "hi " + b.Name}, nil }),
		apispec.Get(apispec.Op{ID: "open", Method: http.MethodGet, Path: "/o", Summary: "O"},
			http.StatusNoContent, func(context.Context) (apispec.NoContent, error) { return apispec.NoContent{}, nil }),
	}}
}

func TestBody(t *testing.T) {
	t.Parallel()

	r := chi.NewRouter()
	var failed error
	require.NoError(t, apispec.Mount(r, bodySpec(), apispec.MountOptions{
		WriteError: func(w http.ResponseWriter, _ *http.Request, err error) {
			failed = err
			w.WriteHeader(http.StatusBadRequest)
		},
	}))

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{name: "decoded", body: `{"name":"x"}`, wantStatus: http.StatusOK, wantBody: `{"name":"hi x"}` + "\n"},
		{name: "unknown fields ignored", body: `{"name":"x","extra":1}`, wantStatus: http.StatusOK, wantBody: `{"name":"hi x"}` + "\n"},
		{name: "empty", body: ``, wantStatus: http.StatusBadRequest},
		{name: "not json", body: `nope`, wantStatus: http.StatusBadRequest},
		{name: "trailing value", body: `{"name":"x"} {"name":"y"}`, wantStatus: http.StatusBadRequest},
		{name: "trailing garbage", body: `{"name":"x"}garbage`, wantStatus: http.StatusBadRequest},
		{name: "trailing newline ok", body: "{\"name\":\"x\"}\n", wantStatus: http.StatusOK, wantBody: `{"name":"hi x"}` + "\n"},
		{name: "wrong type", body: `{"name":5}`, wantStatus: http.StatusBadRequest},
		{name: "too large", body: `{"name":"` + strings.Repeat("a", 2<<20) + `"}`, wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failed = nil
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/g", io.NopCloser(strings.NewReader(tt.body))))

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, rec.Body.String())
			if tt.wantStatus == http.StatusBadRequest {
				var be *apispec.BindError
				require.ErrorAs(t, failed, &be)
				assert.Equal(t, apispec.BodyParam, be.Param)
			}
		})
	}
}

func TestYAMLBodyAndBearer(t *testing.T) {
	t.Parallel()

	doc, err := bodySpec().YAML(apispec.DocInfo{Title: "t", Version: "1"})
	require.NoError(t, err)
	got := string(doc)

	assert.Contains(t, got, "securitySchemes:")
	assert.Contains(t, got, "bearerAuth:")
	assert.Contains(t, got, "scheme: bearer")
	assert.Equal(t, 1, strings.Count(got, "- bearerAuth: []"), "only the operation that takes the token lists it")
	assert.Contains(t, got, "requestBody:")
	assert.Contains(t, got, "required: true", "a body is required")
}

type maybeNew struct {
	Name  string `json:"name" required:"true"`
	again bool
}

func (m maybeNew) ResponseStatus() int {
	if m.again {
		return http.StatusOK
	}
	return 0
}

type itemPath struct {
	ID string `path:"id"`
}

func TestStatusProviderAndPathBody(t *testing.T) {
	t.Parallel()

	r := chi.NewRouter()
	require.NoError(t, apispec.Mount(r, apispec.Spec{Ops: []apispec.Op{
		apispec.PathBody(apispec.Op{ID: "put", Method: http.MethodPost, Path: "/items/{id}", Summary: "P"},
			http.StatusCreated, func(_ context.Context, p itemPath, b greeting) (maybeNew, error) {
				return maybeNew{Name: p.ID + ":" + b.Name, again: b.Name == "again"}, nil
			}),
	}}, apispec.MountOptions{}))

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string
	}{
		{name: "the operation's status", body: `{"name":"x"}`, wantStatus: http.StatusCreated, wantBody: `{"name":"7:x"}` + "\n"},
		{name: "the result's own status", body: `{"name":"again"}`, wantStatus: http.StatusOK, wantBody: `{"name":"7:again"}` + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/items/7", strings.NewReader(tt.body)))

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantBody, rec.Body.String())
		})
	}
}

func TestOperationCacheControlOnSuccessAndError(t *testing.T) {
	t.Parallel()

	r := chi.NewRouter()
	require.NoError(t, apispec.Mount(r, apispec.Spec{Ops: []apispec.Op{
		apispec.Get(apispec.Op{ID: "ok", Method: http.MethodGet, Path: "/ok", Summary: "O", CacheControl: "no-store"},
			http.StatusOK, func(context.Context) (pong, error) { return pong{}, nil }),
		apispec.Get(apispec.Op{ID: "bad", Method: http.MethodGet, Path: "/bad", Summary: "B", CacheControl: "no-store"},
			http.StatusOK, func(context.Context) (pong, error) { return pong{}, errors.New("nope") }),
		apispec.Get(apispec.Op{ID: "plain", Method: http.MethodGet, Path: "/plain", Summary: "P"},
			http.StatusOK, func(context.Context) (pong, error) { return pong{}, nil }),
	}}, apispec.MountOptions{WriteError: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) }}))

	for path, want := range map[string]string{"/ok": "no-store", "/bad": "no-store", "/plain": ""} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody))
		assert.Equal(t, want, rec.Header().Get("Cache-Control"), path)
	}
}

func TestAnonymousBearerListsNoTokenAsAnAlternative(t *testing.T) {
	t.Parallel()

	spec := apispec.Spec{Ops: []apispec.Op{
		apispec.Body(apispec.Op{ID: "open", Method: http.MethodPut, Path: "/open", Summary: "O", Bearer: true, Anonymous: true},
			http.StatusOK, func(_ context.Context, b greeting) (greeting, error) { return b, nil }),
	}}
	doc, err := spec.YAML(apispec.DocInfo{Title: "t", Version: "1"})
	require.NoError(t, err)
	got := string(doc)
	assert.Contains(t, got, "security:\n        - {}\n        - bearerAuth: []", "no token first, then the bearer token")
}
