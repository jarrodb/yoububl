package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/wordfilter"
)

// testFilter holds a harmless stand-in for a listed word.
var testFilter = wordfilter.New("blorp\nsnazzle")

func (e *saveEnv) submit(token, meme string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/api/v1/memes/"+meme+"/submission", token, nil)
}

func (e *saveEnv) feature(t *testing.T, meme string) {
	t.Helper()
	e.sql(t, `UPDATE memes SET featured_at = now() WHERE short_id = $1`, meme)
}

func TestSubmitMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{filter: testFilter})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	b := e.newBoard(t, "alice", "board")
	e.joinBoard(t, "bob", e.newInvite(t, b.ID, 7))

	// A brand new account is refused before anything else about the meme.
	mine := e.saved(t, "alice", "a fine caption")
	rec := e.submit("alice", mine.ID)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "account_too_new", decodeProblem(t, rec).Code)
	assert.Equal(t, http.StatusForbidden, e.submit("alice", "nOsUcH00").Code, "even for a meme that is not there")
	e.offset.Store(int64(25 * time.Hour))

	assert.Equal(t, http.StatusUnauthorized, e.submit("", mine.ID).Code)

	hidden := e.saved(t, "alice", "hidden")
	e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, hidden.ID)
	featured := e.saved(t, "alice", "featured")
	e.feature(t, featured.ID)
	boardMeme := decodeDetail(t, e.saveTo("alice", b.ID, "in the board", nil))
	bobsHidden := e.saved(t, "bob", "bob hidden")
	e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, bobsHidden.ID)
	rejected := e.saved(t, "alice", "rejected one")
	e.sql(t, `INSERT INTO submissions (meme_id, submitter_id, status, reason, created_at)
		SELECT id, author_id, 'rejected', 'Not funny', now() - interval '3 days' FROM memes WHERE short_id = $1`, rejected.ID)
	badText := e.saved(t, "alice", "what a blorp")
	badAdded := decodeDetail(t, e.save("alice", e.content("fine", bubble("Snazzle!")), nil))
	spaced := decodeDetail(t, e.save("alice", e.content("b l o r p"), nil))
	bobs := e.saved(t, "bob", "bob's")

	tests := []struct {
		name       string
		token      string
		meme       string
		wantStatus int
		wantCode   string
		wantDetail string
	}{
		{name: "no such meme", token: "alice", meme: "nOsUcH00", wantStatus: 404, wantCode: "not_found"},
		{name: "another user's hidden meme", token: "alice", meme: bobsHidden.ID, wantStatus: 404, wantCode: "not_found"},
		{name: "another user's meme", token: "alice", meme: bobs.ID, wantStatus: 403, wantCode: "not_author"},
		{name: "a board meme", token: "alice", meme: boardMeme.ID, wantStatus: 422, wantCode: "board_meme"},
		{name: "a board meme of another member", token: "bob", meme: boardMeme.ID, wantStatus: 403, wantCode: "not_author"},
		{name: "a hidden meme", token: "alice", meme: hidden.ID, wantStatus: 422, wantCode: "not_published"},
		{name: "a meme already in Funnies", token: "alice", meme: featured.ID, wantStatus: 409, wantCode: "already_featured"},
		{name: "a rejected meme", token: "alice", meme: rejected.ID, wantStatus: 409, wantCode: "rejected"},
		{name: "a filtered balloon", token: "alice", meme: badText.ID, wantStatus: 422, wantCode: "filtered", wantDetail: "Funnies does not take that wording. Change it and save a new meme."},
		{name: "a filtered added bubble", token: "alice", meme: badAdded.ID, wantStatus: 422, wantCode: "filtered"},
		{name: "a filtered word spread apart", token: "alice", meme: spaced.ID, wantStatus: 422, wantCode: "filtered"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.submit(tt.token, tt.meme)
			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			p := decodeProblem(t, rec)
			assert.Equal(t, tt.wantCode, p.Code)
			if tt.wantDetail != "" {
				assert.Equal(t, tt.wantDetail, p.Detail)
				assert.NotContains(t, rec.Body.String(), "blorp", "the answer does not say which word")
			}
		})
	}

	t.Run("a submission, and its state", func(t *testing.T) {
		rec := e.submit("alice", mine.ID)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		sub := decodeJSON[server.MemeSubmission](t, rec, http.StatusCreated)
		assert.Equal(t, "pending", sub.Status)
		assert.Nil(t, sub.Reason)
		assert.WithinDuration(t, time.Now().Add(25*time.Hour), sub.CreatedAt, time.Minute)

		var raw map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
		assert.Contains(t, raw, "reason", "a null reason is written")
		assert.Nil(t, raw["reason"])

		author := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+mine.ID, "alice", nil))
		require.NotNil(t, author.Submission, "the author sees it")
		assert.Equal(t, "pending", author.Submission.Status)
		for _, token := range []string{"", "bob"} {
			assert.Nil(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+mine.ID, token, nil)).Submission, "token %q", token)
		}
		list := decodeJSON[server.MyMemeList](t, e.do(http.MethodGet, "/api/v1/me/memes", "alice", nil), http.StatusOK)
		var found bool
		for _, it := range list.Items {
			if d := it.Detail(); d != nil && d.ID == mine.ID {
				found = true
				require.NotNil(t, d.Submission, "My memes shows the state")
			}
		}
		assert.True(t, found)

		rec = e.submit("alice", mine.ID)
		require.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "already_submitted", decodeProblem(t, rec).Code)

		e.sql(t, `UPDATE submissions SET status = 'rejected', reason = 'Not funny' WHERE meme_id = (SELECT id FROM memes WHERE short_id = $1)`, mine.ID)
		after := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+mine.ID, "alice", nil))
		assert.Equal(t, "rejected", after.Submission.Status)
		require.NotNil(t, after.Submission.Reason)
		assert.Equal(t, "Not funny", *after.Submission.Reason)
	})

	t.Run("three a day", func(t *testing.T) {
		e.sql(t, `UPDATE submissions SET created_at = now() - interval '3 days'`)
		var shorts []string
		for i := range 4 {
			shorts = append(shorts, e.saved(t, "alice", fmt.Sprintf("quota %d", i)).ID)
		}
		for _, s := range shorts[:3] {
			require.Equal(t, http.StatusCreated, e.submit("alice", s).Code)
		}
		rec := e.submit("alice", shorts[3])
		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		assert.Equal(t, "submit_limit", decodeProblem(t, rec).Code)
		// A deleted meme frees none of it.
		require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+shorts[0], "alice", nil).Code)
		assert.Equal(t, http.StatusTooManyRequests, e.submit("alice", shorts[3]).Code)
	})
}

