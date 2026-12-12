package memes_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
)

// moderator is a user with the moderator role and a handle.
func (e *env) moderator(ctx context.Context, t *testing.T, role string) person {
	t.Helper()
	u, err := e.users.Resolve(ctx, "https://auth.test/", "mod-"+uuid.NewString(), role)
	require.NoError(t, err)
	handle := "mod_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	u, err = e.users.SetHandle(ctx, u.ID, handle)
	require.NoError(t, err)
	return person{User: u, handle: handle}
}

// submitted saves a meme of the author and submits it.
func (e *env) submitted(ctx context.Context, t *testing.T, repo *memes.Repo, author person) (memes.Detail, uuid.UUID) {
	t.Helper()
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = repo.Submit(ctx, author.ID, d.ShortID, never)
	require.NoError(t, err)
	var id uuid.UUID
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT id FROM submissions WHERE meme_id = $1`, d.ID).Scan(&id))
	return d, id
}

type notification struct {
	Kind   string
	Reason *string
	Meme   *string
}

func (e *env) notifications(ctx context.Context, t *testing.T, repo *memes.Repo, user person) []notification {
	t.Helper()
	page, err := repo.ListNotifications(ctx, user.ID, "", 50)
	require.NoError(t, err)
	var out []notification
	for _, n := range page.Items {
		out = append(out, notification{Kind: n.Kind, Reason: n.Reason, Meme: n.MemeShortID})
	}
	return out
}

func (e *env) actions(ctx context.Context, t *testing.T, repo *memes.Repo) []memes.ModAction {
	t.Helper()
	page, err := repo.ListModActions(ctx, "", 100)
	require.NoError(t, err)
	return page.Items
}

func kinds(ns []notification) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Kind
	}
	return out
}

func TestModerationActions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	mod := e.moderator(ctx, t, "moderator")
	reporters := []person{e.person(ctx, t), e.person(ctx, t)}

	const (
		published = memes.StatusPublished
		hidden    = memes.StatusHidden
		removed   = memes.StatusRemoved
	)
	tests := []struct {
		name string
		// start sets the meme up from published.
		start func(t *testing.T, d memes.Detail, author person)
		act   func(d memes.Detail) (memes.Affected, error)
		// wantStatus is what the meme is afterwards; wantStale the state a
		// refusal names.
		wantStatus   string
		wantStale    string
		wantFeatured bool
		wantKind     string
		wantAction   string
	}{
		{
			name: "hide a published meme", wantStatus: hidden, wantKind: memes.NotifyMemeHidden, wantAction: memes.ActionHide,
			act: func(d memes.Detail) (memes.Affected, error) { return repo.HideMeme(ctx, mod.ID, d.ShortID, "rude") },
		},
		{
			name: "hide a hidden meme", wantStatus: hidden, wantStale: hidden,
			start: func(t *testing.T, d memes.Detail, _ person) {
				e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, d.ID)
			},
			act: func(d memes.Detail) (memes.Affected, error) { return repo.HideMeme(ctx, mod.ID, d.ShortID, "rude") },
		},
		{
			name: "hide a removed meme", wantStatus: removed, wantStale: removed,
			start: func(t *testing.T, d memes.Detail, _ person) {
				e.exec(t, `UPDATE memes SET status = 'removed' WHERE id = $1`, d.ID)
			},
			act: func(d memes.Detail) (memes.Affected, error) { return repo.HideMeme(ctx, mod.ID, d.ShortID, "rude") },
		},
		{
			name: "remove a published meme", wantStatus: removed, wantKind: memes.NotifyMemeRemoved, wantAction: memes.ActionRemove,
			act: func(d memes.Detail) (memes.Affected, error) {
				return repo.RemoveMeme(ctx, mod.ID, d.ShortID, "hateful")
			},
		},
		{
			name: "remove a hidden meme", wantStatus: removed, wantKind: memes.NotifyMemeRemoved, wantAction: memes.ActionRemove,
			start: func(t *testing.T, d memes.Detail, _ person) {
				e.exec(t, `UPDATE memes SET status = 'hidden' WHERE id = $1`, d.ID)
			},
			act: func(d memes.Detail) (memes.Affected, error) {
				return repo.RemoveMeme(ctx, mod.ID, d.ShortID, "hateful")
			},
		},
		{
			name: "remove a removed meme", wantStatus: removed, wantStale: removed,
			start: func(t *testing.T, d memes.Detail, _ person) {
				e.exec(t, `UPDATE memes SET status = 'removed' WHERE id = $1`, d.ID)
			},
			act: func(d memes.Detail) (memes.Affected, error) {
				return repo.RemoveMeme(ctx, mod.ID, d.ShortID, "hateful")
			},
		},
		{
			name: "restore a hidden meme", wantStatus: published, wantKind: memes.NotifyMemeRestored, wantAction: memes.ActionRestore,
			start: func(t *testing.T, d memes.Detail, _ person) {
				e.exec(t, `UPDATE memes SET status = 'hidden', hidden_reason = 'x' WHERE id = $1`, d.ID)
			},
			act: func(d memes.Detail) (memes.Affected, error) {
				return memes.Affected{}, e.restore(ctx, repo, mod.ID, d.ShortID, "my mistake")
			},
		},
		{
			name: "restore a removed meme without a reason", wantStatus: published, wantKind: memes.NotifyMemeRestored, wantAction: memes.ActionRestore,
			start: func(t *testing.T, d memes.Detail, _ person) {
				e.exec(t, `UPDATE memes SET status = 'removed' WHERE id = $1`, d.ID)
			},
			act: func(d memes.Detail) (memes.Affected, error) {
				return memes.Affected{}, e.restore(ctx, repo, mod.ID, d.ShortID, "")
			},
		},
		{
			name: "restore a published meme with open reports dismisses them", wantStatus: published, wantAction: memes.ActionRestore,
			start: func(t *testing.T, d memes.Detail, _ person) {
				require.NoError(t, repo.AddReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: reporters[0].ID, Reason: "spam"}))
			},
			act: func(d memes.Detail) (memes.Affected, error) {
				return memes.Affected{}, e.restore(ctx, repo, mod.ID, d.ShortID, "fine")
			},
		},
		{
			name: "restore a published meme with no reports", wantStatus: published, wantStale: published,
			act: func(d memes.Detail) (memes.Affected, error) {
				return memes.Affected{}, e.restore(ctx, repo, mod.ID, d.ShortID, "")
			},
		},
		{
			name: "unfeature a featured meme", wantStatus: published, wantKind: memes.NotifyMemeUnfeatured, wantAction: memes.ActionUnfeature,
			start: func(t *testing.T, d memes.Detail, _ person) { e.feature(ctx, t, d.ID, time.Now()) },
			act: func(d memes.Detail) (memes.Affected, error) {
				return repo.UnfeatureMeme(ctx, mod.ID, d.ShortID, "not for Funnies")
			},
		},
		{
			name: "unfeature a meme that is not featured", wantStatus: published, wantStale: "not_featured",
			act: func(d memes.Detail) (memes.Affected, error) { return repo.UnfeatureMeme(ctx, mod.ID, d.ShortID, "no") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			author := e.person(ctx, t)
			d, _, err := repo.Create(ctx, e.meme(author.ID))
			require.NoError(t, err)
			if tt.start != nil {
				tt.start(t, d, author)
			}
			before := len(e.actions(ctx, t, repo))
			beforeNotes := len(e.notifications(ctx, t, repo, author))

			_, err = tt.act(d)

			if tt.wantStale != "" {
				var st *memes.StaleError
				require.ErrorAs(t, err, &st)
				assert.Equal(t, tt.wantStale, st.State)
				assert.Len(t, e.actions(ctx, t, repo), before, "a stale action logs nothing")
				assert.Len(t, e.notifications(ctx, t, repo, author), beforeNotes, "and tells no one")
			} else {
				require.NoError(t, err)
				acts := e.actions(ctx, t, repo)
				require.Len(t, acts, before+1)
				assert.Equal(t, tt.wantAction, acts[0].Action, "the newest entry of the log")
				require.NotNil(t, acts[0].ActorHandle)
				assert.Equal(t, mod.handle, *acts[0].ActorHandle)
				require.NotNil(t, acts[0].MemeShortID)
				assert.Equal(t, d.ShortID, *acts[0].MemeShortID)
				notes := e.notifications(ctx, t, repo, author)
				if tt.wantKind == "" {
					assert.Len(t, notes, beforeNotes, "no notification when the status did not change")
				} else {
					require.Len(t, notes, beforeNotes+1)
					assert.Equal(t, tt.wantKind, notes[0].Kind)
					require.NotNil(t, notes[0].Meme)
					assert.Equal(t, d.ShortID, *notes[0].Meme)
				}
			}
			var status string
			var featured bool
			require.NoError(t, e.pool.QueryRow(ctx, `SELECT status, featured_at IS NOT NULL FROM memes WHERE id = $1`, d.ID).Scan(&status, &featured))
			assert.Equal(t, tt.wantStatus, status)
			assert.Equal(t, tt.wantFeatured, featured)
			var open int
			require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports WHERE meme_id = $1 AND status = 'open'`, d.ID).Scan(&open))
			if tt.wantStale == "" && tt.wantAction != memes.ActionUnfeature {
				assert.Zero(t, open, "the open reports closed")
			}
		})
	}

	t.Run("hide keeps a featured meme featured and out of the feed", func(t *testing.T) {
		author := e.person(ctx, t)
		d := e.funniesMeme(ctx, t, repo, author, time.Now())
		_, err := repo.HideMeme(ctx, mod.ID, d.ShortID, "later")
		require.NoError(t, err)
		var featured bool
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT featured_at IS NOT NULL FROM memes WHERE id = $1`, d.ID).Scan(&featured))
		assert.True(t, featured)
		page, err := repo.List(ctx, nil, "", 50)
		require.NoError(t, err)
		for _, m := range page.Items {
			assert.NotEqual(t, d.ShortID, m.ShortID)
		}
	})

	t.Run("unknown memes", func(t *testing.T) {
		_, err := repo.HideMeme(ctx, mod.ID, "nOsUcH00", "x")
		require.ErrorIs(t, err, memes.ErrNotFound)
		_, err = repo.RemoveMeme(ctx, mod.ID, "nOsUcH00", "x")
		require.ErrorIs(t, err, memes.ErrNotFound)
		require.ErrorIs(t, e.restore(ctx, repo, mod.ID, "nOsUcH00", ""), memes.ErrNotFound)
		_, err = repo.UnfeatureMeme(ctx, mod.ID, "nOsUcH00", "x")
		require.ErrorIs(t, err, memes.ErrNotFound)
	})

	t.Run("reasons", func(t *testing.T) {
		author := e.person(ctx, t)
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		for name, reason := range map[string]string{
			"empty": "", "blank": "  \n ", "301 characters": strings.Repeat("é", 301), "a control character": "bad\x07reason",
		} {
			_, err := repo.HideMeme(ctx, mod.ID, d.ShortID, reason)
			require.ErrorIs(t, err, memes.ErrBadReason, name)
			_, err = repo.RemoveMeme(ctx, mod.ID, d.ShortID, reason)
			require.ErrorIs(t, err, memes.ErrBadReason, name)
			_, err = repo.UnfeatureMeme(ctx, mod.ID, d.ShortID, reason)
			require.ErrorIs(t, err, memes.ErrBadReason, name)
		}
		_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, strings.Repeat("é", 300))
		require.NoError(t, err, "300 is fine")
		require.ErrorIs(t, e.restore(ctx, repo, mod.ID, d.ShortID, strings.Repeat("é", 301)), memes.ErrBadReason, "an optional reason is still limited")
	})
}

func TestAutoHideIsLoggedAndNotifiedInTheSameTransaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.person(ctx, t)
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	r := []person{e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)}
	report := func(p person) (*memes.Affected, error) {
		return repo.FileReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: p.ID, Reason: "spam"})
	}

	hid, err := report(r[0])
	require.NoError(t, err)
	assert.Nil(t, hid)
	hid, err = report(r[1])
	require.NoError(t, err)
	assert.Nil(t, hid, "two reports do not hide it")
	assert.Empty(t, e.actions(ctx, t, repo))

	// A failure in the notification undoes the hide, the log and the report.
	e.exec(t, `ALTER TABLE notifications RENAME TO notifications_gone`)
	_, err = report(r[2])
	require.Error(t, err)
	e.exec(t, `ALTER TABLE notifications_gone RENAME TO notifications`)
	got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
	require.NoError(t, err)
	assert.Equal(t, memes.StatusPublished, got.Status, "nothing was hidden")
	var reports int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports WHERE meme_id = $1`, d.ID).Scan(&reports))
	assert.Equal(t, 2, reports, "and the third report is not there")
	assert.Empty(t, e.actions(ctx, t, repo))

	hid, err = report(r[2])
	require.NoError(t, err)
	require.NotNil(t, hid)
	assert.Equal(t, memes.Affected{ShortID: d.ShortID, ImageKey: d.ImageKey}, *hid, "the meme to purge")
	acts := e.actions(ctx, t, repo)
	require.Len(t, acts, 1)
	assert.Equal(t, memes.ActionAutoHide, acts[0].Action)
	assert.Nil(t, acts[0].ActorHandle, "the system")
	require.NotNil(t, acts[0].MemeShortID)
	notes := e.notifications(ctx, t, repo, author)
	require.Len(t, notes, 1)
	assert.Equal(t, memes.NotifyMemeHidden, notes[0].Kind)
	require.NotNil(t, notes[0].Reason)
	assert.Equal(t, "Hidden after reports while a moderator looks at it.", *notes[0].Reason)
	var open int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports WHERE meme_id = $1 AND status = 'open'`, d.ID).Scan(&open))
	assert.Equal(t, 3, open, "the reports stay open for a moderator")

	// A board meme is hidden too, with nothing public to purge.
	owner := e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, author)
	for _, p := range r {
		e.join(ctx, t, repo, b, owner, p)
	}
	bm := e.boardMeme(t, repo, b, author)
	var last *memes.Affected
	for _, p := range r {
		last, err = repo.FileReport(ctx, memes.Report{MemeShortID: bm.ShortID, ReporterID: p.ID, Reason: "spam"})
		require.NoError(t, err)
	}
	require.NotNil(t, last)
	assert.Empty(t, last.ShortID, "nothing public to purge for a board meme")
}

func TestRestoreClosesReportsAndRequeues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.person(ctx, t)
	mod := e.moderator(ctx, t, "moderator")
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	first := []person{e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)}
	second := []person{e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)}
	report := func(p person) *memes.Affected {
		h, err := repo.FileReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: p.ID, Reason: "spam"})
		require.NoError(t, err)
		return h
	}
	status := func() string {
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		return got.Status
	}
	for _, p := range first {
		report(p)
	}
	require.Equal(t, memes.StatusHidden, status())
	counts, err := repo.ModCounts(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, counts.Reports)

	require.NoError(t, e.restore(ctx, repo, mod.ID, d.ShortID, "fine"))
	require.Equal(t, memes.StatusPublished, status())
	counts, err = repo.ModCounts(ctx)
	require.NoError(t, err)
	assert.Zero(t, counts.Reports, "the reports closed")

	report(second[0])
	report(second[1])
	assert.Equal(t, memes.StatusPublished, status(), "two new reports are not three")
	page, err := repo.ListModReports(ctx, mod.ID, "", 10)
	require.NoError(t, err)
	require.Len(t, page.Items, 1, "it is queued")
	assert.Equal(t, 2, page.Items[0].Weight, "with only the new reports")
	assert.Len(t, page.Items[0].Reports, 2)
	assert.NotNil(t, report(second[2]), "the third new one hides it again")
	assert.Equal(t, memes.StatusHidden, status())

	// Someone who reported before cannot report again.
	_, err = repo.FileReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: first[0].ID, Reason: "spam"})
	require.ErrorIs(t, err, memes.ErrNotFound, "a hidden meme is not theirs to see")
	require.NoError(t, e.restore(ctx, repo, mod.ID, d.ShortID, ""))
	_, err = repo.FileReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: first[0].ID, Reason: "spam"})
	require.ErrorIs(t, err, memes.ErrAlreadyReported)
}

func TestSubmissionDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	mod := e.moderator(ctx, t, "moderator")

	t.Run("approve", func(t *testing.T) {
		author := e.person(ctx, t)
		d, id := e.submitted(ctx, t, repo, author)
		require.NoError(t, repo.ApproveSubmission(ctx, mod.ID, id))
		var featured bool
		var status string
		var reviewer *uuid.UUID
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT m.featured_at IS NOT NULL, s.status, s.reviewer_id FROM memes m JOIN submissions s ON s.meme_id = m.id WHERE m.id = $1`, d.ID).
			Scan(&featured, &status, &reviewer))
		assert.True(t, featured)
		assert.Equal(t, memes.SubmissionApproved, status)
		require.NotNil(t, reviewer)
		assert.Equal(t, mod.ID, *reviewer)
		assert.Equal(t, []string{memes.NotifySubmissionApproved}, kinds(e.notifications(ctx, t, repo, author)))
		acts := e.actions(ctx, t, repo)
		require.Len(t, acts, 1)
		assert.Equal(t, memes.ActionApprove, acts[0].Action)
		page, err := repo.List(ctx, nil, "", 10)
		require.NoError(t, err)
		require.Len(t, page.Items, 1, "it is in Funnies")

		var st *memes.StaleError
		require.ErrorAs(t, repo.ApproveSubmission(ctx, mod.ID, id), &st, "once")
		assert.Equal(t, memes.SubmissionApproved, st.State)
		require.ErrorAs(t, repo.RejectSubmission(ctx, mod.ID, id, "too late"), &st)
	})

	t.Run("reject", func(t *testing.T) {
		author := e.person(ctx, t)
		d, id := e.submitted(ctx, t, repo, author)
		require.ErrorIs(t, repo.RejectSubmission(ctx, mod.ID, id, ""), memes.ErrBadReason)
		require.ErrorIs(t, repo.RejectSubmission(ctx, mod.ID, id, strings.Repeat("x", 301)), memes.ErrBadReason)
		require.NoError(t, repo.RejectSubmission(ctx, mod.ID, id, "  Not funny  "))
		notes := e.notifications(ctx, t, repo, author)
		require.Len(t, notes, 1)
		assert.Equal(t, memes.NotifySubmissionRejected, notes[0].Kind)
		assert.Equal(t, "Not funny", *notes[0].Reason)
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		require.NotNil(t, got.Submission)
		assert.Equal(t, memes.SubmissionRejected, got.Submission.Status)
		assert.Equal(t, "Not funny", *got.Submission.Reason)
		assert.Nil(t, got.FeaturedAt, "a rejected meme stays a link meme")
		_, err = repo.Submit(ctx, author.ID, d.ShortID, never)
		require.ErrorIs(t, err, memes.ErrSubmissionRejected, "and is not submitted again")
		var st *memes.StaleError
		require.ErrorAs(t, repo.RejectSubmission(ctx, mod.ID, id, "again"), &st)
		assert.Equal(t, memes.SubmissionRejected, st.State)
	})

	t.Run("approval rechecks the meme", func(t *testing.T) {
		tests := []struct {
			name      string
			change    string
			wantState string
		}{
			{name: "the meme was hidden", change: `UPDATE memes SET status = 'hidden' WHERE id = $1`, wantState: "hidden"},
			{name: "the meme was removed", change: `UPDATE memes SET status = 'removed' WHERE id = $1`, wantState: "removed"},
			{name: "the meme is featured already", change: `UPDATE memes SET featured_at = now() WHERE id = $1`, wantState: "featured"},
			{name: "the panel was withdrawn", change: `UPDATE sources SET status = 'withdrawn' WHERE id = (SELECT source_id FROM memes WHERE id = $1)`, wantState: "source_withdrawn"},
			{name: "the author was suspended", change: `UPDATE users SET status = 'suspended' WHERE id = (SELECT author_id FROM memes WHERE id = $1)`, wantState: "author_unavailable"},
			{name: "the meme was deleted", change: `DELETE FROM memes WHERE id = $1`, wantState: "meme_gone"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				author := e.person(ctx, t)
				d, id := e.submitted(ctx, t, repo, author)
				mustExec(ctx, t, e, tt.change, d.ID)
				defer mustExec(ctx, t, e, `UPDATE sources SET status = 'approved'`)

				var st *memes.StaleError
				require.ErrorAs(t, repo.ApproveSubmission(ctx, mod.ID, id), &st)
				assert.Equal(t, tt.wantState, st.State)
				var status string
				require.NoError(t, e.pool.QueryRow(ctx, `SELECT status FROM submissions WHERE id = $1`, id).Scan(&status))
				assert.Equal(t, memes.SubmissionPending, status, "the submission stays pending")
				assert.Empty(t, e.notifications(ctx, t, repo, author))
			})
		}
	})

	t.Run("unknown", func(t *testing.T) {
		require.ErrorIs(t, repo.ApproveSubmission(ctx, mod.ID, uuid.New()), memes.ErrNotFound)
		require.ErrorIs(t, repo.RejectSubmission(ctx, mod.ID, uuid.New(), "x"), memes.ErrNotFound)
	})
}

func TestTwoModeratorsActingAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.person(ctx, t)
	mods := make([]person, 8)
	for i := range mods {
		mods[i] = e.moderator(ctx, t, "moderator")
	}

	race := func(t *testing.T, act func(m person) error) (won, stale int32) {
		var w, s atomic.Int32
		var wg sync.WaitGroup
		for _, m := range mods {
			wg.Go(func() {
				err := act(m)
				switch {
				case err == nil:
					w.Add(1)
				case assert.ErrorIs(t, err, memes.ErrStale):
					s.Add(1)
				}
			})
		}
		wg.Wait()
		return w.Load(), s.Load()
	}

	t.Run("hide", func(t *testing.T) {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		won, stale := race(t, func(m person) error { _, err := repo.HideMeme(ctx, m.ID, d.ShortID, "rude"); return err })
		assert.Equal(t, int32(1), won)
		assert.Equal(t, int32(len(mods)-1), stale)
		var n int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM moderation_actions WHERE meme_id = $1`, d.ID).Scan(&n))
		assert.Equal(t, 1, n, "one entry in the log")
		assert.Len(t, e.notifications(ctx, t, repo, author), 1, "one notification")
	})

	t.Run("approve", func(t *testing.T) {
		_, id := e.submitted(ctx, t, repo, author)
		won, stale := race(t, func(m person) error { return repo.ApproveSubmission(ctx, m.ID, id) })
		assert.Equal(t, int32(1), won)
		assert.Equal(t, int32(len(mods)-1), stale)
	})

	t.Run("approve against reject", func(t *testing.T) {
		// A lock taken in the wrong order shows up as a deadlock within a few rounds.
		for range 10 {
			d, id := e.submitted(ctx, t, repo, e.person(ctx, t)) // each has its own daily quota
			var wg sync.WaitGroup
			var approved, rejected error
			wg.Go(func() { approved = repo.ApproveSubmission(ctx, mods[0].ID, id) })
			wg.Go(func() { rejected = repo.RejectSubmission(ctx, mods[1].ID, id, "no") })
			wg.Wait()
			require.Equal(t, approved == nil, rejected != nil, "exactly one wins")
			var featured bool
			var status string
			require.NoError(t, e.pool.QueryRow(ctx, `SELECT m.featured_at IS NOT NULL, s.status FROM memes m JOIN submissions s ON s.meme_id = m.id WHERE m.id = $1`, d.ID).Scan(&featured, &status))
			if approved == nil {
				assert.True(t, featured)
				assert.Equal(t, memes.SubmissionApproved, status)
				require.ErrorIs(t, rejected, memes.ErrStale)
			} else {
				assert.False(t, featured)
				assert.Equal(t, memes.SubmissionRejected, status)
				require.ErrorIs(t, approved, memes.ErrStale)
			}
		}
	})

	t.Run("hide against remove", func(t *testing.T) {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		var wg sync.WaitGroup
		var hid, rem error
		wg.Go(func() { _, hid = repo.HideMeme(ctx, mods[0].ID, d.ShortID, "a") })
		wg.Go(func() { _, rem = repo.RemoveMeme(ctx, mods[1].ID, d.ShortID, "b") })
		wg.Wait()
		// Remove works on hidden too, so both may win, in either order; hide
		// cannot follow remove.
		require.NoError(t, rem)
		if hid != nil {
			require.ErrorIs(t, hid, memes.ErrStale)
		}
		var status string
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT status FROM memes WHERE id = $1`, d.ID).Scan(&status))
		assert.Equal(t, memes.StatusRemoved, status)
	})
}

