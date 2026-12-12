package memes_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
)

func never([]string) bool  { return false }
func always([]string) bool { return true }

// feature puts a meme in Funnies, featured at the given time.
func (e *env) feature(ctx context.Context, t *testing.T, id uuid.UUID, at time.Time) {
	t.Helper()
	_, err := e.pool.Exec(ctx, `UPDATE memes SET featured_at = $2 WHERE id = $1`, id, at)
	require.NoError(t, err)
}

// funniesMeme saves a meme of author and features it.
func (e *env) funniesMeme(ctx context.Context, t *testing.T, repo *memes.Repo, author person, at time.Time) memes.Detail {
	t.Helper()
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	e.feature(ctx, t, d.ID, at)
	return d
}

// like inserts a like made at the time, for ranking tests.
func (e *env) like(ctx context.Context, t *testing.T, user person, meme uuid.UUID, at time.Time) {
	t.Helper()
	_, err := e.pool.Exec(ctx, `INSERT INTO likes (user_id, meme_id, created_at) VALUES ($1, $2, $3)`, user.ID, meme, at)
	require.NoError(t, err)
}

func TestSubmit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author, other := e.person(ctx, t), e.person(ctx, t)
	owner := e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, author)

	save := func(who person) memes.Detail {
		d, _, err := repo.Create(ctx, e.meme(who.ID))
		require.NoError(t, err)
		return d
	}
	submitted := func(status string) memes.Detail {
		d := save(author)
		_, err := e.pool.Exec(ctx, `INSERT INTO submissions (meme_id, submitter_id, status) VALUES ($1, $2, $3)`, d.ID, author.ID, status)
		require.NoError(t, err)
		return d
	}
	hidden := save(author)
	e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, hidden.ID)
	featured := save(author)
	e.feature(ctx, t, featured.ID, time.Now())
	boardMeme := e.boardMeme(t, repo, b, author)
	seed, err := repo.UpsertSeed(ctx, memes.Seed{
		Ref: "seed", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "seed.png", Width: 1, Height: 1,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "seed"}}},
	})
	require.NoError(t, err)
	othersHidden := save(other)
	e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, othersHidden.ID)

	tests := []struct {
		name   string
		user   person
		short  func() string
		filter func([]string) bool
		want   error
	}{
		{name: "a new meme", user: author, short: func() string { return save(author).ShortID }, filter: never},
		{name: "no such meme", user: author, short: func() string { return "nOsUcH00" }, filter: never, want: memes.ErrNotFound},
		{name: "another user's hidden meme", user: author, short: func() string { return othersHidden.ShortID }, filter: never, want: memes.ErrNotFound},
		{name: "another user's meme", user: author, short: func() string { return save(other).ShortID }, filter: never, want: memes.ErrNotAuthor},
		{name: "a seed meme", user: author, short: func() string { return seed }, filter: never, want: memes.ErrNotAuthor},
		{name: "a board meme", user: author, short: func() string { return boardMeme.ShortID }, filter: never, want: memes.ErrBoardMeme},
		{name: "a hidden meme", user: author, short: func() string { return hidden.ShortID }, filter: never, want: memes.ErrNotPublished},
		{name: "a meme already in Funnies", user: author, short: func() string { return featured.ShortID }, filter: never, want: memes.ErrAlreadyFeatured},
		{name: "a pending submission", user: author, short: func() string { return submitted("pending").ShortID }, filter: never, want: memes.ErrAlreadySubmitted},
		{name: "an approved submission", user: author, short: func() string { return submitted("approved").ShortID }, filter: never, want: memes.ErrAlreadySubmitted},
		{name: "a rejected submission", user: author, short: func() string { return submitted("rejected").ShortID }, filter: never, want: memes.ErrSubmissionRejected},
		{name: "wording the filter refuses", user: other, short: func() string { return save(other).ShortID }, filter: always, want: memes.ErrFiltered},
		{name: "a pending submission comes before the filter", user: author, short: func() string { return submitted("pending").ShortID }, filter: always, want: memes.ErrAlreadySubmitted},
		{name: "not the author comes before the filter", user: author, short: func() string { return save(other).ShortID }, filter: always, want: memes.ErrNotAuthor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Each case has its own quota: the user's earlier submissions
			// are dated outside the window.
			mustExec(ctx, t, e, `UPDATE submissions SET created_at = now() - interval '3 days'`)
			short := tt.short()
			sub, err := repo.Submit(ctx, tt.user.ID, short, tt.filter)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, memes.SubmissionPending, sub.Status)
			assert.Nil(t, sub.Reason)
			d, err := repo.GetDetail(ctx, short, &tt.user.ID)
			require.NoError(t, err)
			require.NotNil(t, d.Submission, "the author sees the submission")
			assert.Equal(t, memes.SubmissionPending, d.Submission.Status)
			assert.Nil(t, d.FeaturedAt, "pending leaves the meme in the link lane")
		})
	}

	t.Run("the filter sees every text, and a refusal stores nothing", func(t *testing.T) {
		n := e.meme(other.ID)
		n.Content.Areas[0].Text = "balloon text"
		n.Content.Added = nil
		d, _, err := repo.Create(ctx, n)
		require.NoError(t, err)
		mustExec(ctx, t, e, `UPDATE memes SET content = jsonb_set(content, '{added}', '[{"kind":"oval","box":[0.1,0.1,0.5,0.5],"style":"blend","text":"added text"}]') WHERE id = $1`, d.ID)
		var seen []string
		_, err = repo.Submit(ctx, other.ID, d.ShortID, func(texts []string) bool { seen = texts; return true })
		require.ErrorIs(t, err, memes.ErrFiltered)
		assert.Equal(t, []string{"balloon text", "added text"}, seen)
		var n2 int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM submissions WHERE meme_id = $1`, d.ID).Scan(&n2))
		assert.Zero(t, n2)
	})
}

func TestSubmitOrderOfRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	young := memes.New(e.pool)
	author := e.person(ctx, t)
	m, _, err := young.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	// A new account is refused before anything about the meme is looked at.
	for _, short := range []string{m.ShortID, "nOsUcH00"} {
		_, err := young.Submit(ctx, author.ID, short, always)
		require.ErrorIs(t, err, memes.ErrAccountTooNew, short)
	}
	old := memes.New(e.pool).WithClock(func() time.Time { return author.CreatedAt.Add(memes.MinSubmitterAge) })
	_, err = young.Submit(ctx, author.ID, m.ShortID, never)
	require.ErrorIs(t, err, memes.ErrAccountTooNew)
	_, err = old.Submit(ctx, author.ID, m.ShortID, never)
	require.NoError(t, err, "at exactly 24 hours")
	almost := memes.New(e.pool).WithClock(func() time.Time { return author.CreatedAt.Add(memes.MinSubmitterAge - time.Second) })
	m2, _, err := young.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = almost.Submit(ctx, author.ID, m2.ShortID, never)
	require.ErrorIs(t, err, memes.ErrAccountTooNew, "a second short of it")
}

func TestSubmitQuota(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	clock := time.Now().Add(48 * time.Hour)
	repo := memes.New(e.pool).WithClock(func() time.Time { return clock })
	author := e.person(ctx, t)
	var shorts []string
	for range 6 {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		shorts = append(shorts, d.ShortID)
	}
	for _, s := range shorts[:memes.MaxSubmissions] {
		_, err := repo.Submit(ctx, author.ID, s, never)
		require.NoError(t, err)
	}
	_, err := repo.Submit(ctx, author.ID, shorts[3], never)
	require.ErrorIs(t, err, memes.ErrSubmitLimit)

	// Deleting the submitted memes frees none of it.
	for _, s := range shorts[:memes.MaxSubmissions] {
		_, err := repo.Delete(ctx, s, author.ID)
		require.NoError(t, err)
	}
	var orphaned int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM submissions WHERE meme_id IS NULL AND submitter_id = $1`, author.ID).Scan(&orphaned))
	assert.Equal(t, memes.MaxSubmissions, orphaned, "the submissions stay, without their memes")
	_, err = repo.Submit(ctx, author.ID, shorts[3], never)
	require.ErrorIs(t, err, memes.ErrSubmitLimit, "deleting a meme frees no quota")

	// The window rolls.
	clock = clock.Add(memes.SubmitWindow + time.Minute)
	_, err = repo.Submit(ctx, author.ID, shorts[3], never)
	require.NoError(t, err)

	// A rejected submission counts too.
	other := e.person(ctx, t)
	memeID := make([]string, 4)
	for i := range memeID {
		d, _, err := repo.Create(ctx, e.meme(other.ID))
		require.NoError(t, err)
		memeID[i] = d.ShortID
	}
	for _, s := range memeID[:3] {
		_, err := repo.Submit(ctx, other.ID, s, never)
		require.NoError(t, err)
	}
	e.exec(t, `UPDATE submissions SET status = 'rejected', reason = 'no' WHERE submitter_id = $1`, other.ID)
	_, err = repo.Submit(ctx, other.ID, memeID[3], never)
	require.ErrorIs(t, err, memes.ErrSubmitLimit)
}

func TestSubmitQuotaHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.person(ctx, t)
	shorts := make([]string, 12)
	for i := range shorts {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		shorts[i] = d.ShortID
	}
	var ok, limited atomic.Int32
	var wg sync.WaitGroup
	for _, s := range shorts {
		wg.Go(func() {
			_, err := repo.Submit(ctx, author.ID, s, never)
			switch {
			case err == nil:
				ok.Add(1)
			case assert.ErrorIs(t, err, memes.ErrSubmitLimit):
				limited.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(memes.MaxSubmissions), ok.Load())
	assert.Equal(t, int32(len(shorts)-memes.MaxSubmissions), limited.Load())
}

func TestOneSubmissionPerMemeUnderConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.person(ctx, t)
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	var ok, dup atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			_, err := repo.Submit(ctx, author.ID, d.ShortID, never)
			switch {
			case err == nil:
				ok.Add(1)
			case assert.ErrorIs(t, err, memes.ErrAlreadySubmitted):
				dup.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(1), ok.Load())
	assert.Equal(t, int32(9), dup.Load())
	var n int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM submissions WHERE meme_id = $1`, d.ID).Scan(&n))
	assert.Equal(t, 1, n)

	// The database holds the line too.
	_, err = e.pool.Exec(ctx, `INSERT INTO submissions (meme_id, submitter_id) VALUES ($1, $2)`, d.ID, author.ID)
	require.Error(t, err, "one submission per meme, ever")
}

func TestSubmissionIsVisibleToItsAuthorOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author, other := e.person(ctx, t), e.person(ctx, t)
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = repo.Submit(ctx, author.ID, d.ShortID, never)
	require.NoError(t, err)
	e.exec(t, `UPDATE submissions SET status = 'rejected', reason = 'Not funny' WHERE meme_id = $1`, d.ID)

	got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
	require.NoError(t, err)
	require.NotNil(t, got.Submission)
	assert.Equal(t, memes.SubmissionRejected, got.Submission.Status)
	require.NotNil(t, got.Submission.Reason)
	assert.Equal(t, "Not funny", *got.Submission.Reason)
	assert.False(t, got.Submission.CreatedAt.IsZero())

	for name, viewer := range map[string]*uuid.UUID{"another user": &other.ID, "signed out": nil} {
		got, err := repo.GetDetail(ctx, d.ShortID, viewer)
		require.NoError(t, err, name)
		assert.Nil(t, got.Submission, name)
	}
	page, err := repo.ListMine(ctx, author.ID, "", 10)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.NotNil(t, page.Items[0].Submission, "My memes shows it")
}

func TestLike(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	author, fan, fan2, owner := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, author)

	funny := e.funniesMeme(ctx, t, repo, author, time.Now())
	seed, err := repo.UpsertSeed(ctx, memes.Seed{
		Ref: "seed", SourceID: e.src.ID, RenderVersion: "v", ImageKey: "seed.png", Width: 1, Height: 1,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "seed"}}},
	})
	require.NoError(t, err)
	link, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	hiddenFunny := e.funniesMeme(ctx, t, repo, author, time.Now())
	e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, hiddenFunny.ID)
	boardMeme := e.boardMeme(t, repo, b, author)
	unapproved := e.funniesMeme(ctx, t, repo, author, time.Now())
	e.exec(t, `UPDATE memes SET image_key = NULL WHERE id = $1`, unapproved.ID)

	t.Run("a like, twice, and an unlike, twice", func(t *testing.T) {
		st, err := repo.Like(ctx, fan.ID, funny.ShortID)
		require.NoError(t, err)
		assert.Equal(t, memes.LikeState{Likes: 1, Liked: true}, st)
		st, err = repo.Like(ctx, fan.ID, funny.ShortID)
		require.NoError(t, err)
		assert.Equal(t, memes.LikeState{Likes: 1, Liked: true}, st, "liking again changes nothing")
		st, err = repo.Like(ctx, fan2.ID, funny.ShortID)
		require.NoError(t, err)
		assert.Equal(t, memes.LikeState{Likes: 2, Liked: true}, st)

		got, err := repo.GetDetail(ctx, funny.ShortID, &fan.ID)
		require.NoError(t, err)
		assert.Equal(t, 2, got.Likes)
		assert.True(t, got.Liked)
		got, err = repo.GetDetail(ctx, funny.ShortID, nil)
		require.NoError(t, err)
		assert.Equal(t, 2, got.Likes)
		assert.False(t, got.Liked, "false when signed out")

		st, err = repo.Unlike(ctx, fan.ID, funny.ShortID)
		require.NoError(t, err)
		assert.Equal(t, memes.LikeState{Likes: 1, Liked: false}, st)
		st, err = repo.Unlike(ctx, fan.ID, funny.ShortID)
		require.NoError(t, err)
		assert.Equal(t, memes.LikeState{Likes: 1, Liked: false}, st, "unliking again changes nothing")
	})

	t.Run("a seed meme belongs to the system user, so anyone may like it", func(t *testing.T) {
		st, err := repo.Like(ctx, author.ID, seed)
		require.NoError(t, err)
		assert.Equal(t, 1, st.Likes)
	})

	t.Run("the author's own meme", func(t *testing.T) {
		_, err := repo.Like(ctx, author.ID, funny.ShortID)
		require.ErrorIs(t, err, memes.ErrOwnMeme)
	})

	t.Run("anything but a Funnies meme is not found", func(t *testing.T) {
		for name, short := range map[string]string{
			"a link meme": link.ShortID, "a hidden Funnies meme": hiddenFunny.ShortID, "a board meme": boardMeme.ShortID,
			"a meme with no image": unapproved.ShortID, "an unknown meme": "nOsUcH00",
		} {
			_, err := repo.Like(ctx, fan.ID, short)
			require.ErrorIs(t, err, memes.ErrNotFound, name)
			_, err = repo.Unlike(ctx, fan.ID, short)
			require.ErrorIs(t, err, memes.ErrNotFound, name)
		}
		mustExec(ctx, t, e, `UPDATE sources SET status = 'withdrawn'`)
		_, err := repo.Like(ctx, fan.ID, funny.ShortID)
		require.ErrorIs(t, err, memes.ErrNotFound, "a withdrawn panel")
		mustExec(ctx, t, e, `UPDATE sources SET status = 'approved'`)
	})

	t.Run("the feeds carry likes and liked", func(t *testing.T) {
		page, err := repo.List(ctx, &fan2.ID, "", 10)
		require.NoError(t, err)
		byID := map[string]memes.Meme{}
		for _, m := range page.Items {
			byID[m.ShortID] = m
		}
		assert.Equal(t, 1, byID[funny.ShortID].Likes)
		assert.True(t, byID[funny.ShortID].Liked, "the viewer's own like")
		assert.False(t, byID[seed].Liked)
		page, err = repo.List(ctx, nil, "", 10)
		require.NoError(t, err)
		for _, m := range page.Items {
			assert.False(t, m.Liked, "signed out")
		}
		mix, err := repo.ListMix(ctx, &fan2.ID, 1, "", 10)
		require.NoError(t, err)
		for _, m := range mix.Items {
			if m.ShortID == funny.ShortID {
				assert.True(t, m.Liked)
				assert.Equal(t, 1, m.Likes)
			}
		}
	})
}

func TestLikeQuota(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	clock := time.Now()
	repo := memes.New(e.pool).WithClock(func() time.Time { return clock })
	author, fan := e.person(ctx, t), e.person(ctx, t)
	// A thousand Funnies memes, the fan liking all but five.
	e.exec(t, `
		INSERT INTO memes (author_id, source_id, content, render_version, image_key, width, height, status, published_at, featured_at)
		SELECT $1, $2, '{"version":2,"areas":[]}', 'v', 'k' || g, 1, 1, 'published', now(), now() FROM generate_series(1, $3::int) g`,
		author.ID, e.src.ID, memes.MaxLikes+20)
	e.exec(t, `
		INSERT INTO likes (user_id, meme_id, created_at)
		SELECT $1, id, $2 FROM (SELECT id FROM memes ORDER BY image_key LIMIT $3) q`,
		fan.ID, clock.Add(-time.Hour), memes.MaxLikes-5)

	var shorts []string
	rows, err := e.pool.Query(ctx, `SELECT short_id FROM memes WHERE id NOT IN (SELECT meme_id FROM likes) ORDER BY image_key LIMIT 20`)
	require.NoError(t, err)
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		shorts = append(shorts, s)
	}
	require.NoError(t, rows.Err())
	require.Len(t, shorts, 20)

	var made, refused atomic.Int32
	var wg sync.WaitGroup
	for _, s := range shorts {
		wg.Go(func() {
			_, err := repo.Like(ctx, fan.ID, s)
			switch {
			case err == nil:
				made.Add(1)
			case assert.ErrorIs(t, err, memes.ErrLikeLimit):
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(5), made.Load(), "the quota holds under concurrent likes")
	assert.Equal(t, int32(15), refused.Load())

	// A like already made is not a new one.
	var liked string
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT short_id FROM memes WHERE id IN (SELECT meme_id FROM likes WHERE user_id = $1) LIMIT 1`, fan.ID).Scan(&liked))
	_, err = repo.Like(ctx, fan.ID, liked)
	require.NoError(t, err, "at the limit, liking what is liked changes nothing")

	// Unliking has no quota, and the window rolls.
	_, err = repo.Unlike(ctx, fan.ID, liked)
	require.NoError(t, err)
	clock = clock.Add(memes.LikeWindow)
	_, err = repo.Like(ctx, fan.ID, shorts[len(shorts)-1])
	require.NoError(t, err, "a day on, the likes have left the window")
}

