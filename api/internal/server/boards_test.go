package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/server"
)

func (e *saveEnv) setHandle(t *testing.T, token, handle string) {
	t.Helper()
	rec := e.do(http.MethodPut, "/api/v1/me/handle", token, map[string]string{"handle": handle})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	require.Equal(t, want, rec.Code, rec.Body.String())
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v))
	return v
}

func (e *saveEnv) newBoard(t *testing.T, token, name string) server.Board {
	t.Helper()
	return decodeJSON[server.Board](t, e.do(http.MethodPost, "/api/v1/boards", token, map[string]string{"name": name}), http.StatusCreated)
}

// newInvite is alice's invite to her board.
func (e *saveEnv) newInvite(t *testing.T, board string, days int) server.CreatedInvite {
	t.Helper()
	return decodeJSON[server.CreatedInvite](t,
		e.do(http.MethodPost, "/api/v1/boards/"+board+"/invites", "alice", map[string]int{"expires_in_days": days}), http.StatusCreated)
}

func (e *saveEnv) joinBoard(t *testing.T, token string, inv server.CreatedInvite) server.Board {
	t.Helper()
	return decodeJSON[server.Board](t, e.do(http.MethodPost, "/api/v1/invites/"+inv.Token+"/join", token, nil), http.StatusOK)
}

// boardOf makes alice's board (alice and bob have handles) with bob in it.
func (e *saveEnv) boardWithMember(t *testing.T) server.Board {
	t.Helper()
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	b := e.newBoard(t, "alice", "The Funnies Club")
	e.joinBoard(t, "bob", e.newInvite(t, b.ID, 7))
	return b
}

func (e *saveEnv) saveTo(token, board, text string, extra map[string]any) *httptest.ResponseRecorder {
	body := map[string]any{"board_id": board}
	for k, v := range extra {
		body[k] = v
	}
	return e.save(token, e.content(text), body)
}

