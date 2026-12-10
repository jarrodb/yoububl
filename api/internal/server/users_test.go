package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/server"
	"github.com/jarrodb/yoububl/api/internal/testdb"
	"github.com/jarrodb/yoububl/api/internal/users"
)

const testIssuer = "https://auth.yoububl.test/"

// fakeValidator accepts the tokens it knows: the token is the subject,
// "mod:" and "admin:" prefixes set the role claim.
type fakeValidator map[string]*auth.Claims

func (f fakeValidator) Validate(_ context.Context, raw string) (*auth.Claims, error) {
	if c, ok := f[raw]; ok {
		return c, nil
	}
	return nil, auth.ErrInvalidToken
}

var tokens = fakeValidator{
	"alice":     {Issuer: testIssuer, Subject: "email|alice", Role: "user"},
	"bob":       {Issuer: testIssuer, Subject: "email|bob", Role: "user"},
	"moderator": {Issuer: testIssuer, Subject: "email|mod", Role: "moderator"},
}

type authedServer struct {
	h     http.Handler
	pool  *pgxpool.Pool
	users *users.Repo
	logs  *bytes.Buffer
}

func newAuthed(t *testing.T) authedServer {
	t.Helper()
	pool := testdb.New(t).Pool
	repo := users.New(pool)
	var logs bytes.Buffer
	log, err := logging.NewWriter(&logs, "")
	require.NoError(t, err)
	h, err := server.New(server.Deps{
		Log: log, DB: pingFunc(func(context.Context) error { return nil }),
		Users: repo, Validator: tokens,
	})
	require.NoError(t, err)
	return authedServer{h: h, pool: pool, users: repo, logs: &logs}
}

func (s authedServer) do(method, path, token, body string) *httptest.ResponseRecorder {
	var rd io.Reader = http.NoBody
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequestWithContext(context.Background(), method, path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	return rec
}

func decodeMe(t *testing.T, rec *httptest.ResponseRecorder) server.Me {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	var me server.Me
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
	return me
}

func TestMeRequiresSignIn(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	tests := []struct {
		name   string
		method string
		path   string
		token  string
		body   string
	}{
		{name: "get anonymous", method: http.MethodGet, path: "/api/v1/me"},
		{name: "set handle anonymous", method: http.MethodPut, path: "/api/v1/me/handle", body: `{"handle":"abc"}`},
		{name: "delete anonymous", method: http.MethodDelete, path: "/api/v1/me"},
		{name: "get bad token", method: http.MethodGet, path: "/api/v1/me", token: "forged"},
		{name: "bad token on a public route", method: http.MethodGet, path: "/api/v1/version", token: "forged"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := s.do(tt.method, tt.path, tt.token, tt.body)

			require.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.Contains(t, rec.Header().Get("WWW-Authenticate"), "Bearer")
			p := decodeProblem(t, rec)
			assert.Equal(t, "unauthorized", p.Code)
			assert.Contains(t, p.Instance, "urn:request:")
		})
	}
}

func TestPublicRoutesStayAnonymous(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	for _, path := range []string{"/healthz", "/readyz", "/api/v1/version"} {
		assert.Equal(t, http.StatusOK, okOrNoContent(s.do(http.MethodGet, path, "", "").Code), path)
	}
	assert.Equal(t, http.StatusOK, okOrNoContent(s.do(http.MethodGet, "/api/v1/version", "alice", "").Code), "and with a token")
}

func okOrNoContent(code int) int {
	if code == http.StatusNoContent {
		return http.StatusOK
	}
	return code
}

func TestGetMe(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	me := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", ""))
	assert.Regexp(t, `^[0-9a-f-]{36}$`, me.ID)
	assert.Nil(t, me.Handle)
	assert.Equal(t, "user", me.Role)
	assert.Equal(t, "active", me.Status)
	assert.WithinDuration(t, time.Now(), me.CreatedAt, time.Minute)
	assert.Nil(t, me.HandleChangeableAt)

	again := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", ""))
	assert.Equal(t, me, again, "the first request created the account; later ones find it")

	assert.NotEqual(t, me.ID, decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "bob", "")).ID)

	mod := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "moderator", ""))
	assert.Equal(t, "moderator", mod.Role, "the role comes from the token")
}

func TestGetMeWireFormat(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	rec := s.do(http.MethodGet, "/api/v1/me", "alice", "")
	var raw map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
	assert.Contains(t, raw, "handle", "null handle is written, not left out")
	assert.Nil(t, raw["handle"])
	assert.Contains(t, raw, "handle_changeable_at")
	assert.Nil(t, raw["handle_changeable_at"])
}

