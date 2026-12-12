package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/server"
)

// fakePurger records what it is asked to purge.
type fakePurger struct {
	mu    sync.Mutex
	calls [][]string
	err   error
}

func (f *fakePurger) Purge(_ context.Context, urls []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string(nil), urls...))
	return f.err
}

func (f *fakePurger) take() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

// memeURLs are the URLs a purge of a link meme names.
func memeURLs(id, version string) []string {
	base := publicURL + "/api/v1/memes/" + id
	return []string{
		publicURL + "/m/" + id, base,
		base + "/image", base + "/image?v=" + version,
		base + "/image?w=480", base + "/image?v=" + version + "&w=480",
		base + "/image?w=960", base + "/image?v=" + version + "&w=960",
		base + "/image?w=1200", base + "/image?v=" + version + "&w=1200",
	}
}

func versionOf(t *testing.T, image string) string {
	t.Helper()
	_, v, ok := strings.Cut(image, "?v=")
	require.True(t, ok)
	return v
}

func (e *saveEnv) notes(t *testing.T, token string) []server.NotificationItem {
	t.Helper()
	return decodeJSON[server.NotificationList](t, e.do(http.MethodGet, "/api/v1/me/notifications", token, nil), http.StatusOK).Items
}

func TestModeratorEndpointsNeedAModerator(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "a meme")
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	e.setHandle(t, "moderator", "themod")
	e.do(http.MethodGet, "/api/v1/me", "carol", nil)
	id := uuid.NewString()

	endpoints := []struct {
		name, method, path string
		body               any
	}{
		{"submissions", http.MethodGet, "/api/v1/mod/submissions", nil},
		{"reports", http.MethodGet, "/api/v1/mod/reports", nil},
		{"appeals", http.MethodGet, "/api/v1/mod/appeals", nil},
		{"actions", http.MethodGet, "/api/v1/mod/actions", nil},
		{"counts", http.MethodGet, "/api/v1/mod/counts", nil},
		{"approve", http.MethodPost, "/api/v1/mod/submissions/" + id + "/approve", nil},
		{"reject", http.MethodPost, "/api/v1/mod/submissions/" + id + "/reject", map[string]string{"reason": "x"}},
		{"hide", http.MethodPost, "/api/v1/mod/memes/" + m.ID + "/hide", map[string]string{"reason": "x"}},
		{"remove", http.MethodPost, "/api/v1/mod/memes/" + m.ID + "/remove", map[string]string{"reason": "x"}},
		{"restore", http.MethodPost, "/api/v1/mod/memes/" + m.ID + "/restore", map[string]string{"from": "published"}},
		{"unfeature", http.MethodPost, "/api/v1/mod/memes/" + m.ID + "/unfeature", map[string]string{"reason": "x"}},
		{"suspend", http.MethodPost, "/api/v1/mod/users/bob/suspend", map[string]string{"reason": "x"}},
		{"unsuspend", http.MethodPost, "/api/v1/mod/users/bob/unsuspend", map[string]string{}},
		{"decide", http.MethodPost, "/api/v1/mod/appeals/" + id + "/decide", map[string]string{"decision": "uphold", "reason": "x"}},
	}
	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|mod2'`)
	e.do(http.MethodGet, "/api/v1/me", "mod2", nil)
	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|mod2'`)
	for _, ep := range endpoints {
		t.Run(ep.name, func(t *testing.T) {
			rec := e.do(ep.method, ep.path, "", ep.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, "signed out")
			rec = e.do(ep.method, ep.path, "alice", ep.body)
			require.Equal(t, http.StatusForbidden, rec.Code, "a plain user")
			assert.Equal(t, "not_moderator", decodeProblem(t, rec).Code)
			rec = e.do(ep.method, ep.path, "mod2", ep.body)
			require.Equal(t, http.StatusForbidden, rec.Code, "a suspended moderator")
			assert.Equal(t, "suspended", decodeProblem(t, rec).Code)
			assert.Equal(t, "no-store", e.do(ep.method, ep.path, "alice", ep.body).Header().Get("Cache-Control"))
		})
	}
}

