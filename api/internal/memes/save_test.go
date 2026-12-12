package memes_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/testdb"
	"github.com/jarrodb/yoububl/api/internal/users"
)

type env struct {
	pool  *pgxpool.Pool
	users *users.Repo
	src   sources.Seeded
	n     atomic.Int64
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t).Pool
	src, err := sources.New(pool).UpsertSeed(context.Background(), sources.Seed{
		Ref: "panel", Title: "Mutt and Jeff", Artist: "Bud Fisher", Width: 400, Height: 300,
		Keys:  sources.Keys{Original: "originals/seed/panel.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.5, 0.2}, Tolerance: 8}},
	})
	require.NoError(t, err)
	return &env{pool: pool, users: users.New(pool), src: src}
}

func (e *env) user(t *testing.T, role string) users.User {
	t.Helper()
	u, err := e.users.Resolve(t.Context(), "https://auth.test/", fmt.Sprintf("sub-%d", e.n.Add(1)), role)
	require.NoError(t, err)
	return u
}

// meme is a NewMeme with its own image key and idempotency key.
func (e *env) meme(author uuid.UUID) memes.NewMeme {
	k := uuid.New()
	return memes.NewMeme{
		AuthorID: author, SourceID: e.src.ID, IdempotencyKey: k, RenderVersion: "v", Width: 400, Height: 300,
		ImageKey: "renders/memes/" + author.String() + "/" + k.String() + ".png",
		Content: memes.Content{Version: memes.ContentVersion, Areas: []memes.AreaText{
			{AreaID: e.src.AreaIDs[0], Text: "hello"},
		}},
	}
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}

// afterAccountAge is a clock far enough ahead that every account is old
// enough to report.
func afterAccountAge() time.Time { return time.Now().Add(memes.MinReporterAge + time.Hour) }

func TestCreateAndDetail(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	author := e.user(t, "user")
	_, err := e.users.SetHandle(ctx, author.ID, "maker")
	require.NoError(t, err)

	parentNew := e.meme(author.ID)
	parent, created, err := repo.Create(ctx, parentNew)
	require.NoError(t, err)
	require.True(t, created)
	assert.Equal(t, memes.StatusPublished, parent.Status)
	assert.Nil(t, parent.FeaturedAt, "a saved meme is not in Funnies")
	assert.Equal(t, "maker", *parent.AuthorHandle)
	assert.Equal(t, "hello", parent.Content.Areas[0].Text)
	assert.Equal(t, "Bud Fisher", parent.Source.Artist)
	assert.Nil(t, parent.ParentShortID)

	child := e.meme(author.ID)
	child.ParentID = &parent.ID
	got, _, err := repo.Create(ctx, child)
	require.NoError(t, err)
	require.NotNil(t, got.ParentShortID)
	assert.Equal(t, parent.ShortID, *got.ParentShortID)

	missing := e.meme(author.ID)
	gone := uuid.New()
	missing.ParentID = &gone
	_, _, err = repo.Create(ctx, missing)
	require.ErrorIs(t, err, memes.ErrBadParent)

	// A parent that is no longer published is shown as one to its author, who
	// may still see it, and to no one else.
	e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, parent.ID)
	got, err = repo.GetDetail(ctx, got.ShortID, &author.ID)
	require.NoError(t, err)
	require.NotNil(t, got.ParentShortID)
	assert.Equal(t, parent.ShortID, *got.ParentShortID)
	stranger := e.user(t, "user")
	got, err = repo.GetDetail(ctx, got.ShortID, &stranger.ID)
	require.NoError(t, err)
	assert.Nil(t, got.ParentShortID)
}

