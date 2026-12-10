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
	assert.Equal(t, 3, n)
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
	assert.Equal(t, 3, n)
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