func TestSuspension(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	mod := e.moderator(ctx, t, "moderator")
	other := e.moderator(ctx, t, "moderator")
	admin := e.moderator(ctx, t, "admin")
	user := e.person(ctx, t)
	d, _, err := repo.Create(ctx, e.meme(user.ID))
	require.NoError(t, err)
	status := func(p person) string {
		u, err := e.users.Get(ctx, p.ID)
		require.NoError(t, err)
		return u.Status
	}

	for name, target := range map[string]person{"themself": mod, "another moderator": other, "an admin": admin} {
		require.ErrorIs(t, repo.SuspendUser(ctx, mod.ID, target.handle, "x"), memes.ErrProtected, name)
		assert.Equal(t, "active", status(target), name)
	}
	require.ErrorIs(t, repo.SuspendUser(ctx, mod.ID, "nobody_here", "x"), memes.ErrNotFound)
	require.ErrorIs(t, repo.SuspendUser(ctx, mod.ID, user.handle, ""), memes.ErrBadReason)
	require.ErrorIs(t, repo.UnsuspendUser(ctx, mod.ID, user.handle, ""), memes.ErrStale, "not suspended")

	require.NoError(t, repo.SuspendUser(ctx, mod.ID, strings.ToUpper(user.handle), "spam"))
	assert.Equal(t, "suspended", status(user), "by handle in any case")
	var st *memes.StaleError
	require.ErrorAs(t, repo.SuspendUser(ctx, other.ID, user.handle, "again"), &st)
	assert.Equal(t, "suspended", st.State)
	got, err := repo.GetDetail(ctx, d.ShortID, nil)
	require.NoError(t, err)
	assert.Equal(t, memes.StatusPublished, got.Status, "suspension does not hide their memes")

	require.NoError(t, repo.UnsuspendUser(ctx, mod.ID, user.handle, ""))
	assert.Equal(t, "active", status(user))
	assert.Equal(t, []string{memes.NotifyAccountUnsuspended, memes.NotifyAccountSuspended}, kinds(e.notifications(ctx, t, repo, user)))
	acts := e.actions(ctx, t, repo)
	require.Len(t, acts, 2)
	assert.Equal(t, memes.ActionUnsuspend, acts[0].Action)
	require.NotNil(t, acts[0].TargetHandle)
	assert.Equal(t, user.handle, *acts[0].TargetHandle)
	assert.Nil(t, acts[0].MemeShortID)
}