func TestHideRemoveUnfeatureAndTheirPurges(t *testing.T) {
	t.Parallel()
	fp := &fakePurger{}
	e := newSaveEnv(t, saveOptions{purger: fp})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "moderator", "themod")
	hideBody := map[string]string{"reason": "Too rude."}

	m := e.saved(t, "alice", "to be hidden")
	version := versionOf(t, m.Image)
	rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/hide", "moderator", hideBody)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Equal(t, [][]string{memeURLs(m.ID, version)}, fp.take(), "purged once, after the commit")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil).Code)
	author := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	assert.Equal(t, "hidden", author.Status)
	require.NotNil(t, author.Moderation)
	assert.Equal(t, "hide", author.Moderation.Action)
	assert.Equal(t, "Too rude.", *author.Moderation.Reason)
	assert.True(t, author.Moderation.CanAppeal)
	assert.Nil(t, author.Moderation.Appeal)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "moderator", nil).Code, "a hidden meme is the author's alone, moderators read it in the queue")

	t.Run("a stale action purges nothing", func(t *testing.T) {
		rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/hide", "moderator", hideBody)
		require.Equal(t, http.StatusConflict, rec.Code)
		p := decodeProblem(t, rec)
		assert.Equal(t, "stale", p.Code)
		assert.Equal(t, "hidden", p.State, "the current state")
		assert.Empty(t, fp.take())
	})

	t.Run("a refused reason purges nothing", func(t *testing.T) {
		fresh := e.saved(t, "alice", "another")
		for _, reason := range []string{"", "   ", strings.Repeat("x", 301)} {
			rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+fresh.ID+"/hide", "moderator", map[string]string{"reason": reason})
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
			assert.Equal(t, "bad_reason", decodeProblem(t, rec).Code)
		}
		assert.Empty(t, fp.take())
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, "/api/v1/mod/memes/nOsUcH00/hide", "moderator", hideBody).Code)
		assert.Empty(t, fp.take())
	})

	t.Run("nothing is purged when the transaction fails", func(t *testing.T) {
		fresh := e.saved(t, "alice", "rolled back")
		e.sql(t, `ALTER TABLE notifications RENAME TO notifications_gone`)
		rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+fresh.ID+"/hide", "moderator", hideBody)
		e.sql(t, `ALTER TABLE notifications_gone RENAME TO notifications`)
		require.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Empty(t, fp.take(), "never on a rollback")
		assert.Equal(t, "published", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+fresh.ID, "alice", nil)).Status)
	})

	t.Run("remove", func(t *testing.T) {
		removed := e.saved(t, "alice", "to be removed")
		rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+removed.ID+"/remove", "moderator", map[string]string{"reason": "Hateful."})
		require.Equal(t, http.StatusNoContent, rec.Code)
		assert.Equal(t, [][]string{memeURLs(removed.ID, versionOf(t, removed.Image))}, fp.take())
		assert.Equal(t, "removed", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+removed.ID, "alice", nil)).Status)
		// Its images stay: the object is still there for an appeal.
		var key string
		require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, removed.ID).Scan(&key))
		assert.True(t, e.objects.has(key))
		rec = e.do(http.MethodPost, "/api/v1/mod/memes/"+removed.ID+"/remove", "moderator", map[string]string{"reason": "again"})
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "removed", decodeProblem(t, rec).State)
	})

	t.Run("unfeature", func(t *testing.T) {
		featured := e.saved(t, "alice", "in Funnies")
		e.feature(t, featured.ID)
		rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+featured.ID+"/unfeature", "moderator", map[string]string{"reason": "Not for Funnies."})
		require.Equal(t, http.StatusNoContent, rec.Code)
		assert.Equal(t, [][]string{memeURLs(featured.ID, versionOf(t, featured.Image))}, fp.take())
		assert.False(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+featured.ID, "", nil)).Featured)
		rec = e.do(http.MethodPost, "/api/v1/mod/memes/"+featured.ID+"/unfeature", "moderator", map[string]string{"reason": "again"})
		assert.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "not_featured", decodeProblem(t, rec).State)
		assert.Empty(t, fp.take())
	})

	t.Run("restore does not purge", func(t *testing.T) {
		rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/restore", "moderator", map[string]string{"from": "hidden"})
		require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
		assert.Empty(t, fp.take())
		assert.Equal(t, "published", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil)).Status)
		rec = e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/restore", "moderator", map[string]string{"from": "published", "reason": "again"})
		require.Equal(t, http.StatusConflict, rec.Code, "a published meme with no reports")
		assert.Equal(t, "published", decodeProblem(t, rec).State)
	})

	t.Run("a purge that fails is not the request's failure", func(t *testing.T) {
		fp.err = context.DeadlineExceeded
		defer func() { fp.err = nil }()
		fresh := e.saved(t, "alice", "cdn down")
		rec := e.do(http.MethodPost, "/api/v1/mod/memes/"+fresh.ID+"/hide", "moderator", hideBody)
		assert.Equal(t, http.StatusNoContent, rec.Code)
		assert.Len(t, fp.take(), 1, "tried once, not retried")
	})
}

func TestAutoHideIsPurged(t *testing.T) {
	t.Parallel()
	fp := &fakePurger{}
	e := newSaveEnv(t, saveOptions{purger: fp})
	e.offset.Store(int64(25 * time.Hour))
	m := e.saved(t, "alice", "reported")
	for _, token := range []string{"bob", "carol"} {
		require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", token, `{"reason":"spam"}`).Code)
	}
	assert.Empty(t, fp.take(), "two reports hide nothing")
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "dave", `{"reason":"spam"}`).Code)
	assert.Equal(t, [][]string{memeURLs(m.ID, versionOf(t, m.Image))}, fp.take())

	author := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	require.NotNil(t, author.Moderation)
	assert.Equal(t, "auto_hide", author.Moderation.Action)
	assert.Equal(t, "Hidden after reports while a moderator looks at it.", *author.Moderation.Reason)
	notes := e.notes(t, "alice")
	require.Len(t, notes, 1)
	assert.Equal(t, "meme_hidden", notes[0].Kind)
	assert.Equal(t, m.ID, *notes[0].MemeID)
	log := decodeJSON[server.ModActionList](t, e.do(http.MethodGet, "/api/v1/mod/actions", "moderator", nil), http.StatusOK)
	require.Len(t, log.Items, 1)
	assert.Equal(t, "auto_hide", log.Items[0].Action)
	assert.Nil(t, log.Items[0].ActorHandle)
}

