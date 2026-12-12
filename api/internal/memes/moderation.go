package memes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Limits on moderation text.
const (
	// MaxReason is the longest reason a moderator gives, in characters.
	MaxReason = 300
	// MaxAppealNote is the longest appeal note, in characters.
	MaxAppealNote = 500
	// AutoHideReason is the notification text of a meme the reports hid.
	AutoHideReason = "Hidden after reports while a moderator looks at it."
)

// Moderation actions, as the log names them.
const (
	ActionApprove   = "approve"
	ActionReject    = "reject"
	ActionHide      = "hide"
	ActionRestore   = "restore"
	ActionRemove    = "remove"
	ActionUnfeature = "unfeature"
	ActionSuspend   = "suspend"
	ActionUnsuspend = "unsuspend"
	ActionAutoHide  = "auto_hide"
)

// Notification kinds.
const (
	NotifySubmissionApproved = "submission_approved"
	NotifySubmissionRejected = "submission_rejected"
	NotifyMemeHidden         = "meme_hidden"
	NotifyMemeRemoved        = "meme_removed"
	NotifyMemeRestored       = "meme_restored"
	NotifyMemeUnfeatured     = "meme_unfeatured"
	NotifyAppealUpheld       = "appeal_upheld"
	NotifyAppealReversed     = "appeal_reversed"
	NotifyAccountSuspended   = "account_suspended"
	NotifyAccountUnsuspended = "account_unsuspended"
)

// Appeal statuses and decisions.
const (
	AppealPending  = "pending"
	AppealUpheld   = "upheld"
	AppealReversed = "reversed"
)

var (
	// ErrStale is an action on a state that has moved: another moderator got
	// there first, or the target changed. It is a *StaleError.
	ErrStale = errors.New("state has changed")
	// ErrProtected is a moderator suspending themself, a moderator or an admin.
	ErrProtected = errors.New("user is protected")
	// ErrBadReason is a reason that is missing, too long or holds control
	// characters.
	ErrBadReason = errors.New("bad reason")
	// ErrBadNote is an appeal note that is missing, too long or holds control
	// characters.
	ErrBadNote = errors.New("bad note")
	// ErrNotAppealable is an appeal of a meme that is not hidden or removed.
	ErrNotAppealable = errors.New("meme cannot be appealed")
	// ErrAlreadyAppealed is a second appeal of one action.
	ErrAlreadyAppealed = errors.New("action already appealed")
)

// StateSuperseded is the stale state of an appeal of an action a later one
// replaced.
const StateSuperseded = "superseded"

// StaleError is an ErrStale with the state the target is in now.
type StaleError struct {
	State string
}

func (e *StaleError) Error() string { return "state has changed: " + e.State }

// Is makes a StaleError an ErrStale.
func (e *StaleError) Is(target error) bool { return target == ErrStale }

func stale(state string) error { return &StaleError{State: state} }

// Affected is a meme whose cached copies a change makes stale, in the link
// lane: the URLs to purge are made from it.
type Affected struct {
	ShortID  string
	ImageKey string
}

// CleanReason trims text and checks it is 1 to max characters with no control
// characters; a blank one is allowed when required is false and comes back
// empty.
func CleanReason(text string, required bool, maxChars int) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		if required {
			return "", ErrBadReason
		}
		return "", nil
	}
	if utf8.RuneCountInString(text) > maxChars {
		return "", ErrBadReason
	}
	for _, r := range text {
		if unicode.IsControl(r) {
			return "", ErrBadReason
		}
	}
	return text, nil
}

// optional is a text for a nullable column: nil when blank.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func insertAction(ctx context.Context, tx pgx.Tx, actor *uuid.UUID, action string, meme, target, submission *uuid.UUID, reason string, now time.Time) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO moderation_actions (actor_id, action, meme_id, target_user_id, submission_id, reason, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		actor, action, meme, target, submission, optional(reason), now).Scan(&id)
	return id, err
}