func TestSetMyHandle(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	put := func(token, body string) *httptest.ResponseRecorder {
		return s.do(http.MethodPut, "/api/v1/me/handle", token, body)
	}

	me := decodeMe(t, put("alice", `{"handle":"Mutt_Jeff"}`))
	require.NotNil(t, me.Handle)
	assert.Equal(t, "mutt_jeff", *me.Handle)
	require.NotNil(t, me.HandleChangeableAt)
	assert.WithinDuration(t, time.Now().Add(users.HandleCooldown), *me.HandleChangeableAt, time.Minute)

	assert.Equal(t, me, decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", "")), "GET /me shows the same")

	tests := []struct {
		name       string
		token      string
		body       string
		wantStatus int
		wantCode   string
		wantField  bool
		wantDetail string
	}{
		{name: "too short", token: "bob", body: `{"handle":"ab"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_handle", wantField: true},
		{name: "too long", token: "bob", body: `{"handle":"abcdefghijklmnopqrstu"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_handle", wantField: true},
		{name: "bad characters", token: "bob", body: `{"handle":"no spaces"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_handle", wantField: true},
		{name: "empty", token: "bob", body: `{"handle":""}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_handle", wantField: true},
		{name: "missing field", token: "bob", body: `{}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_handle", wantField: true},
		{name: "not json", token: "bob", body: `nope`, wantStatus: http.StatusBadRequest, wantCode: "bad_request", wantDetail: "The request body is not valid."},
		{name: "handle of the wrong type", token: "bob", body: `{"handle":5}`, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "no body", token: "bob", body: ``, wantStatus: http.StatusBadRequest, wantCode: "bad_request"},
		{name: "reserved", token: "bob", body: `{"handle":"Admin"}`, wantStatus: http.StatusConflict, wantCode: "handle_reserved"},
		{name: "taken", token: "bob", body: `{"handle":"mutt_jeff"}`, wantStatus: http.StatusConflict, wantCode: "handle_taken"},
		{name: "taken in another case", token: "bob", body: `{"handle":"MUTT_JEFF"}`, wantStatus: http.StatusConflict, wantCode: "handle_taken"},
		{name: "cooldown", token: "alice", body: `{"handle":"another"}`, wantStatus: http.StatusConflict, wantCode: "handle_cooldown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := put(tt.token, tt.body)

			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			p := decodeProblem(t, rec)
			assert.Equal(t, tt.wantCode, p.Code)
			assert.Equal(t, tt.wantStatus, p.Status)
			if tt.wantField {
				require.Len(t, p.Errors, 1)
				assert.Equal(t, "handle", p.Errors[0].Field)
			}
			if tt.wantDetail != "" {
				assert.Equal(t, tt.wantDetail, p.Detail)
			}
		})
	}

	t.Run("cooldown names the time", func(t *testing.T) {
		p := decodeProblem(t, put("alice", `{"handle":"another"}`))
		assert.Contains(t, p.Detail, me.HandleChangeableAt.UTC().Format(time.RFC3339))
	})

	t.Run("a refused change changes nothing", func(t *testing.T) {
		got := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "bob", ""))
		assert.Nil(t, got.Handle)
	})

	t.Run("the same handle again is not a change", func(t *testing.T) {
		again := decodeMe(t, put("alice", `{"handle":"MUTT_JEFF"}`))
		assert.Equal(t, me, again)
	})
}

func TestSuspended(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	me := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", ""))
	suspend(t, s, me.ID)

	got := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", ""))
	assert.Equal(t, "suspended", got.Status, "a suspended user can read")

	rec := s.do(http.MethodPut, "/api/v1/me/handle", "alice", `{"handle":"sneaky"}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	p := decodeProblem(t, rec)
	assert.Equal(t, "suspended", p.Code)

	again := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", ""))
	assert.Nil(t, again.Handle, "and cannot write")

	assert.Equal(t, http.StatusNoContent, s.do(http.MethodDelete, "/api/v1/me", "alice", "").Code, "but can delete the account")
}

func TestDeleteMe(t *testing.T) {
	t.Parallel()
	s := newAuthed(t)

	me := decodeMe(t, s.do(http.MethodPut, "/api/v1/me/handle", "alice", `{"handle":"leaving"}`))

	rec := s.do(http.MethodDelete, "/api/v1/me", "alice", "")
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Body.String())
	_, err := s.users.Get(context.Background(), mustUUID(t, me.ID))
	require.ErrorIs(t, err, users.ErrNotFound)
	assert.NotContains(t, s.logs.String(), "email|alice", "the subject is never logged")

	// The handle is free again, and the same token signs in as a new user.
	fresh := decodeMe(t, s.do(http.MethodGet, "/api/v1/me", "alice", ""))
	assert.NotEqual(t, me.ID, fresh.ID)
	assert.Nil(t, fresh.Handle)
	decodeMe(t, s.do(http.MethodPut, "/api/v1/me/handle", "bob", `{"handle":"leaving"}`))
}

func TestResolveFailureIs500(t *testing.T) {
	t.Parallel()
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)
	h, err := server.New(server.Deps{
		Log: log, DB: pingFunc(func(context.Context) error { return nil }),
		Users: brokenUsers{}, Validator: tokens,
	})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/me", http.NoBody)
	req.Header.Set("Authorization", "Bearer alice")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, "internal_error", decodeProblem(t, rec).Code)
}

func TestNewRefusesHalfAuth(t *testing.T) {
	t.Parallel()
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)

	_, err = server.New(server.Deps{Log: log, Validator: tokens})
	require.ErrorContains(t, err, "go together")
	_, err = server.New(server.Deps{Log: log, Users: brokenUsers{}})
	require.ErrorContains(t, err, "go together")
}

func TestMeWithoutAuthConfigured(t *testing.T) {
	t.Parallel()
	h, _ := newHandler(t, pingFunc(func(context.Context) error { return nil }))

	rec := do(h, http.MethodGet, "/api/v1/me")
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "no validator: every request is anonymous")
	assert.Equal(t, "unauthorized", decodeProblem(t, rec).Code)
}

type brokenUsers struct{ server.UserStore }

func (brokenUsers) Resolve(context.Context, string, string, string) (users.User, error) {
	return users.User{}, errors.New("db down")
}

func suspend(t *testing.T, s authedServer, id string) {
	t.Helper()
	_, err := s.pool.Exec(context.Background(), `UPDATE users SET status = 'suspended' WHERE id = $1`, mustUUID(t, id))
	require.NoError(t, err)
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	require.NoError(t, err)
	return id
}