func TestAuthorDeletionsArePurged(t *testing.T) {
	t.Parallel()
	fp := &fakePurger{}
	e := newSaveEnv(t, saveOptions{purger: fp})
	b := e.boardWithMember(t)
	m := e.saved(t, "alice", "one")
	n := e.saved(t, "alice", "two")
	boardMeme := decodeDetail(t, e.saveTo("alice", b.ID, "private", nil))
	_ = boardMeme

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+m.ID, "alice", nil).Code)
	assert.Equal(t, [][]string{memeURLs(m.ID, versionOf(t, m.Image))}, fp.take())

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/me", "alice", nil).Code)
	calls := fp.take()
	require.Len(t, calls, 1, "one purge for the account")
	assert.ElementsMatch(t, memeURLs(n.ID, versionOf(t, n.Image)), calls[0], "the link memes' URLs; a board meme is never cached")
}

func TestApprovingAndRejectingSubmissions(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{filter: testFilter})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "moderator", "themod")
	e.offset.Store(int64(25 * time.Hour))
	good := e.saved(t, "alice", "approve me")
	bad := e.saved(t, "alice", "reject me")
	require.Equal(t, http.StatusCreated, e.submit("alice", good.ID).Code)
	require.Equal(t, http.StatusCreated, e.submit("alice", bad.ID).Code)

	queue := decodeJSON[server.ModSubmissionList](t, e.do(http.MethodGet, "/api/v1/mod/submissions", "moderator", nil), http.StatusOK)
	require.Len(t, queue.Items, 2)
	first := queue.Items[0]
	assert.Equal(t, good.ID, first.Meme.ID, "oldest first")
	require.NotNil(t, first.Submitter.Handle)
	assert.Equal(t, "alice", *first.Submitter.Handle)
	assert.False(t, first.Submitter.AccountCreatedAt.IsZero())
	assert.Equal(t, "approve me", first.Meme.Content.Areas[0].Text)
	counts := decodeJSON[server.ModCounts](t, e.do(http.MethodGet, "/api/v1/mod/counts", "moderator", nil), http.StatusOK)
	assert.Equal(t, server.ModCounts{Submissions: 2}, counts)

	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/submissions/"+first.ID+"/approve", "moderator", nil).Code)
	assert.True(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+good.ID, "", nil)).Featured)
	funnies := decodeJSON[server.MemeList](t, e.do(http.MethodGet, "/api/v1/memes", "", nil), http.StatusOK)
	require.Len(t, funnies.Items, 1)
	assert.Equal(t, good.ID, funnies.Items[0].ID)
	assert.Equal(t, "submission_approved", e.notes(t, "alice")[0].Kind)

	rec := e.do(http.MethodPost, "/api/v1/mod/submissions/"+first.ID+"/approve", "moderator", nil)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "approved", decodeProblem(t, rec).State)

	second := queue.Items[1]
	rec = e.do(http.MethodPost, "/api/v1/mod/submissions/"+second.ID+"/reject", "moderator", map[string]string{"reason": ""})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "bad_reason", decodeProblem(t, rec).Code)
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/submissions/"+second.ID+"/reject", "moderator", map[string]string{"reason": "Not funny."}).Code)
	rejected := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+bad.ID, "alice", nil))
	require.NotNil(t, rejected.Submission)
	assert.Equal(t, "rejected", rejected.Submission.Status)
	assert.Equal(t, "Not funny.", *rejected.Submission.Reason)
	notes := e.notes(t, "alice")
	assert.Equal(t, "submission_rejected", notes[0].Kind)
	assert.Equal(t, "Not funny.", *notes[0].Reason)

	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, "/api/v1/mod/submissions/"+uuid.NewString()+"/approve", "moderator", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, "/api/v1/mod/submissions/not-a-uuid/reject", "moderator", map[string]string{"reason": "x"}).Code)
	assert.Empty(t, decodeJSON[server.ModSubmissionList](t, e.do(http.MethodGet, "/api/v1/mod/submissions", "moderator", nil), http.StatusOK).Items)
}

func TestSuspendingThroughTheAPI(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "moderator", "themod")
	e.setHandle(t, "mod2", "mod_two")
	e.setHandle(t, "admin", "theadmin")
	suspend := func(token, handle string) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/mod/users/"+handle+"/suspend", token, map[string]string{"reason": "Spam."})
	}

	for _, target := range []string{"themod", "mod_two", "theadmin"} {
		rec := suspend("moderator", target)
		require.Equal(t, http.StatusForbidden, rec.Code, target)
		assert.Equal(t, "protected_user", decodeProblem(t, rec).Code, target)
	}
	assert.Equal(t, http.StatusNotFound, suspend("moderator", "nobody_here").Code)
	assert.Equal(t, http.StatusUnprocessableEntity, e.do(http.MethodPost, "/api/v1/mod/users/alice/suspend", "moderator", map[string]string{"reason": " "}).Code)

	m := e.saved(t, "alice", "mine")
	require.Equal(t, http.StatusNoContent, suspend("moderator", "alice").Code)
	rec := suspend("moderator", "alice")
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "suspended", decodeProblem(t, rec).State)

	assert.Equal(t, "suspended", decodeJSON[server.Me](t, e.do(http.MethodGet, "/api/v1/me", "alice", nil), http.StatusOK).Status)
	rec = e.save("alice", e.content("blocked"), nil)
	require.Equal(t, http.StatusForbidden, rec.Code, "suspension blocks saving")
	assert.Equal(t, "suspended", decodeProblem(t, rec).Code)
	assert.Equal(t, "published", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil)).Status, "their meme stays")
	assert.Equal(t, "account_suspended", e.notes(t, "alice")[0].Kind)

	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/users/ALICE/unsuspend", "moderator", map[string]string{}).Code)
	assert.Equal(t, http.StatusCreated, e.save("alice", e.content("allowed"), nil).Code, "unsuspend restores it")
	assert.Equal(t, "account_unsuspended", e.notes(t, "alice")[0].Kind)
	rec = e.do(http.MethodPost, "/api/v1/mod/users/alice/unsuspend", "moderator", map[string]string{})
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "active", decodeProblem(t, rec).State)
}