func TestAppeals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author, other := e.person(ctx, t), e.person(ctx, t)
	mod := e.moderator(ctx, t, "moderator")
	hide := func() memes.Detail {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "rude")
		require.NoError(t, err)
		return d
	}
	appealID := func(d memes.Detail) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT a.id FROM appeals a JOIN moderation_actions ma ON ma.id = a.action_id WHERE ma.meme_id = $1 ORDER BY a.created_at DESC LIMIT 1`, d.ID).Scan(&id))
		return id
	}

	t.Run("refusals", func(t *testing.T) {
		d := hide()
		published, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		_, err = e.appeal(ctx, repo, other.ID, d.ShortID, "not yours")
		require.ErrorIs(t, err, memes.ErrNotFound, "another user's meme")
		_, err = e.appeal(ctx, repo, author.ID, "nOsUcH00", "x")
		require.ErrorIs(t, err, memes.ErrNotFound)
		_, err = e.appeal(ctx, repo, author.ID, published.ShortID, "it is fine")
		require.ErrorIs(t, err, memes.ErrNotAppealable, "a published meme")
		for name, note := range map[string]string{"empty": "", "blank": "  ", "501 characters": strings.Repeat("x", 501), "a control character": "a\x07b"} {
			_, err = e.appeal(ctx, repo, author.ID, d.ShortID, note)
			require.ErrorIs(t, err, memes.ErrBadNote, name)
		}
	})

	t.Run("one per action", func(t *testing.T) {
		d := hide()
		a, err := e.appeal(ctx, repo, author.ID, d.ShortID, strings.Repeat("é", 500))
		require.NoError(t, err)
		assert.Equal(t, memes.AppealPending, a.Status)
		_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "again")
		require.ErrorIs(t, err, memes.ErrAlreadyAppealed)

		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		require.NotNil(t, got.Moderation)
		assert.False(t, got.Moderation.CanAppeal)
		require.NotNil(t, got.Moderation.Appeal)
		assert.Equal(t, memes.AppealPending, got.Moderation.Appeal.Status)

		// Restored and hidden again: a new action, a new appeal.
		require.NoError(t, e.restore(ctx, repo, mod.ID, d.ShortID, ""))
		_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "second time")
		require.NoError(t, err)
		got, err = repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		assert.True(t, got.Moderation.CanAppeal, "the new action is not appealed yet")
		assert.Nil(t, got.Moderation.Appeal)
		_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "this one too")
		require.NoError(t, err)
	})

	t.Run("reverse restores", func(t *testing.T) {
		d := hide()
		_, err := e.appeal(ctx, repo, author.ID, d.ShortID, "it was a joke")
		require.NoError(t, err)
		id := appealID(d)
		other := e.moderator(ctx, t, "moderator")
		require.ErrorIs(t, repo.DecideAppeal(ctx, mod.ID, id, true, ""), memes.ErrBadReason)
		require.NoError(t, repo.DecideAppeal(ctx, mod.ID, id, true, "You are right."))

		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		assert.Equal(t, memes.StatusPublished, got.Status)
		assert.Nil(t, got.Moderation, "a published meme has none")
		acts := e.actions(ctx, t, repo)
		assert.Equal(t, memes.ActionRestore, acts[0].Action)
		require.NotNil(t, acts[0].Reason)
		assert.Equal(t, "You are right.", *acts[0].Reason)
		notes := e.notifications(ctx, t, repo, author)
		assert.Equal(t, memes.NotifyAppealReversed, notes[0].Kind)
		assert.Equal(t, "You are right.", *notes[0].Reason)

		var st *memes.StaleError
		require.ErrorAs(t, repo.DecideAppeal(ctx, other.ID, id, false, "late"), &st, "a decision is final")
		assert.Equal(t, memes.AppealReversed, st.State)
	})

	t.Run("uphold leaves it", func(t *testing.T) {
		d := hide()
		_, err := e.appeal(ctx, repo, author.ID, d.ShortID, "please")
		require.NoError(t, err)
		id := appealID(d)
		before := len(e.actions(ctx, t, repo))
		require.NoError(t, repo.DecideAppeal(ctx, mod.ID, id, false, "It stays hidden."))
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		assert.Equal(t, memes.StatusHidden, got.Status)
		assert.Len(t, e.actions(ctx, t, repo), before, "upholding is not a new action")
		assert.Equal(t, memes.NotifyAppealUpheld, e.notifications(ctx, t, repo, author)[0].Kind)
		require.NotNil(t, got.Moderation.Appeal)
		assert.Equal(t, memes.AppealUpheld, got.Moderation.Appeal.Status)
		require.NotNil(t, got.Moderation.Appeal.DecisionReason)
		assert.Equal(t, "It stays hidden.", *got.Moderation.Appeal.DecisionReason)
		assert.False(t, got.Moderation.CanAppeal)
		var st *memes.StaleError
		require.ErrorAs(t, repo.DecideAppeal(ctx, mod.ID, id, true, "changed my mind"), &st)
	})

	t.Run("a meme restored by a moderator meanwhile", func(t *testing.T) {
		d := hide()
		_, err := e.appeal(ctx, repo, author.ID, d.ShortID, "please")
		require.NoError(t, err)
		require.NoError(t, e.restore(ctx, repo, mod.ID, d.ShortID, "ok"))
		before := len(e.actions(ctx, t, repo))
		require.NoError(t, repo.DecideAppeal(ctx, mod.ID, appealID(d), true, "as asked"))
		assert.Len(t, e.actions(ctx, t, repo), before, "nothing left to restore")
	})

	t.Run("an older appeal cannot undo a newer action", func(t *testing.T) {
		d := hide()
		_, err := e.appeal(ctx, repo, author.ID, d.ShortID, "please")
		require.NoError(t, err)
		id := appealID(d)
		// A moderator then removes the meme: a newer action than the one appealed.
		_, err = repo.RemoveMeme(ctx, mod.ID, d.ShortID, "On second thought, hateful.")
		require.NoError(t, err)
		mustExec(ctx, t, e, `INSERT INTO reports (meme_id, reporter_id, reason, weight) VALUES ($1, $2, 'hateful', 1)`, d.ID, other.ID)
		before := len(e.actions(ctx, t, repo))

		var st *memes.StaleError
		require.ErrorAs(t, repo.DecideAppeal(ctx, mod.ID, id, true, "Reverse it."), &st)
		assert.Equal(t, memes.StateSuperseded, st.State)
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		assert.Equal(t, memes.StatusRemoved, got.Status, "still removed")
		assert.Len(t, e.actions(ctx, t, repo), before, "no restore was logged")
		var open int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports WHERE meme_id = $1 AND status = 'open'`, d.ID).Scan(&open))
		assert.Equal(t, 1, open, "and the reports were not closed")
		var status string
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT status FROM appeals WHERE id = $1`, id).Scan(&status))
		assert.Equal(t, memes.AppealPending, status, "the appeal stays pending")

		// It can still be upheld, which settles it.
		require.NoError(t, repo.DecideAppeal(ctx, mod.ID, id, false, "Superseded by the removal."))
		assert.Equal(t, memes.NotifyAppealUpheld, e.notifications(ctx, t, repo, author)[0].Kind)

		// The newest action is the one to appeal.
		_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "now this one")
		require.NoError(t, err)
		require.NoError(t, repo.DecideAppeal(ctx, mod.ID, appealID(d), true, "Fine."))
		got, err = repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		assert.Equal(t, memes.StatusPublished, got.Status, "the appeal of the latest action reverses it")
	})

	t.Run("an appeal whose meme is gone", func(t *testing.T) {
		d := hide()
		_, err := e.appeal(ctx, repo, author.ID, d.ShortID, "please")
		require.NoError(t, err)
		id := appealID(d)
		_, err = repo.Delete(ctx, d.ShortID, author.ID)
		require.NoError(t, err)
		var st *memes.StaleError
		require.ErrorAs(t, repo.DecideAppeal(ctx, mod.ID, id, true, "ok"), &st)
		assert.Equal(t, "meme_gone", st.State)
		require.ErrorIs(t, repo.DecideAppeal(ctx, mod.ID, uuid.New(), true, "ok"), memes.ErrNotFound)
	})

	t.Run("an automatic hide can be appealed", func(t *testing.T) {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		for range 3 {
			_, err := repo.FileReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: e.person(ctx, t).ID, Reason: "spam"})
			require.NoError(t, err)
		}
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		require.NotNil(t, got.Moderation)
		assert.Equal(t, memes.ActionAutoHide, got.Moderation.Action)
		assert.Equal(t, memes.AutoHideReason, *got.Moderation.Reason)
		assert.True(t, got.Moderation.CanAppeal)
		_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "wrongly reported")
		require.NoError(t, err)
	})

	t.Run("moderation is for the author", func(t *testing.T) {
		d := hide()
		for name, viewer := range map[string]*uuid.UUID{"someone else": &other.ID, "signed out": nil} {
			_, err := repo.GetDetail(ctx, d.ShortID, viewer)
			require.ErrorIs(t, err, memes.ErrNotFound, name+": a hidden meme is not theirs to read")
		}
		mine, err := repo.ListMine(ctx, author.ID, "", 50)
		require.NoError(t, err)
		var seen bool
		for _, m := range mine.Items {
			if m.ShortID == d.ShortID {
				seen = true
				require.NotNil(t, m.Moderation, "My memes carries it")
				assert.Equal(t, memes.ActionHide, m.Moderation.Action)
				assert.Equal(t, "rude", *m.Moderation.Reason)
			}
		}
		assert.True(t, seen)
	})
}

func TestModQueues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	base := time.Now().Add(25 * time.Hour)
	clock := base
	repo := memes.New(e.pool).WithClock(func() time.Time { clock = clock.Add(time.Second); return clock })
	mod := e.moderator(ctx, t, "moderator")
	owner := e.person(ctx, t)

	t.Run("submissions, oldest first", func(t *testing.T) {
		var ids []string
		for range 3 {
			author := e.person(ctx, t)
			_, id := e.submitted(ctx, t, repo, author)
			ids = append(ids, id.String())
		}
		var got []string
		cursor := ""
		for {
			page, err := repo.ListModSubmissions(ctx, mod.ID, cursor, 2)
			require.NoError(t, err)
			for _, s := range page.Items {
				got = append(got, s.ID.String())
				assert.NotZero(t, s.Meme.ID, "the meme as a moderator sees it")
				assert.NotNil(t, s.SubmitterHandle)
				assert.False(t, s.SubmitterJoined.IsZero())
			}
			if page.Next == "" {
				break
			}
			cursor = page.Next
		}
		assert.Equal(t, ids, got)
		_, err := repo.ListModSubmissions(ctx, mod.ID, "%%%", 2)
		require.ErrorIs(t, err, memes.ErrBadCursor)
	})

	t.Run("reports, heaviest then oldest", func(t *testing.T) {
		author := e.person(ctx, t)
		mk := func() memes.Detail {
			d, _, err := repo.Create(ctx, e.meme(author.ID))
			require.NoError(t, err)
			return d
		}
		a, b, c := mk(), mk(), mk()
		report := func(d memes.Detail, who person, at time.Time) {
			mustExec(ctx, t, e, `INSERT INTO reports (meme_id, reporter_id, reason, weight, created_at) VALUES ($1, $2, 'spam', $3, $4)`,
				d.ID, who.ID, 1, at)
		}
		// a: weight 2 from t0; b: weight 2 from t1; c: weight 1 from t-1.
		report(a, e.person(ctx, t), base)
		report(a, e.person(ctx, t), base.Add(time.Minute))
		report(b, e.person(ctx, t), base.Add(time.Hour))
		report(b, e.person(ctx, t), base.Add(2*time.Hour))
		report(c, e.person(ctx, t), base.Add(-time.Hour))

		var got []string
		var weights []int
		cursor := ""
		for {
			page, err := repo.ListModReports(ctx, mod.ID, cursor, 1)
			require.NoError(t, err)
			for _, it := range page.Items {
				got = append(got, it.Meme.ShortID)
				weights = append(weights, it.Weight)
				assert.NotEmpty(t, it.Reports)
				assert.NotNil(t, it.Reports[0].ReporterHandle)
			}
			if page.Next == "" {
				break
			}
			cursor = page.Next
		}
		assert.Equal(t, []string{a.ShortID, b.ShortID, c.ShortID}, got)
		assert.Equal(t, []int{2, 2, 1}, weights)
		_, err := repo.ListModReports(ctx, mod.ID, "e30", 2)
		require.ErrorIs(t, err, memes.ErrBadCursor)
	})

	t.Run("a moderator reads every lane and status", func(t *testing.T) {
		author := e.person(ctx, t)
		b := e.board(ctx, t, repo, owner)
		e.join(ctx, t, repo, b, owner, author)
		bn := e.meme(author.ID)
		bn.BoardID = &b.ID
		bm, _, err := repo.Create(ctx, bn)
		require.NoError(t, err)
		mustExec(ctx, t, e, `UPDATE memes SET status = 'hidden' WHERE id = $1`, bm.ID)
		mustExec(ctx, t, e, `INSERT INTO reports (meme_id, reporter_id, reason, weight, created_at) VALUES ($1, $2, 'spam', 3, $3)`, bm.ID, owner.ID, base)
		page, err := repo.ListModReports(ctx, mod.ID, "", 50)
		require.NoError(t, err)
		var found bool
		for _, it := range page.Items {
			if it.Meme.ShortID == bm.ShortID {
				found = true
				assert.False(t, it.Meme.Restricted, "the moderator is not a member and sees all")
				assert.Equal(t, memes.StatusHidden, it.Meme.Status)
				require.NotNil(t, it.Meme.Board)
				assert.Equal(t, "hello", it.Meme.Content.Areas[0].Text)
			}
		}
		assert.True(t, found)
	})

	t.Run("appeals, oldest first", func(t *testing.T) {
		var ids []uuid.UUID
		for range 2 {
			author := e.person(ctx, t)
			d, _, err := repo.Create(ctx, e.meme(author.ID))
			require.NoError(t, err)
			_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "rude")
			require.NoError(t, err)
			a, err := e.appeal(ctx, repo, author.ID, d.ShortID, "please")
			require.NoError(t, err)
			ids = append(ids, a.ID)
		}
		page, err := repo.ListModAppeals(ctx, mod.ID, "", 50)
		require.NoError(t, err)
		require.Len(t, page.Items, 2)
		assert.Equal(t, ids[0], page.Items[0].ID)
		assert.Equal(t, memes.ActionHide, page.Items[0].Action.Action)
		require.NotNil(t, page.Items[0].Action.ActorHandle)
		assert.Equal(t, mod.handle, *page.Items[0].Action.ActorHandle)
		assert.Equal(t, "please", page.Items[0].Note)
		assert.NotZero(t, page.Items[0].Meme.ID)
		one, err := repo.ListModAppeals(ctx, mod.ID, "", 1)
		require.NoError(t, err)
		require.NotEmpty(t, one.Next)
		rest, err := repo.ListModAppeals(ctx, mod.ID, one.Next, 1)
		require.NoError(t, err)
		require.Len(t, rest.Items, 1)
		assert.Equal(t, ids[1], rest.Items[0].ID)
	})

	t.Run("the log, newest first, and the counts", func(t *testing.T) {
		page, err := repo.ListModActions(ctx, "", 1)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.NotEmpty(t, page.Next)
		more, err := repo.ListModActions(ctx, page.Next, 100)
		require.NoError(t, err)
		require.Len(t, more.Items, 1, "the two hides of the appeals")
		assert.True(t, more.Items[0].CreatedAt.Before(page.Items[0].CreatedAt))
		_, err = repo.ListModActions(ctx, "%%%", 2)
		require.ErrorIs(t, err, memes.ErrBadCursor)

		c, err := repo.ModCounts(ctx)
		require.NoError(t, err)
		assert.Equal(t, memes.ModCounts{Submissions: 3, Reports: 4, Appeals: 2}, c)
	})
}

func TestNotifications(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	clock := time.Now().Add(25 * time.Hour)
	repo := memes.New(e.pool).WithClock(func() time.Time { clock = clock.Add(time.Minute); return clock })
	mod := e.moderator(ctx, t, "moderator")
	author, other := e.person(ctx, t), e.person(ctx, t)
	var shorts []string
	for range 3 {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "reason")
		require.NoError(t, err)
		shorts = append(shorts, d.ShortID)
	}
	od, _, err := repo.Create(ctx, e.meme(other.ID))
	require.NoError(t, err)
	_, err = repo.HideMeme(ctx, mod.ID, od.ShortID, "reason")
	require.NoError(t, err)

	unread := func(p person) int {
		n, err := repo.UnreadNotifications(ctx, p.ID)
		require.NoError(t, err)
		return n
	}
	assert.Equal(t, 3, unread(author))
	assert.Equal(t, 1, unread(other))

	page, err := repo.ListNotifications(ctx, author.ID, "", 2)
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.NotEmpty(t, page.Next)
	assert.Equal(t, shorts[2], *page.Items[0].MemeShortID, "newest first")
	assert.Equal(t, shorts[1], *page.Items[1].MemeShortID)
	assert.False(t, page.Items[0].Read)
	rest, err := repo.ListNotifications(ctx, author.ID, page.Next, 2)
	require.NoError(t, err)
	require.Len(t, rest.Items, 1)
	assert.Equal(t, shorts[0], *rest.Items[0].MemeShortID)
	_, err = repo.ListNotifications(ctx, author.ID, "%%%", 2)
	require.ErrorIs(t, err, memes.ErrBadCursor)

	// Read what the first page shows.
	require.NoError(t, repo.MarkNotificationsRead(ctx, author.ID, []uuid.UUID{page.Items[0].ID, page.Items[1].ID}))
	assert.Equal(t, 1, unread(author), "the third, on the next page, stays unread")
	require.NoError(t, repo.MarkNotificationsRead(ctx, author.ID, []uuid.UUID{page.Items[0].ID, page.Items[1].ID}), "again")
	assert.Equal(t, 1, unread(author))
	assert.Equal(t, 1, unread(other), "another user's are untouched")

	// Another user's IDs are ignored, as are IDs that are not there.
	theirs, err := repo.ListNotifications(ctx, other.ID, "", 10)
	require.NoError(t, err)
	require.NoError(t, repo.MarkNotificationsRead(ctx, author.ID, []uuid.UUID{theirs.Items[0].ID, uuid.New()}))
	assert.Equal(t, 1, unread(other), "marking another's read does nothing")
	assert.Equal(t, 1, unread(author))

	require.NoError(t, repo.MarkNotificationsRead(ctx, author.ID, []uuid.UUID{rest.Items[0].ID}))
	assert.Zero(t, unread(author))
	after, err := repo.ListNotifications(ctx, author.ID, "", 10)
	require.NoError(t, err)
	for _, n := range after.Items {
		assert.True(t, n.Read)
	}
}

func TestAccountDeletionKeepsTheLog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	mod := e.moderator(ctx, t, "moderator")
	author := e.person(ctx, t)
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "rude")
	require.NoError(t, err)
	_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "please")
	require.NoError(t, err)
	require.NoError(t, repo.SuspendUser(ctx, mod.ID, author.handle, "spam"))

	_, err = repo.DeleteAccount(ctx, author.ID)
	require.NoError(t, err)
	var notes, appeals, actions int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&notes))
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM appeals`).Scan(&appeals))
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM moderation_actions`).Scan(&actions))
	assert.Zero(t, notes, "notifications go with the user")
	assert.Zero(t, appeals, "and their appeals")
	assert.Equal(t, 2, actions, "the log keeps its rows")
	log := e.actions(ctx, t, repo)
	for _, a := range log {
		assert.Nil(t, a.MemeShortID, "the meme is gone")
		assert.Nil(t, a.TargetHandle, "and the user")
	}

	_, err = repo.DeleteAccount(ctx, mod.ID)
	require.NoError(t, err)
	for _, a := range e.actions(ctx, t, repo) {
		assert.Nil(t, a.ActorHandle, "a deleted moderator leaves the entries without a name")
	}
}

func TestTheCurrentActionIsDecidedByTheLockNotTheClock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	// A clock that runs backwards: every action is stamped earlier than the
	// one before it, as when a transaction takes its time before it takes
	// the lock.
	at := time.Now().Add(48 * time.Hour)
	var mu sync.Mutex
	repo := memes.New(e.pool).WithClock(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		at = at.Add(-time.Hour)
		return at
	})
	author := e.person(ctx, t)
	mod := e.moderator(ctx, t, "moderator")
	current := func(d memes.Detail) (string, bool) {
		var action *string
		require.NoError(t, e.pool.QueryRow(ctx, `
			SELECT ma.action FROM memes m LEFT JOIN moderation_actions ma ON ma.id = m.moderation_action_id WHERE m.id = $1`, d.ID).Scan(&action))
		if action == nil {
			return "", false
		}
		return *action, true
	}
	fresh := func() memes.Detail {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		return d
	}
	appealedAction := func(d memes.Detail) string {
		var action string
		require.NoError(t, e.pool.QueryRow(ctx, `
			SELECT ma.action FROM appeals a JOIN moderation_actions ma ON ma.id = a.action_id WHERE ma.meme_id = $1 ORDER BY a.created_at DESC LIMIT 1`, d.ID).Scan(&action))
		return action
	}

	t.Run("an appeal is of the action done last, stamped earlier", func(t *testing.T) {
		d := fresh()
		_, err := repo.HideMeme(ctx, mod.ID, d.ShortID, "first")
		require.NoError(t, err)
		_, err = repo.RemoveMeme(ctx, mod.ID, d.ShortID, "second")
		require.NoError(t, err)
		var hideAt, removeAt time.Time
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT created_at FROM moderation_actions WHERE meme_id = $1 AND action = 'hide'`, d.ID).Scan(&hideAt))
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT created_at FROM moderation_actions WHERE meme_id = $1 AND action = 'remove'`, d.ID).Scan(&removeAt))
		require.True(t, removeAt.Before(hideAt), "the removal is stamped before the hide")

		action, ok := current(d)
		require.True(t, ok)
		assert.Equal(t, memes.ActionRemove, action)
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		require.NotNil(t, got.Moderation)
		assert.Equal(t, memes.ActionRemove, got.Moderation.Action, "what the author is shown")
		_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "please")
		require.NoError(t, err)
		assert.Equal(t, memes.ActionRemove, appealedAction(d), "the appeal is of the removal")
	})

	t.Run("an old appeal is superseded whatever the stamps say", func(t *testing.T) {
		d := fresh()
		_, err := repo.HideMeme(ctx, mod.ID, d.ShortID, "first")
		require.NoError(t, err)
		a, err := e.appeal(ctx, repo, author.ID, d.ShortID, "of the hide")
		require.NoError(t, err)
		_, err = repo.RemoveMeme(ctx, mod.ID, d.ShortID, "second")
		require.NoError(t, err)

		var st *memes.StaleError
		require.ErrorAs(t, repo.DecideAppeal(ctx, mod.ID, a.ID, true, "reverse"), &st, "the hide has the later stamp, but is not the current action")
		assert.Equal(t, memes.StateSuperseded, st.State)
		got, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
		require.NoError(t, err)
		assert.Equal(t, memes.StatusRemoved, got.Status)
	})

	t.Run("a restore clears it", func(t *testing.T) {
		d := fresh()
		_, err := repo.HideMeme(ctx, mod.ID, d.ShortID, "first")
		require.NoError(t, err)
		require.NoError(t, e.restore(ctx, repo, mod.ID, d.ShortID, ""))
		_, ok := current(d)
		assert.False(t, ok)
		_, err = e.appeal(ctx, repo, author.ID, d.ShortID, "nothing to appeal")
		require.ErrorIs(t, err, memes.ErrNotAppealable)
		_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "again")
		require.NoError(t, err)
		action, ok := current(d)
		require.True(t, ok)
		assert.Equal(t, memes.ActionHide, action)
	})

	t.Run("two moderators at once leave one current action, the last to lock", func(t *testing.T) {
		d := fresh()
		other := e.moderator(ctx, t, "moderator")
		var wg sync.WaitGroup
		var hidErr, remErr error
		wg.Go(func() { _, hidErr = repo.HideMeme(ctx, mod.ID, d.ShortID, "hide") })
		wg.Go(func() { _, remErr = repo.RemoveMeme(ctx, other.ID, d.ShortID, "remove") })
		wg.Wait()
		require.NoError(t, remErr)
		if hidErr != nil {
			require.ErrorIs(t, hidErr, memes.ErrStale)
		}
		var status string
		var act *string
		require.NoError(t, e.pool.QueryRow(ctx, `
			SELECT m.status, ma.action FROM memes m LEFT JOIN moderation_actions ma ON ma.id = m.moderation_action_id WHERE m.id = $1`, d.ID).Scan(&status, &act))
		assert.Equal(t, memes.StatusRemoved, status)
		require.NotNil(t, act)
		assert.Equal(t, memes.ActionRemove, *act, "the current action is the one that left the meme in this state")
	})
}

func TestApprovalLocksTheMemeBeforeTheSubmission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	mod := e.moderator(ctx, t, "moderator")
	author := e.person(ctx, t)
	d, id := e.submitted(ctx, t, repo, author)

	// What an author's delete does first: it holds the meme's row.
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM memes WHERE id = $1 FOR UPDATE`, d.ID)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- repo.ApproveSubmission(ctx, mod.ID, id) }()
	e.waitBlocked(ctx, t)

	// The approval waits for the meme and holds nothing of the submission, so
	// the delete, which goes on to the submission, cannot deadlock with it.
	var one int
	require.NoError(t, tx.QueryRow(ctx, `SELECT 1 FROM submissions WHERE id = $1 FOR UPDATE NOWAIT`, id).Scan(&one),
		"the submission is free while the approval waits for the meme")
	_, err = tx.Exec(ctx, `DELETE FROM memes WHERE id = $1`, d.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	var st *memes.StaleError
	require.ErrorAs(t, <-done, &st)
	assert.Equal(t, "meme_gone", st.State)
}

