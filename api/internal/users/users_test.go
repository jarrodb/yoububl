package users_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/testdb"
	"github.com/jarrodb/yoububl/api/internal/users"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

const issuer = "https://auth.yoububl.test/"

// clock is a settable time source.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)} }

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newRepo(t *testing.T) (*users.Repo, *clock) {
	t.Helper()
	c := newClock()
	return users.New(testdb.New(t).Pool).WithClock(c.now), c
}

func mustResolve(t *testing.T, r *users.Repo, subject string) users.User {
	t.Helper()
	u, err := r.Resolve(context.Background(), issuer, subject, "user")
	require.NoError(t, err)
	return u
}

func TestNormalizeHandle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw     string
		want    string
		wantErr error
	}{
		{raw: "mutt", want: "mutt"},
		{raw: "Mutt_Jeff", want: "mutt_jeff"},
		{raw: "abc", want: "abc"},
		{raw: strings.Repeat("a", 20), want: strings.Repeat("a", 20)},
		{raw: "a1_", want: "a1_"},
		{raw: "ab", wantErr: users.ErrInvalidHandle},
		{raw: strings.Repeat("a", 21), wantErr: users.ErrInvalidHandle},
		{raw: "", wantErr: users.ErrInvalidHandle},
		{raw: "has space", wantErr: users.ErrInvalidHandle},
		{raw: " padded", wantErr: users.ErrInvalidHandle},
		{raw: "dash-ed", wantErr: users.ErrInvalidHandle},
		{raw: "dot.ted", wantErr: users.ErrInvalidHandle},
		{raw: "emoji\U0001F600", wantErr: users.ErrInvalidHandle},
		{raw: "café", wantErr: users.ErrInvalidHandle},
		{raw: "kelvinK", wantErr: users.ErrInvalidHandle},
		{raw: "new\nline", wantErr: users.ErrInvalidHandle},
		{raw: "admin", wantErr: users.ErrHandleReserved},
		{raw: "ADMIN", wantErr: users.ErrHandleReserved},
		{raw: "Moderator", wantErr: users.ErrHandleReserved},
		{raw: "yoububl", wantErr: users.ErrHandleReserved},
		{raw: "funnies", wantErr: users.ErrHandleReserved},
		{raw: "null", wantErr: users.ErrHandleReserved},
		{raw: "mod", wantErr: users.ErrHandleReserved},
		{raw: "api", wantErr: users.ErrHandleReserved},
		{raw: "help", wantErr: users.ErrHandleReserved},
		{raw: "root", wantErr: users.ErrHandleReserved},
		{raw: "system", wantErr: users.ErrHandleReserved},
		{raw: "support", wantErr: users.ErrHandleReserved},
		{raw: "make", wantErr: users.ErrHandleReserved},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()
			got, err := users.NormalizeHandle(tt.raw)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := newRepo(t)

	first, err := r.Resolve(ctx, issuer, "email|a", "user")
	require.NoError(t, err)
	assert.Equal(t, users.RoleUser, first.Role)
	assert.Equal(t, users.StatusActive, first.Status)
	assert.Nil(t, first.Handle)
	assert.Nil(t, first.HandleChangeableAt)

	again, err := r.Resolve(ctx, issuer, "email|a", "user")
	require.NoError(t, err)
	assert.Equal(t, first, again, "resolving twice gives the same user")

	other, err := r.Resolve(ctx, issuer, "email|b", "user")
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, other.ID)

	elsewhere, err := r.Resolve(ctx, "https://other.test/", "email|a", "user")
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, elsewhere.ID, "the issuer is part of the identity")
}

func TestResolveMirrorsRole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := newRepo(t)

	steps := []struct{ claim, want string }{
		{"user", users.RoleUser},
		{"moderator", users.RoleModerator},
		{"admin", users.RoleAdmin},
		{"moderator", users.RoleModerator},
		{"root", users.RoleUser},
		{"", users.RoleUser},
		{"admin", users.RoleAdmin},
		{"user", users.RoleUser},
	}
	var id uuid.UUID
	for _, s := range steps {
		u, err := r.Resolve(ctx, issuer, "email|m", s.claim)
		require.NoError(t, err, s.claim)
		assert.Equal(t, s.want, u.Role, "claim %q", s.claim)
		if id == uuid.Nil {
			id = u.ID
		}
		assert.Equal(t, id, u.ID, "the user stays the same row")
		got, err := r.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, s.want, got.Role)
	}
}

