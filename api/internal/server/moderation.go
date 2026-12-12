package server

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
)

// purgeTimeout bounds one purge, which runs apart from the request that
// asked.
const purgeTimeout = 10 * time.Second

// purgeURLs are the cached URLs of a link meme: its page, its API record, its
// image, and the image at each version and width a client asks for.
func purgeURLs(base string, a memes.Affected) []string {
	if a.ShortID == "" {
		return nil
	}
	api := base + "/api/v1/memes/" + a.ShortID
	urls := []string{base + "/m/" + a.ShortID, api}
	if a.ImageKey == "" {
		return urls
	}
	image := api + "/image"
	v := "?v=" + keyVersion(a.ImageKey)
	urls = append(urls, image, image+v)
	for _, w := range imageWidths {
		q := "w=" + strconv.Itoa(w)
		urls = append(urls, image+"?"+q, image+v+"&"+q)
	}
	return urls
}

// purge drops memes' cached copies. It runs after the change has committed,
// with a context of its own: a failure is logged with the meme and not
// retried, since images are cached for an hour at most.
func (h *handlers) purge(ctx context.Context, affected ...memes.Affected) {
	if h.purger == nil {
		return
	}
	var urls []string
	for _, a := range affected {
		urls = append(urls, purgeURLs(h.publicURL, a)...)
	}
	if len(urls) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), purgeTimeout)
	defer cancel()
	if err := h.purger.Purge(ctx, urls); err != nil {
		ids := make([]string, 0, len(affected))
		for _, a := range affected {
			ids = append(ids, a.ShortID)
		}
		h.log.ErrorContext(ctx, "cache purge failed", "error", err, "memes", ids)
	}
}

// requireModerator is the principal of a request that needs a moderator or an
// admin: 401 signed out, 403 suspended, 403 not_moderator.
func requireModerator(ctx context.Context) (auth.Principal, error) {
	p, err := auth.RequireActive(ctx)
	if err != nil {
		return auth.Principal{}, err
	}
	if !p.IsModerator() {
		return auth.Principal{}, problem.Forbidden("not_moderator", "Only moderators can do this.")
	}
	return p, nil
}

// moderationProblem is the answer to a refusal from a moderation action; an
// error it does not know passes through, to be a 500.
func moderationProblem(err error) error {
	var st *memes.StaleError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &st):
		return problem.Conflict("stale", "Someone else got there first, or the state has changed: it is now "+st.State+".").WithState(st.State)
	case errors.Is(err, memes.ErrNotFound):
		return problem.NotFound()
	case errors.Is(err, memes.ErrProtected):
		return problem.Forbidden("protected_user", "Moderators and admins cannot be suspended.")
	case errors.Is(err, memes.ErrBadReason):
		return problem.Unprocessable("bad_reason", "A reason is 1 to 300 characters, with no control characters.")
	case errors.Is(err, memes.ErrBadNote):
		return problem.Unprocessable("bad_note", "A note is 1 to 500 characters, with no control characters.")
	case errors.Is(err, memes.ErrNotAppealable):
		return problem.Unprocessable("not_appealable", "Only a hidden or removed meme can be appealed.")
	case errors.Is(err, memes.ErrAlreadyAppealed):
		return problem.Conflict("already_appealed", "This action was already appealed.")
	case errors.Is(err, memes.ErrBadCursor):
		return problem.BadRequest("The cursor is not one this API issued.")
	}
	return err
}

// ReasonRequest is a moderator's reason.
type ReasonRequest struct {
	Reason string `json:"reason" required:"true" minLength:"1" maxLength:"300" description:"1 to 300 characters after trimming, no control characters."`
}

// OptionalReasonRequest is a reason that may be left out.
type OptionalReasonRequest struct {
	Reason *string `json:"reason,omitempty" maxLength:"300"`
}

// RestoreRequest restores a meme, or dismisses its reports.
type RestoreRequest struct {
	From   string  `json:"from" required:"true" enum:"published,hidden,removed" description:"The status the moderator saw. If the meme is in another now, nothing is done (409 stale): a dismissal opened on a published meme cannot publish one another moderator removed."`
	Reason *string `json:"reason,omitempty" maxLength:"300"`
}

