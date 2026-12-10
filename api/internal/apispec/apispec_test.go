package apispec_test

import (
	"context"
	"errors"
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