func TestBoardLifecycle(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	e.do(http.MethodGet, "/api/v1/me", "carol", nil)

	b := e.newBoard(t, "alice", "  The Funnies Club ")
	assert.Equal(t, "The Funnies Club", b.Name)
	assert.Equal(t, "owner", b.Role)
	assert.Equal(t, 1, b.MemberCount)
	require.NotNil(t, b.Owner.Handle)
	assert.Equal(t, "alice", *b.Owner.Handle)
	rec := e.do(http.MethodGet, "/api/v1/boards/"+b.ID, "alice", nil)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, b, decodeJSON[server.Board](t, rec, http.StatusOK))

	inv := e.newInvite(t, b.ID, 30)
	assert.Regexp(t, `^[A-Za-z0-9_-]{22}$`, inv.Token)
	assert.Equal(t, publicURL+"/join/"+inv.Token, inv.URL)
	assert.WithinDuration(t, time.Now().Add(30*24*time.Hour), inv.ExpiresAt, time.Minute)

	t.Run("the invite preview", func(t *testing.T) {
		pv := decodeJSON[server.InvitePreview](t, e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "", nil), http.StatusOK)
		assert.Equal(t, "The Funnies Club", pv.Board.Name)
		assert.Equal(t, 1, pv.Board.MemberCount)
		assert.Equal(t, "alice", *pv.Board.OwnerHandle)
		assert.False(t, pv.Member, "false without a token")
		assert.Nil(t, pv.Board.ID, "a link does not tell a non-member the board's ID")
		mine := decodeJSON[server.InvitePreview](t, e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "alice", nil), http.StatusOK)
		assert.True(t, mine.Member)
		require.NotNil(t, mine.Board.ID, "a member gets it, to open the board without joining")
		assert.Equal(t, b.ID, *mine.Board.ID)
		other := e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "bob", nil)
		assert.False(t, decodeJSON[server.InvitePreview](t, other, http.StatusOK).Member)
		assert.NotContains(t, other.Body.String(), b.ID, "not in the body at all")
		assert.NotContains(t, e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "", nil).Body.String(), b.ID)
		rec := e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "", nil)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	})

	t.Run("joining", func(t *testing.T) {
		rec := e.do(http.MethodPost, "/api/v1/invites/"+inv.Token+"/join", "carol", nil)
		require.Equal(t, http.StatusForbidden, rec.Code, "carol has no handle")
		assert.Equal(t, "handle_required", decodeProblem(t, rec).Code)
		assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodPost, "/api/v1/invites/"+inv.Token+"/join", "", nil).Code)

		joined := e.joinBoard(t, "bob", inv)
		assert.Equal(t, "member", joined.Role)
		assert.Equal(t, 2, joined.MemberCount)
		assert.Equal(t, 2, e.joinBoard(t, "bob", inv).MemberCount, "joining twice is a 200 and adds nobody")
		after := decodeJSON[server.InvitePreview](t, e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "bob", nil), http.StatusOK)
		assert.True(t, after.Member)
		require.NotNil(t, after.Board.ID)
		assert.Equal(t, b.ID, *after.Board.ID)
	})

	t.Run("lists", func(t *testing.T) {
		mine := decodeJSON[server.BoardList](t, e.do(http.MethodGet, "/api/v1/me/boards", "bob", nil), http.StatusOK)
		require.Len(t, mine.Items, 1)
		assert.Equal(t, b.ID, mine.Items[0].ID)
		assert.Equal(t, "member", mine.Items[0].Role)
		assert.Empty(t, decodeJSON[server.BoardList](t, e.do(http.MethodGet, "/api/v1/me/boards", "carol", nil), http.StatusOK).Items)

		members := decodeJSON[server.MemberList](t, e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/members", "bob", nil), http.StatusOK)
		require.Len(t, members.Items, 2)
		assert.Equal(t, "alice", *members.Items[0].Handle)
		assert.Equal(t, "owner", members.Items[0].Role)
		assert.Equal(t, "bob", *members.Items[1].Handle)

		invites := decodeJSON[server.InviteList](t, e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/invites", "alice", nil), http.StatusOK)
		require.Len(t, invites.Items, 1)
		assert.Equal(t, inv.ID, invites.Items[0].ID)
		rec := e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/invites", "alice", nil)
		assert.NotContains(t, rec.Body.String(), inv.Token, "no tokens in the list")
		assert.NotContains(t, rec.Body.String(), "token")
	})

	t.Run("revoking", func(t *testing.T) {
		other := e.newBoard(t, "alice", "Another")
		foreign := e.newInvite(t, other.ID, 7)
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/invites/"+foreign.ID, "alice", nil).Code, "an invite of another board")
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/invites/not-a-uuid", "alice", nil).Code)
		assert.Equal(t, http.StatusForbidden, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/invites/"+inv.ID, "bob", nil).Code)

		assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/invites/"+inv.ID, "alice", nil).Code)
		assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/invites/"+inv.ID, "alice", nil).Code, "twice is the same")
		for _, req := range []struct{ method, path string }{
			{http.MethodGet, "/api/v1/invites/" + inv.Token},
			{http.MethodPost, "/api/v1/invites/" + inv.Token + "/join"},
		} {
			rec := e.do(req.method, req.path, "alice", nil)
			require.Equal(t, http.StatusNotFound, rec.Code)
			assert.Equal(t, "invite_gone", decodeProblem(t, rec).Code)
		}
		assert.Equal(t, 2, decodeJSON[server.Board](t, e.do(http.MethodGet, "/api/v1/boards/"+b.ID, "alice", nil), http.StatusOK).MemberCount, "revoking removes no one")
	})

	t.Run("a token that cannot be one", func(t *testing.T) {
		for _, token := range []string{"short", strings.Repeat("A", 23), strings.Repeat("!", 22)} {
			rec := e.do(http.MethodGet, "/api/v1/invites/"+url.PathEscape(token), "", nil)
			require.Equal(t, http.StatusNotFound, rec.Code, token)
			assert.Equal(t, "invite_gone", decodeProblem(t, rec).Code)
		}
	})

	t.Run("leaving and removing", func(t *testing.T) {
		rec := e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/alice", "alice", nil)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Equal(t, "owner_cannot_leave", decodeProblem(t, rec).Code)
		rec = e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/alice", "bob", nil)
		require.Equal(t, http.StatusForbidden, rec.Code)
		assert.Equal(t, "not_owner", decodeProblem(t, rec).Code)
		assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/bob", "bob", nil).Code, "leaving")
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/boards/"+b.ID, "bob", nil).Code)
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/bob", "alice", nil).Code, "no longer a member")

		again := e.newInvite(t, b.ID, 1)
		e.joinBoard(t, "bob", again)
		assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/BOB", "alice", nil).Code, "the owner removes, by handle in any case")
	})

	t.Run("deleting", func(t *testing.T) {
		assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID, "alice", nil).Code)
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/boards/"+b.ID, "alice", nil).Code)
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID, "alice", nil).Code)
	})
}

