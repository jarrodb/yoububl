package auth

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/users"
)

// Validator checks a bearer token. *TokenValidator is one.
type Validator interface {
	Validate(ctx context.Context, raw string) (*Claims, error)
}

// Resolver maps validated claims to the principal, creating the user on first
// sign-in.
type Resolver interface {
	Resolve(ctx context.Context, c *Claims) (Principal, error)
}

// UserStore is the part of the users table the resolver needs.
// *users.Repo is one.
type UserStore interface {
	Resolve(ctx context.Context, issuer, subject, role string) (users.User, error)
}

// NewResolver resolves claims to the user in store.
func NewResolver(store UserStore) Resolver { return storeResolver{store} }

type storeResolver struct{ store UserStore }

func (r storeResolver) Resolve(ctx context.Context, c *Claims) (Principal, error) {
	u, err := r.store.Resolve(ctx, c.Issuer, c.Subject, c.Role)
	if err != nil {
		return Principal{}, err
	}
	p := Principal{UserID: u.ID, Role: u.Role, Suspended: u.Status == users.StatusSuspended}
	if u.Handle != nil {
		p.Handle = *u.Handle
	}
	return p, nil
}

// Middleware, logging to log, puts the signed-in user in the request context. A request with
// no Authorization header goes on anonymous. One that carries a header that
// does not hold a valid token gets 401: a bad token is never taken for none.
func Middleware(log *slog.Logger, v Validator, res Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")
			if header == "" {
				next.ServeHTTP(w, r)
				return
			}
			raw, ok := bearer(header)
			if !ok {
				unauthorized(log, w, r, "malformed Authorization header")
				return
			}
			claims, err := v.Validate(r.Context(), raw)
			if err != nil {
				unauthorized(log, w, r, err.Error())
				return
			}
			p, err := res.Resolve(r.Context(), claims)
			if err != nil {
				log.ErrorContext(r.Context(), "resolve user failed", "error", err, "request_id", chimw.GetReqID(r.Context()))
				problem.Write(w, problem.Internal().WithInstance(problem.Instance(chimw.GetReqID(r.Context()))))
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

func bearer(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

func unauthorized(log *slog.Logger, w http.ResponseWriter, r *http.Request, reason string) {
	id := chimw.GetReqID(r.Context())
	log.WarnContext(r.Context(), "token rejected", "reason", reason, "request_id", id)
	w.Header().Set("WWW-Authenticate", problem.BearerChallenge+`, error="invalid_token"`)
	problem.Write(w, problem.Unauthorized().WithInstance(problem.Instance(id)))
}