func TestAppealsThroughTheAPI(t *testing.T) {
	t.Parallel()
	fp := &fakePurger{}
	e := newSaveEnv(t, saveOptions{purger: fp})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "moderator", "themod")
	m := e.saved(t, "alice", "mine")
	// The author appeals the action they were shown.
	appeal := func(token, id, note string) *httptest.ResponseRecorder {
		action := uuid.NewString()
		if d := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+id, "alice", nil)); d.Moderation != nil {
			action = d.Moderation.ActionID
		}
		return e.do(http.MethodPost, "/api/v1/memes/"+id+"/appeal", token, map[string]string{"action_id": action, "note": note})
	}

	rec := appeal("alice", m.ID, "it is fine")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "not_appealable", decodeProblem(t, rec).Code)
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/hide", "moderator", map[string]string{"reason": "Rude."}).Code)

	assert.Equal(t, http.StatusUnauthorized, appeal("", m.ID, "x").Code)
	assert.Equal(t, http.StatusNotFound, appeal("bob", m.ID, "mine now").Code, "not the author's")
	rec = appeal("alice", m.ID, "")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "bad_note", decodeProblem(t, rec).Code)
	assert.Equal(t, "bad_note", decodeProblem(t, appeal("alice", m.ID, strings.Repeat("x", 501))).Code)

	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|alice'`)
	rec = appeal("alice", m.ID, "I was only joking.")
	require.Equal(t, http.StatusCreated, rec.Code, "a suspended author may appeal: "+rec.Body.String())
	a := decodeJSON[server.MemeAppeal](t, rec, http.StatusCreated)
	assert.Equal(t, "pending", a.Status)
	assert.Nil(t, a.DecisionReason)
	e.sql(t, `UPDATE users SET status = 'active' WHERE subject = 'email|alice'`)
	rec = appeal("alice", m.ID, "again")
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "already_appealed", decodeProblem(t, rec).Code)

	got := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	require.NotNil(t, got.Moderation)
	assert.False(t, got.Moderation.CanAppeal)
	require.NotNil(t, got.Moderation.Appeal)
	assert.Equal(t, "pending", got.Moderation.Appeal.Status)

	queue := decodeJSON[server.ModAppealList](t, e.do(http.MethodGet, "/api/v1/mod/appeals", "moderator", nil), http.StatusOK)
	require.Len(t, queue.Items, 1)
	item := queue.Items[0]
	assert.Equal(t, "I was only joking.", item.Note)
	assert.Equal(t, "hide", item.Action.Action)
	assert.Equal(t, "Rude.", *item.Action.Reason)
	assert.Equal(t, "themod", *item.Action.ActorHandle)
	assert.Equal(t, m.ID, item.Meme.ID)
	assert.Equal(t, server.ModCounts{Appeals: 1}, decodeJSON[server.ModCounts](t, e.do(http.MethodGet, "/api/v1/mod/counts", "moderator", nil), http.StatusOK))

	decide := func(decision, reason string) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/mod/appeals/"+item.ID+"/decide", "moderator", map[string]string{"decision": decision, "reason": reason})
	}
	assert.Equal(t, http.StatusBadRequest, decide("maybe", "x").Code)
	assert.Equal(t, http.StatusUnprocessableEntity, decide("reverse", "").Code)
	fp.take()
	require.Equal(t, http.StatusNoContent, decide("reverse", "You are right.").Code)
	assert.Equal(t, "published", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil)).Status)
	rec = decide("uphold", "too late")
	require.Equal(t, http.StatusConflict, rec.Code, "final")
	assert.Equal(t, "reversed", decodeProblem(t, rec).State)
	notes := e.notes(t, "alice")
	assert.Equal(t, "appeal_reversed", notes[0].Kind)
	assert.Equal(t, "You are right.", *notes[0].Reason)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, "/api/v1/mod/appeals/"+uuid.NewString()+"/decide", "moderator", map[string]string{"decision": "uphold", "reason": "x"}).Code)
}

