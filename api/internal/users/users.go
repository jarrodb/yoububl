// Package users reads and writes accounts: the identity a token issuer
// vouches for, the handle people see, and the role and status the API
// enforces.
package users

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Roles a user holds. The token's role claim sets it on every sign-in.
const (
	RoleUser      = "user"
	RoleModerator = "moderator"
	RoleAdmin     = "admin"
)

// Statuses of an account. A suspended user can sign in and read but not write.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
)

// HandleCooldown is how long a handle stays once set.
const HandleCooldown = 30 * 24 * time.Hour

// uniqueViolation is the SQLSTATE of a unique index refusing a row.
const uniqueViolation = "23505"

// uniqueHandleIndex is the index that holds handles unique without regard to case.
const uniqueHandleIndex = "users_handle_lower_key"

var (
	// ErrNotFound is a user that does not exist.
	ErrNotFound = errors.New("user not found")
	// ErrInvalidHandle is a handle that is not 3 to 20 of a-z, 0-9 and _.
	ErrInvalidHandle = errors.New("handle must be 3 to 20 characters of a-z, 0-9 and _")
	// ErrHandleReserved is a handle the site keeps for itself.
	ErrHandleReserved = errors.New("handle is reserved")
	// ErrHandleTaken is a handle another user holds, in any case.
	ErrHandleTaken = errors.New("handle is taken")
)

// CooldownError is a handle change refused because the last one is too recent.
type CooldownError struct {
	// Until is the first moment the handle can change.
	Until time.Time
}

func (e *CooldownError) Error() string {
	return "handle changed too recently, next change allowed " + e.Until.UTC().Format(time.RFC3339)
}

var handlePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,20}$`)

// reserved are handles no user may take.
var reserved = []string{
	"admin", "mod", "moderator", "yoububl", "api", "m", "make", "funnies",
	"support", "help", "root", "system", "null", "me",
}

// NormalizeHandle checks raw and returns the form it is stored in: lowercase.
func NormalizeHandle(raw string) (string, error) {
	if !handlePattern.MatchString(raw) {
		return "", ErrInvalidHandle
	}
	h := strings.ToLower(raw)
	if slices.Contains(reserved, h) {
		return "", ErrHandleReserved
	}
	return h, nil
}

// User is an account.
type User struct {
	ID     uuid.UUID
	Handle *string
	Role   string
	Status string
	// CreatedAt is when the user first signed in.
	CreatedAt time.Time
	// HandleChangeableAt is when the handle can next change; nil when it
	// can change now.
	HandleChangeableAt *time.Time
}

// Repo is the users table.
type Repo struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New wraps pool.
func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, now: time.Now} }

// WithClock returns a Repo that reads the time from now: the handle
// cooldown follows it. For tests.
func (r *Repo) WithClock(now func() time.Time) *Repo {
	return &Repo{pool: r.pool, now: now}
}

const userColumns = `id, handle, handle_changed_at, role, status, created_at`

func (r *Repo) scanUser(row pgx.CollectableRow) (User, error) {
	var u User
	var changedAt *time.Time
	if err := row.Scan(&u.ID, &u.Handle, &changedAt, &u.Role, &u.Status, &u.CreatedAt); err != nil {
		return User{}, err
	}
	u.CreatedAt = u.CreatedAt.UTC()
	if u.Handle != nil && changedAt != nil {
		if until := changedAt.Add(HandleCooldown).UTC(); until.After(r.now()) {
			u.HandleChangeableAt = &until
		}
	}
	return u, nil
}

func (r *Repo) one(ctx context.Context, sql string, args ...any) (User, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return User{}, err
	}
	u, err := pgx.CollectOneRow(rows, r.scanUser)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

// Resolve returns the user for a token's issuer and subject, creating it on
// first sign-in, and sets its role from the token's claim (anything but
// moderator or admin is user). The common case, a user whose role has not
// changed, is one read.
func (r *Repo) Resolve(ctx context.Context, issuer, subject, role string) (User, error) {
	if role != RoleModerator && role != RoleAdmin {
		role = RoleUser
	}
	u, err := r.one(ctx, `SELECT `+userColumns+` FROM users WHERE issuer = $1 AND subject = $2`, issuer, subject)
	if err == nil && u.Role == role {
		return u, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("resolve user: %w", err)
	}
	u, err = r.one(ctx, `
		INSERT INTO users (issuer, subject, role) VALUES ($1, $2, $3)
		ON CONFLICT (issuer, subject) DO UPDATE SET role = EXCLUDED.role, updated_at = now()
		RETURNING `+userColumns, issuer, subject, role)
	if err != nil {
		return User{}, fmt.Errorf("resolve user: %w", err)
	}
	return u, nil
}

// Get returns a user by ID.
func (r *Repo) Get(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := r.one(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("get user: %w", err)
	}
	return u, err
}

// SetHandle sets a user's handle. The first one is free; after that the
// handle changes once per HandleCooldown. Setting the handle a user already
// holds changes nothing. It returns ErrInvalidHandle, ErrHandleReserved,
// ErrHandleTaken, a *CooldownError, or ErrNotFound.
func (r *Repo) SetHandle(ctx context.Context, id uuid.UUID, raw string) (User, error) {
	handle, err := NormalizeHandle(raw)
	if err != nil {
		return User{}, err
	}
	var out User
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var current *string
		var changedAt *time.Time
		err := tx.QueryRow(ctx, `SELECT handle, handle_changed_at FROM users WHERE id = $1 FOR UPDATE`, id).
			Scan(&current, &changedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		now := r.now()
		if current != nil && *current == handle {
			rows, err := tx.Query(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id)
			if err != nil {
				return err
			}
			out, err = pgx.CollectOneRow(rows, r.scanUser)
			return err
		}
		if current != nil && changedAt != nil {
			if until := changedAt.Add(HandleCooldown); until.After(now) {
				return &CooldownError{Until: until.UTC()}
			}
		}
		rows, err := tx.Query(ctx, `
			UPDATE users SET handle = $2, handle_changed_at = $3, updated_at = $3
			WHERE id = $1 RETURNING `+userColumns, id, handle, now)
		if err != nil {
			return err
		}
		out, err = pgx.CollectOneRow(rows, r.scanUser)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == uniqueHandleIndex {
		return User{}, ErrHandleTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("set handle: %w", err)
	}
	return out, nil
}

// Delete removes a user and, by cascade, their memes. It returns
// ErrNotFound when there is no such user.
func (r *Repo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
