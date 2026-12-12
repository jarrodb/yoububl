package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/users"
)

// Principal is the signed-in user of a request.
type Principal struct {
	UserID uuid.UUID
	Role   string
	// Suspended users can sign in and read but not write.
	Suspended bool
	// Handle is empty until the user has chosen one.
	Handle string
}

// IsModerator is true for a moderator or an admin.
func (p Principal) IsModerator() bool {
	return p.Role == users.RoleModerator || p.Role == users.RoleAdmin
}

type principalKey struct{}

// WithPrincipal returns ctx carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the request's principal; false for an anonymous request.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// RequireUser is the principal of a request that needs a signed-in user. An
// anonymous request gets a 401 problem, as the error.
func RequireUser(ctx context.Context) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return Principal{}, problem.Unauthorized()
	}
	return p, nil
}

// RequireActive is RequireUser for a write: a suspended user gets a 403
// problem with code suspended.
func RequireActive(ctx context.Context) (Principal, error) {
	p, err := RequireUser(ctx)
	if err != nil {
		return Principal{}, err
	}
	if p.Suspended {
		return Principal{}, problem.Forbidden("suspended", "This account is suspended and cannot make changes.")
	}
	return p, nil
}
