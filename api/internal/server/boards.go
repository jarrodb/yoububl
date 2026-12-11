package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
)

// BoardStore is what the handlers read and write boards through. *memes.Repo
// satisfies it.
type BoardStore interface {
	CreateBoard(ctx context.Context, owner uuid.UUID, name string) (memes.Board, error)
	GetBoard(ctx context.Context, viewer uuid.UUID, shortID string) (memes.Board, error)
	ListBoards(ctx context.Context, user uuid.UUID, cursor string, limit int) (memes.BoardPage, error)
	DeleteBoard(ctx context.Context, user uuid.UUID, shortID string) (imageKeys []string, err error)
	ListBoardMemes(ctx context.Context, viewer uuid.UUID, shortID, cursor string, limit int) (memes.DetailPage, error)
	ListMembers(ctx context.Context, viewer uuid.UUID, shortID string) ([]memes.Member, error)
	RemoveMember(ctx context.Context, actor uuid.UUID, shortID, handle string) error
	CreateInvite(ctx context.Context, actor uuid.UUID, shortID string, days int) (memes.Invite, error)
	ListInvites(ctx context.Context, actor uuid.UUID, shortID string) ([]memes.Invite, error)
	RevokeInvite(ctx context.Context, actor uuid.UUID, shortID string, invite uuid.UUID) error
	PreviewInvite(ctx context.Context, token string, viewer *uuid.UUID) (memes.InvitePreview, error)
	JoinInvite(ctx context.Context, user uuid.UUID, token string) (memes.Board, error)
}

// Board is a board as one of its members sees it.
type Board struct {
	ID          string     `json:"id" required:"true" description:"Short public ID; the board's page is /b/{id}."`
	Name        string     `json:"name" required:"true"`
	Role        string     `json:"role" required:"true" enum:"owner,member" description:"The caller's role."`
	Owner       BoardOwner `json:"owner" required:"true"`
	MemberCount int        `json:"member_count" required:"true"`
	CreatedAt   time.Time  `json:"created_at" required:"true"`
}

// BoardOwner is who owns a board.
type BoardOwner struct {
	Handle *string `json:"handle" required:"true" description:"Null while the owner has not chosen one."`
}

