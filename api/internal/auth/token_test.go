package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/auth"
)

const (
	testAudience = "https://yoububl.test/api"
	testKID      = "key-1"
)

// issuerFixture is an issuer: a JWKS endpoint and the key behind it.
type issuerFixture struct {
	url string // the issuer, trailing slash included
	key *rsa.PrivateKey
}

func newIssuer(t *testing.T) *issuerFixture {
	t.Helper()
	key := newKey(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": testKID,
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &issuerFixture{url: srv.URL + "/", key: key}
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return key
}

func (f *issuerFixture) validator(t *testing.T) *auth.TokenValidator {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	keys, err := auth.NewJWKSKeyfunc(ctx, f.url)
	require.NoError(t, err)
	return auth.NewTokenValidator(f.url, testAudience, keys)
}

// claims is a valid set of claims, which a test then breaks.
func (f *issuerFixture) claims(extra map[string]any) jwt.MapClaims {
	c := jwt.MapClaims{
		"iss": f.url,
		"sub": "email|abc",
		"aud": []string{testAudience},
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(),
	}
	for k, v := range extra {
		if v == nil {
			delete(c, k)
			continue
		}
		c[k] = v
	}
	return c
}

func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	tok.Header["kid"] = testKID
	s, err := tok.SignedString(key)
	require.NoError(t, err)
	return s
}

func TestValidate(t *testing.T) {
	t.Parallel()
	f := newIssuer(t)
	v := f.validator(t)
	other := newKey(t)

	tests := []struct {
		name    string
		token   string
		wantErr bool
		want    auth.Claims
	}{
		{
			name:  "valid user",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(nil)),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{
			name:  "audience among several",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"aud": []string{"https://x/userinfo", testAudience}})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{
			name:  "audience as a string",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"aud": testAudience})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{
			name:  "moderator claim",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{auth.RoleClaim: "moderator"})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "moderator"},
		},
		{
			name:  "admin claim",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{auth.RoleClaim: "admin"})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "admin"},
		},
		{
			name:  "unknown role is user",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{auth.RoleClaim: "root"})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{
			name:  "role of another type is user",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{auth.RoleClaim: 7})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{
			name:  "empty role is user",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{auth.RoleClaim: ""})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{
			name:  "just expired is within the leeway",
			token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"exp": time.Now().Add(-5 * time.Second).Unix()})),
			want:  auth.Claims{Issuer: f.url, Subject: "email|abc", Role: "user"},
		},
		{name: "expired", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}))},
		{name: "no expiry", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"exp": nil}))},
		{name: "not yet valid", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"nbf": time.Now().Add(time.Hour).Unix()}))},
		{name: "wrong audience", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"aud": []string{"https://other/api"}}))},
		{name: "no audience", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"aud": nil}))},
		{name: "wrong issuer", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"iss": "https://evil.test/"}))},
		{name: "no subject", wantErr: true, token: sign(t, jwt.SigningMethodRS256, f.key, f.claims(map[string]any{"sub": nil}))},
		{name: "signed by another key", wantErr: true, token: sign(t, jwt.SigningMethodRS256, other, f.claims(nil))},
		{name: "alg none", wantErr: true, token: sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, f.claims(nil))},
		{name: "HS256", wantErr: true, token: sign(t, jwt.SigningMethodHS256, []byte("secret"), f.claims(nil))},
		{name: "RS384", wantErr: true, token: sign(t, jwt.SigningMethodRS384, f.key, f.claims(nil))},
		{name: "garbage", wantErr: true, token: "not.a.token"},
		{name: "empty", wantErr: true, token: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := v.Validate(context.Background(), tt.token)
			if tt.wantErr {
				require.ErrorIs(t, err, auth.ErrInvalidToken)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, *got)
		})
	}
}

func TestJWKSFirstFetchMustSucceed(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	_, err := auth.NewJWKSKeyfunc(ctx, srv.URL+"/")
	require.Error(t, err)
}