func TestTheLogSaysWhatBecameOfTheMeme(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	mod := e.moderator(ctx, t, "moderator")
	author := e.person(ctx, t)
	statusOf := func(d memes.Detail) *string {
		for _, a := range e.actions(ctx, t, repo) {
			if a.MemeShortID != nil && *a.MemeShortID == d.ShortID {
				return a.MemeStatus
			}
		}
		t.Fatalf("no log entry for %s", d.ShortID)
		return nil
	}
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "rude")
	require.NoError(t, err)
	require.NotNil(t, statusOf(d))
	assert.Equal(t, memes.StatusHidden, *statusOf(d), "a hidden meme can be restored from its row")
	_, err = repo.RemoveMeme(ctx, mod.ID, d.ShortID, "worse")
	require.NoError(t, err)
	assert.Equal(t, memes.StatusRemoved, *statusOf(d))
	require.NoError(t, e.restore(ctx, repo, mod.ID, d.ShortID, ""))
	assert.Equal(t, memes.StatusPublished, *statusOf(d))

	require.NoError(t, repo.SuspendUser(ctx, mod.ID, author.handle, "x"))
	var suspend *memes.ModAction
	acts := e.actions(ctx, t, repo)
	for i := range acts {
		if acts[i].Action == memes.ActionSuspend {
			suspend = &acts[i]
		}
	}
	require.NotNil(t, suspend)
	assert.Nil(t, suspend.MemeStatus, "no meme, no status")

	_, err = repo.Delete(ctx, d.ShortID, author.ID)
	require.NoError(t, err)
	for _, a := range e.actions(ctx, t, repo) {
		assert.Nil(t, a.MemeStatus, "gone")
	}
}