func TestNotificationsAPI(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	m1, m2 := e.saved(t, "alice", "one"), e.saved(t, "alice", "two")
	for _, m := range []string{m1.ID, m2.ID} {
		require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m+"/hide", "moderator", map[string]string{"reason": "Rude."}).Code)
	}

	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodGet, "/api/v1/me/notifications", "", nil).Code)
	me := decodeJSON[server.Me](t, e.do(http.MethodGet, "/api/v1/me", "alice", nil), http.StatusOK)
	assert.Equal(t, 2, me.UnreadNotifications)
	rec := e.do(http.MethodGet, "/api/v1/me/notifications?limit=1", "alice", nil)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	page := decodeJSON[server.NotificationList](t, rec, http.StatusOK)
	require.Len(t, page.Items, 1)
	require.NotNil(t, page.NextCursor)
	n := page.Items[0]
	assert.Equal(t, "meme_hidden", n.Kind)
	assert.Equal(t, m2.ID, *n.MemeID, "newest first")
	assert.Equal(t, "Rude.", *n.Reason)
	assert.False(t, n.Read)
	next := decodeJSON[server.NotificationList](t, e.do(http.MethodGet, "/api/v1/me/notifications?cursor="+*page.NextCursor, "alice", nil), http.StatusOK)
	require.Len(t, next.Items, 1)
	assert.Equal(t, m1.ID, *next.Items[0].MemeID)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/me/notifications?cursor=%25%25", "alice", nil).Code)
	assert.Empty(t, e.notes(t, "bob"), "another user's")

	read := func(token string, ids ...string) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/me/notifications/read", token, map[string][]string{"ids": ids})
	}
	unread := func() int {
		return decodeJSON[server.Me](t, e.do(http.MethodGet, "/api/v1/me", "alice", nil), http.StatusOK).UnreadNotifications
	}
	require.Equal(t, http.StatusNoContent, read("alice", n.ID).Code)
	assert.Equal(t, 1, unread())
	require.Equal(t, http.StatusNoContent, read("alice", n.ID).Code, "again")
	assert.Equal(t, 1, unread())
	require.Equal(t, http.StatusNoContent, read("alice", next.Items[0].ID, uuid.NewString()).Code, "an ID that is not there is ignored")
	assert.Zero(t, unread())

	// Another user's notification is not theirs to read.
	e.sql(t, `UPDATE notifications SET read_at = NULL`)
	assert.Equal(t, http.StatusNoContent, read("bob", n.ID).Code)
	assert.Equal(t, 2, unread(), "bob's call changed nothing of alice's")

	// Refusals.
	for name, ids := range map[string][]string{"none": {}, "not UUIDs": {"yesterday"}} {
		rec := read("alice", ids...)
		assert.Equal(t, http.StatusBadRequest, rec.Code, name)
	}
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	assert.Equal(t, http.StatusBadRequest, read("alice", tooMany...).Code, "101")
	assert.Equal(t, http.StatusNoContent, read("alice", tooMany[:100]...).Code, "100")
	assert.Equal(t, http.StatusUnauthorized, read("", n.ID).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, "/api/v1/me/notifications/read", "alice", `{"before":"2026-01-01T00:00:00Z"}`).Code, "the old body is no body")

	var raw map[string]any
	require.NoError(t, json.Unmarshal(e.do(http.MethodGet, "/api/v1/me", "alice", nil).Body.Bytes(), &raw))
	assert.Contains(t, raw, "unread_notifications")
	// The handle change answers with the count too.
	set := decodeJSON[server.Me](t, e.do(http.MethodPut, "/api/v1/me/handle", "bob", map[string]string{"handle": "bobby"}), http.StatusOK)
	assert.Zero(t, set.UnreadNotifications)
}

func TestReportsQueueAndRestoreThroughTheAPI(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	e.setHandle(t, "carol", "carol")
	e.offset.Store(int64(25 * time.Hour))
	m := e.saved(t, "alice", "reported")
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "bob", `{"reason":"other","note":"Not nice."}`).Code)

	q := decodeJSON[server.ModReportList](t, e.do(http.MethodGet, "/api/v1/mod/reports", "moderator", nil), http.StatusOK)
	require.Len(t, q.Items, 1)
	assert.Equal(t, m.ID, q.Items[0].Meme.ID)
	assert.Equal(t, 1, q.Items[0].OpenWeight)
	require.Len(t, q.Items[0].Reports, 1)
	assert.Equal(t, "other", q.Items[0].Reports[0].Reason)
	assert.Equal(t, "Not nice.", *q.Items[0].Reports[0].Note)
	assert.Equal(t, "bob", *q.Items[0].Reports[0].Reporter)
	assert.Equal(t, server.ModCounts{Reports: 1}, decodeJSON[server.ModCounts](t, e.do(http.MethodGet, "/api/v1/mod/counts", "moderator", nil), http.StatusOK))

	// Dismiss the report on a published meme.
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/restore", "moderator", map[string]string{"from": "published", "reason": "Fine."}).Code)
	assert.Empty(t, decodeJSON[server.ModReportList](t, e.do(http.MethodGet, "/api/v1/mod/reports", "moderator", nil), http.StatusOK).Items)
	assert.Empty(t, e.notes(t, "alice"), "no notification: the status did not change")
}

