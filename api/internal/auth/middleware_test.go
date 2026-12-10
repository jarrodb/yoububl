package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/users"
)

type fakeUsers struct {
	got   [][3]string
	user  users.User
	err   error
	calls int
}

func (f *fakeUsers) Resolve(_ context.Context, issuer, subject, role string) (users.User, error) {
	f.calls++
	f.got = append(f.got, [3]string{issuer, subject, role})
	return f.user, f.err
}

func serve(t *testing.T, v auth.Validator, store auth.UserStore, header string) (*httptest.ResponseRecorder, *auth.Principal) {
	t.Helper()
	log, err := logging.NewWriter(io.Discard, "")
	require.NoError(t, err)
	var seen *auth.Principal
	h := auth.Middleware(log, v, auth.NewResolver(store))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.FromContext(r.Context()); ok {
			seen = &p
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", http.NoBody)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, seen
}

func TestMiddleware(t *testing.T) {
	t.Parallel()
	f := newIssuer(t)
	v := f.validator(t)
	handle := "mutt"
	id := uuid.New()
	active := users.User{ID: id, Handle: &handle, Role: users.RoleModerator, Status: users.StatusActive}
	suspended := users.User{ID: id, Role: users.RoleUser, Status: users.StatusSuspended}

	valid := "Bearer " + sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{auth.RoleClaim: "moderator"}))
	expired := "Bearer " + sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"exp": 1}))

	tests := []struct {
		name        string
		header      string
		store       *fakeUsers
		wantStatus  int
		wantCode    string
		wantP       *auth.Principal
		wantResolve [][3]string
	}{
		{name: "no header is anonymous", store: &fakeUsers{}, wantStatus: http.StatusNoContent},
		{
			name: "valid token", header: valid, store: &fakeUsers{user: active}, wantStatus: http.StatusNoContent,
			wantP:       &auth.Principal{UserID: id, Role: users.RoleModerator, Handle: "mutt"},
			wantResolve: [][3]string{{f.url, "email|abc", "moderator"}},
		},
		{
			name: "suspended user", header: valid, store: &fakeUsers{user: suspended}, wantStatus: http.StatusNoContent,
			wantP:       &auth.Principal{UserID: id, Role: users.RoleUser, Suspended: true},
			wantResolve: [][3]string{{f.url, "email|abc", "moderator"}},
		},
		{name: "expired token", header: expired, store: &fakeUsers{}, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
		{name: "garbage token", header: "Bearer nope", store: &fakeUsers{}, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
		{name: "basic scheme", header: "Basic dTpw", store: &fakeUsers{}, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
		{name: "bearer without token", header: "Bearer", store: &fakeUsers{}, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
		{name: "scheme in other case", header: "bearer " + valid[len("Bearer "):], store: &fakeUsers{user: active}, wantStatus: http.StatusNoContent,
			wantP: &auth.Principal{UserID: id, Role: users.RoleModerator, Handle: "mutt"}, wantResolve: [][3]string{{f.url, "email|abc", "moderator"}}},
		{name: "store failure", header: valid, store: &fakeUsers{err: errors.New("db down")}, wantStatus: http.StatusInternalServerError, wantCode: "internal_error",
			wantResolve: [][3]string{{f.url, "email|abc", "moderator"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec, p := serve(t, v, tt.store, tt.header)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantP, p)
			assert.Equal(t, tt.wantResolve, tt.store.got)
			if tt.wantCode == "" {
				return
			}
			var got problem.Problem
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			assert.Equal(t, tt.wantCode, got.Code)
			if tt.wantStatus == http.StatusUnauthorized {
				assert.Contains(t, rec.Header().Get("WWW-Authenticate"), "Bearer")
				assert.Contains(t, rec.Header().Get("WWW-Authenticate"), "invalid_token")
				assert.Zero(t, tt.store.calls, "a rejected token resolves no user")
			}
		})
	}
}

func TestRequire(t *testing.T) {
	t.Parallel()

	anon := context.Background()
	active := auth.WithPrincipal(anon, auth.Principal{UserID: uuid.New()})
	suspended := auth.WithPrincipal(anon, auth.Principal{UserID: uuid.New(), Suspended: true})

	tests := []struct {
		name       string
		ctx        context.Context
		require    func(context.Context) (auth.Principal, error)
		wantStatus int
		wantCode   string
	}{
		{name: "user anonymous", ctx: anon, require: auth.RequireUser, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
		{name: "user active", ctx: active, require: auth.RequireUser},
		{name: "user suspended may read", ctx: suspended, require: auth.RequireUser},
		{name: "active anonymous", ctx: anon, require: auth.RequireActive, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
		{name: "active active", ctx: active, require: auth.RequireActive},
		{name: "active suspended", ctx: suspended, require: auth.RequireActive, wantStatus: http.StatusForbidden, wantCode: "suspended"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := tt.require(tt.ctx)
			if tt.wantCode == "" {
				require.NoError(t, err)
				assert.NotEqual(t, uuid.Nil, p.UserID)
				return
			}
			var prob *problem.Problem
			require.ErrorAs(t, err, &prob)
			assert.Equal(t, tt.wantStatus, prob.Status)
			assert.Equal(t, tt.wantCode, prob.Code)
		})
	}
}

func TestPrincipalIsModerator(t *testing.T) {
	t.Parallel()
	assert.False(t, auth.Principal{Role: users.RoleUser}.IsModerator())
	assert.True(t, auth.Principal{Role: users.RoleModerator}.IsModerator())
	assert.True(t, auth.Principal{Role: users.RoleAdmin}.IsModerator())
}
