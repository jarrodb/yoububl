package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
)

// LikeState is a meme's likes after a like or an unlike.
type LikeState struct {
	Likes int  `json:"likes" required:"true" description:"Every like the meme has had, all time."`
	Liked bool `json:"liked" required:"true" description:"The caller likes it."`
}

// filteredDetail is the answer to a submission the word filter refuses. It
// does not say which word.
const filteredDetail = "Funnies does not take that wording. Change it and save a new meme."

func (h *handlers) submitMeme(ctx context.Context, p memePath) (MemeSubmission, error) {
	user, err := auth.RequireActive(ctx) // 401, then 403 suspended
	if err != nil {
		return MemeSubmission{}, err
	}
	sub, err := h.memes.Submit(ctx, user.UserID, p.ID, func(texts []string) bool { return h.filter.Match(texts...) })
	switch {
	case err == nil:
		return *submissionView(&sub), nil
	case errors.Is(err, memes.ErrAccountTooNew):
		return MemeSubmission{}, problem.Forbidden("account_too_new", "Accounts can submit memes 24 hours after they sign up.")
	case errors.Is(err, memes.ErrNotFound):
		return MemeSubmission{}, problem.NotFound()
	case errors.Is(err, memes.ErrNotAuthor):
		return MemeSubmission{}, problem.Forbidden("not_author", "Only the author can submit a meme.")
	case errors.Is(err, memes.ErrBoardMeme):
		return MemeSubmission{}, problem.Unprocessable("board_meme", "A meme saved to a board cannot go to Funnies.")
	case errors.Is(err, memes.ErrNotPublished):
		return MemeSubmission{}, problem.Unprocessable("not_published", "Only a published meme can be submitted.")
	case errors.Is(err, memes.ErrAlreadyFeatured):
		return MemeSubmission{}, problem.Conflict("already_featured", "This meme is already in Funnies.")
	case errors.Is(err, memes.ErrAlreadySubmitted):
		return MemeSubmission{}, problem.Conflict("already_submitted", "This meme was already submitted.")
	case errors.Is(err, memes.ErrSubmissionRejected):
		return MemeSubmission{}, problem.Conflict("rejected", "This meme was submitted and not accepted. A meme is submitted once.")
	case errors.Is(err, memes.ErrFiltered):
		return MemeSubmission{}, problem.Unprocessable("filtered", filteredDetail)
	case errors.Is(err, memes.ErrSubmitLimit):
		return MemeSubmission{}, problem.TooManyRequests("submit_limit", fmt.Sprintf("You can submit %d memes in 24 hours.", memes.MaxSubmissions))
	}
	return MemeSubmission{}, err
}

func (h *handlers) likeMeme(ctx context.Context, p memePath) (LikeState, error) {
	user, err := auth.RequireActive(ctx)
	if err != nil {
		return LikeState{}, err
	}
	st, err := h.memes.Like(ctx, user.UserID, p.ID)
	switch {
	case err == nil:
		return LikeState{Likes: st.Likes, Liked: st.Liked}, nil
	case errors.Is(err, memes.ErrNotFound):
		return LikeState{}, problem.NotFound()
	case errors.Is(err, memes.ErrOwnMeme):
		return LikeState{}, problem.Forbidden("own_meme", "You cannot like your own meme.")
	case errors.Is(err, memes.ErrLikeLimit):
		return LikeState{}, problem.TooManyRequests("like_limit", fmt.Sprintf("You can like %d memes in 24 hours.", memes.MaxLikes))
	}
	return LikeState{}, err
}

// unlikeMeme removes a like, as a suspended user may: it only reduces.
func (h *handlers) unlikeMeme(ctx context.Context, p memePath) (LikeState, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return LikeState{}, err
	}
	st, err := h.memes.Unlike(ctx, user.UserID, p.ID)
	switch {
	case err == nil:
		return LikeState{Likes: st.Likes, Liked: st.Liked}, nil
	case errors.Is(err, memes.ErrNotFound):
		return LikeState{}, problem.NotFound()
	}
	return LikeState{}, err
}