func TestModeratorsReadBoardMemes(t *testing.T) {
	t.Parallel()
	fp := &fakePurger{}
	e := newSaveEnv(t, saveOptions{purger: fp})
	b := e.boardWithMember(t)
	e.offset.Store(int64(25 * time.Hour))
	m := decodeDetail(t, e.saveTo("bob", b.ID, "board caption", nil))
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "alice", `{"reason":"spam"}`).Code)

	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "moderator", nil).Code, "a moderator is no board member")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "moderator", `{"reason":"spam"}`).Code)

	q := decodeJSON[server.ModReportList](t, e.do(http.MethodGet, "/api/v1/mod/reports", "moderator", nil), http.StatusOK)
	require.Len(t, q.Items, 1, "but the queue shows it")
	item := q.Items[0].Meme
	assert.Equal(t, "board caption", item.Content.Areas[0].Text)
	require.NotNil(t, item.Board)
	assert.Equal(t, b.ID, item.Board.ID)
	assert.Contains(t, item.Image, "&sig=", "its image is a signed URL, as for members")
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, item.Image, "", nil).Code)

	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/hide", "moderator", map[string]string{"reason": "Rude."}).Code)
	assert.Empty(t, fp.take(), "a board meme is never cached: nothing to purge")
	assert.Equal(t, "hidden", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "bob", nil)).Status)
}

func TestHiddenMemeImagesReachItsAuthorAndModerators(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.offset.Store(int64(25 * time.Hour))

	for _, action := range []string{"hide", "remove"} {
		t.Run(action, func(t *testing.T) {
			m := e.saved(t, "alice", "caption of the "+action)
			assert.NotContains(t, m.Image, "sig=", "a published link meme keeps its public URL")
			public := e.do(http.MethodGet, m.Image, "", nil)
			require.Equal(t, http.StatusOK, public.Code)
			assert.Equal(t, "public, max-age=3600", public.Header().Get("Cache-Control"))

			require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/"+action, "moderator", map[string]string{"reason": "No."}).Code)

			// The old public URL no longer works, for anyone.
			for _, token := range []string{"", "alice", "bob", "moderator"} {
				rec := e.do(http.MethodGet, m.Image, token, nil)
				require.Equal(t, http.StatusNotFound, rec.Code, "token %q", token)
				assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			}

			// The author's detail carries a signed URL.
			mine := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
			require.Contains(t, mine.Image, "&sig=")
			require.Contains(t, mine.Image, "&exp=")
			rec := e.do(http.MethodGet, mine.Image, "", nil)
			require.Equal(t, http.StatusOK, rec.Code, "the URL is the access: no token")
			assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
			assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			for _, w := range []string{"480", "960"} {
				rec := e.do(http.MethodGet, mine.Image+"&w="+w, "", nil)
				require.Equal(t, http.StatusOK, rec.Code, "width "+w)
				assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
				assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			}

			// So does My memes.
			list := decodeJSON[server.MyMemeList](t, e.do(http.MethodGet, "/api/v1/me/memes", "alice", nil), http.StatusOK)
			var inList string
			for _, it := range list.Items {
				if d := it.Detail(); d != nil && d.ID == m.ID {
					inList = d.Image
				}
			}
			assert.Contains(t, inList, "&sig=")

			// A stranger gets no URL: the meme is not theirs to read.
			for _, token := range []string{"", "bob"} {
				assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, token, nil).Code, "token %q", token)
			}

			// A moderator reads it in the queues, with a signed URL of its own.
			e.sql(t, `INSERT INTO reports (meme_id, reporter_id, reason, weight)
				SELECT m.id, (SELECT id FROM users WHERE subject = 'email|alice'), 'spam', 1 FROM memes m WHERE m.short_id = $1
				ON CONFLICT DO NOTHING`, m.ID)
			q := decodeJSON[server.ModReportList](t, e.do(http.MethodGet, "/api/v1/mod/reports", "moderator", nil), http.StatusOK)
			var modImage string
			for _, it := range q.Items {
				if it.Meme.ID == m.ID {
					modImage = it.Meme.Image
				}
			}
			require.Contains(t, modImage, "&sig=", "a hidden meme in the queue")
			assert.Equal(t, http.StatusOK, e.do(http.MethodGet, modImage, "", nil).Code)

			t.Run("refusals", func(t *testing.T) {
				path, q := signedParts(t, mine.Image)
				with := func(change func(url.Values)) string {
					c := url.Values{}
					for k, v := range q {
						c[k] = append([]string(nil), v...)
					}
					change(c)
					return path + "?" + c.Encode()
				}
				tests := []struct{ name, target string }{
					{name: "no signature", target: path + "?v=" + q.Get("v")},
					{name: "a tampered signature", target: with(func(v url.Values) { v.Set("sig", "AAAA"+v.Get("sig")[4:]) })},
					{name: "a later expiry", target: with(func(v url.Values) { x, _ := strconv.Atoi(v.Get("exp")); v.Set("exp", strconv.Itoa(x+600)) })},
					{name: "another version", target: with(func(v url.Values) { v.Set("v", "000000000000") })},
					{name: "no exp", target: with(func(v url.Values) { v.Del("exp") })},
				}
				for _, tt := range tests {
					rec := e.do(http.MethodGet, tt.target, "alice", nil)
					require.Equal(t, http.StatusNotFound, rec.Code, tt.name+": a token does not help")
					assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"), tt.name)
				}
				// Expired.
				e.skew.Store(int64(11 * time.Minute))
				defer e.skew.Store(0)
				rec := e.do(http.MethodGet, mine.Image, "", nil)
				require.Equal(t, http.StatusNotFound, rec.Code, "expired")
				assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			})

			// Restored: public again, with the public URL, and the signed one
			// still works as an ordinary public image.
			require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/restore", "moderator", map[string]string{"from": map[string]string{"hide": "hidden", "remove": "removed"}[action]}).Code)
			back := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil))
			assert.NotContains(t, back.Image, "sig=")
			rec = e.do(http.MethodGet, back.Image, "", nil)
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
		})
	}
}