func TestBoardRefusals(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	e.do(http.MethodGet, "/api/v1/me", "carol", nil)
	inv := e.newInvite(t, b.ID, 7)
	own := "/api/v1/boards/" + b.ID

	tests := []struct {
		name       string
		method     string
		path       string
		token      string
		body       any
		wantStatus int
		wantCode   string
	}{
		{name: "create signed out", method: http.MethodPost, path: "/api/v1/boards", body: `{"name":"x"}`, wantStatus: 401, wantCode: "unauthorized"},
		{name: "create with a blank name", method: http.MethodPost, path: "/api/v1/boards", token: "alice", body: `{"name":"  "}`, wantStatus: 422, wantCode: "bad_name"},
		{name: "create with a long name", method: http.MethodPost, path: "/api/v1/boards", token: "alice", body: map[string]string{"name": strings.Repeat("n", 61)}, wantStatus: 422, wantCode: "bad_name"},
		{name: "create with a control character", method: http.MethodPost, path: "/api/v1/boards", token: "alice", body: `{"name":"a\u0007b"}`, wantStatus: 422, wantCode: "bad_name"},
		{name: "create with no body", method: http.MethodPost, path: "/api/v1/boards", token: "alice", body: ``, wantStatus: 400, wantCode: "bad_request"},
		{name: "get as a stranger", method: http.MethodGet, path: own, token: "carol", wantStatus: 404, wantCode: "not_found"},
		{name: "get signed out", method: http.MethodGet, path: own, wantStatus: 401, wantCode: "unauthorized"},
		{name: "get an unknown board", method: http.MethodGet, path: "/api/v1/boards/nOsUcH00", token: "alice", wantStatus: 404, wantCode: "not_found"},
		{name: "memes as a stranger", method: http.MethodGet, path: own + "/memes", token: "carol", wantStatus: 404, wantCode: "not_found"},
		{name: "members as a stranger", method: http.MethodGet, path: own + "/members", token: "carol", wantStatus: 404, wantCode: "not_found"},
		{name: "delete as a stranger", method: http.MethodDelete, path: own, token: "carol", wantStatus: 404, wantCode: "not_found"},
		{name: "delete as a member", method: http.MethodDelete, path: own, token: "bob", wantStatus: 403, wantCode: "not_owner"},
		{name: "invite as a stranger", method: http.MethodPost, path: own + "/invites", token: "carol", body: `{}`, wantStatus: 404, wantCode: "not_found"},
		{name: "invite as a member", method: http.MethodPost, path: own + "/invites", token: "bob", body: `{}`, wantStatus: 403, wantCode: "not_owner"},
		{name: "invite for 2 days", method: http.MethodPost, path: own + "/invites", token: "alice", body: `{"expires_in_days":2}`, wantStatus: 422, wantCode: "bad_expiry"},
		{name: "invite for 0 days", method: http.MethodPost, path: own + "/invites", token: "alice", body: `{"expires_in_days":0}`, wantStatus: 422, wantCode: "bad_expiry"},
		{name: "invites listed by a member", method: http.MethodGet, path: own + "/invites", token: "bob", wantStatus: 403, wantCode: "not_owner"},
		{name: "invites listed by a stranger", method: http.MethodGet, path: own + "/invites", token: "carol", wantStatus: 404, wantCode: "not_found"},
		{name: "revoke as a member", method: http.MethodDelete, path: own + "/invites/" + inv.ID, token: "bob", wantStatus: 403, wantCode: "not_owner"},
		{name: "remove as a stranger", method: http.MethodDelete, path: own + "/members/bob", token: "carol", wantStatus: 404, wantCode: "not_found"},
		{name: "remove signed out", method: http.MethodDelete, path: own + "/members/bob", wantStatus: 401, wantCode: "unauthorized"},
		{name: "join an unknown token", method: http.MethodPost, path: "/api/v1/invites/AAAAAAAAAAAAAAAAAAAAAA/join", token: "bob", wantStatus: 404, wantCode: "invite_gone"},
		{name: "preview an unknown token", method: http.MethodGet, path: "/api/v1/invites/AAAAAAAAAAAAAAAAAAAAAA", wantStatus: 404, wantCode: "invite_gone"},
		{name: "my boards signed out", method: http.MethodGet, path: "/api/v1/me/boards", wantStatus: 401, wantCode: "unauthorized"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.do(tt.method, tt.path, tt.token, tt.body)
			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			assert.Equal(t, tt.wantCode, decodeProblem(t, rec).Code)
		})
	}

	t.Run("a board that is full", func(t *testing.T) {
		// 197 more members: with alice and bob the board has 199.
		e.sql(t, `INSERT INTO users (issuer, subject) SELECT 'https://fill/', 'f' || g FROM generate_series(1, 197) g`)
		e.sql(t, `
			INSERT INTO board_members (board_id, user_id, role)
			SELECT (SELECT id FROM boards WHERE short_id = $1), id, 'member' FROM users WHERE issuer = 'https://fill/'`, b.ID)
		e.setHandle(t, "carol", "carol")
		e.joinBoard(t, "carol", inv)
		e.setHandle(t, "dave", "dave")
		rec := e.do(http.MethodPost, "/api/v1/invites/"+inv.Token+"/join", "dave", nil)
		require.Equal(t, http.StatusConflict, rec.Code)
		assert.Equal(t, "board_full", decodeProblem(t, rec).Code)
	})
}

func TestBoardAndInviteLimits(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	b := e.newBoard(t, "alice", "first")
	for i := 1; i < memes.MaxBoards; i++ {
		e.newBoard(t, "alice", fmt.Sprintf("board %d", i))
	}
	rec := e.do(http.MethodPost, "/api/v1/boards", "alice", map[string]string{"name": "one too many"})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "board_limit", decodeProblem(t, rec).Code)

	for range memes.MaxOpenInvites {
		e.newInvite(t, b.ID, 7)
	}
	rec = e.do(http.MethodPost, "/api/v1/boards/"+b.ID+"/invites", "alice", `{}`)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "invite_limit", decodeProblem(t, rec).Code)
}

func TestInviteDefaultsToSevenDays(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	b := e.newBoard(t, "alice", "b")
	inv := decodeJSON[server.CreatedInvite](t, e.do(http.MethodPost, "/api/v1/boards/"+b.ID+"/invites", "alice", `{}`), http.StatusCreated)
	assert.WithinDuration(t, time.Now().Add(7*24*time.Hour), inv.ExpiresAt, time.Minute)
}

