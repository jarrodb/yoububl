package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/db"
	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

// execute runs the root command with args and returns its stdout.
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRoot()
	root.SetOut(&out)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

func TestVersion(t *testing.T) {
	out, err := execute(t, "version")
	require.NoError(t, err)
	assert.Equal(t, "yoububl dev (commit none, render "+render.Version+")\n", out)
}

func TestOpenAPI(t *testing.T) {
	want, err := server.OpenAPI()
	require.NoError(t, err)

	t.Run("stdout", func(t *testing.T) {
		out, err := execute(t, "openapi")
		require.NoError(t, err)
		assert.Equal(t, string(want), out)
	})
	t.Run("file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "openapi.yaml")
		out, err := execute(t, "openapi", "-o", path)
		require.NoError(t, err)
		assert.Empty(t, out)
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, string(want), string(got))
	})
}

func TestCommandsNeedDatabaseURL(t *testing.T) {
	t.Setenv("YOUBUBL_DATABASE_URL", "")

	for _, cmd := range []string{"serve", "work", "migrate"} {
		t.Run(cmd, func(t *testing.T) {
			_, err := execute(t, cmd)
			assert.ErrorContains(t, err, "YOUBUBL_DATABASE_URL is required")
		})
	}
}

func TestServeNeedsAuth(t *testing.T) {
	t.Setenv("YOUBUBL_DATABASE_URL", "postgres://unused@localhost/unused")
	t.Setenv("YOUBUBL_AUTH_ISSUER", "")
	t.Setenv("YOUBUBL_AUTH_AUDIENCE", "")

	_, err := execute(t, "serve")
	assert.ErrorContains(t, err, "YOUBUBL_AUTH_ISSUER is required")
	assert.ErrorContains(t, err, "YOUBUBL_AUTH_AUDIENCE is required")
}

func TestServeNeedsShareURLs(t *testing.T) {
	t.Setenv("YOUBUBL_DATABASE_URL", "postgres://unused@localhost/unused")
	t.Setenv("YOUBUBL_AUTH_ISSUER", "https://auth.yoububl.test/")
	t.Setenv("YOUBUBL_AUTH_AUDIENCE", "https://yoububl.test/api")
	t.Setenv("YOUBUBL_WEB_ORIGIN", "")
	t.Setenv("YOUBUBL_PUBLIC_URL", "")
	t.Setenv("YOUBUBL_IMAGE_SIGNING_KEY", "")

	_, err := execute(t, "serve")
	assert.ErrorContains(t, err, "YOUBUBL_WEB_ORIGIN is required")
	assert.ErrorContains(t, err, "YOUBUBL_PUBLIC_URL is required")
	assert.ErrorContains(t, err, "YOUBUBL_IMAGE_SIGNING_KEY is required")
}

func TestBadLogLevel(t *testing.T) {
	t.Setenv("YOUBUBL_LOG_LEVEL", "loud")

	_, err := execute(t, "version")
	assert.ErrorContains(t, err, "loud")
}

func TestMigrate(t *testing.T) {
	url := testdb.NewURL(t, false)
	t.Setenv("YOUBUBL_DATABASE_URL", url)

	_, err := execute(t, "migrate")
	require.NoError(t, err)

	pool, err := db.New(context.Background(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	var citext bool
	require.NoError(t, pool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'citext')`).Scan(&citext))
	assert.True(t, citext)

	_, err = execute(t, "migrate")
	require.NoError(t, err, "a second run applies nothing and succeeds")
}

func TestWorkRefusesAheadDatabase(t *testing.T) {
	url := testdb.NewURL(t, true)
	t.Setenv("YOUBUBL_DATABASE_URL", url)
	t.Setenv("YOUBUBL_AUTH_ISSUER", "https://auth.yoububl.test/")
	t.Setenv("YOUBUBL_AUTH_AUDIENCE", "https://yoububl.test/api")
	t.Setenv("YOUBUBL_WEB_ORIGIN", "http://web:8080")
	t.Setenv("YOUBUBL_PUBLIC_URL", "https://yoububl.test")
	t.Setenv("YOUBUBL_IMAGE_SIGNING_KEY", "dGVzdC1rZXktdGVzdC1rZXktdGVzdC1rZXktdGVzdC1rZXk=")

	pool, err := db.New(context.Background(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	_, err = pool.Exec(context.Background(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, true)`)
	require.NoError(t, err)

	for _, cmd := range []string{"serve", "work"} {
		_, err := execute(t, cmd)
		assert.ErrorContains(t, err, "ahead of this binary", cmd)
	}
}

func TestRunWorkerBlocksUntilCanceled(t *testing.T) {
	t.Parallel()

	logs := make(chan string, 8)
	log, err := logging.NewWriter(writerFunc(func(p []byte) { logs <- string(p) }), "")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runWorker(ctx, log) }()

	assert.Contains(t, <-logs, "worker idle")
	select {
	case err := <-done:
		t.Fatalf("worker returned before cancel: %v", err)
	default:
	}

	cancel()
	require.NoError(t, <-done)
	assert.Contains(t, <-logs, "worker stopped")
}

type writerFunc func([]byte)

func (f writerFunc) Write(p []byte) (int, error) {
	f(p)
	return len(p), nil
}