func TestSubmitWhileSuspended(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{filter: testFilter})
	m := e.saved(t, "dave", "mine")
	e.offset.Store(int64(25 * time.Hour))
	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|dave'`)
	rec := e.submit("dave", m.ID)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "suspended", decodeProblem(t, rec).Code)
}

func TestLikeMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	mine := e.saved(t, "alice", "funny")
	e.feature(t, mine.ID)
	link := e.saved(t, "alice", "just a link")
	likePath := func(id string) string { return "/api/v1/memes/" + id + "/like" }

	t.Run("refusals", func(t *testing.T) {
		tests := []struct {
			name       string
			method     string
			token      string
			meme       string
			wantStatus int
			wantCode   string
		}{
			{name: "signed out", method: http.MethodPut, meme: mine.ID, wantStatus: 401, wantCode: "unauthorized"},
			{name: "signed out unlike", method: http.MethodDelete, meme: mine.ID, wantStatus: 401, wantCode: "unauthorized"},
			{name: "the author's own meme", method: http.MethodPut, token: "alice", meme: mine.ID, wantStatus: 403, wantCode: "own_meme"},
			{name: "a link meme", method: http.MethodPut, token: "bob", meme: link.ID, wantStatus: 404, wantCode: "not_found"},
			{name: "a link meme, unliked", method: http.MethodDelete, token: "bob", meme: link.ID, wantStatus: 404, wantCode: "not_found"},
			{name: "an unknown meme", method: http.MethodPut, token: "bob", meme: "nOsUcH00", wantStatus: 404, wantCode: "not_found"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				rec := e.do(tt.method, likePath(tt.meme), tt.token, nil)
				require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
				assert.Equal(t, tt.wantCode, decodeProblem(t, rec).Code)
			})
		}
	})

	t.Run("like, again, and unlike, again", func(t *testing.T) {
		for range 2 {
			rec := e.do(http.MethodPut, likePath(mine.ID), "bob", nil)
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			assert.Equal(t, server.LikeState{Likes: 1, Liked: true}, decodeJSON[server.LikeState](t, rec, http.StatusOK))
		}
		assert.Equal(t, server.LikeState{Likes: 2, Liked: true}, decodeJSON[server.LikeState](t, e.do(http.MethodPut, likePath(mine.ID), "carol", nil), http.StatusOK))

		// Every read carries it: the detail and the Funnies list.
		d := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+mine.ID, "bob", nil))
		assert.Equal(t, 2, d.Likes)
		assert.True(t, d.Liked)
		assert.False(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+mine.ID, "", nil)).Liked, "signed out")
		list := decodeJSON[server.MemeList](t, e.do(http.MethodGet, "/api/v1/memes", "carol", nil), http.StatusOK)
		require.Len(t, list.Items, 1)
		assert.Equal(t, 2, list.Items[0].Likes)
		assert.True(t, list.Items[0].Liked)
		anon := decodeJSON[server.MemeList](t, e.do(http.MethodGet, "/api/v1/memes", "", nil), http.StatusOK)
		assert.False(t, anon.Items[0].Liked)
		var raw map[string]any
		require.NoError(t, json.Unmarshal(e.do(http.MethodGet, "/api/v1/memes", "", nil).Body.Bytes(), &raw))
		assert.Contains(t, raw["items"].([]any)[0], "likes")

		for range 2 {
			assert.Equal(t, server.LikeState{Likes: 1, Liked: false}, decodeJSON[server.LikeState](t, e.do(http.MethodDelete, likePath(mine.ID), "bob", nil), http.StatusOK))
		}
	})

	t.Run("a suspended user may unlike, not like", func(t *testing.T) {
		require.Equal(t, http.StatusOK, e.do(http.MethodPut, likePath(mine.ID), "bob", nil).Code)
		e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|bob'`)
		rec := e.do(http.MethodPut, likePath(mine.ID), "bob", nil)
		require.Equal(t, http.StatusForbidden, rec.Code)
		assert.Equal(t, "suspended", decodeProblem(t, rec).Code)
		st := decodeJSON[server.LikeState](t, e.do(http.MethodDelete, likePath(mine.ID), "bob", nil), http.StatusOK)
		assert.False(t, st.Liked)
	})

	t.Run("a day's quota", func(t *testing.T) {
		var me server.Me
		require.NoError(t, json.Unmarshal(e.do(http.MethodGet, "/api/v1/me", "dave", nil).Body.Bytes(), &me))
		e.sql(t, `
			INSERT INTO memes (author_id, source_id, content, render_version, image_key, width, height, status, published_at, featured_at)
			SELECT (SELECT id FROM users WHERE subject = 'email|alice'), $1, '{"version":2,"areas":[]}', 'v', 'q' || g, 1, 1, 'published', now(), now()
			FROM generate_series(1, $2::int) g`, e.src.ID, memes.MaxLikes)
		e.sql(t, `
			INSERT INTO likes (user_id, meme_id)
			SELECT $1::uuid, id FROM memes WHERE image_key LIKE 'q%' LIMIT $2`, me.ID, memes.MaxLikes)
		rec := e.do(http.MethodPut, likePath(mine.ID), "dave", nil)
		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		assert.Equal(t, "like_limit", decodeProblem(t, rec).Code)
		// Unliking has no quota.
		var any string
		require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT short_id FROM memes WHERE image_key = 'q1'`).Scan(&any))
		assert.Equal(t, http.StatusOK, e.do(http.MethodDelete, likePath(any), "dave", nil).Code)
	})
}

func TestTopOrder(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	oldest := e.saved(t, "alice", "one")
	middle := e.saved(t, "alice", "two")
	newest := e.saved(t, "alice", "three")
	for i, m := range []string{oldest.ID, middle.ID, newest.ID} {
		e.sql(t, `UPDATE memes SET featured_at = now() - ($2::int * interval '1 hour') WHERE short_id = $1`, m, 30-i*10)
	}
	ids := func(rec interface{ Bytes() []byte }) []string {
		var l server.MemeList
		require.NoError(t, json.Unmarshal(rec.Bytes(), &l))
		var out []string
		for _, it := range l.Items {
			out = append(out, it.ID)
		}
		return out
	}
	top := func(token string) []string {
		rec := e.do(http.MethodGet, "/api/v1/memes?order=top", token, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return ids(rec.Body)
	}
	assert.Equal(t, []string{newest.ID, middle.ID, oldest.ID}, top(""), "no likes: newest featured first")

	require.Equal(t, http.StatusOK, e.do(http.MethodPut, "/api/v1/memes/"+oldest.ID+"/like", "bob", nil).Code)
	assert.Equal(t, []string{oldest.ID, newest.ID, middle.ID}, top(""), "a like moves a meme to the top")
	require.Equal(t, http.StatusOK, e.do(http.MethodPut, "/api/v1/memes/"+middle.ID+"/like", "bob", nil).Code)
	require.Equal(t, http.StatusOK, e.do(http.MethodPut, "/api/v1/memes/"+middle.ID+"/like", "carol", nil).Code)
	assert.Equal(t, []string{middle.ID, oldest.ID, newest.ID}, top("bob"))
	require.Equal(t, http.StatusOK, e.do(http.MethodDelete, "/api/v1/memes/"+middle.ID+"/like", "bob", nil).Code)
	require.Equal(t, http.StatusOK, e.do(http.MethodDelete, "/api/v1/memes/"+middle.ID+"/like", "carol", nil).Code)
	assert.Equal(t, []string{oldest.ID, newest.ID, middle.ID}, top(""), "an unlike moves it back")

	// Pages.
	rec := e.do(http.MethodGet, "/api/v1/memes?order=top&limit=2", "", nil)
	var first server.MemeList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &first))
	require.NotNil(t, first.NextCursor)
	next := e.do(http.MethodGet, "/api/v1/memes?order=top&limit=2&cursor="+*first.NextCursor, "", nil)
	assert.Equal(t, []string{middle.ID}, ids(next.Body))
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/memes?order=top&cursor=%25%25", "", nil).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodGet, "/api/v1/memes?order=best", "", nil).Code)
	assert.True(t, strings.HasPrefix(*first.NextCursor, "ey"), "an opaque cursor")
}

func TestFunniesItemsSayWhichAreMine(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	alices := e.saved(t, "alice", "alice's")
	bobs := e.saved(t, "bob", "bob's")
	e.feature(t, alices.ID)
	e.feature(t, bobs.ID)

	mine := func(token string) map[string]bool {
		rec := e.do(http.MethodGet, "/api/v1/memes", token, nil)
		list := decodeJSON[server.MemeList](t, rec, http.StatusOK)
		var raw struct {
			Items []map[string]any `json:"items"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
		out := map[string]bool{}
		for i, it := range list.Items {
			out[it.ID] = it.Mine
			assert.Contains(t, raw.Items[i], "mine", "always written")
		}
		return out
	}
	assert.Equal(t, map[string]bool{alices.ID: true, bobs.ID: false}, mine("alice"))
	assert.Equal(t, map[string]bool{alices.ID: false, bobs.ID: true}, mine("bob"))
	assert.Equal(t, map[string]bool{alices.ID: false, bobs.ID: false}, mine("carol"))
	assert.Equal(t, map[string]bool{alices.ID: false, bobs.ID: false}, mine(""), "false when signed out")

	top := decodeJSON[server.MemeList](t, e.do(http.MethodGet, "/api/v1/memes?order=top", "alice", nil), http.StatusOK)
	for _, it := range top.Items {
		assert.Equal(t, it.ID == alices.ID, it.Mine, "Top too")
	}
	mix := decodeJSON[server.MemeList](t, e.do(http.MethodGet, "/api/v1/memes?order=mix&seed=3", "bob", nil), http.StatusOK)
	for _, it := range mix.Items {
		assert.Equal(t, it.ID == bobs.ID, it.Mine, "and Mix")
	}
	assert.True(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+alices.ID, "alice", nil)).Mine, "the detail as before")
	assert.False(t, decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+alices.ID, "bob", nil)).Mine)
}
