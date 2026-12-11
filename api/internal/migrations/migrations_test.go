package migrations_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/migrations"
	"github.com/jarrodb/yoububl/api/internal/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func TestUpDownUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.NewEmpty(t)
	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only

	citext := func() bool {
		var ok bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'citext')`).Scan(&ok))
		return ok
	}

	n, err := migrations.Up(ctx, sqlDB)
	require.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.True(t, citext())

	n, err = migrations.Up(ctx, sqlDB)
	require.NoError(t, err)
	assert.Zero(t, n, "idempotent")

	p, err := migrations.Provider(sqlDB)
	require.NoError(t, err)
	_, err = p.DownTo(ctx, 0)
	require.NoError(t, err)
	assert.False(t, citext())

	n, err = migrations.Up(ctx, sqlDB)
	require.NoError(t, err)
	assert.Equal(t, 5, n)
}

func TestCheckCurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.New(t)
	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only

	require.NoError(t, migrations.CheckCurrent(ctx, sqlDB))

	_, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, true)`)
	require.NoError(t, err)
	assert.ErrorIs(t, migrations.CheckCurrent(ctx, sqlDB), migrations.ErrDatabaseAhead)
}

func TestSharingMigrationBackfillsSeedMemes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.NewEmpty(t)
	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only

	p, err := migrations.Provider(sqlDB)
	require.NoError(t, err)
	_, err = p.UpTo(ctx, 4)
	require.NoError(t, err)
	var src string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO sources (status, original_key, width, height, title, rights)
		VALUES ('approved', 'o.png', 1, 1, 't', 'public_domain') RETURNING id`).Scan(&src))
	var author string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO users (issuer, subject) VALUES ('https://a/', 's') RETURNING id`).Scan(&author))
	_, err = pool.Exec(ctx, `
		INSERT INTO memes (source_id, content, render_version, image_key, width, height, status, seed_ref, published_at)
		VALUES ($1, '{}', 'v', 'k', 1, 1, 'published', 'seed', '2026-01-02T03:04:05Z'),
		       ($1, '{}', 'v', 'k2', 1, 1, 'published', NULL, '2026-01-02T03:04:05Z')`, src)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO memes (source_id, author_id, content, render_version, image_key, width, height, status, created_at)
		VALUES ($1, $2, '{}', 'v', 'k3', 1, 1, 'published', '2026-01-02T03:04:05Z')`, src, author)
	require.NoError(t, err)

	_, err = p.Up(ctx)
	require.NoError(t, err)

	var handle string
	var featured bool
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT u.handle, m.featured_at = m.published_at FROM memes m JOIN users u ON u.id = m.author_id WHERE m.seed_ref = 'seed'`).
		Scan(&handle, &featured))
	assert.Equal(t, "yoububl", handle, "seed memes belong to the system user")
	assert.True(t, featured, "and are featured from their publish time")
	var other int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE image_key = 'k2' AND (author_id IS NOT NULL OR featured_at IS NOT NULL)`).Scan(&other))
	assert.Zero(t, other)
	var saves int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM meme_saves WHERE author_id = $1 AND created_at = '2026-01-02T03:04:05Z'`, author).Scan(&saves))
	assert.Equal(t, 1, saves, "an existing meme counts as one save, a seed meme as none")
	var ledger int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM meme_saves`).Scan(&ledger))
	assert.Equal(t, 1, ledger)

	_, err = p.DownTo(ctx, 4)
	require.NoError(t, err)
	var users int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE issuer = 'yoububl'`).Scan(&users))
	assert.Zero(t, users, "down removes the system user")
	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}
