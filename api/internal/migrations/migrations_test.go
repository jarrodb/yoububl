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
	assert.Equal(t, 8, n)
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
	assert.Equal(t, 8, n)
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

func TestBoardsMigrationDownRemovesBoardMemes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.NewEmpty(t)
	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only

	p, err := migrations.Provider(sqlDB)
	require.NoError(t, err)
	_, err = p.Up(ctx)
	require.NoError(t, err)

	var src, owner, board string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO sources (status, original_key, width, height, title, rights)
		VALUES ('approved', 'o.png', 1, 1, 't', 'public_domain') RETURNING id`).Scan(&src))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO users (issuer, subject) VALUES ('https://a/', 's') RETURNING id`).Scan(&owner))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO boards (owner_id, name) VALUES ($1, 'b') RETURNING id`, owner).Scan(&board))
	_, err = pool.Exec(ctx, `
		INSERT INTO memes (source_id, author_id, board_id, content, render_version, image_key, width, height, status)
		VALUES ($1, $2, $3, '{}', 'v', 'board.png', 1, 1, 'published'),
		       ($1, $2, NULL, '{}', 'v', 'link.png', 1, 1, 'published')`, src, owner, board)
	require.NoError(t, err)
	var boardMeme string
	require.NoError(t, pool.QueryRow(ctx, `SELECT id FROM memes WHERE image_key = 'board.png'`).Scan(&boardMeme))
	_, err = pool.Exec(ctx, `
		INSERT INTO memes (source_id, author_id, parent_id, content, render_version, image_key, width, height, status)
		VALUES ($1, $2, $3, '{}', 'v', 'remix.png', 1, 1, 'published')`, src, owner, boardMeme)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO reports (meme_id, reporter_id, reason, weight) VALUES ($1, $2, 'spam', 1)`, boardMeme, owner)
	require.NoError(t, err)

	_, err = p.DownTo(ctx, 5)
	require.NoError(t, err)

	var keys []string
	rows, err := pool.Query(ctx, `SELECT image_key FROM memes ORDER BY image_key`)
	require.NoError(t, err)
	for rows.Next() {
		var k string
		require.NoError(t, rows.Scan(&k))
		keys = append(keys, k)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"link.png", "remix.png"}, keys, "the board meme is gone, link memes stay, and so does a remix of it")
	var parent *string
	require.NoError(t, pool.QueryRow(ctx, `SELECT parent_id FROM memes WHERE image_key = 'remix.png'`).Scan(&parent))
	assert.Nil(t, parent)
	var reports int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reports`).Scan(&reports))
	assert.Zero(t, reports)

	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}

func TestModerationMigrationBackfillsAutoHides(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.NewEmpty(t)
	sqlDB := pool.Stdlib()
	defer sqlDB.Close() //nolint:errcheck // adapter only

	p, err := migrations.Provider(sqlDB)
	require.NoError(t, err)
	_, err = p.UpTo(ctx, 7)
	require.NoError(t, err)

	var src, author, reporter string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO sources (status, original_key, width, height, title, rights)
		VALUES ('approved', 'o.png', 1, 1, 't', 'public_domain') RETURNING id`).Scan(&src))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO users (issuer, subject) VALUES ('https://a/', 'author') RETURNING id`).Scan(&author))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO users (issuer, subject) VALUES ('https://a/', 'reporter') RETURNING id`).Scan(&reporter))
	meme := func(key, status string, hiddenReason *string) string {
		var id string
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO memes (source_id, author_id, content, render_version, image_key, width, height, status, hidden_reason, updated_at)
			VALUES ($1, $2, '{}', 'v', $3, 1, 1, $4, $5, '2026-02-03T04:05:06Z') RETURNING id`, src, author, key, status, hiddenReason).Scan(&id))
		return id
	}
	reports := "reports"
	report := func(memeID, status string) {
		_, err := pool.Exec(ctx, `INSERT INTO reports (meme_id, reporter_id, reason, weight, status) VALUES ($1, $2, 'spam', 3, $3)`, memeID, reporter, status)
		require.NoError(t, err)
	}
	hiddenOpen := meme("hidden-open.png", "hidden", &reports)
	report(hiddenOpen, "open")
	// Hidden by reports whose reporters have since deleted their accounts: no
	// report rows are left.
	hiddenNoRows := meme("hidden-no-rows.png", "hidden", &reports)
	// Not hidden by reports: a pruned seed, and a hide with another reason.
	_ = meme("hidden-pruned.png", "hidden", nil)
	other := "something else"
	hiddenOther := meme("hidden-other.png", "hidden", &other)
	report(hiddenOther, "open")
	publishedOpen := meme("published-open.png", "published", nil)
	report(publishedOpen, "open")

	_, err = p.Up(ctx)
	require.NoError(t, err)

	rows, err := pool.Query(ctx, `SELECT meme_id, action, actor_id, reason, created_at = '2026-02-03T04:05:06Z' FROM moderation_actions`)
	require.NoError(t, err)
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var memeID, action string
		var actor *string
		var reason *string
		var dated bool
		require.NoError(t, rows.Scan(&memeID, &action, &actor, &reason, &dated))
		got[memeID] = true
		assert.Equal(t, "auto_hide", action)
		assert.Nil(t, actor, "the system")
		require.NotNil(t, reason)
		assert.Equal(t, "reports", *reason)
		assert.True(t, dated, "dated when it was hidden")
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]bool{hiddenOpen: true, hiddenNoRows: true}, got, "the memes the reports hid, whether or not the reports are still there")

	for _, id := range []string{hiddenOpen, hiddenNoRows} {
		var current bool
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT m.moderation_action_id = ma.id FROM memes m JOIN moderation_actions ma ON ma.meme_id = m.id WHERE m.id = $1`, id).Scan(&current))
		assert.True(t, current, "the backfilled action is the meme's current one, so its author can appeal it")
	}
	var others int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE moderation_action_id IS NOT NULL AND id NOT IN ($1, $2)`, hiddenOpen, hiddenNoRows).Scan(&others))
	assert.Zero(t, others)
}