// DecideRequest is a moderator's decision on an appeal.
type DecideRequest struct {
	Decision string `json:"decision" required:"true" enum:"uphold,reverse" description:"uphold keeps the moderation; reverse restores the meme."`
	Reason   string `json:"reason" required:"true" minLength:"1" maxLength:"300"`
}

// AppealRequest is an author's appeal.
type AppealRequest struct {
	ActionID string `json:"action_id" required:"true" format:"uuid" description:"The action the author was shown (moderation.action_id). If another has replaced it, the appeal is refused (409 stale, state superseded)."`
	Note     string `json:"note" required:"true" minLength:"1" maxLength:"500" description:"1 to 500 characters after trimming, no control characters."`
}

type submissionPath struct {
	ID string `path:"id" format:"uuid" description:"The submission's ID."`
}

type appealPath struct {
	ID string `path:"id" format:"uuid" description:"The appeal's ID."`
}

type userHandlePath struct {
	Handle string `path:"handle" description:"The user's handle."`
}

// ModUser is who a queue item is about.
type ModUser struct {
	Handle           *string   `json:"handle" required:"true" description:"Null while the user has none."`
	AccountCreatedAt time.Time `json:"account_created_at" required:"true" description:"When the account was made; its age is the time since."`
}

// ModSubmissionItem is a pending submission in the queue.
type ModSubmissionItem struct {
	ID        string     `json:"id" required:"true" format:"uuid" description:"The submission's ID, for approve and reject."`
	CreatedAt time.Time  `json:"created_at" required:"true"`
	Submitter ModUser    `json:"submitter" required:"true"`
	Meme      MemeDetail `json:"meme" required:"true" description:"As a moderator sees it: every status and lane."`
}