// notify tells a user what a moderator did. A user who is gone is told
// nothing.
func notify(ctx context.Context, tx pgx.Tx, user *uuid.UUID, kind string, meme *uuid.UUID, action uuid.UUID, reason string, now time.Time) error {
	if user == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO notifications (user_id, kind, meme_id, action_id, reason, created_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		*user, kind, meme, action, optional(reason), now)
	return err
}

// setCurrentAction records the action that put the meme in its state.
func setCurrentAction(ctx context.Context, tx pgx.Tx, meme, action uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE memes SET moderation_action_id = $2 WHERE id = $1`, meme, action)
	return err
}

// closeReports closes a meme's open reports and says how many there were.
func closeReports(ctx context.Context, tx pgx.Tx, meme uuid.UUID, by uuid.UUID, now time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE reports SET status = 'closed', resolved_at = $2, resolver_id = $3 WHERE meme_id = $1 AND status = 'open'`,
		meme, now, by)
	return tag.RowsAffected(), err
}

// lockedMeme is a meme row a moderation action holds.
type lockedMeme struct {
	ID       uuid.UUID
	Short    string
	Author   *uuid.UUID
	Status   string
	Featured *time.Time
	Board    *uuid.UUID
	ImageKey string
	// Action is the hide or removal that put the meme in its state, nil when
	// it is published.
	Action *uuid.UUID
}

func (m lockedMeme) affected() Affected { return Affected{ShortID: m.Short, ImageKey: m.ImageKey} }

// lockMeme takes a meme's row FOR UPDATE, whatever its status or lane.
func lockMeme(ctx context.Context, tx pgx.Tx, shortID string) (lockedMeme, error) {
	var m lockedMeme
	err := tx.QueryRow(ctx, `
		SELECT id, short_id, author_id, status, featured_at, board_id, coalesce(image_key, ''), moderation_action_id
		FROM memes WHERE short_id = $1 FOR UPDATE`, shortID).
		Scan(&m.ID, &m.Short, &m.Author, &m.Status, &m.Featured, &m.Board, &m.ImageKey, &m.Action)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedMeme{}, ErrNotFound
	}
	return m, err
}