func TestAnUnrelatedUnsignedImageStaysNotFound(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "mine")
	e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, m.ID)
	for _, token := range []string{"", "alice", "bob", "moderator"} {
		rec := e.do(http.MethodGet, "/api/v1/memes/"+m.ID+"/image", token, nil)
		require.Equal(t, http.StatusNotFound, rec.Code, "token %q", token)
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	}
	rec := e.do(http.MethodGet, "/api/v1/memes/"+m.ID+"/image?w=480", "alice", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestImageAvailableSaysWhetherTheImageCanBeFetched(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.offset.Store(int64(25 * time.Hour))
	m := e.saved(t, "alice", "mine")
	read := func(token string) server.MemeDetail {
		return decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, token, nil))
	}
	fetch := func(d server.MemeDetail) int { return e.do(http.MethodGet, d.Image, "", nil).Code }

	d := read("alice")
	assert.True(t, d.ImageAvailable, "a published meme")
	assert.True(t, d.Available)
	assert.Equal(t, http.StatusOK, fetch(d))

	e.sql(t, `UPDATE sources SET status = 'withdrawn'`)
	d = read("alice")
	assert.False(t, d.ImageAvailable, "a published meme whose panel was withdrawn has no image")
	assert.False(t, d.Available)
	assert.Equal(t, http.StatusNotFound, fetch(d))
	assert.NotContains(t, d.Image, "sig=", "and no signed URL for it")
	list := decodeJSON[server.MyMemeList](t, e.do(http.MethodGet, "/api/v1/me/memes", "alice", nil), http.StatusOK)
	require.Len(t, list.Items, 1)
	assert.False(t, list.Items[0].Detail().ImageAvailable)

	// Hidden, with the panel still withdrawn: the author and the moderators
	// read it, and its image comes with the signed URL.
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/hide", "moderator", map[string]string{"reason": "x"}).Code)
	d = read("alice")
	assert.True(t, d.ImageAvailable, "hidden: the image is the author's to see")
	assert.False(t, d.Available, "though the meme is not available to anyone")
	assert.Contains(t, d.Image, "sig=")
	assert.Equal(t, http.StatusOK, fetch(d))

	e.sql(t, `UPDATE sources SET status = 'approved'`)
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/remove", "moderator", map[string]string{"reason": "x"}).Code)
	d = read("alice")
	assert.True(t, d.ImageAvailable)
	assert.True(t, d.Status == "removed")
	assert.Equal(t, http.StatusOK, fetch(d))

	// The queue reads it as a moderator does.
	e.sql(t, `INSERT INTO reports (meme_id, reporter_id, reason, weight)
		SELECT m.id, (SELECT id FROM users WHERE subject = 'email|alice'), 'spam', 1 FROM memes m WHERE m.short_id = $1`, m.ID)
	q := decodeJSON[server.ModReportList](t, e.do(http.MethodGet, "/api/v1/mod/reports", "moderator", nil), http.StatusOK)
	require.Len(t, q.Items, 1)
	assert.True(t, q.Items[0].Meme.ImageAvailable)
	assert.Equal(t, http.StatusOK, fetch(q.Items[0].Meme))

	// A withdrawn panel's published meme, in the queue: still no image.
	other := e.saved(t, "alice", "other")
	e.sql(t, `UPDATE sources SET status = 'withdrawn'`)
	e.sql(t, `INSERT INTO reports (meme_id, reporter_id, reason, weight)
		SELECT m.id, (SELECT id FROM users WHERE subject = 'email|alice'), 'spam', 1 FROM memes m WHERE m.short_id = $1`, other.ID)
	q = decodeJSON[server.ModReportList](t, e.do(http.MethodGet, "/api/v1/mod/reports", "moderator", nil), http.StatusOK)
	for _, it := range q.Items {
		if it.Meme.ID == other.ID {
			assert.False(t, it.Meme.ImageAvailable)
			assert.Equal(t, http.StatusNotFound, fetch(it.Meme))
		}
	}
}

