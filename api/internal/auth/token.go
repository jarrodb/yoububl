// Package auth validates the issuer's access tokens, resolves them to the
// signed-in user, and carries that user, the Principal, through a request.
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
)

// RoleClaim is the access token claim that carries the user's role: user,
// moderator, or admin. The issuer's post-login action sets it.
const RoleClaim = "https://yoububl.com/role"

// leeway is the clock skew tolerated on exp and nbf.
const leeway = 30 * time.Second

// ErrInvalidToken is any supplied token that does not validate: a bad
// signature, expired, the wrong issuer or audience, or an algorithm other
// than RS256. The reason is for logs; it never reaches a response.
var ErrInvalidToken = errors.New("invalid access token")

// Claims is the validated part of an access token. Subject identifies the
// user to the issuer and is never logged or returned by the API.
type Claims struct {
	Issuer  string
	Subject string
	// Role is user, moderator, or admin; user when the claim is absent or
	// holds anything else.
	Role string
}

type tokenClaims struct {
	jwt.RegisteredClaims
	// Role is any: a claim of another type must read as user, not reject the token.
	Role any `json:"https://yoububl.com/role"`
}

// TokenValidator validates access tokens for one issuer and audience.
type TokenValidator struct {
	issuer   string
	audience string
	keys     keyfunc.Keyfunc
}

// NewTokenValidator validates against issuer and audience, with signing keys
// from keys.
func NewTokenValidator(issuer, audience string, keys keyfunc.Keyfunc) *TokenValidator {
	return &TokenValidator{issuer: issuer, audience: audience, keys: keys}
}

// NewJWKSKeyfunc fetches the issuer's signing keys from its well-known JWKS
// document and keeps them current: an hourly refresh, and a refetch (at most
// every 5 minutes) for a token whose key ID is unknown, so a key rotation is
// picked up. The first fetch must succeed, so a wrong issuer fails at start
// rather than as a 401 on every request. ctx bounds the refresh goroutine.
func NewJWKSKeyfunc(ctx context.Context, issuer string) (keyfunc.Keyfunc, error) {
	url := strings.TrimSuffix(issuer, "/") + "/.well-known/jwks.json"
	failFirst := false
	kf, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{url}, keyfunc.Override{
		HTTPTimeout:               10 * time.Second,
		NoErrorReturnFirstHTTPReq: &failFirst,
	})
	if err != nil {
		return nil, fmt.Errorf("auth: load signing keys from %s: %w", url, err)
	}
	return kf, nil
}

// Validate checks raw's RS256 signature against the issuer's keys, and its
// expiry, issuer, and audience.
func (v *TokenValidator) Validate(ctx context.Context, raw string) (*Claims, error) {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(leeway),
	)
	var claims tokenClaims
	if _, err := parser.ParseWithClaims(raw, &claims, v.keys.KeyfuncCtx(ctx)); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if claims.Subject == "" {
		return nil, fmt.Errorf("%w: no sub claim", ErrInvalidToken)
	}
	return &Claims{Issuer: claims.Issuer, Subject: claims.Subject, Role: roleOf(claims.Role)}, nil
}

func roleOf(claim any) string {
	if s, ok := claim.(string); ok && (s == "moderator" || s == "admin") {
		return s
	}
	return "user"
}
