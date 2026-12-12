package purge_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/purge"
)

type request struct {
	Path  string
	Auth  string
	Type  string
	Files []string
}

func cloudflareStub(t *testing.T, status func(n int) int) (*httptest.Server, func() []request) {
	t.Helper()
	var mu sync.Mutex
	var got []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Files []string `json:"files"`
		}
		assert.NoError(t, json.Unmarshal(raw, &body))
		mu.Lock()
		got = append(got, request{Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Type: r.Header.Get("Content-Type"), Files: body.Files})
		n := len(got)
		mu.Unlock()
		code := status(n)
		w.WriteHeader(code)
		if code == http.StatusOK {
			_, _ = io.WriteString(w, `{"success":true,"errors":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":false,"errors":[{"code":1000,"message":"nope"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []request {
		mu.Lock()
		defer mu.Unlock()
		return append([]request(nil), got...)
	}
}

func urls(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("https://yoububl.com/m/%d", i)
	}
	return out
}

func TestCloudflareRequestShape(t *testing.T) {
	t.Parallel()
	srv, requests := cloudflareStub(t, func(int) int { return http.StatusOK })
	c := purge.NewCloudflare("zone123", "s3cret", srv.URL, nil)

	require.NoError(t, c.Purge(context.Background(), urls(2)))
	got := requests()
	require.Len(t, got, 1)
	assert.Equal(t, "/zones/zone123/purge_cache", got[0].Path)
	assert.Equal(t, "Bearer s3cret", got[0].Auth)
	assert.Equal(t, "application/json", got[0].Type)
	assert.Equal(t, urls(2), got[0].Files)
}

func TestCloudflareBatches(t *testing.T) {
	t.Parallel()
	srv, requests := cloudflareStub(t, func(int) int { return http.StatusOK })
	c := purge.NewCloudflare("z", "t", srv.URL, nil)

	require.NoError(t, c.Purge(context.Background(), urls(65)))
	got := requests()
	require.Len(t, got, 3)
	assert.Len(t, got[0].Files, 30)
	assert.Len(t, got[1].Files, 30)
	assert.Len(t, got[2].Files, 5)
	var all []string
	for _, r := range got {
		all = append(all, r.Files...)
	}
	assert.Equal(t, urls(65), all)

	require.NoError(t, c.Purge(context.Background(), nil))
	assert.Len(t, requests(), 3, "no URLs, no request")
}

func TestCloudflareFailures(t *testing.T) {
	t.Parallel()
	srv, requests := cloudflareStub(t, func(n int) int {
		if n == 1 {
			return http.StatusForbidden
		}
		return http.StatusOK
	})
	c := purge.NewCloudflare("z", "s3cret", srv.URL, nil)

	err := c.Purge(context.Background(), urls(40))
	require.Error(t, err)
	assert.ErrorContains(t, err, "status 403")
	assert.ErrorContains(t, err, "nope")
	assert.NotContains(t, err.Error(), "s3cret", "the token is not in an error")
	assert.Len(t, requests(), 2, "a failed batch does not keep the rest cached")

	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	require.Error(t, purge.NewCloudflare("z", "t", closed.URL, nil).Purge(context.Background(), urls(1)))
}

func TestLoggingPurgerDoesNothing(t *testing.T) {
	t.Parallel()
	require.NoError(t, purge.Logging{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}.Purge(context.Background(), urls(3)))
}