func TestSuspendedUsersOnBoards(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	e.setHandle(t, "carol", "carol")
	b := e.newBoard(t, "alice", "board")
	inv := e.newInvite(t, b.ID, 7)
	e.joinBoard(t, "bob", inv)
	e.joinBoard(t, "carol", inv)
	other := e.newInvite(t, b.ID, 7)
	own := "/api/v1/boards/" + b.ID

	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject IN ('email|alice', 'email|bob')`)

	tests := []struct {
		name       string
		method     string
		path       string
		token      string
		body       any
		wantStatus int
		wantCode   string
	}{
		{name: "create a board", method: http.MethodPost, path: "/api/v1/boards", token: "bob", body: `{"name":"x"}`, wantStatus: 403, wantCode: "suspended"},
		{name: "join", method: http.MethodPost, path: "/api/v1/invites/" + other.Token + "/join", token: "bob", wantStatus: 403, wantCode: "suspended"},
		{name: "issue an invite", method: http.MethodPost, path: own + "/invites", token: "alice", body: `{}`, wantStatus: 403, wantCode: "suspended"},
		{name: "save to a board", method: http.MethodPost, path: "/api/v1/memes", token: "bob", body: map[string]any{"source_id": e.src.ShortID, "board_id": b.ID, "content": e.content("x"), "idempotency_key": uuid.NewString()}, wantStatus: 403, wantCode: "suspended"},
		{name: "view the board", method: http.MethodGet, path: own, token: "bob", wantStatus: 200},
		{name: "view its memes", method: http.MethodGet, path: own + "/memes", token: "bob", wantStatus: 200},
		{name: "view its members", method: http.MethodGet, path: own + "/members", token: "bob", wantStatus: 200},
		{name: "list invites as the owner", method: http.MethodGet, path: own + "/invites", token: "alice", wantStatus: 200},
		{name: "list my boards", method: http.MethodGet, path: "/api/v1/me/boards", token: "bob", wantStatus: 200},
		{name: "leave", method: http.MethodDelete, path: own + "/members/bob", token: "bob", wantStatus: 204},
		{name: "the owner removes a member", method: http.MethodDelete, path: own + "/members/carol", token: "alice", wantStatus: 204},
		{name: "the owner revokes an invite", method: http.MethodDelete, path: own + "/invites/" + other.ID, token: "alice", wantStatus: 204},
		{name: "the owner deletes the board", method: http.MethodDelete, path: own, token: "alice", wantStatus: 204},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.do(tt.method, tt.path, tt.token, tt.body)
			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			if tt.wantCode != "" {
				assert.Equal(t, tt.wantCode, decodeProblem(t, rec).Code)
			}
		})
	}
}

func TestSuspendedMemberCannotReportBoardMeme(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	m := decodeDetail(t, e.saveTo("alice", b.ID, "in the board", nil))
	e.offset.Store(int64(25 * time.Hour))
	e.sql(t, `UPDATE users SET status = 'suspended' WHERE subject = 'email|bob'`)
	rec := e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "bob", `{"reason":"spam"}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, "suspended", decodeProblem(t, rec).Code)
}