func TestParentIsNamedOnlyToThoseWhoMaySeeIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	parentAuthor, child := e.user(t, "user"), e.user(t, "user")
	otherSrc, err := sources.New(e.pool).UpsertSeed(ctx, sources.Seed{
		Ref: "other", Title: "Other", Width: 400, Height: 300, Keys: sources.Keys{Original: "o.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.5, 0.5}, Tolerance: 8}},
	})
	require.NoError(t, err)
	pn := e.meme(parentAuthor.ID)
	pn.SourceID = otherSrc.ID
	pn.Content.Areas[0].AreaID = otherSrc.AreaIDs[0]
	parent, _, err := repo.Create(ctx, pn)
	require.NoError(t, err)
	cn := e.meme(child.ID)
	cn.ParentID = &parent.ID
	kid, _, err := repo.Create(ctx, cn)
	require.NoError(t, err)

	run := func(sql string, args ...any) {
		_, err := e.pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	parentOf := func() *string {
		d, err := repo.GetDetail(ctx, kid.ShortID, &child.ID)
		require.NoError(t, err)
		return d.ParentShortID
	}
	require.NotNil(t, parentOf(), "a parent anyone may see is named")

	tests := []struct {
		name   string
		break_ string
	}{
		{name: "its panel is withdrawn", break_: `UPDATE sources SET status = 'withdrawn' WHERE id = $1`},
		{name: "its panel was taken down", break_: `UPDATE sources SET status = 'taken_down' WHERE id = $1`},
		{name: "it has no image", break_: `UPDATE memes SET image_key = NULL WHERE source_id = $1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run(`UPDATE sources SET status = 'approved' WHERE id = $1`, otherSrc.ID)
			run(`UPDATE memes SET image_key = 'p.png' WHERE id = $1`, parent.ID)
			require.NotNil(t, parentOf())
			run(tt.break_, otherSrc.ID)
			assert.Nil(t, parentOf(), "the child's reader is not the parent's author")
			d, err := repo.GetDetail(ctx, kid.ShortID, &parentAuthor.ID)
			require.NoError(t, err)
			require.NotNil(t, d.ParentShortID, "the parent's author may still see their own meme")
		})
	}
}

func TestIdempotentCreate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	a, b := e.user(t, "user"), e.user(t, "user")

	n := e.meme(a.ID)
	first, created, err := repo.Create(ctx, n)
	require.NoError(t, err)
	require.True(t, created)
	again, created, err := repo.Create(ctx, n)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.ShortID, again.ShortID)

	byKey, err := repo.GetByIdempotencyKey(ctx, a.ID, n.IdempotencyKey)
	require.NoError(t, err)
	assert.Equal(t, first.ShortID, byKey.ShortID)
	_, err = repo.GetByIdempotencyKey(ctx, b.ID, n.IdempotencyKey)
	require.ErrorIs(t, err, memes.ErrNotFound, "another user's key is another key")

	other := e.meme(b.ID)
	other.IdempotencyKey = n.IdempotencyKey
	second, created, err := repo.Create(ctx, other)
	require.NoError(t, err)
	assert.True(t, created)
	assert.NotEqual(t, first.ShortID, second.ShortID)

	// The same key sent together makes one meme.
	var wg sync.WaitGroup
	k := e.meme(a.ID)
	ids := make([]string, 8)
	for i := range ids {
		wg.Go(func() {
			d, _, err := repo.Create(ctx, k)
			assert.NoError(t, err)
			ids[i] = d.ShortID
		})
	}
	wg.Wait()
	for _, id := range ids {
		assert.Equal(t, ids[0], id)
	}
	var count int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE idempotency_key = $1 AND author_id = $2`, k.IdempotencyKey, a.ID).Scan(&count))
	assert.Equal(t, 1, count)
}

func TestSaveQuota(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	now := time.Now()
	clock := now
	repo := memes.New(e.pool).WithClock(func() time.Time { return clock })
	author := e.user(t, "user")

	// Saves 25 hours ago are out of the window; SaveQuota-5 inside it leave
	// room for exactly 5.
	e.exec(t, `INSERT INTO meme_saves (author_id, created_at) SELECT $1, $2 FROM generate_series(1, 50)`,
		author.ID, now.Add(-25*time.Hour))
	e.exec(t, `INSERT INTO meme_saves (author_id, created_at) SELECT $1, $2 FROM generate_series(1, $3::int)`,
		author.ID, now.Add(-time.Hour), memes.SaveQuota-5)
	used, err := repo.RecentSaves(ctx, author.ID)
	require.NoError(t, err)
	assert.Equal(t, memes.SaveQuota-5, used)

	var ok, refused atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			_, _, err := repo.Create(ctx, e.meme(author.ID))
			switch {
			case err == nil:
				ok.Add(1)
			case assert.ErrorIs(t, err, memes.ErrQuota):
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(5), ok.Load(), "the quota holds under concurrent saves")
	assert.Equal(t, int32(19), refused.Load())
	used, err = repo.RecentSaves(ctx, author.ID)
	require.NoError(t, err)
	assert.Equal(t, memes.SaveQuota, used)

	// The window rolls: 23.5 hours on, the 195 saved an hour before the
	// start have left it and the 5 saved at the start have not.
	clock = now.Add(23*time.Hour + 30*time.Minute)
	used, err = repo.RecentSaves(ctx, author.ID)
	require.NoError(t, err)
	assert.Equal(t, 5, used)
	_, _, err = repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	other := e.user(t, "user")
	_, _, err = repo.Create(ctx, e.meme(other.ID))
	require.NoError(t, err, "the quota is per user")
}

func TestReports(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.user(t, "user")
	r1, r2, r3 := e.user(t, "user"), e.user(t, "user"), e.user(t, "user")
	mod := e.user(t, "moderator")

	report := func(short string, u users.User, reason, note string) error {
		return repo.AddReport(ctx, memes.Report{
			MemeShortID: short, ReporterID: u.ID, Moderator: u.Role != users.RoleUser, Reason: reason, Note: note,
		})
	}
	status := func(short string) (string, *string) {
		d, err := repo.GetDetail(ctx, short, &author.ID)
		require.NoError(t, err)
		return d.Status, d.HiddenReason
	}

	t.Run("three users hide a meme", func(t *testing.T) {
		m, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		require.NoError(t, report(m.ShortID, r1, "spam", ""))
		require.NoError(t, report(m.ShortID, r2, "other", "  not funny  "))
		s, _ := status(m.ShortID)
		assert.Equal(t, memes.StatusPublished, s, "two reports are not enough")

		require.ErrorIs(t, report(m.ShortID, r1, "hateful", ""), memes.ErrAlreadyReported)
		s, _ = status(m.ShortID)
		assert.Equal(t, memes.StatusPublished, s, "a repeat adds no weight")

		require.NoError(t, report(m.ShortID, r3, "sexual", ""))
		s, reason := status(m.ShortID)
		assert.Equal(t, memes.StatusHidden, s)
		require.NotNil(t, reason)
		assert.Equal(t, memes.HiddenByReports, *reason)

		_, err = repo.GetDetail(ctx, m.ShortID, &r1.ID)
		require.ErrorIs(t, err, memes.ErrNotFound, "a hidden meme is 404 to others")
		_, err = repo.GetDetail(ctx, m.ShortID, nil)
		require.ErrorIs(t, err, memes.ErrNotFound)
		_, err = repo.Get(ctx, m.ShortID)
		require.ErrorIs(t, err, memes.ErrNotFound, "and its image")
		require.ErrorIs(t, report(m.ShortID, mod, "spam", ""), memes.ErrNotFound, "it cannot be reported again")

		var note *string
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT note FROM reports WHERE reporter_id = $1`, r2.ID).Scan(&note))
		require.NotNil(t, note)
		assert.Equal(t, "not funny", *note, "notes are trimmed")
	})

	t.Run("a moderator hides at once", func(t *testing.T) {
		m, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		require.NoError(t, report(m.ShortID, mod, "harassment", ""))
		s, _ := status(m.ShortID)
		assert.Equal(t, memes.StatusHidden, s)
	})

	t.Run("reports arriving together all count", func(t *testing.T) {
		m, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		var wg sync.WaitGroup
		for _, u := range []users.User{r1, r2, r3} {
			wg.Go(func() { assert.NoError(t, report(m.ShortID, u, "spam", "")) })
		}
		wg.Wait()
		s, _ := status(m.ShortID)
		assert.Equal(t, memes.StatusHidden, s)
	})

	t.Run("refusals", func(t *testing.T) {
		m, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		tests := []struct {
			name     string
			reporter users.User
			short    string
			reason   string
			note     string
			want     error
		}{
			{name: "own meme", reporter: author, short: m.ShortID, reason: "spam", want: memes.ErrOwnMeme},
			{name: "no such meme", reporter: r1, short: "nOsUcH00", reason: "spam", want: memes.ErrNotFound},
			{name: "other needs a note", reporter: r1, short: m.ShortID, reason: "other", want: memes.ErrBadReport},
			{name: "a blank note is no note", reporter: r1, short: m.ShortID, reason: "other", note: "   ", want: memes.ErrBadReport},
			{name: "note too long", reporter: r1, short: m.ShortID, reason: "spam", note: strings.Repeat("é", memes.MaxNote+1), want: memes.ErrBadReport},
			{name: "unknown reason", reporter: r1, short: m.ShortID, reason: "boring", want: memes.ErrBadReport},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				require.ErrorIs(t, report(tt.short, tt.reporter, tt.reason, tt.note), tt.want)
			})
		}
		var n int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports WHERE meme_id = $1`, m.ID).Scan(&n))
		assert.Zero(t, n, "a refused report leaves no row")
	})
}