// act runs one moderation action: a transaction that the caller's function
// fills, returning what to purge once it commits. Refusals pass through, other
// errors are wrapped.
func (r *Repo) act(ctx context.Context, what string, fn func(tx pgx.Tx, now time.Time) (Affected, error)) (Affected, error) {
	var out Affected
	now := r.now()
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var err error
		out, err = fn(tx, now)
		return err
	})
	for _, refusal := range []error{ErrNotFound, ErrStale, ErrProtected, ErrBadReason, ErrBadNote, ErrNotAppealable, ErrAlreadyAppealed} {
		if errors.Is(err, refusal) {
			return Affected{}, err
		}
	}
	if err != nil {
		return Affected{}, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// affectedIfLink is a meme's Affected when it is in the link lane, whose cached
// copies are public; a board meme's are never cached.
func affectedIfLink(m lockedMeme) Affected {
	if m.Board != nil {
		return Affected{}
	}
	return m.affected()
}

// HideMeme hides a published meme: its reports close, its author is told, and
// it keeps its place in Funnies. Reason is required. A meme in any other state
// is ErrStale.
func (r *Repo) HideMeme(ctx context.Context, mod uuid.UUID, shortID, reason string) (Affected, error) {
	reason, err := CleanReason(reason, true, MaxReason)
	if err != nil {
		return Affected{}, err
	}
	return r.act(ctx, "hide meme", func(tx pgx.Tx, now time.Time) (Affected, error) {
		m, err := lockMeme(ctx, tx, shortID)
		if err != nil {
			return Affected{}, err
		}
		if m.Status != StatusPublished {
			return Affected{}, stale(m.Status)
		}
		if _, err := tx.Exec(ctx, `UPDATE memes SET status = 'hidden', hidden_reason = $2, updated_at = $3 WHERE id = $1`, m.ID, reason, now); err != nil {
			return Affected{}, err
		}
		if _, err := closeReports(ctx, tx, m.ID, mod, now); err != nil {
			return Affected{}, err
		}
		action, err := insertAction(ctx, tx, &mod, ActionHide, &m.ID, nil, nil, reason, now)
		if err != nil {
			return Affected{}, err
		}
		if err := setCurrentAction(ctx, tx, m.ID, action); err != nil {
			return Affected{}, err
		}
		return affectedIfLink(m), notify(ctx, tx, m.Author, NotifyMemeHidden, &m.ID, action, reason, now)
	})
}

// RemoveMeme removes a published or hidden meme. The stored images stay: only
// an appeal brings it back. Reason is required. ErrStale otherwise.
func (r *Repo) RemoveMeme(ctx context.Context, mod uuid.UUID, shortID, reason string) (Affected, error) {
	reason, err := CleanReason(reason, true, MaxReason)
	if err != nil {
		return Affected{}, err
	}
	return r.act(ctx, "remove meme", func(tx pgx.Tx, now time.Time) (Affected, error) {
		m, err := lockMeme(ctx, tx, shortID)
		if err != nil {
			return Affected{}, err
		}
		if m.Status != StatusPublished && m.Status != StatusHidden {
			return Affected{}, stale(m.Status)
		}
		if _, err := tx.Exec(ctx, `UPDATE memes SET status = 'removed', hidden_reason = $2, updated_at = $3 WHERE id = $1`, m.ID, reason, now); err != nil {
			return Affected{}, err
		}
		if _, err := closeReports(ctx, tx, m.ID, mod, now); err != nil {
			return Affected{}, err
		}
		action, err := insertAction(ctx, tx, &mod, ActionRemove, &m.ID, nil, nil, reason, now)
		if err != nil {
			return Affected{}, err
		}
		if err := setCurrentAction(ctx, tx, m.ID, action); err != nil {
			return Affected{}, err
		}
		return affectedIfLink(m), notify(ctx, tx, m.Author, NotifyMemeRemoved, &m.ID, action, reason, now)
	})
}

// RestoreMeme publishes a hidden or removed meme again, telling its author, or
// dismisses the open reports of a published one. Either way the open reports
// close, so new reports queue the meme and hide it only when they reach the
// threshold anew. from is the status the moderator saw; under the meme's lock,
// a meme in any other status is ErrStale with the current one, so a dismissal
// opened on a published meme cannot republish what another moderator removed
// meanwhile. Reason is optional. A published meme without open reports is
// ErrStale.
func (r *Repo) RestoreMeme(ctx context.Context, mod uuid.UUID, shortID, from, reason string) error {
	reason, err := CleanReason(reason, false, MaxReason)
	if err != nil {
		return err
	}
	_, err = r.act(ctx, "restore meme", func(tx pgx.Tx, now time.Time) (Affected, error) {
		m, err := lockMeme(ctx, tx, shortID)
		if err != nil {
			return Affected{}, err
		}
		if m.Status != from {
			return Affected{}, stale(m.Status)
		}
		return Affected{}, restore(ctx, tx, m, mod, reason, now)
	})
	return err
}

// restore is RestoreMeme on a locked meme.
func restore(ctx context.Context, tx pgx.Tx, m lockedMeme, mod uuid.UUID, reason string, now time.Time) error {
	changed := false
	switch m.Status {
	case StatusHidden, StatusRemoved:
		changed = true
		if _, err := tx.Exec(ctx, `UPDATE memes SET status = 'published', hidden_reason = NULL, moderation_action_id = NULL, updated_at = $2 WHERE id = $1`, m.ID, now); err != nil {
			return err
		}
	case StatusPublished:
	default:
		return stale(m.Status)
	}
	closed, err := closeReports(ctx, tx, m.ID, mod, now)
	if err != nil {
		return err
	}
	if !changed && closed == 0 {
		return stale(m.Status)
	}
	action, err := insertAction(ctx, tx, &mod, ActionRestore, &m.ID, nil, nil, reason, now)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	return notify(ctx, tx, m.Author, NotifyMemeRestored, &m.ID, action, reason, now)
}

// UnfeatureMeme takes a meme out of Funnies, back to the link lane. Reason is
// required. A meme that is not featured is ErrStale.
func (r *Repo) UnfeatureMeme(ctx context.Context, mod uuid.UUID, shortID, reason string) (Affected, error) {
	reason, err := CleanReason(reason, true, MaxReason)
	if err != nil {
		return Affected{}, err
	}
	return r.act(ctx, "unfeature meme", func(tx pgx.Tx, now time.Time) (Affected, error) {
		m, err := lockMeme(ctx, tx, shortID)
		if err != nil {
			return Affected{}, err
		}
		if m.Featured == nil {
			return Affected{}, stale("not_featured")
		}
		if _, err := tx.Exec(ctx, `UPDATE memes SET featured_at = NULL, updated_at = $2 WHERE id = $1`, m.ID, now); err != nil {
			return Affected{}, err
		}
		action, err := insertAction(ctx, tx, &mod, ActionUnfeature, &m.ID, nil, nil, reason, now)
		if err != nil {
			return Affected{}, err
		}
		return affectedIfLink(m), notify(ctx, tx, m.Author, NotifyMemeUnfeatured, &m.ID, action, reason, now)
	})
}

// ApproveSubmission features the meme of a pending submission. The submission
// must be pending, and the meme still published, in the link lane, from an
// approved panel, not featured, with an author who is not suspended: anything
// else is ErrStale and the submission stays pending.
func (r *Repo) ApproveSubmission(ctx context.Context, mod, submission uuid.UUID) error {
	_, err := r.act(ctx, "approve submission", func(tx pgx.Tx, now time.Time) (Affected, error) {
		// The meme is locked before the submission, the order of everything that
		// deletes a meme (which cascades to its submission): read which meme it
		// is without a lock, lock that, then lock the submission and look
		// again at both.
		var status string
		var meme *uuid.UUID
		var submitter uuid.UUID
		err := tx.QueryRow(ctx, `SELECT status, meme_id, submitter_id FROM submissions WHERE id = $1`, submission).
			Scan(&status, &meme, &submitter)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, ErrNotFound
		}
		if err != nil {
			return Affected{}, err
		}
		if status != SubmissionPending {
			return Affected{}, stale(status)
		}
		if meme == nil {
			return Affected{}, stale("meme_gone")
		}
		var memeStatus, sourceStatus string
		var board *uuid.UUID
		var featured *time.Time
		var authorStatus *string
		err = tx.QueryRow(ctx, `
			SELECT m.status, m.board_id, m.featured_at, s.status, u.status
			FROM memes m JOIN sources s ON s.id = m.source_id LEFT JOIN users u ON u.id = m.author_id
			WHERE m.id = $1 FOR UPDATE OF m`, *meme).Scan(&memeStatus, &board, &featured, &sourceStatus, &authorStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, stale("meme_gone")
		}
		if err != nil {
			return Affected{}, err
		}
		var current *uuid.UUID
		err = tx.QueryRow(ctx, `SELECT status, meme_id FROM submissions WHERE id = $1 FOR UPDATE`, submission).Scan(&status, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, stale("meme_gone")
		}
		if err != nil {
			return Affected{}, err
		}
		switch {
		case status != SubmissionPending:
			return Affected{}, stale(status)
		case current == nil || *current != *meme:
			return Affected{}, stale("meme_gone")
		case memeStatus != StatusPublished:
			return Affected{}, stale(memeStatus)
		case board != nil:
			return Affected{}, stale("board_meme")
		case featured != nil:
			return Affected{}, stale("featured")
		case sourceStatus != "approved":
			return Affected{}, stale("source_" + sourceStatus)
		case authorStatus == nil || *authorStatus != "active":
			return Affected{}, stale("author_unavailable")
		}
		if _, err := tx.Exec(ctx, `UPDATE memes SET featured_at = $2, updated_at = $2 WHERE id = $1`, *meme, now); err != nil {
			return Affected{}, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE submissions SET status = 'approved', reviewer_id = $2, reviewed_at = $3 WHERE id = $1`, submission, mod, now); err != nil {
			return Affected{}, err
		}
		action, err := insertAction(ctx, tx, &mod, ActionApprove, meme, nil, &submission, "", now)
		if err != nil {
			return Affected{}, err
		}
		return Affected{}, notify(ctx, tx, &submitter, NotifySubmissionApproved, meme, action, "", now)
	})
	return err
}

// RejectSubmission rejects a pending submission with a reason, which its
// submitter is told. The meme stays in the link lane and cannot be submitted
// again. ErrStale for a submission that is not pending.
func (r *Repo) RejectSubmission(ctx context.Context, mod, submission uuid.UUID, reason string) error {
	reason, err := CleanReason(reason, true, MaxReason)
	if err != nil {
		return err
	}
	_, err = r.act(ctx, "reject submission", func(tx pgx.Tx, now time.Time) (Affected, error) {
		// The meme's row first, as approval takes it: logging the rejection
		// refers to the meme, which asks for a lock on its row, and a lock
		// taken the other way round would wait on an approval that waits on this.
		var meme *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT meme_id FROM submissions WHERE id = $1`, submission).Scan(&meme)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, ErrNotFound
		}
		if err != nil {
			return Affected{}, err
		}
		if meme != nil {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM memes WHERE id = $1 FOR SHARE`, *meme); err != nil {
				return Affected{}, err
			}
		}
		var status string
		var submitter uuid.UUID
		err = tx.QueryRow(ctx, `SELECT status, meme_id, submitter_id FROM submissions WHERE id = $1 FOR UPDATE`, submission).
			Scan(&status, &meme, &submitter)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, ErrNotFound
		}
		if err != nil {
			return Affected{}, err
		}
		if status != SubmissionPending {
			return Affected{}, stale(status)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE submissions SET status = 'rejected', reason = $2, reviewer_id = $3, reviewed_at = $4 WHERE id = $1`,
			submission, reason, mod, now); err != nil {
			return Affected{}, err
		}
		action, err := insertAction(ctx, tx, &mod, ActionReject, meme, nil, &submission, reason, now)
		if err != nil {
			return Affected{}, err
		}
		return Affected{}, notify(ctx, tx, &submitter, NotifySubmissionRejected, meme, action, reason, now)
	})
	return err
}

