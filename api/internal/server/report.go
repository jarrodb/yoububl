package server

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
)

// ReportRequest is a complaint about a meme.
type ReportRequest struct {
	Reason string  `json:"reason" required:"true" enum:"hateful,sexual,harassment,spam,other"`
	Note   *string `json:"note,omitempty" maxLength:"500" description:"Required for reason other."`
}

func (h *handlers) reportMeme(ctx context.Context, p memePath, body ReportRequest) (apispec.NoContent, error) {
	user, err := auth.RequireActive(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	if !memes.ValidReason(body.Reason) {
		return apispec.NoContent{}, problem.BadRequest("reason is hateful, sexual, harassment, spam or other.")
	}
	note := ""
	if body.Note != nil {
		note = strings.TrimSpace(*body.Note)
	}
	if body.Reason == "other" && note == "" {
		return apispec.NoContent{}, problem.Unprocessable("note_required", "Say what is wrong when the reason is other.")
	}
	// PostgreSQL stores no NUL in text.
	if strings.ContainsRune(note, 0) {
		return apispec.NoContent{}, problem.Unprocessable("bad_note", "The note contains a null character. Remove it and send again.")
	}
	if utf8.RuneCountInString(note) > memes.MaxNote {
		return apispec.NoContent{}, problem.Unprocessable("note_too_long", "The note is at most 500 characters.")
	}
	hidden, err := h.memes.FileReport(ctx, memes.Report{
		MemeShortID: p.ID, ReporterID: user.UserID, Moderator: user.IsModerator(), Reason: body.Reason, Note: note,
	})
	switch {
	case err == nil:
		// The reports hid the meme: its cached copies go, after the commit.
		if hidden != nil {
			h.purge(ctx, *hidden)
		}
		return apispec.NoContent{}, nil
	case errors.Is(err, memes.ErrNotFound):
		return apispec.NoContent{}, problem.NotFound()
	case errors.Is(err, memes.ErrOwnMeme):
		return apispec.NoContent{}, problem.Unprocessable("own_meme", "You cannot report your own meme. Delete it instead.")
	case errors.Is(err, memes.ErrAccountTooNew):
		return apispec.NoContent{}, problem.Forbidden("account_too_new", "Accounts can report memes 24 hours after they sign up.")
	case errors.Is(err, memes.ErrAlreadyReported):
		return apispec.NoContent{}, problem.Conflict("already_reported", "You already reported this meme.")
	case errors.Is(err, memes.ErrBadReport):
		return apispec.NoContent{}, problem.BadRequest("The report is not valid.")
	}
	return apispec.NoContent{}, err
}