func TestReportAccountAge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	author := e.user(t, "user")
	reporter := e.user(t, "user")
	m, _, err := memes.New(e.pool).Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	tests := []struct {
		name string
		at   time.Duration
		want error
	}{
		{name: "just signed up", at: 0, want: memes.ErrAccountTooNew},
		{name: "23 hours", at: 23 * time.Hour, want: memes.ErrAccountTooNew},
		{name: "24 hours", at: 24 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := memes.New(e.pool).WithClock(func() time.Time { return reporter.CreatedAt.Add(tt.at) })
			err := repo.AddReport(ctx, memes.Report{MemeShortID: m.ShortID, ReporterID: reporter.ID, Reason: "spam"})
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestDeleteMemeAndAccount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author, other := e.user(t, "user"), e.user(t, "user")

	a, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	b, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	require.NoError(t, repo.AddReport(ctx, memes.Report{MemeShortID: a.ShortID, ReporterID: other.ID, Reason: "spam"}))

	_, err = repo.Delete(ctx, a.ShortID, other.ID)
	require.ErrorIs(t, err, memes.ErrNotFound, "only the author deletes")
	key, err := repo.Delete(ctx, a.ShortID, author.ID)
	require.NoError(t, err)
	assert.Equal(t, a.ImageKey, key, "the deleted meme's own image")
	_, err = repo.GetDetail(ctx, a.ShortID, &author.ID)
	require.ErrorIs(t, err, memes.ErrNotFound)
	var reports int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports`).Scan(&reports))
	assert.Zero(t, reports, "the meme's reports go with it")

	keys, err := repo.ImageKeys(ctx, author.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{b.ImageKey}, keys)
	key, err = repo.Delete(ctx, b.ShortID, author.ID)
	require.NoError(t, err)
	assert.Equal(t, b.ImageKey, key)

	// A hidden meme can still be deleted by its author.
	c, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	e.exec(t, `UPDATE memes SET status = 'removed' WHERE id = $1`, c.ID)
	_, err = repo.Delete(ctx, c.ShortID, author.ID)
	require.NoError(t, err)

	t.Run("account deletion cascades", func(t *testing.T) {
		m, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		mine, _, err := repo.Create(ctx, e.meme(other.ID))
		require.NoError(t, err)
		require.NoError(t, repo.AddReport(ctx, memes.Report{MemeShortID: m.ShortID, ReporterID: other.ID, Reason: "spam"}))
		require.NoError(t, repo.AddReport(ctx, memes.Report{MemeShortID: mine.ShortID, ReporterID: author.ID, Reason: "spam"}))

		require.NoError(t, e.users.Delete(ctx, other.ID))
		var memeCount, reportCount int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE author_id = $1`, other.ID).Scan(&memeCount))
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports`).Scan(&reportCount))
		assert.Zero(t, memeCount, "the user's memes go")
		assert.Zero(t, reportCount, "the user's reports go, and so do the reports of their memes")
		_, err = repo.GetDetail(ctx, m.ShortID, &author.ID)
		require.NoError(t, err, "other people's memes stay")
	})
}

func TestListMine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	base := time.Now()
	var tick atomic.Int64
	repo := memes.New(e.pool).WithClock(func() time.Time { return base.Add(time.Duration(tick.Add(1)) * time.Second) })
	author, other := e.user(t, "user"), e.user(t, "user")

	var shorts []string
	for range 5 {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		shorts = append(shorts, d.ShortID)
	}
	_, _, err := repo.Create(ctx, e.meme(other.ID))
	require.NoError(t, err)
	e.exec(t, `UPDATE memes SET status = 'hidden', hidden_reason = 'reports' WHERE short_id = $1`, shorts[1])

	var got []string
	cursor := ""
	for {
		page, err := repo.ListMine(ctx, author.ID, cursor, 2)
		require.NoError(t, err)
		for _, d := range page.Items {
			got = append(got, d.ShortID)
			if d.ShortID == shorts[1] {
				assert.Equal(t, memes.StatusHidden, d.Status)
				require.NotNil(t, d.HiddenReason)
			}
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	assert.Equal(t, []string{shorts[4], shorts[3], shorts[2], shorts[1], shorts[0]}, got, "newest first, every status, only the author's")

	_, err = repo.ListMine(ctx, author.ID, "%%%", 2)
	require.ErrorIs(t, err, memes.ErrBadCursor)
}

func TestFunniesAreFeaturedMemes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	author := e.user(t, "user")

	quiet, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	older, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	newer, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	list := func() []string {
		page, err := repo.List(ctx, nil, "", 10)
		require.NoError(t, err)
		var out []string
		for _, m := range page.Items {
			out = append(out, m.ShortID)
		}
		return out
	}
	mix := func() []string {
		page, err := repo.ListMix(ctx, nil, 7, "", 10)
		require.NoError(t, err)
		var out []string
		for _, m := range page.Items {
			out = append(out, m.ShortID)
		}
		return out
	}
	assert.Empty(t, list(), "saved memes are not in Funnies")
	assert.Empty(t, mix())
	_, err = repo.Get(ctx, quiet.ShortID)
	require.NoError(t, err, "but their link works")

	// Featured out of publish order: the feed follows featured_at.
	e.exec(t, `UPDATE memes SET featured_at = now() - interval '2 days' WHERE id = $1`, newer.ID)
	e.exec(t, `UPDATE memes SET featured_at = now() - interval '1 day' WHERE id = $1`, older.ID)
	assert.Equal(t, []string{older.ShortID, newer.ShortID}, list())
	assert.ElementsMatch(t, []string{older.ShortID, newer.ShortID}, mix())

	e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, older.ID)
	assert.Equal(t, []string{newer.ShortID}, list(), "a hidden meme leaves Funnies")
}

func TestSeedReimportKeepsFeaturedAt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	seed := memes.Seed{
		Ref: "m1", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "renders/seed/m1.png", Width: 400, Height: 300,
		Content: memes.Content{Version: memes.ContentVersion, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "one"}}},
	}
	short, err := repo.UpsertSeed(ctx, seed)
	require.NoError(t, err)

	read := func() (featured time.Time, author *uuid.UUID, handle *string) {
		d, err := repo.GetDetail(ctx, short, nil)
		require.NoError(t, err)
		require.NotNil(t, d.FeaturedAt, "a seed meme is featured")
		return *d.FeaturedAt, d.AuthorID, d.AuthorHandle
	}
	first, author, handle := read()
	require.NotNil(t, author)
	require.NotNil(t, handle)
	assert.Equal(t, "yoububl", *handle, "seed memes belong to the system user")

	// A seed from before the author column: no author, no featured_at.
	e.exec(t, `UPDATE memes SET author_id = NULL WHERE short_id = $1`, short)
	seed.Content.Areas[0].Text = "two"
	again, err := repo.UpsertSeed(ctx, seed)
	require.NoError(t, err)
	assert.Equal(t, short, again)
	second, author2, _ := read()
	assert.True(t, first.Equal(second), "a re-import keeps the first featured_at")
	assert.Equal(t, author, author2, "and sets the author to the system user")
}

func TestSeedReimportLeavesAnUnfeaturedMemeUnfeatured(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	mod := e.moderator(ctx, t, "moderator")
	seed := memes.Seed{
		Ref: "m1", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "renders/seed/m1.png", Width: 400, Height: 300,
		Content: memes.Content{Version: memes.ContentVersion, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "one"}}},
	}
	short, err := repo.UpsertSeed(ctx, seed)
	require.NoError(t, err)
	page, err := repo.List(ctx, nil, "", 10)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)

	_, err = repo.UnfeatureMeme(ctx, mod.ID, short, "Not for Funnies.")
	require.NoError(t, err)
	seed.Content.Areas[0].Text = "edited"
	again, err := repo.UpsertSeed(ctx, seed)
	require.NoError(t, err)
	assert.Equal(t, short, again)

	got, err := repo.GetDetail(ctx, short, nil)
	require.NoError(t, err)
	assert.Nil(t, got.FeaturedAt, "a re-import does not put it back in Funnies")
	assert.Equal(t, "edited", got.Content.Areas[0].Text, "though it updates the content")
	page, err = repo.List(ctx, nil, "", 10)
	require.NoError(t, err)
	assert.Empty(t, page.Items)
}

func TestSystemUser(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// The system user cannot be reached by a token: its issuer is not a URL.
	var n int
	require.NoError(t, e.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM users WHERE issuer = 'yoububl' AND subject = 'system' AND handle = 'yoububl'`).Scan(&n))
	assert.Equal(t, 1, n)
}