func TestResolveKeepsStatusAndHandle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.New(t).Pool
	r := users.New(pool)

	u := mustResolve(t, r, "email|s")
	_, err := r.SetHandle(ctx, u.ID, "keeper")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, u.ID)
	require.NoError(t, err)

	got, err := r.Resolve(ctx, issuer, "email|s", "admin")
	require.NoError(t, err)
	assert.Equal(t, users.StatusSuspended, got.Status, "a token cannot lift a suspension")
	require.NotNil(t, got.Handle)
	assert.Equal(t, "keeper", *got.Handle)
	assert.Equal(t, users.RoleAdmin, got.Role)
}

func TestResolveConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := newRepo(t)

	const n = 8
	ids := make([]uuid.UUID, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var u users.User
			u, errs[i] = r.Resolve(ctx, issuer, "email|race", "moderator")
			ids[i] = u.ID
		}()
	}
	wg.Wait()
	for i := range n {
		require.NoError(t, errs[i])
		assert.Equal(t, ids[0], ids[i], "first sign-in races settle on one user")
	}
}

func TestSetHandle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, clk := newRepo(t)
	a, b := mustResolve(t, r, "email|a"), mustResolve(t, r, "email|b")

	u, err := r.SetHandle(ctx, a.ID, "Mutt_Jeff")
	require.NoError(t, err)
	require.NotNil(t, u.Handle)
	assert.Equal(t, "mutt_jeff", *u.Handle, "stored lowercase")
	require.NotNil(t, u.HandleChangeableAt)
	assert.Equal(t, clk.now().Add(users.HandleCooldown), *u.HandleChangeableAt)

	t.Run("taken in any case", func(t *testing.T) {
		for _, raw := range []string{"mutt_jeff", "MUTT_JEFF", "Mutt_Jeff"} {
			_, err := r.SetHandle(ctx, b.ID, raw)
			require.ErrorIs(t, err, users.ErrHandleTaken, raw)
		}
		got, err := r.Get(ctx, b.ID)
		require.NoError(t, err)
		assert.Nil(t, got.Handle, "a refused change leaves no handle")
	})

	t.Run("invalid and reserved", func(t *testing.T) {
		_, err := r.SetHandle(ctx, b.ID, "no")
		require.ErrorIs(t, err, users.ErrInvalidHandle)
		_, err = r.SetHandle(ctx, b.ID, "Admin")
		require.ErrorIs(t, err, users.ErrHandleReserved)
	})

	t.Run("the first handle is free of the cooldown", func(t *testing.T) {
		got, err := r.SetHandle(ctx, b.ID, "bud_fisher")
		require.NoError(t, err)
		assert.Equal(t, "bud_fisher", *got.Handle)
	})

	t.Run("unknown user", func(t *testing.T) {
		_, err := r.SetHandle(ctx, uuid.New(), "nobody")
		require.ErrorIs(t, err, users.ErrNotFound)
	})
}

func TestSetHandleCooldown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, clk := newRepo(t)
	u := mustResolve(t, r, "email|c")

	_, err := r.SetHandle(ctx, u.ID, "first")
	require.NoError(t, err)
	setAt := clk.now()
	wantUntil := setAt.Add(users.HandleCooldown)

	steps := []struct {
		name    string
		advance time.Duration
		handle  string
		wantErr bool
	}{
		{name: "right away", handle: "second", wantErr: true},
		{name: "a day later", advance: 24 * time.Hour, handle: "second", wantErr: true},
		{name: "a moment before the end", advance: users.HandleCooldown - 24*time.Hour - time.Second, handle: "second", wantErr: true},
		{name: "at the end", advance: time.Second, handle: "second"},
	}
	for _, s := range steps {
		clk.advance(s.advance)
		got, err := r.SetHandle(ctx, u.ID, s.handle)
		if !s.wantErr {
			require.NoError(t, err, s.name)
			assert.Equal(t, s.handle, *got.Handle, s.name)
			continue
		}
		var cd *users.CooldownError
		require.ErrorAs(t, err, &cd, s.name)
		assert.Equal(t, wantUntil, cd.Until, s.name)
		assert.Contains(t, cd.Error(), wantUntil.Format(time.RFC3339))
	}

	// The cooldown restarts from the change.
	_, err = r.SetHandle(ctx, u.ID, "third")
	var cd *users.CooldownError
	require.ErrorAs(t, err, &cd)
	assert.Equal(t, clk.now().Add(users.HandleCooldown), cd.Until)

	got, err := r.Get(ctx, u.ID)
	require.NoError(t, err)
	assert.Equal(t, "second", *got.Handle)
	require.NotNil(t, got.HandleChangeableAt)

	clk.advance(users.HandleCooldown)
	got, err = r.Get(ctx, u.ID)
	require.NoError(t, err)
	assert.Nil(t, got.HandleChangeableAt, "nil once the handle can change")
}