// BoardList is a page of the caller's boards.
type BoardList struct {
	Items      []Board `json:"items" required:"true"`
	NextCursor *string `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// Member is a member of a board.
type Member struct {
	Handle   *string   `json:"handle" required:"true" description:"Null while the member has not chosen one; the owner may be without one."`
	Role     string    `json:"role" required:"true" enum:"owner,member"`
	JoinedAt time.Time `json:"joined_at" required:"true"`
}

// MemberList is a board's members, the owner first.
type MemberList struct {
	Items []Member `json:"items" required:"true"`
}

// CreateBoardRequest is a board to make.
type CreateBoardRequest struct {
	Name string `json:"name" required:"true" minLength:"1" maxLength:"60" description:"1 to 60 characters after trimming, no control characters."`
}

// ExpiryDays is the days an invite lasts: 1, 7 or 30.
type ExpiryDays int

// Enum lists the values, as numbers: the enum tag would write them as strings.
func (ExpiryDays) Enum() []any { return []any{1, 7, 30} }

// CreateInviteRequest is an invite to make.
type CreateInviteRequest struct {
	ExpiresInDays *ExpiryDays `json:"expires_in_days,omitempty" description:"1, 7 (the default) or 30."`
}

// CreatedInvite is a new invite. The token is shown here only.
type CreatedInvite struct {
	ID        string    `json:"id" required:"true" format:"uuid"`
	Token     string    `json:"token" required:"true" description:"Shown once; only its hash is kept."`
	URL       string    `json:"url" required:"true" description:"The link to share: the site's /join/{token}."`
	ExpiresAt time.Time `json:"expires_at" required:"true"`
}

// InviteSummary is an open invite, without its token.
type InviteSummary struct {
	ID        string    `json:"id" required:"true" format:"uuid"`
	CreatedAt time.Time `json:"created_at" required:"true"`
	ExpiresAt time.Time `json:"expires_at" required:"true"`
}

// InviteList is a board's open invites.
type InviteList struct {
	Items []InviteSummary `json:"items" required:"true"`
}

// InvitePreview is what an invite link shows before joining.
type InvitePreview struct {
	Board     InviteBoard `json:"board" required:"true"`
	ExpiresAt time.Time   `json:"expires_at" required:"true"`
	Member    bool        `json:"member" required:"true" description:"The caller already belongs to the board. False without a token."`
}

// InviteBoard is the board an invite is for.
type InviteBoard struct {
	ID          *string `json:"id,omitempty" description:"The board's short ID, only when member is true: a link does not tell anyone else the ID."`
	Name        string  `json:"name" required:"true"`
	OwnerHandle *string `json:"owner_handle" required:"true"`
	MemberCount int     `json:"member_count" required:"true"`
}

type boardPath struct {
	ID string `path:"id" pattern:"^[A-Za-z0-9_-]{8}$" description:"The board's short ID."`
}

type boardMemberPath struct {
	ID     string `path:"id" pattern:"^[A-Za-z0-9_-]{8}$" description:"The board's short ID."`
	Handle string `path:"handle" description:"The member's handle."`
}

type boardInvitePath struct {
	ID       string `path:"id" pattern:"^[A-Za-z0-9_-]{8}$" description:"The board's short ID."`
	InviteID string `path:"invite_id" format:"uuid" description:"The invite's ID."`
}

type invitePath struct {
	Token string `path:"token" pattern:"^[A-Za-z0-9_-]{22}$" description:"The invite token from its link."`
}

type listBoardsQuery struct {
	Cursor *string `query:"cursor" description:"A next_cursor from the previous page."`
	Limit  *int    `query:"limit" minimum:"1" maximum:"100" description:"Page size, 24 when absent."`
}

var inviteTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

func boardView(b memes.Board) Board {
	return Board{
		ID: b.ShortID, Name: b.Name, Role: b.Role, Owner: BoardOwner{Handle: b.OwnerHandle},
		MemberCount: b.MemberCount, CreatedAt: b.CreatedAt,
	}
}

// boardProblem is the answer to a refusal from the boards repo; an error it
// does not know passes through, to be a 500.
func boardProblem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, memes.ErrNotFound):
		return problem.NotFound()
	case errors.Is(err, memes.ErrNotOwner):
		return problem.Forbidden("not_owner", "Only the board's owner can do this.")
	case errors.Is(err, memes.ErrOwnerCannotLeave):
		return problem.Unprocessable("owner_cannot_leave", "The owner cannot leave the board. Delete it instead.")
	case errors.Is(err, memes.ErrBadName):
		return problem.Unprocessable("bad_name", "A board's name is 1 to 60 characters, with no control characters.")
	case errors.Is(err, memes.ErrBoardLimit):
		return problem.Unprocessable("board_limit", "You can own 20 boards.")
	case errors.Is(err, memes.ErrBoardFull):
		return problem.Conflict("board_full", "The board has 200 members, the most it holds.")
	case errors.Is(err, memes.ErrInviteLimit):
		return problem.Unprocessable("invite_limit", "The board has 20 open invites. Revoke one first.")
	case errors.Is(err, memes.ErrBadExpiry):
		return problem.Unprocessable("bad_expiry", "An invite lasts 1, 7 or 30 days.")
	case errors.Is(err, memes.ErrInviteGone):
		return problem.New(http.StatusNotFound, "invite_gone", "Not Found", "This invite expired or was revoked.")
	case errors.Is(err, memes.ErrBadCursor):
		return problem.BadRequest("The cursor is not one this API issued.")
	}
	return err
}

func (h *handlers) createBoard(ctx context.Context, body CreateBoardRequest) (Board, error) {
	user, err := auth.RequireActive(ctx)
	if err != nil {
		return Board{}, err
	}
	b, err := h.boards.CreateBoard(ctx, user.UserID, body.Name)
	if err != nil {
		return Board{}, boardProblem(err)
	}
	return boardView(b), nil
}

func (h *handlers) listMyBoards(ctx context.Context, q listBoardsQuery) (BoardList, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return BoardList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.boards.ListBoards(ctx, user.UserID, cursor, limit)
	if err != nil {
		return BoardList{}, boardProblem(err)
	}
	out := BoardList{Items: make([]Board, 0, len(page.Items))}
	for _, b := range page.Items {
		out.Items = append(out.Items, boardView(b))
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

func (h *handlers) getBoard(ctx context.Context, p boardPath) (Board, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return Board{}, err
	}
	b, err := h.boards.GetBoard(ctx, user.UserID, p.ID)
	if err != nil {
		return Board{}, boardProblem(err)
	}
	return boardView(b), nil
}

// deleteBoard deletes the board, as a suspended owner may: it only reduces
// access.
func (h *handlers) deleteBoard(ctx context.Context, p boardPath) (apispec.NoContent, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	keys, err := h.boards.DeleteBoard(ctx, user.UserID, p.ID)
	if err != nil {
		return apispec.NoContent{}, boardProblem(err)
	}
	if len(keys) > 0 {
		h.deleteImages(ctx, keys...)
	}
	return apispec.NoContent{}, nil
}

func (h *handlers) listBoardMemes(ctx context.Context, p boardPath, q listBoardsQuery) (MemeDetailList, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return MemeDetailList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.boards.ListBoardMemes(ctx, user.UserID, p.ID, cursor, limit)
	if err != nil {
		return MemeDetailList{}, boardProblem(err)
	}
	out := MemeDetailList{Items: make([]MemeDetail, 0, len(page.Items))}
	for _, d := range page.Items {
		out.Items = append(out.Items, h.memeDetail(d, &user.UserID))
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

func (h *handlers) listBoardMembers(ctx context.Context, p boardPath) (MemberList, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return MemberList{}, err
	}
	members, err := h.boards.ListMembers(ctx, user.UserID, p.ID)
	if err != nil {
		return MemberList{}, boardProblem(err)
	}
	out := MemberList{Items: make([]Member, 0, len(members))}
	for _, m := range members {
		out.Items = append(out.Items, Member{Handle: m.Handle, Role: m.Role, JoinedAt: m.JoinedAt})
	}
	return out, nil
}

// removeBoardMember lets the owner remove a member and a member leave. A
// suspended user may do either: both only reduce access.
func (h *handlers) removeBoardMember(ctx context.Context, p boardMemberPath) (apispec.NoContent, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	if err := h.boards.RemoveMember(ctx, user.UserID, p.ID, p.Handle); err != nil {
		return apispec.NoContent{}, boardProblem(err)
	}
	return apispec.NoContent{}, nil
}

func (h *handlers) createBoardInvite(ctx context.Context, p boardPath, body CreateInviteRequest) (CreatedInvite, error) {
	user, err := auth.RequireActive(ctx)
	if err != nil {
		return CreatedInvite{}, err
	}
	days := memes.DefaultInviteDays
	if body.ExpiresInDays != nil {
		days = int(*body.ExpiresInDays)
	}
	inv, err := h.boards.CreateInvite(ctx, user.UserID, p.ID, days)
	if err != nil {
		return CreatedInvite{}, boardProblem(err)
	}
	return CreatedInvite{ID: inv.ID.String(), Token: inv.Token, URL: h.publicURL + "/join/" + inv.Token, ExpiresAt: inv.ExpiresAt}, nil
}

func (h *handlers) listBoardInvites(ctx context.Context, p boardPath) (InviteList, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return InviteList{}, err
	}
	invites, err := h.boards.ListInvites(ctx, user.UserID, p.ID)
	if err != nil {
		return InviteList{}, boardProblem(err)
	}
	out := InviteList{Items: make([]InviteSummary, 0, len(invites))}
	for _, i := range invites {
		out.Items = append(out.Items, InviteSummary{ID: i.ID.String(), CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt})
	}
	return out, nil
}

// revokeBoardInvite revokes, as a suspended owner may: it only reduces access.
func (h *handlers) revokeBoardInvite(ctx context.Context, p boardInvitePath) (apispec.NoContent, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	id, err := uuid.Parse(p.InviteID)
	if err != nil {
		return apispec.NoContent{}, problem.NotFound()
	}
	if err := h.boards.RevokeInvite(ctx, user.UserID, p.ID, id); err != nil {
		return apispec.NoContent{}, boardProblem(err)
	}
	return apispec.NoContent{}, nil
}

func (h *handlers) getInvite(ctx context.Context, p invitePath) (InvitePreview, error) {
	if !inviteTokenPattern.MatchString(p.Token) {
		return InvitePreview{}, boardProblem(memes.ErrInviteGone)
	}
	pv, err := h.boards.PreviewInvite(ctx, p.Token, viewerID(ctx))
	if err != nil {
		return InvitePreview{}, boardProblem(err)
	}
	board := InviteBoard{Name: pv.BoardName, OwnerHandle: pv.OwnerHandle, MemberCount: pv.MemberCount}
	if pv.Member {
		board.ID = &pv.BoardShortID
	}
	return InvitePreview{Board: board, ExpiresAt: pv.ExpiresAt, Member: pv.Member}, nil
}

func (h *handlers) joinInvite(ctx context.Context, p invitePath) (Board, error) {
	user, err := auth.RequireActive(ctx)
	if err != nil {
		return Board{}, err
	}
	if user.Handle == "" {
		return Board{}, problem.Forbidden("handle_required", "Choose a handle before joining a board.")
	}
	if !inviteTokenPattern.MatchString(p.Token) {
		return Board{}, boardProblem(memes.ErrInviteGone)
	}
	b, err := h.boards.JoinInvite(ctx, user.UserID, p.Token)
	if err != nil {
		return Board{}, boardProblem(err)
	}
	return boardView(b), nil
}