// SuspendUser suspends the user with the handle: they can sign in and read, not
// write. Their memes stay. A moderator, an admin, or the moderator themself is
// ErrProtected; a user already suspended is ErrStale; an unknown handle is
// ErrNotFound. Reason is required.
func (r *Repo) SuspendUser(ctx context.Context, mod uuid.UUID, handle, reason string) error {
	return r.setSuspension(ctx, mod, handle, reason, true)
}

// UnsuspendUser lifts a suspension. Reason is optional. A user not suspended is
// ErrStale.
func (r *Repo) UnsuspendUser(ctx context.Context, mod uuid.UUID, handle, reason string) error {
	return r.setSuspension(ctx, mod, handle, reason, false)
}

func (r *Repo) setSuspension(ctx context.Context, mod uuid.UUID, handle, reason string, suspend bool) error {
	reason, err := CleanReason(reason, suspend, MaxReason)
	if err != nil {
		return err
	}
	_, err = r.act(ctx, "set suspension", func(tx pgx.Tx, now time.Time) (Affected, error) {
		var id uuid.UUID
		var role, status string
		err := tx.QueryRow(ctx, `SELECT id, role, status FROM users WHERE lower(handle) = lower($1) FOR UPDATE`, handle).Scan(&id, &role, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, ErrNotFound
		}
		if err != nil {
			return Affected{}, err
		}
		action, kind, to, from := ActionSuspend, NotifyAccountSuspended, "suspended", "active"
		if suspend {
			if id == mod || role != "user" {
				return Affected{}, ErrProtected
			}
		} else {
			action, kind, to, from = ActionUnsuspend, NotifyAccountUnsuspended, "active", "suspended"
		}
		if status != from {
			return Affected{}, stale(status)
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET status = $2, updated_at = $3 WHERE id = $1`, id, to, now); err != nil {
			return Affected{}, err
		}
		act, err := insertAction(ctx, tx, &mod, action, nil, &id, nil, reason, now)
		if err != nil {
			return Affected{}, err
		}
		return Affected{}, notify(ctx, tx, &id, kind, nil, act, reason, now)
	})
	return err
}

// AppealState is an appeal as its author sees it.
type AppealState struct {
	ID        uuid.UUID
	Status    string
	CreatedAt time.Time
}

// Appeal asks a moderator to look again at the hide, removal or automatic hide
// the author was shown: action must still be the one that put the meme in its
// state, under the meme's lock, or it is ErrStale with state "superseded". The
// meme must be the caller's and hidden or removed (ErrNotAppealable); each
// action is appealed once (ErrAlreadyAppealed); the note is 1 to 500
// characters (ErrBadNote). A suspended author may appeal.
func (r *Repo) Appeal(ctx context.Context, author uuid.UUID, shortID string, shown uuid.UUID, note string) (AppealState, error) {
	note, err := CleanReason(note, true, MaxAppealNote)
	if err != nil {
		return AppealState{}, ErrBadNote
	}
	var out AppealState
	now := r.now()
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var meme uuid.UUID
		var status string
		err := tx.QueryRow(ctx, `
			SELECT m.id, m.status FROM memes m JOIN sources s ON s.id = m.source_id
			WHERE m.short_id = $1 AND m.author_id = $2 AND `+viewableBy("$2")+`
			FOR UPDATE OF m`, shortID, author).Scan(&meme, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != StatusHidden && status != StatusRemoved {
			return ErrNotAppealable
		}
		// The action that put the meme in its state: set when it was done, under
		// the lock this transaction now holds.
		var current *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT moderation_action_id FROM memes WHERE id = $1`, meme).Scan(&current); err != nil {
			return err
		}
		if current == nil {
			return ErrNotAppealable
		}
		if *current != shown {
			return stale(StateSuperseded)
		}
		action := *current
		err = tx.QueryRow(ctx, `
			INSERT INTO appeals (action_id, author_id, note, created_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (action_id) DO NOTHING RETURNING id, status, created_at`, action, author, note, now).
			Scan(&out.ID, &out.Status, &out.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAlreadyAppealed
		}
		return err
	})
	for _, refusal := range []error{ErrNotFound, ErrNotAppealable, ErrAlreadyAppealed, ErrStale} {
		if errors.Is(err, refusal) {
			return AppealState{}, err
		}
	}
	if err != nil {
		return AppealState{}, fmt.Errorf("appeal: %w", err)
	}
	return out, nil
}

