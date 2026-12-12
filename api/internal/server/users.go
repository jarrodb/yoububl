package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/users"
)

// UserStore is what the handlers and the sign-in middleware use of the users
// table. *users.Repo satisfies it.
type UserStore interface {
	auth.UserStore
	Get(ctx context.Context, id uuid.UUID) (users.User, error)
	SetHandle(ctx context.Context, id uuid.UUID, handle string) (users.User, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// Me is the signed-in user's account.
type Me struct {
	ID                  string     `json:"id" required:"true" format:"uuid"`
	Handle              *string    `json:"handle" required:"true" description:"The name shown on the user's memes; null until the user chooses one."`
	Role                string     `json:"role" required:"true" enum:"user,moderator,admin" description:"Set from the sign-in token on every request."`
	Status              string     `json:"status" required:"true" enum:"active,suspended" description:"A suspended user can sign in and read but not write."`
	CreatedAt           time.Time  `json:"created_at" required:"true"`
	HandleChangeableAt  *time.Time `json:"handle_changeable_at" required:"true" description:"When the handle can next change; null when it can change now."`
	UnreadNotifications int        `json:"unread_notifications" required:"true" description:"Notifications from moderators not yet marked read."`
}

// SetHandleRequest is the handle to take.
type SetHandleRequest struct {
	Handle string `json:"handle" required:"true" minLength:"3" maxLength:"20" pattern:"^[A-Za-z0-9_]{3,20}$" description:"3 to 20 of a-z, 0-9 and _, in any case; stored lowercase."`
}

func meOf(u users.User) Me {
	return Me{
		ID: u.ID.String(), Handle: u.Handle, Role: u.Role, Status: u.Status,
		CreatedAt: u.CreatedAt, HandleChangeableAt: u.HandleChangeableAt,
	}
}

func (h *handlers) getMe(ctx context.Context) (Me, error) {
	p, err := auth.RequireUser(ctx)
	if err != nil {
		return Me{}, err
	}
	u, err := h.users.Get(ctx, p.UserID)
	if errors.Is(err, users.ErrNotFound) {
		// Deleted since the middleware resolved the token.
		return Me{}, problem.Unauthorized()
	}
	if err != nil {
		return Me{}, err
	}
	me := meOf(u)
	if h.memes != nil {
		if me.UnreadNotifications, err = h.memes.UnreadNotifications(ctx, u.ID); err != nil {
			return Me{}, err
		}
	}
	return me, nil
}

func (h *handlers) setMyHandle(ctx context.Context, body SetHandleRequest) (Me, error) {
	p, err := auth.RequireActive(ctx)
	if err != nil {
		return Me{}, err
	}
	u, err := h.users.SetHandle(ctx, p.UserID, body.Handle)
	var cooldown *users.CooldownError
	switch {
	case err == nil:
		me := meOf(u)
		if h.memes != nil {
			if me.UnreadNotifications, err = h.memes.UnreadNotifications(ctx, u.ID); err != nil {
				return Me{}, err
			}
		}
		return me, nil
	case errors.Is(err, users.ErrInvalidHandle):
		return Me{}, problem.New(http.StatusBadRequest, "invalid_handle", "Bad Request", "The handle is not valid.").
			WithErrors(problem.FieldError{Field: "handle", Detail: users.ErrInvalidHandle.Error()})
	case errors.Is(err, users.ErrHandleReserved):
		return Me{}, problem.Conflict("handle_reserved", "That handle is reserved.")
	case errors.Is(err, users.ErrHandleTaken):
		return Me{}, problem.Conflict("handle_taken", "Another user has that handle.")
	case errors.As(err, &cooldown):
		return Me{}, problem.Conflict("handle_cooldown", fmt.Sprintf(
			"The handle changed recently. It can change again at %s.", cooldown.Until.UTC().Format(time.RFC3339)))
	case errors.Is(err, users.ErrNotFound):
		return Me{}, problem.Unauthorized()
	}
	return Me{}, err
}

func (h *handlers) deleteMe(ctx context.Context) (apispec.NoContent, error) {
	p, err := auth.RequireUser(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	// The memes' repo deletes the user with them, so the keys of their
	// images are those of every save that committed before the delete.
	var keys []string
	var public []memes.Affected
	if h.memes != nil {
		if keys, public, err = h.memes.DeleteAccountPurge(ctx, p.UserID); err != nil {
			return apispec.NoContent{}, err
		}
	} else if err = h.users.Delete(ctx, p.UserID); err != nil && !errors.Is(err, users.ErrNotFound) {
		return apispec.NoContent{}, err
	}
	if len(keys) > 0 {
		h.deleteImages(ctx, keys...)
	}
	h.purge(ctx, public...)
	h.log.InfoContext(ctx, "account deleted", "user_id", p.UserID.String())
	return apispec.NoContent{}, nil
}