func TestDeletingMemesFreesNoQuota(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	author := e.user(t, "user")

	e.exec(t, `INSERT INTO meme_saves (author_id) SELECT $1 FROM generate_series(1, $2::int)`, author.ID, memes.SaveQuota-1)
	last, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, _, err = repo.Create(ctx, e.meme(author.ID))
	require.ErrorIs(t, err, memes.ErrQuota)

	_, err = repo.Delete(ctx, last.ShortID, author.ID)
	require.NoError(t, err)
	_, _, err = repo.Create(ctx, e.meme(author.ID))
	require.ErrorIs(t, err, memes.ErrQuota, "the delete freed nothing")

	// A replay of a save counts once.
	n := e.meme(e.user(t, "user").ID)
	_, _, err = repo.Create(ctx, n)
	require.NoError(t, err)
	_, _, err = repo.Create(ctx, n)
	require.NoError(t, err)
	used, err := repo.RecentSaves(ctx, n.AuthorID)
	require.NoError(t, err)
	assert.Equal(t, 1, used)

	// The ledger goes with the account.
	require.NoError(t, e.users.Delete(ctx, author.ID))
	var rows int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM meme_saves WHERE author_id = $1`, author.ID).Scan(&rows))
	assert.Zero(t, rows)
}

func TestDeleteAccountListsEverySaveCommittedBeforeIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	author := e.user(t, "user")
	other := e.user(t, "user")
	first, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, _, err = repo.Create(ctx, e.meme(other.ID))
	require.NoError(t, err)

	// A save in flight holds the author lock. The delete waits for it, so a
	// meme committed meanwhile is in the list of images to remove.
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('memes.author:' || $1::text, 0))`, author.ID.String())
	require.NoError(t, err)

	type result struct {
		keys []string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		keys, err := repo.DeleteAccount(ctx, author.ID)
		done <- result{keys, err}
	}()
	require.Eventually(t, func() bool {
		var waiting int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting))
		return waiting > 0
	}, 10*time.Second, 10*time.Millisecond, "the delete waits on the author lock")
	select {
	case r := <-done:
		t.Fatalf("the delete finished while the lock was held: %v", r)
	default:
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO memes (author_id, source_id, content, render_version, image_key, width, height, status)
		VALUES ($1, $2, '{"version":2,"areas":[]}', 'v', 'late.png', 1, 1, 'published')`, author.ID, e.src.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	r := <-done
	require.NoError(t, r.err)
	assert.ElementsMatch(t, []string{first.ImageKey, "late.png"}, r.keys)
	var n int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE id = $1`, author.ID).Scan(&n))
	assert.Zero(t, n)
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE author_id = $1`, author.ID).Scan(&n))
	assert.Zero(t, n)
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE author_id = $1`, other.ID).Scan(&n))
	assert.Equal(t, 1, n, "another user's memes stay")

	keys, err := repo.DeleteAccount(ctx, author.ID)
	require.NoError(t, err)
	assert.Empty(t, keys, "a user that is gone deletes nothing")
}