func TestSetHandleSameHandleKeepsCooldown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, clk := newRepo(t)
	u := mustResolve(t, r, "email|same")

	first, err := r.SetHandle(ctx, u.ID, "steady")
	require.NoError(t, err)
	clk.advance(time.Hour)

	again, err := r.SetHandle(ctx, u.ID, "STEADY")
	require.NoError(t, err, "the handle already held is not a change")
	assert.Equal(t, first.HandleChangeableAt, again.HandleChangeableAt, "and does not restart the cooldown")
}

func TestSetHandleRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := newRepo(t)

	const n = 6
	ids := make([]uuid.UUID, n)
	for i := range n {
		ids[i] = mustResolve(t, r, "email|r"+string(rune('a'+i))).ID
	}
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.SetHandle(ctx, ids[i], "contested")
		}()
	}
	wg.Wait()

	won := 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		require.ErrorIs(t, err, users.ErrHandleTaken)
	}
	assert.Equal(t, 1, won, "exactly one user takes the handle")
}

func TestDeleteCascadesMemes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.New(t).Pool
	r := users.New(pool)
	srcRepo, memeRepo := sources.New(pool), memes.New(pool)

	src, err := srcRepo.UpsertSeed(ctx, sources.Seed{
		Ref: "p", Title: "Mutt and Jeff", Artist: "Bud Fisher", Width: 400, Height: 300,
		Keys:  sources.Keys{Original: "originals/seed/p.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.5, 0.2}, Tolerance: 8}},
	})
	require.NoError(t, err)
	seed := func(ref string) memes.Seed {
		return memes.Seed{
			Ref: ref, SourceID: src.ID, RenderVersion: "0.1.1", ImageKey: "renders/seed/" + ref + ".png", Width: 400, Height: 300,
			Content: memes.Content{Version: memes.ContentVersion, Areas: []memes.AreaText{{AreaID: src.AreaIDs[0], Text: ref}}},
		}
	}
	for _, ref := range []string{"mine", "theirs", "seed"} {
		_, err := memeRepo.UpsertSeed(ctx, seed(ref))
		require.NoError(t, err)
	}

	gone, kept := mustResolve(t, r, "email|gone"), mustResolve(t, r, "email|kept")
	for ref, owner := range map[string]uuid.UUID{"mine": gone.ID, "theirs": kept.ID} {
		_, err := pool.Exec(ctx, `UPDATE memes SET author_id = $1 WHERE seed_ref = $2`, owner, ref)
		require.NoError(t, err)
	}

	require.NoError(t, r.Delete(ctx, gone.ID))

	var refs []string
	rows, err := pool.Query(ctx, `SELECT seed_ref FROM memes ORDER BY seed_ref`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var ref string
		require.NoError(t, rows.Scan(&ref))
		refs = append(refs, ref)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"seed", "theirs"}, refs, "the deleted user's meme goes; others stay")

	_, err = r.Get(ctx, gone.ID)
	require.ErrorIs(t, err, users.ErrNotFound)
	_, err = r.Get(ctx, kept.ID)
	require.NoError(t, err)
	require.ErrorIs(t, r.Delete(ctx, gone.ID), users.ErrNotFound)

	again := mustResolve(t, r, "email|gone")
	assert.NotEqual(t, gone.ID, again.ID, "the same identity signs in as a new user")
	assert.Nil(t, again.Handle)
}

func TestMemeAuthorMustExist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.New(t).Pool
	src, err := sources.New(pool).UpsertSeed(ctx, sources.Seed{
		Ref: "p", Title: "t", Artist: "a", Width: 4, Height: 3,
		Keys:  sources.Keys{Original: "originals/seed/p.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.5, 0.2}, Tolerance: 8}},
	})
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		INSERT INTO memes (author_id, source_id, content, render_version, width, height, status)
		VALUES ($1, $2, '{}', '0', 1, 1, 'draft')`, uuid.New(), src.ID)
	require.Error(t, err, "author_id references users")
}