func TestBoardMemeVisibilityThroughEveryRead(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	e.offset.Store(int64(25 * time.Hour))
	e.setHandle(t, "dave", "dave")
	e.joinBoard(t, "dave", e.newInvite(t, b.ID, 7))
	e.do(http.MethodGet, "/api/v1/me", "carol", nil)

	rec := e.saveTo("bob", b.ID, "SECRET CAPTION", nil)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	m := decodeDetail(t, rec)
	require.NotNil(t, m.Board)
	assert.Equal(t, b.ID, m.Board.ID)
	assert.Equal(t, "The Funnies Club", m.Board.Name)
	assert.False(t, m.Featured)
	assert.Contains(t, m.Image, "&exp=")
	assert.Contains(t, m.Image, "&sig=")

	get := func(token string) *httptest.ResponseRecorder {
		return e.do(http.MethodGet, "/api/v1/memes/"+m.ID, token, nil)
	}
	for _, token := range []string{"alice", "bob", "dave"} {
		rec := get(token)
		require.Equal(t, http.StatusOK, rec.Code, token)
		assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		assert.Contains(t, decodeDetail(t, rec).Image, "&sig=", "a signed URL, whoever the member")
	}
	for _, token := range []string{"", "carol"} {
		assert.Equal(t, http.StatusNotFound, get(token).Code, "token %q", token)
	}

	t.Run("the board's list", func(t *testing.T) {
		list := decodeJSON[server.MemeDetailList](t, e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/memes", "dave", nil), http.StatusOK)
		require.Len(t, list.Items, 1)
		assert.Equal(t, m.ID, list.Items[0].ID)
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/memes", "carol", nil).Code)
		assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/memes", "", nil).Code)
	})

	t.Run("the share page is the not found page", func(t *testing.T) {
		rec := e.do(http.MethodGet, "/m/"+m.ID, "", nil)
		require.Equal(t, http.StatusNotFound, rec.Code)
		body := rec.Body.String()
		assert.Contains(t, body, "Not found")
		assert.Contains(t, body, `content="noindex"`)
		for _, leak := range []string{"SECRET", "og:image", "og:description", "Funnies Club", "bob"} {
			assert.NotContains(t, body, leak)
		}
	})

	t.Run("Funnies", func(t *testing.T) {
		list := decodeJSON[server.MemeList](t, e.do(http.MethodGet, "/api/v1/memes", "", nil), http.StatusOK)
		assert.Empty(t, list.Items)
	})

	t.Run("a report", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "carol", `{"reason":"spam"}`).Code)
		assert.Equal(t, http.StatusNoContent, e.do(http.MethodPost, "/api/v1/memes/"+m.ID+"/reports", "dave", `{"reason":"spam"}`).Code)
	})

	t.Run("a remix", func(t *testing.T) {
		rec := e.save("carol", e.content("sneaky"), map[string]any{"parent_id": m.ID})
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Equal(t, "bad_parent", decodeProblem(t, rec).Code, "a parent the caller cannot see")

		rec = e.save("dave", e.content("to the link lane"), map[string]any{"parent_id": m.ID})
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Equal(t, "parent_board", decodeProblem(t, rec).Code)

		rec = e.save("dave", e.content("to another board"), map[string]any{"parent_id": m.ID, "board_id": e.newBoard(t, "dave", "dave's").ID})
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Equal(t, "parent_board", decodeProblem(t, rec).Code)

		rec = e.saveTo("dave", b.ID, "same board", map[string]any{"parent_id": m.ID})
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		remix := decodeDetail(t, rec)
		require.NotNil(t, remix.ParentID)
		assert.Equal(t, m.ID, *remix.ParentID)
	})

	t.Run("a remix of a link meme into a board", func(t *testing.T) {
		link := e.saved(t, "carol", "link")
		rec := e.saveTo("dave", b.ID, "from the link lane", map[string]any{"parent_id": link.ID})
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	})

	t.Run("save to a board that is not the caller's", func(t *testing.T) {
		rec := e.saveTo("carol", b.ID, "let me in", nil)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
		rec = e.saveTo("alice", "nOsUcH00", "nowhere", nil)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
		assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
	})

	t.Run("after the author is removed", func(t *testing.T) {
		require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/bob", "alice", nil).Code)

		assert.Equal(t, http.StatusNotFound, get("bob").Code, "even their own meme")
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/memes", "bob", nil).Code)
		assert.Equal(t, http.StatusOK, get("alice").Code, "the others still read it")

		rec := e.do(http.MethodGet, "/api/v1/me/memes", "bob", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		var raw struct {
			Items []map[string]any `json:"items"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
		var restricted map[string]any
		for _, it := range raw.Items {
			if it["id"] == m.ID {
				restricted = it
			}
		}
		require.NotNil(t, restricted)
		keys := make([]string, 0, len(restricted))
		for k := range restricted {
			keys = append(keys, k)
		}
		assert.ElementsMatch(t, []string{"id", "status", "created_at", "board", "restricted"}, keys,
			"no content, image, source, parent or author")
		assert.Equal(t, true, restricted["restricted"])
		assert.Equal(t, b.ID, restricted["board"].(map[string]any)["id"])
		assert.NotContains(t, rec.Body.String(), "SECRET")

		assert.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/memes/"+m.ID, "bob", nil).Code, "the author can delete it")
		assert.Equal(t, http.StatusNotFound, get("alice").Code)
	})
}

func TestReplayOfABoardSaveAfterRemoval(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	body := map[string]any{"source_id": e.src.ShortID, "board_id": b.ID, "content": e.content("again"), "idempotency_key": uuid.NewString()}
	require.Equal(t, http.StatusCreated, e.do(http.MethodPost, "/api/v1/memes", "bob", body).Code)
	assert.Equal(t, http.StatusOK, e.do(http.MethodPost, "/api/v1/memes", "bob", body).Code, "a replay while a member")

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID+"/members/bob", "alice", nil).Code)
	rec := e.do(http.MethodPost, "/api/v1/memes", "bob", body)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "no detail and no signed URL goes out")
	assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
	assert.NotContains(t, rec.Body.String(), "sig=")
}

func TestSaveToABoardRacingARemoval(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	before := e.objects.count()
	var once sync.Once
	e.objects.onPut = func(key string) {
		if strings.HasPrefix(key, "renders/memes/") {
			once.Do(func() {
				// The owner removes the author while the meme renders.
				e.sql(t, `DELETE FROM board_members WHERE role = 'member'`)
			})
		}
	}
	rec := e.saveTo("bob", b.ID, "too late", nil)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
	assert.Equal(t, before, e.objects.count(), "the render is not left in the bucket")
}

func TestSaveToABoardRacingItsDeletion(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	before := e.objects.count()
	var once sync.Once
	e.objects.onPut = func(key string) {
		if strings.HasPrefix(key, "renders/memes/") {
			once.Do(func() { e.sql(t, `DELETE FROM boards`) })
		}
	}
	rec := e.saveTo("bob", b.ID, "too late", nil)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
	assert.Equal(t, before, e.objects.count())
}

func TestParentHiddenDuringTheRender(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	parent := e.saved(t, "alice", "parent")
	var once sync.Once
	e.objects.onPut = func(key string) {
		// The render is done and about to be stored.
		if strings.HasPrefix(key, "renders/memes/") {
			once.Do(func() { e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, parent.ID) })
		}
	}
	before := e.objects.count()
	rec := e.save("bob", e.content("remix"), map[string]any{"parent_id": parent.ID})
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "the parent was hidden during the render")
	assert.Equal(t, "bad_parent", decodeProblem(t, rec).Code)
	assert.Equal(t, before, e.objects.count())
}

// committedThenBoardLost saves the meme, then reports the access lost, as the
// read after the insert does when the author left the board in between.
type committedThenBoardLost struct{ server.MemeStore }

func (c committedThenBoardLost) Create(ctx context.Context, n memes.NewMeme) (memes.Detail, bool, error) {
	if _, _, err := c.MemeStore.Create(ctx, n); err != nil {
		return memes.Detail{}, false, err
	}
	return memes.Detail{}, true, fmt.Errorf("%w: %w", memes.ErrCommitted, memes.ErrBadBoard)
}

func TestBoardAccessLostAfterTheInsert(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{wrapMemes: func(r *memes.Repo) server.MemeStore { return committedThenBoardLost{r} }})
	b := e.boardWithMember(t)
	before := e.objects.count()
	rec := e.saveTo("bob", b.ID, "saved, then out", nil)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
	assert.NotContains(t, rec.Body.String(), "sig=")
	assert.Equal(t, before+1, e.objects.count(), "the meme is saved, so its image stays")
}

func TestBoardDeletionDeletesImages(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	keep := e.newBoard(t, "alice", "keeper")
	a := decodeDetail(t, e.saveTo("alice", b.ID, "alice's", nil))
	m := decodeDetail(t, e.saveTo("bob", b.ID, "bob's", nil))
	k := decodeDetail(t, e.saveTo("alice", keep.ID, "kept", nil))
	keyOf := func(id string) string {
		var key string
		require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, id).Scan(&key))
		return key
	}
	aKey, mKey, kKey := keyOf(a.ID), keyOf(m.ID), keyOf(k.ID)
	require.Equal(t, http.StatusOK, e.do(http.MethodGet, a.Image+"&w=480", "", nil).Code)
	require.True(t, e.objects.has(strings.TrimSuffix(aKey, ".png")+"-w480.jpg"))

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/boards/"+b.ID, "alice", nil).Code)

	for _, key := range []string{aKey, mKey, strings.TrimSuffix(aKey, ".png") + "-w480.jpg"} {
		assert.False(t, e.objects.has(key), key)
	}
	assert.True(t, e.objects.has(kKey), "another board's image stays")
}

func TestOwnerAccountDeletionDeletesBoardImages(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	m := decodeDetail(t, e.saveTo("bob", b.ID, "bob's, in alice's board", nil))
	var key string
	require.NoError(t, e.pool.QueryRow(context.Background(), `SELECT image_key FROM memes WHERE short_id = $1`, m.ID).Scan(&key))

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/me", "alice", nil).Code)
	assert.False(t, e.objects.has(key), "the board went with its owner, and the image with it")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/boards/"+b.ID, "bob", nil).Code)
}

func TestMemberAccountDeletion(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	bobs := decodeDetail(t, e.saveTo("bob", b.ID, "bob's", nil))
	alices := decodeDetail(t, e.saveTo("alice", b.ID, "alice's", nil))

	require.Equal(t, http.StatusNoContent, e.do(http.MethodDelete, "/api/v1/me", "bob", nil).Code)
	assert.Equal(t, http.StatusOK, e.do(http.MethodGet, "/api/v1/memes/"+alices.ID, "alice", nil).Code)
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/"+bobs.ID, "alice", nil).Code)
	assert.Equal(t, 1, decodeJSON[server.Board](t, e.do(http.MethodGet, "/api/v1/boards/"+b.ID, "alice", nil), http.StatusOK).MemberCount)
}

func signedParts(t *testing.T, image string) (path string, q url.Values) {
	t.Helper()
	u, err := url.Parse(image)
	require.NoError(t, err)
	return u.Path, u.Query()
}

func TestSignedBoardImages(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	m := decodeDetail(t, e.saveTo("bob", b.ID, "board image", nil))
	other := decodeDetail(t, e.saveTo("bob", b.ID, "another", nil))
	link := e.saved(t, "alice", "a link meme")
	path, q := signedParts(t, m.Image)
	_, otherQ := signedParts(t, other.Image)

	with := func(change func(url.Values)) string {
		c := url.Values{}
		for k, v := range q {
			c[k] = append([]string(nil), v...)
		}
		change(c)
		return path + "?" + c.Encode()
	}
	version := q.Get("v")
	good := path + "?" + q.Encode()

	t.Run("accepted", func(t *testing.T) {
		rec := e.do(http.MethodGet, good, "", nil)
		require.Equal(t, http.StatusOK, rec.Code, "no token: the URL is the access")
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	})
	t.Run("widths are outside the signature", func(t *testing.T) {
		for _, w := range []string{"480", "960", "1200"} {
			rec := e.do(http.MethodGet, good+"&w="+w, "", nil)
			require.Equal(t, http.StatusOK, rec.Code, w)
			assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
			assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		}
	})
	t.Run("refused", func(t *testing.T) {
		tests := []struct{ name, path string }{
			{name: "a tampered signature", path: with(func(v url.Values) { v.Set("sig", v.Get("sig")[:len(v.Get("sig"))-2]+"AA") })},
			{name: "a signature of another meme", path: with(func(v url.Values) { v.Set("sig", otherQ.Get("sig")) })},
			{name: "a later expiry", path: with(func(v url.Values) { x, _ := strconv.Atoi(v.Get("exp")); v.Set("exp", strconv.Itoa(x+3600)) })},
			{name: "a wrong version", path: with(func(v url.Values) { v.Set("v", "000000000000") })},
			{name: "a missing signature", path: with(func(v url.Values) { v.Del("sig") })},
			{name: "a missing expiry", path: with(func(v url.Values) { v.Del("exp") })},
			{name: "neither", path: path + "?v=" + version},
			{name: "nothing", path: path},
			{name: "a signature that is not base64", path: with(func(v url.Values) { v.Set("sig", "!!!") })},
			{name: "an expiry that is not a number", path: with(func(v url.Values) { v.Set("exp", "soon") })},
			{name: "an unknown meme", path: "/api/v1/memes/nOsUcH00/image?" + q.Encode()},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				rec := e.do(http.MethodGet, tt.path, "", nil)
				require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
				assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"), "a refusal must not be cached")
				assert.NotEqual(t, "image/png", rec.Header().Get("Content-Type"))
			})
		}
		t.Run("a bad width is a bad request, uncached", func(t *testing.T) {
			rec := e.do(http.MethodGet, good+"&w=100", "", nil)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		})
	})
	t.Run("a member with a token and no signature gets nothing either", func(t *testing.T) {
		rec := e.do(http.MethodGet, path+"?v="+version, "bob", nil)
		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
	t.Run("a hidden meme's image is the signed URL's too, and nothing else gets it", func(t *testing.T) {
		e.sql(t, `UPDATE memes SET status = 'hidden' WHERE short_id = $1`, other.ID)
		_, oq := signedParts(t, other.Image)
		rec := e.do(http.MethodGet, "/api/v1/memes/"+other.ID+"/image?"+oq.Encode(), "", nil)
		require.Equal(t, http.StatusOK, rec.Code, "its author and the moderators are given such a URL")
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		rec = e.do(http.MethodGet, "/api/v1/memes/"+other.ID+"/image?v="+oq.Get("v"), "", nil)
		require.Equal(t, http.StatusNotFound, rec.Code, "unsigned")
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	})
	t.Run("conditional requests run the checks first", func(t *testing.T) {
		ok := e.do(http.MethodGet, good, "", nil)
		etag := ok.Header().Get("ETag")
		require.NotEmpty(t, etag)
		req := func(target string) *httptest.ResponseRecorder {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, http.NoBody)
			r.Header.Set("If-None-Match", etag)
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, r)
			return rec
		}
		rec := req(good)
		assert.Equal(t, http.StatusNotModified, rec.Code)
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		rec = req(with(func(v url.Values) { v.Set("sig", "AAAA") }))
		assert.Equal(t, http.StatusNotFound, rec.Code, "a bad signature is never answered 304")
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		rec = req(path)
		assert.Equal(t, http.StatusNotFound, rec.Code, "nor an unsigned request")
	})
	t.Run("expired", func(t *testing.T) {
		e.skew.Store(int64(11 * time.Minute))
		defer e.skew.Store(0)
		rec := e.do(http.MethodGet, good, "", nil)
		require.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		// A fresh fetch of the meme carries a fresh URL.
		fresh := decodeDetail(t, e.do(http.MethodGet, "/api/v1/memes/"+m.ID, "bob", nil)).Image
		assert.Equal(t, http.StatusOK, e.do(http.MethodGet, fresh, "", nil).Code)
	})
	t.Run("link images are unchanged", func(t *testing.T) {
		rec := e.do(http.MethodGet, link.Image, "", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
		rec = e.do(http.MethodGet, link.Image+"&exp=1&sig=nonsense", "", nil)
		require.Equal(t, http.StatusOK, rec.Code, "exp and sig are ignored")
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"), "but a URL with extras is not one to cache")
		rec = e.do(http.MethodGet, link.Image+"&w=480", "", nil)
		assert.Equal(t, "public, max-age=3600", rec.Header().Get("Cache-Control"))
		assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/memes/nOsUcH00/image", "", nil).Code)
		rec = e.do(http.MethodGet, "/api/v1/memes/nOsUcH00/image", "", nil)
		assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"), "a refusal is private even for no meme")
	})
}

func TestSignedURLExpiry(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	e.saveTo("bob", b.ID, "one", nil)
	e.saveTo("bob", b.ID, "two", nil)

	// A list's URLs share one expiry: ten minutes, rounded up to the minute.
	rec := e.do(http.MethodGet, "/api/v1/boards/"+b.ID+"/memes", "alice", nil)
	before := time.Now()
	list := decodeJSON[server.MemeDetailList](t, rec, http.StatusOK)
	require.Len(t, list.Items, 2)
	exps := map[string]bool{}
	for _, it := range list.Items {
		_, q := signedParts(t, it.Image)
		exps[q.Get("exp")] = true
		exp, err := strconv.ParseInt(q.Get("exp"), 10, 64)
		require.NoError(t, err)
		assert.Zero(t, exp%60, "on a minute")
		assert.GreaterOrEqual(t, exp, before.Add(10*time.Minute).Unix()-1)
		assert.LessOrEqual(t, exp, time.Now().Add(11*time.Minute).Unix())
	}
	assert.Len(t, exps, 1, "one list, one expiry")
}

func TestServerNeedsASigningKey(t *testing.T) {
	t.Parallel()
	log, err := logging.NewWriter(discard{}, "")
	require.NoError(t, err)
	for name, key := range map[string][]byte{"none": nil, "short": []byte("short")} {
		_, err := server.New(server.Deps{Log: log, Memes: fakeMemes{}, Boards: stubBoards{}, ImageSigningKey: key})
		require.Error(t, err, name)
	}
	_, err = server.New(server.Deps{Log: log, Memes: fakeMemes{}, ImageSigningKey: testSigningKey})
	require.Error(t, err, "and boards")
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func TestInviteTokensStayOutOfTheAccessLog(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	e := newSaveEnv(t, saveOptions{logTo: &logs})
	e.setHandle(t, "alice", "alice")
	e.setHandle(t, "bob", "bob")
	b := e.newBoard(t, "alice", "board")
	inv := e.newInvite(t, b.ID, 7)

	require.Equal(t, http.StatusOK, e.do(http.MethodGet, "/api/v1/invites/"+inv.Token, "", nil).Code)
	require.Equal(t, http.StatusOK, e.do(http.MethodPost, "/api/v1/invites/"+inv.Token+"/join", "bob", nil).Code)
	require.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/invites/"+inv.Token+"/nothing", "", nil).Code)
	require.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/invites/AAAAAAAAAAAAAAAAAAAAAA", "", nil).Code)

	out := logs.String()
	assert.NotContains(t, out, inv.Token, "the token is a credential")
	assert.NotContains(t, out, "AAAAAAAAAAAAAAAAAAAAAA")
	var paths []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry), line)
		if p, _ := entry["path"].(string); strings.HasPrefix(p, "/api/v1/invites/") {
			paths = append(paths, p)
		}
	}
	assert.Equal(t, []string{
		"/api/v1/invites/[redacted]",
		"/api/v1/invites/[redacted]/join",
		"/api/v1/invites/[redacted]/nothing",
		"/api/v1/invites/[redacted]",
	}, paths)
	assert.Contains(t, out, "/api/v1/boards/"+b.ID, "other paths are logged as before")
}

func TestLosingDuplicateWhoseBoardAccessWasLostKeepsNoObject(t *testing.T) {
	t.Parallel()
	e := newSaveEnv(t, saveOptions{})
	b := e.boardWithMember(t)
	var me server.Me
	require.NoError(t, json.Unmarshal(e.do(http.MethodGet, "/api/v1/me", "bob", nil).Body.Bytes(), &me))
	bob := uuid.MustParse(me.ID)
	board, err := e.repo.GetBoard(context.Background(), bob, b.ID)
	require.NoError(t, err)
	key := uuid.New()
	body := map[string]any{"source_id": e.src.ShortID, "board_id": b.ID, "content": e.content("race"), "idempotency_key": key.String()}

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	e.objects.onGet = func(k string) {
		if k == "originals/panel.png" {
			once.Do(func() {
				close(entered)
				<-release
			})
		}
	}
	slow := make(chan *httptest.ResponseRecorder, 1)
	go func() { slow <- e.do(http.MethodPost, "/api/v1/memes", "bob", body) }()
	<-entered
	// A duplicate with the same key wins, and bob is removed before the
	// loser reads the meme back.
	_, created, err := e.repo.Create(context.Background(), memes.NewMeme{
		AuthorID: bob, SourceID: e.src.ID, BoardID: &board.ID, IdempotencyKey: key, RenderVersion: "v",
		ImageKey: "renders/memes/winner.png", Width: 400, Height: 300,
		Content: memes.Content{Version: 2, Areas: []memes.AreaText{{AreaID: e.src.AreaIDs[0], Text: "race"}}},
	})
	require.NoError(t, err)
	require.True(t, created)
	e.objects.data["renders/memes/winner.png"] = []byte("winner")
	e.sql(t, `DELETE FROM board_members WHERE role = 'member'`)
	before := e.objects.count()
	close(release)

	rec := <-slow
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, "bad_board", decodeProblem(t, rec).Code)
	assert.Equal(t, before, e.objects.count(), "the loser's render is no one's, and is gone")
	assert.True(t, e.objects.has("renders/memes/winner.png"))
}