// ModSubmissionList is a page of pending submissions, oldest first.
type ModSubmissionList struct {
	Items      []ModSubmissionItem `json:"items" required:"true"`
	NextCursor *string             `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// ModReportEntry is an open report.
type ModReportEntry struct {
	Reason    string    `json:"reason" required:"true" enum:"hateful,sexual,harassment,spam,other"`
	Note      *string   `json:"note" required:"true"`
	Reporter  *string   `json:"reporter" required:"true" description:"The reporter's handle; null while they have none."`
	CreatedAt time.Time `json:"created_at" required:"true"`
}

// ModReportItem is a meme with open reports in the queue.
type ModReportItem struct {
	Meme       MemeDetail       `json:"meme" required:"true"`
	OpenWeight int              `json:"open_weight" required:"true" description:"The summed weight of the open reports; 3 hides a meme."`
	Reports    []ModReportEntry `json:"reports" required:"true" description:"The open reports, oldest first."`
}

// ModReportList is a page of reported memes.
type ModReportList struct {
	Items      []ModReportItem `json:"items" required:"true"`
	NextCursor *string         `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// ModActionRef is an action an appeal is against.
type ModActionRef struct {
	ID          string    `json:"id" required:"true" format:"uuid"`
	Action      string    `json:"action" required:"true" enum:"hide,remove,auto_hide"`
	Reason      *string   `json:"reason" required:"true"`
	ActorHandle *string   `json:"actor_handle" required:"true" description:"Null for the system (auto_hide)."`
	CreatedAt   time.Time `json:"created_at" required:"true"`
}

// ModAppealItem is a pending appeal in the queue.
type ModAppealItem struct {
	ID        string       `json:"id" required:"true" format:"uuid" description:"The appeal's ID, for decide."`
	Note      string       `json:"note" required:"true"`
	CreatedAt time.Time    `json:"created_at" required:"true"`
	Action    ModActionRef `json:"action" required:"true"`
	Meme      MemeDetail   `json:"meme" required:"true"`
}

// ModAppealList is a page of pending appeals, oldest first.
type ModAppealList struct {
	Items      []ModAppealItem `json:"items" required:"true"`
	NextCursor *string         `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// ModActionItem is an entry of the log.
type ModActionItem struct {
	ID           string    `json:"id" required:"true" format:"uuid"`
	Action       string    `json:"action" required:"true" enum:"approve,reject,hide,restore,remove,unfeature,suspend,unsuspend,auto_hide"`
	ActorHandle  *string   `json:"actor_handle" required:"true" description:"Null for the system, or once the moderator's account is gone."`
	MemeID       *string   `json:"meme_id" required:"true" description:"The meme's short ID; null for none, or once it is gone."`
	TargetHandle *string   `json:"target_handle" required:"true"`
	MemeStatus   *string   `json:"meme_status" required:"true" description:"published, hidden or removed: the meme's status now; null when the entry names no meme or it is gone. A hidden or removed meme can be restored."`
	Reason       *string   `json:"reason" required:"true"`
	CreatedAt    time.Time `json:"created_at" required:"true"`
}

// ModActionList is a page of the log, newest first.
type ModActionList struct {
	Items      []ModActionItem `json:"items" required:"true"`
	NextCursor *string         `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// ModCounts are the sizes of the queues.
type ModCounts struct {
	Submissions int `json:"submissions" required:"true" description:"Pending submissions."`
	Reports     int `json:"reports" required:"true" description:"Memes with open reports."`
	Appeals     int `json:"appeals" required:"true" description:"Pending appeals."`
}

type modPageQuery struct {
	Cursor *string `query:"cursor" description:"A next_cursor from the previous page."`
	Limit  *int    `query:"limit" minimum:"1" maximum:"100" description:"Page size, 24 when absent."`
}

func nextCursor(next string) *string {
	if next == "" {
		return nil
	}
	return &next
}

func (h *handlers) listModSubmissions(ctx context.Context, q modPageQuery) (ModSubmissionList, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return ModSubmissionList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.memes.ListModSubmissions(ctx, mod.UserID, cursor, limit)
	if err != nil {
		return ModSubmissionList{}, moderationProblem(err)
	}
	out := ModSubmissionList{Items: make([]ModSubmissionItem, 0, len(page.Items)), NextCursor: nextCursor(page.Next)}
	for _, s := range page.Items {
		out.Items = append(out.Items, ModSubmissionItem{
			ID: s.ID.String(), CreatedAt: s.CreatedAt,
			Submitter: ModUser{Handle: s.SubmitterHandle, AccountCreatedAt: s.SubmitterJoined},
			Meme:      h.memeDetail(s.Meme, &mod.UserID),
		})
	}
	return out, nil
}

func (h *handlers) listModReports(ctx context.Context, q modPageQuery) (ModReportList, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return ModReportList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.memes.ListModReports(ctx, mod.UserID, cursor, limit)
	if err != nil {
		return ModReportList{}, moderationProblem(err)
	}
	out := ModReportList{Items: make([]ModReportItem, 0, len(page.Items)), NextCursor: nextCursor(page.Next)}
	for _, rp := range page.Items {
		item := ModReportItem{Meme: h.memeDetail(rp.Meme, &mod.UserID), OpenWeight: rp.Weight, Reports: make([]ModReportEntry, 0, len(rp.Reports))}
		for _, e := range rp.Reports {
			item.Reports = append(item.Reports, ModReportEntry{Reason: e.Reason, Note: e.Note, Reporter: e.ReporterHandle, CreatedAt: e.CreatedAt})
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (h *handlers) listModAppeals(ctx context.Context, q modPageQuery) (ModAppealList, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return ModAppealList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.memes.ListModAppeals(ctx, mod.UserID, cursor, limit)
	if err != nil {
		return ModAppealList{}, moderationProblem(err)
	}
	out := ModAppealList{Items: make([]ModAppealItem, 0, len(page.Items)), NextCursor: nextCursor(page.Next)}
	for _, a := range page.Items {
		out.Items = append(out.Items, ModAppealItem{
			ID: a.ID.String(), Note: a.Note, CreatedAt: a.CreatedAt,
			Action: ModActionRef{ID: a.Action.ID.String(), Action: a.Action.Action, Reason: a.Action.Reason, ActorHandle: a.Action.ActorHandle, CreatedAt: a.Action.CreatedAt},
			Meme:   h.memeDetail(a.Meme, &mod.UserID),
		})
	}
	return out, nil
}

func (h *handlers) listModActions(ctx context.Context, q modPageQuery) (ModActionList, error) {
	if _, err := requireModerator(ctx); err != nil {
		return ModActionList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.memes.ListModActions(ctx, cursor, limit)
	if err != nil {
		return ModActionList{}, moderationProblem(err)
	}
	out := ModActionList{Items: make([]ModActionItem, 0, len(page.Items)), NextCursor: nextCursor(page.Next)}
	for _, a := range page.Items {
		out.Items = append(out.Items, ModActionItem{
			ID: a.ID.String(), Action: a.Action, ActorHandle: a.ActorHandle, MemeID: a.MemeShortID,
			TargetHandle: a.TargetHandle, MemeStatus: a.MemeStatus, Reason: a.Reason, CreatedAt: a.CreatedAt,
		})
	}
	return out, nil
}

func (h *handlers) getModCounts(ctx context.Context) (ModCounts, error) {
	if _, err := requireModerator(ctx); err != nil {
		return ModCounts{}, err
	}
	c, err := h.memes.ModCounts(ctx)
	if err != nil {
		return ModCounts{}, err
	}
	return ModCounts{Submissions: c.Submissions, Reports: c.Reports, Appeals: c.Appeals}, nil
}

func (h *handlers) approveSubmission(ctx context.Context, p submissionPath) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	id, err := uuid.Parse(p.ID)
	if err != nil {
		return apispec.NoContent{}, problem.NotFound()
	}
	return apispec.NoContent{}, moderationProblem(h.memes.ApproveSubmission(ctx, mod.UserID, id))
}

func (h *handlers) rejectSubmission(ctx context.Context, p submissionPath, body ReasonRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	id, err := uuid.Parse(p.ID)
	if err != nil {
		return apispec.NoContent{}, problem.NotFound()
	}
	return apispec.NoContent{}, moderationProblem(h.memes.RejectSubmission(ctx, mod.UserID, id, body.Reason))
}

func (h *handlers) hideMeme(ctx context.Context, p memePath, body ReasonRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	a, err := h.memes.HideMeme(ctx, mod.UserID, p.ID, body.Reason)
	if err != nil {
		return apispec.NoContent{}, moderationProblem(err)
	}
	h.purge(ctx, a)
	return apispec.NoContent{}, nil
}

func (h *handlers) removeMeme(ctx context.Context, p memePath, body ReasonRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	a, err := h.memes.RemoveMeme(ctx, mod.UserID, p.ID, body.Reason)
	if err != nil {
		return apispec.NoContent{}, moderationProblem(err)
	}
	h.purge(ctx, a)
	return apispec.NoContent{}, nil
}

func (h *handlers) restoreMeme(ctx context.Context, p memePath, body RestoreRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	switch body.From {
	case memes.StatusPublished, memes.StatusHidden, memes.StatusRemoved:
	default:
		return apispec.NoContent{}, problem.BadRequest("from is published, hidden or removed.")
	}
	return apispec.NoContent{}, moderationProblem(h.memes.RestoreMeme(ctx, mod.UserID, p.ID, body.From, deref(body.Reason)))
}

func (h *handlers) unfeatureMeme(ctx context.Context, p memePath, body ReasonRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	a, err := h.memes.UnfeatureMeme(ctx, mod.UserID, p.ID, body.Reason)
	if err != nil {
		return apispec.NoContent{}, moderationProblem(err)
	}
	h.purge(ctx, a)
	return apispec.NoContent{}, nil
}

func (h *handlers) suspendUser(ctx context.Context, p userHandlePath, body ReasonRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	return apispec.NoContent{}, moderationProblem(h.memes.SuspendUser(ctx, mod.UserID, p.Handle, body.Reason))
}

func (h *handlers) unsuspendUser(ctx context.Context, p userHandlePath, body OptionalReasonRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	return apispec.NoContent{}, moderationProblem(h.memes.UnsuspendUser(ctx, mod.UserID, p.Handle, deref(body.Reason)))
}

func (h *handlers) decideAppeal(ctx context.Context, p appealPath, body DecideRequest) (apispec.NoContent, error) {
	mod, err := requireModerator(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	if body.Decision != "uphold" && body.Decision != "reverse" {
		return apispec.NoContent{}, problem.BadRequest("decision is uphold or reverse.")
	}
	id, err := uuid.Parse(p.ID)
	if err != nil {
		return apispec.NoContent{}, problem.NotFound()
	}
	return apispec.NoContent{}, moderationProblem(h.memes.DecideAppeal(ctx, mod.UserID, id, body.Decision == "reverse", body.Reason))
}

// appealMeme is the author's appeal of the latest hide or removal. A
// suspended author may appeal: it asks for access back.
func (h *handlers) appealMeme(ctx context.Context, p memePath, body AppealRequest) (MemeAppeal, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return MemeAppeal{}, err
	}
	action, err := uuid.Parse(body.ActionID)
	if err != nil {
		return MemeAppeal{}, problem.BadRequest("action_id is not a UUID.")
	}
	a, err := h.memes.Appeal(ctx, user.UserID, p.ID, action, body.Note)
	if err != nil {
		return MemeAppeal{}, moderationProblem(err)
	}
	return MemeAppeal{Status: a.Status, CreatedAt: a.CreatedAt}, nil
}

// NotificationItem is something a moderator did that the user is told about.
type NotificationItem struct {
	ID        string    `json:"id" required:"true" format:"uuid"`
	Kind      string    `json:"kind" required:"true" enum:"submission_approved,submission_rejected,meme_hidden,meme_removed,meme_restored,meme_unfeatured,appeal_upheld,appeal_reversed,account_suspended,account_unsuspended"`
	MemeID    *string   `json:"meme_id" required:"true" description:"The meme's short ID; null for none, or once it is gone."`
	Reason    *string   `json:"reason" required:"true"`
	CreatedAt time.Time `json:"created_at" required:"true"`
	Read      bool      `json:"read" required:"true"`
}

// NotificationList is a page of the caller's notifications, newest first.
type NotificationList struct {
	Items      []NotificationItem `json:"items" required:"true"`
	NextCursor *string            `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// MarkReadRequest marks notifications read.
type MarkReadRequest struct {
	IDs []string `json:"ids" required:"true" minItems:"1" maxItems:"100" description:"The caller's own notification IDs, 1 to 100: usually those of the page shown. Others' are ignored."`
}

func (h *handlers) listNotifications(ctx context.Context, q modPageQuery) (NotificationList, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return NotificationList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.memes.ListNotifications(ctx, user.UserID, cursor, limit)
	if err != nil {
		return NotificationList{}, moderationProblem(err)
	}
	out := NotificationList{Items: make([]NotificationItem, 0, len(page.Items)), NextCursor: nextCursor(page.Next)}
	for _, n := range page.Items {
		out.Items = append(out.Items, NotificationItem{
			ID: n.ID.String(), Kind: n.Kind, MemeID: n.MemeShortID, Reason: n.Reason, CreatedAt: n.CreatedAt, Read: n.Read,
		})
	}
	return out, nil
}

func (h *handlers) markNotificationsRead(ctx context.Context, body MarkReadRequest) (apispec.NoContent, error) {
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	if len(body.IDs) < 1 || len(body.IDs) > memes.MaxMarkRead {
		return apispec.NoContent{}, problem.BadRequest("ids holds 1 to 100 notification IDs.")
	}
	ids := make([]uuid.UUID, len(body.IDs))
	for i, s := range body.IDs {
		id, err := uuid.Parse(s)
		if err != nil {
			return apispec.NoContent{}, problem.BadRequest("ids holds notification IDs.")
		}
		ids[i] = id
	}
	return apispec.NoContent{}, h.memes.MarkNotificationsRead(ctx, user.UserID, ids)
}