// DecideAppeal settles a pending appeal. Reversing restores the meme and logs a
// restore action; upholding leaves it. The author is told either way, with
// the reason, which is required. A decision is final: an appeal that is not
// pending is ErrStale, as is the reversal of a meme that has been deleted.
func (r *Repo) DecideAppeal(ctx context.Context, mod, appeal uuid.UUID, reverse bool, reason string) error {
	reason, err := CleanReason(reason, true, MaxReason)
	if err != nil {
		return err
	}
	_, err = r.act(ctx, "decide appeal", func(tx pgx.Tx, now time.Time) (Affected, error) {
		var status string
		var author uuid.UUID
		var appealed uuid.UUID
		var meme *uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT a.status, a.author_id, a.action_id, ma.meme_id
			FROM appeals a JOIN moderation_actions ma ON ma.id = a.action_id
			WHERE a.id = $1 FOR UPDATE OF a`, appeal).Scan(&status, &author, &appealed, &meme)
		if errors.Is(err, pgx.ErrNoRows) {
			return Affected{}, ErrNotFound
		}
		if err != nil {
			return Affected{}, err
		}
		if status != AppealPending {
			return Affected{}, stale(status)
		}
		result, kind, notifyAction := AppealUpheld, NotifyAppealUpheld, appealed
		if reverse {
			result, kind = AppealReversed, NotifyAppealReversed
			if meme == nil {
				return Affected{}, stale("meme_gone")
			}
			var short string
			if err := tx.QueryRow(ctx, `SELECT short_id FROM memes WHERE id = $1`, *meme).Scan(&short); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return Affected{}, stale("meme_gone")
				}
				return Affected{}, err
			}
			m, err := lockMeme(ctx, tx, short)
			if err != nil {
				return Affected{}, err
			}
			// A meme a moderator already restored is as the appeal asked.
			if m.Status == StatusHidden || m.Status == StatusRemoved {
				// Only the action that put the meme in its state may be
				// reversed: an older appeal must not undo what a moderator
				// did after it. Which is current was decided under the lock
				// on the meme, not by the clock. The appeal stays pending, to
				// be upheld.
				latest := uuid.Nil
				if m.Action != nil {
					latest = *m.Action
				}
				if latest != appealed {
					return Affected{}, stale(StateSuperseded)
				}
				if _, err := tx.Exec(ctx, `UPDATE memes SET status = 'published', hidden_reason = NULL, moderation_action_id = NULL, updated_at = $2 WHERE id = $1`, m.ID, now); err != nil {
					return Affected{}, err
				}
				if _, err := closeReports(ctx, tx, m.ID, mod, now); err != nil {
					return Affected{}, err
				}
				if notifyAction, err = insertAction(ctx, tx, &mod, ActionRestore, &m.ID, nil, nil, reason, now); err != nil {
					return Affected{}, err
				}
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE appeals SET status = $2, decision_reason = $3, resolver_id = $4, resolved_at = $5 WHERE id = $1`,
			appeal, result, reason, mod, now); err != nil {
			return Affected{}, err
		}
		return Affected{}, notify(ctx, tx, &author, kind, meme, notifyAction, reason, now)
	})
	return err
}