// restore restores a meme as a moderator who saw it in the status it has now.
func (e *env) restore(ctx context.Context, repo *memes.Repo, mod uuid.UUID, shortID, reason string) error {
	var status string
	if err := e.pool.QueryRow(ctx, `SELECT status FROM memes WHERE short_id = $1`, shortID).Scan(&status); err != nil {
		status = memes.StatusPublished // not there: any status finds that out
	}
	return repo.RestoreMeme(ctx, mod, shortID, status, reason)
}

// appeal appeals the action the author was shown: the meme's current one.
func (e *env) appeal(ctx context.Context, repo *memes.Repo, author uuid.UUID, shortID, note string) (memes.AppealState, error) {
	var action *uuid.UUID
	_ = e.pool.QueryRow(ctx, `SELECT moderation_action_id FROM memes WHERE short_id = $1`, shortID).Scan(&action)
	shown := uuid.Nil
	if action != nil {
		shown = *action
	}
	return repo.Appeal(ctx, author, shortID, shown, note)
}

func TestRestoreIsOfTheStatusTheModeratorSaw(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author, reporter := e.person(ctx, t), e.person(ctx, t)
	a, b := e.moderator(ctx, t, "moderator"), e.moderator(ctx, t, "moderator")
	reported := func() memes.Detail {
		d, _, err := repo.Create(ctx, e.meme(author.ID))
		require.NoError(t, err)
		require.NoError(t, repo.AddReport(ctx, memes.Report{MemeShortID: d.ShortID, ReporterID: reporter.ID, Reason: "spam"}))
		return d
	}
	statusOf := func(d memes.Detail) string {
		var s string
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT status FROM memes WHERE id = $1`, d.ID).Scan(&s))
		return s
	}

	tests := []struct {
		name      string
		setup     func(d memes.Detail)
		from      string
		wantStale string
		want      string
	}{
		{name: "dismiss reports on a published meme", from: memes.StatusPublished, want: memes.StatusPublished},
		{
			name: "a dismissal opened before another moderator removed the meme", from: memes.StatusPublished, wantStale: memes.StatusRemoved, want: memes.StatusRemoved,
			setup: func(d memes.Detail) {
				_, err := repo.RemoveMeme(ctx, b.ID, d.ShortID, "hateful")
				require.NoError(t, err)
			},
		},
		{
			name: "a dismissal opened before another moderator hid the meme", from: memes.StatusPublished, wantStale: memes.StatusHidden, want: memes.StatusHidden,
			setup: func(d memes.Detail) {
				_, err := repo.HideMeme(ctx, b.ID, d.ShortID, "rude")
				require.NoError(t, err)
			},
		},
		{
			name: "a restore of a hidden meme that was removed meanwhile", from: memes.StatusHidden, wantStale: memes.StatusRemoved, want: memes.StatusRemoved,
			setup: func(d memes.Detail) {
				_, err := repo.HideMeme(ctx, b.ID, d.ShortID, "rude")
				require.NoError(t, err)
				_, err = repo.RemoveMeme(ctx, b.ID, d.ShortID, "worse")
				require.NoError(t, err)
			},
		},
		{
			name: "a restore of a hidden meme that is published already", from: memes.StatusHidden, wantStale: memes.StatusPublished, want: memes.StatusPublished,
		},
		{
			name: "a restore from the status it is in", from: memes.StatusRemoved, want: memes.StatusPublished,
			setup: func(d memes.Detail) {
				_, err := repo.RemoveMeme(ctx, b.ID, d.ShortID, "hateful")
				require.NoError(t, err)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := reported()
			if tt.setup != nil {
				tt.setup(d)
			}
			err := repo.RestoreMeme(ctx, a.ID, d.ShortID, tt.from, "ok")
			if tt.wantStale != "" {
				var st *memes.StaleError
				require.ErrorAs(t, err, &st)
				assert.Equal(t, tt.wantStale, st.State, "the current state")
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, statusOf(d))
		})
	}

	t.Run("at the same time as a removal, the meme ends removed", func(t *testing.T) {
		for range 5 {
			d := reported()
			var wg sync.WaitGroup
			var dismissed, removed error
			wg.Go(func() { dismissed = repo.RestoreMeme(ctx, a.ID, d.ShortID, memes.StatusPublished, "dismiss") })
			wg.Go(func() { _, removed = repo.RemoveMeme(ctx, b.ID, d.ShortID, "remove") })
			wg.Wait()
			require.NoError(t, removed, "a removal works from published or hidden")
			if dismissed != nil {
				require.ErrorIs(t, dismissed, memes.ErrStale)
			}
			assert.Equal(t, memes.StatusRemoved, statusOf(d), "the dismissal never republishes what was removed")
		}
	})
}

func TestAppealNamesTheActionTheAuthorWasShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	author := e.person(ctx, t)
	mod := e.moderator(ctx, t, "moderator")
	d, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)
	_, err = repo.HideMeme(ctx, mod.ID, d.ShortID, "rude")
	require.NoError(t, err)
	shown, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
	require.NoError(t, err)
	require.NotNil(t, shown.Moderation)
	hide := shown.Moderation.ActionID
	assert.Equal(t, memes.ActionHide, shown.Moderation.Action)

	// The meme is removed while the author reads the hide.
	_, err = repo.RemoveMeme(ctx, mod.ID, d.ShortID, "hateful")
	require.NoError(t, err)

	var st *memes.StaleError
	_, err = repo.Appeal(ctx, author.ID, d.ShortID, hide, "of the hide")
	require.ErrorAs(t, err, &st, "the author never saw the removal")
	assert.Equal(t, memes.StateSuperseded, st.State)
	_, err = repo.Appeal(ctx, author.ID, d.ShortID, uuid.New(), "of nothing")
	require.ErrorAs(t, err, &st)
	var appeals int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM appeals`).Scan(&appeals))
	assert.Zero(t, appeals, "nothing was filed")

	now, err := repo.GetDetail(ctx, d.ShortID, &author.ID)
	require.NoError(t, err)
	assert.Equal(t, memes.ActionRemove, now.Moderation.Action)
	assert.NotEqual(t, hide, now.Moderation.ActionID)
	_, err = repo.Appeal(ctx, author.ID, d.ShortID, now.Moderation.ActionID, "of the removal")
	require.NoError(t, err)
}

func TestDeleteSaysWhichLaneTheMemeWasIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner := e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	link, _, err := repo.Create(ctx, e.meme(owner.ID))
	require.NoError(t, err)
	inBoard := e.boardMeme(t, repo, b, owner)

	key, board, err := repo.DeleteInLane(ctx, link.ShortID, owner.ID)
	require.NoError(t, err)
	assert.Equal(t, link.ImageKey, key)
	assert.False(t, board)
	key, board, err = repo.DeleteInLane(ctx, inBoard.ShortID, owner.ID)
	require.NoError(t, err)
	assert.Equal(t, inBoard.ImageKey, key)
	assert.True(t, board)
	_, _, err = repo.DeleteInLane(ctx, inBoard.ShortID, owner.ID)
	require.ErrorIs(t, err, memes.ErrNotFound)
}