func TestOnlyTheCanonicalImageURLsAreCachedPublicly(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	m := e.saved(t, "alice", "cache me")
	v := versionOf(t, m.Image)
	base := "/api/v1/memes/" + m.ID + "/image"

	tests := []struct {
		name  string
		query string
		cache string
	}{
		{name: "no query", query: "", cache: "public, max-age=3600"},
		{name: "the version", query: "?v=" + v, cache: "public, max-age=3600"},
		{name: "a width", query: "?w=480", cache: "public, max-age=3600"},
		{name: "the version and a width, in that order", query: "?v=" + v + "&w=960", cache: "public, max-age=3600"},
		{name: "the other order", query: "?w=960&v=" + v, cache: "private, no-store"},
		{name: "an extra parameter", query: "?v=" + v + "&utm=x", cache: "private, no-store"},
		{name: "an extra parameter first", query: "?x=1&v=" + v, cache: "private, no-store"},
		{name: "a width written differently", query: "?w=0480", cache: "private, no-store"},
		{name: "a signature on a public meme", query: "?v=" + v + "&exp=1&sig=x", cache: "private, no-store"},
		{name: "an empty extra", query: "?v=" + v + "&", cache: "private, no-store"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.do(http.MethodGet, base+tt.query, "", nil)
			require.Equal(t, http.StatusOK, rec.Code, "still served")
			assert.Equal(t, tt.cache, rec.Header().Get("Cache-Control"))
		})
	}

	t.Run("a wrong version is still 404, never cached", func(t *testing.T) {
		rec := e.do(http.MethodGet, base+"?v=000000000000", "", nil)
		require.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	})
}

func TestRestoreNamesTheStatusSeen(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.offset.Store(int64(25 * time.Hour))
	m := e.saved(t, "alice", "reported")
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "bob", `{"reason":"spam"}`).Code)
	restore := func(token string, body any) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/restore", token, body)
	}

	for name, body := range map[string]any{"no from": map[string]string{}, "an unknown from": map[string]string{"from": "draft"}, "no body": ""} {
		assert.Equal(t, http.StatusBadRequest, restore("moderator", body).Code, name)
	}

	// Moderator A opens "Dismiss reports" on a published meme; B removes it.
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/remove", "mod2", map[string]string{"reason": "Hateful."}).Code)
	rec := restore("moderator", map[string]string{"from": "published", "reason": "dismiss"})
	require.Equal(t, http.StatusConflict, rec.Code)
	p := decodeProblem(t, rec)
	assert.Equal(t, "stale", p.Code)
	assert.Equal(t, "removed", p.State, "the current state")
	assert.Equal(t, "removed", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil)).Status, "still removed")

	require.Equal(t, http.StatusNoContent, restore("moderator", map[string]string{"from": "removed"}).Code)
	assert.Equal(t, "published", decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "", nil)).Status)
}

func TestAppealNamesTheActionShownThroughTheAPI(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	m := e.saved(t, "alice", "mine")
	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/hide", "moderator", map[string]string{"reason": "Rude."}).Code)

	shown := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	require.NotNil(t, shown.Moderation)
	_, err := uuid.Parse(shown.Moderation.ActionID)
	require.NoError(t, err, "the action's ID is in the detail")

	require.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/mod/memes/"+m.ID+"/remove", "mod2", map[string]string{"reason": "Worse."}).Code)
	appeal := func(action, note string) *httptest.ResponseRecorder {
		return e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/appeal", "alice", map[string]string{"action_id": action, "note": note})
	}
	rec := appeal(shown.Moderation.ActionID, "of the hide")
	require.Equal(t, http.StatusConflict, rec.Code)
	p := decodeProblem(t, rec)
	assert.Equal(t, "stale", p.Code)
	assert.Equal(t, "superseded", p.State)
	assert.Equal(t, http.StatusBadRequest, appeal("not-a-uuid", "x").Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/appeal", "alice", map[string]string{"note": "no action"}).Code)

	now := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "alice", nil))
	assert.NotEqual(t, shown.Moderation.ActionID, now.Moderation.ActionID)
	require.Equal(t, http.StatusCreated, appeal(now.Moderation.ActionID, "of the removal").Code)
}

func TestDeletingABoardMemePurgesNothing(t *testing.T) {
	t.Parallel()
	fp := &fakePurger{}
	e := newSaveEnv(t, saveOptions{purger: fp})
	b := e.boardWithMember(t)
	inBoard := decodeDetail(t, e.saveTo("alice", b.ID, "private", nil))
	link := e.saved(t, "alice", "public")

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+inBoard.ID, "alice", nil).Code)
	assert.Empty(t, fp.take(), "a board meme is never cached publicly")
	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+link.ID, "alice", nil).Code)
	assert.Equal(t, [][]string{memeURLs(link.ID, versionOf(t, link.Image))}, fp.take(), "a link meme is")
}

func TestAWidthMadeAcrossATakedownIsNotCached(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	hidden := false
	m := e.saved(t, "alice", "taken down while the width is made")
	e.objects.onPut = func(key string) {
		// The width is stored: a moderator hides the meme, and its purge goes
		// out, while the request that started before it is still running.
		if strings.HasSuffix(key, "-w480.jpg") && !hidden {
			hidden = true
			e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, m.ID)
		}
	}
	rec := e.do(http.MethodGet, m.Image+"&w=480", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code, "no public answer for a meme that is gone from the public")
	assert.NotEqual(t, "image/jpeg", rec.Header().Get("Content-Type"), "no image went out")
	assert.NotContains(t, rec.Header().Get("Cache-Control"), "public")

	// And an untouched meme's width is cached as ever.
	other := e.saved(t, "alice", "left alone")
	e.objects.onPut = nil
	rec = e.do(http.MethodGet, other.Image+"&w=480", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
}