// FileReport files a report as AddReport does, and says which meme it hid when
// the open reports reached the threshold: the hide is logged as an auto_hide
// action with no actor and the author told, in the same transaction.
func (r *Repo) FileReport(ctx context.Context, rep Report) (hidden *Affected, err error) {
	err = r.addReport(ctx, rep, &hidden)
	return hidden, err
}

// autoHide records the automatic hide of a meme by reports.
func autoHide(ctx context.Context, tx pgx.Tx, meme uuid.UUID, now time.Time) (*Affected, error) {
	var short, imageKey string
	var author, board *uuid.UUID
	err := tx.QueryRow(ctx, `
		UPDATE memes SET status = 'hidden', hidden_reason = $2, updated_at = $3
		WHERE id = $1 AND status = 'published'
		  AND (SELECT coalesce(sum(weight), 0) FROM reports WHERE meme_id = $1 AND status = 'open') >= $4
		RETURNING short_id, coalesce(image_key, ''), author_id, board_id`,
		meme, HiddenByReports, now, ReportThreshold).Scan(&short, &imageKey, &author, &board)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // no hide is the common answer
	}
	if err != nil {
		return nil, err
	}
	action, err := insertAction(ctx, tx, nil, ActionAutoHide, &meme, nil, nil, HiddenByReports, now)
	if err != nil {
		return nil, err
	}
	if err := setCurrentAction(ctx, tx, meme, action); err != nil {
		return nil, err
	}
	if err := notify(ctx, tx, author, NotifyMemeHidden, &meme, action, AutoHideReason, now); err != nil {
		return nil, err
	}
	if board != nil {
		return &Affected{}, nil
	}
	return &Affected{ShortID: short, ImageKey: imageKey}, nil
}