func TestTopOrderAndCursor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	anchor := time.Now()
	repo := memes.New(e.pool).WithClock(func() time.Time { return anchor })
	author := e.person(ctx, t)
	fans := []person{e.person(ctx, t), e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)}

	// Featured oldest to newest: a, b, c, d, e, f.
	memeAt := func(h int) memes.Detail {
		return e.funniesMeme(ctx, t, repo, author, anchor.Add(-time.Duration(h)*time.Hour))
	}
	a, b, c, d, f, g := memeAt(60), memeAt(50), memeAt(40), memeAt(30), memeAt(20), memeAt(10)
	inWindow := anchor.Add(-3 * 24 * time.Hour)
	stale := anchor.Add(-8 * 24 * time.Hour)
	// a: 3 recent likes. b: 3 recent. c: 1 recent and 3 stale. d, f, g: none.
	for _, fan := range fans[:3] {
		e.like(ctx, t, fan, a.ID, inWindow)
		e.like(ctx, t, fan, b.ID, inWindow)
	}
	e.like(ctx, t, fans[0], c.ID, inWindow)
	for _, fan := range fans[1:] {
		e.like(ctx, t, fan, c.ID, stale)
	}
	e.like(ctx, t, fans[0], g.ID, anchor.Add(time.Hour)) // after the anchor: not counted

	ids := func(p memes.Page) []string {
		var out []string
		for _, m := range p.Items {
			out = append(out, m.ShortID)
		}
		return out
	}
	page, err := repo.ListTop(ctx, nil, "", 20)
	require.NoError(t, err)
	// Score 3: b (newer) before a. Then c (1). Then no likes in the window, newest first: g, f, d.
	assert.Equal(t, []string{b.ShortID, a.ShortID, c.ShortID, g.ShortID, f.ShortID, d.ShortID}, ids(page))
	assert.Equal(t, 4, page.Items[2].Likes, "the count shown is every like, not the window's: c has 4")
	assert.Empty(t, page.Next)

	t.Run("pages hold the order, and a like after the anchor moves nothing", func(t *testing.T) {
		first, err := repo.ListTop(ctx, &fans[3].ID, "", 2)
		require.NoError(t, err)
		require.NotEmpty(t, first.Next)
		assert.Equal(t, []string{b.ShortID, a.ShortID}, ids(first))

		// The clock moves on, and likes land: f jumps ahead with three, and
		// a meme is featured, after the anchor.
		anchor = anchor.Add(2 * time.Hour)
		for _, fan := range fans[:3] {
			_, err := repo.Like(ctx, fan.ID, f.ShortID)
			require.NoError(t, err)
		}
		late := e.funniesMeme(ctx, t, repo, author, anchor.Add(-time.Minute))

		var rest []string
		cursor := first.Next
		for cursor != "" {
			p, err := repo.ListTop(ctx, &fans[3].ID, cursor, 2)
			require.NoError(t, err)
			rest = append(rest, ids(p)...)
			cursor = p.Next
		}
		assert.Equal(t, []string{c.ShortID, g.ShortID, f.ShortID, d.ShortID}, rest, "the same order as before the likes")
		assert.NotContains(t, rest, late.ShortID, "a meme featured after the anchor waits for the next visit")

		fresh, err := repo.ListTop(ctx, nil, "", 20)
		require.NoError(t, err)
		assert.Equal(t, []string{f.ShortID, b.ShortID, a.ShortID}, ids(fresh)[:3], "a new visit sees them")
	})

	t.Run("a hidden meme leaves, a bad cursor is refused", func(t *testing.T) {
		mustExec(ctx, t, e, `UPDATE memes SET status = 'hidden' WHERE id = $1`, b.ID)
		p, err := repo.ListTop(ctx, nil, "", 20)
		require.NoError(t, err)
		assert.NotContains(t, ids(p), b.ShortID)
		_, err = repo.ListTop(ctx, nil, "%%%", 10)
		require.ErrorIs(t, err, memes.ErrBadCursor)
		_, err = repo.ListTop(ctx, nil, "e30", 10) // {}
		require.ErrorIs(t, err, memes.ErrBadCursor)
	})
}

func TestAccountDeletionTakesSubmissionsAndLikes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author, fan := e.person(ctx, t), e.person(ctx, t)
	m, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = repo.Submit(ctx, author.ID, m.ShortID, never)
	require.NoError(t, err)
	liked := e.funniesMeme(ctx, t, repo, author, time.Now())
	_, err = repo.Like(ctx, fan.ID, liked.ShortID)
	require.NoError(t, err)

	_, err = repo.DeleteAccount(ctx, fan.ID)
	require.NoError(t, err)
	var likes int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM likes`).Scan(&likes))
	assert.Zero(t, likes, "likes go with the user")
	got, err := repo.GetDetail(ctx, liked.ShortID, nil)
	require.NoError(t, err)
	assert.Zero(t, got.Likes)

	_, err = repo.DeleteAccount(ctx, author.ID)
	require.NoError(t, err)
	var subs int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM submissions`).Scan(&subs))
	assert.Zero(t, subs, "submissions go with the user")
}

// mustExec runs a statement outside the repo, for setup inside subtests.
func mustExec(ctx context.Context, t *testing.T, e *env, sql string, args ...any) {
	t.Helper()
	_, err := e.pool.Exec(ctx, sql, args...)
	require.NoError(t, err)
}
