package memes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// foreignKeyViolation is the SQLSTATE of a row naming one that does not exist,
// and the constraints Create can break that way.
const (
	foreignKeyViolation    = "23503"
	parentConstraint       = "memes_parent_id_fkey"
	authorConstraint       = "memes_author_id_fkey"
	ledgerAuthorConstraint = "meme_saves_author_id_fkey"
)

// publicMeme is a meme anyone may be shown: published, with an image, from an
// approved panel. A board meme is public only to the board's members.
const publicMeme = `(m.status = 'published' AND m.image_key IS NOT NULL AND s.status = 'approved')`

// viewableBy is the condition for the user in placeholder v (a uuid, which may
// be NULL) to see meme m, joined with its source s. A viewer sees a meme
// anyone may be shown and every meme of their own, in any status; a board
// meme only while the viewer is a member of its board, which the same
// statement checks, so a removal is seen by the next one. A NULL viewer sees
// link memes only.
func viewableBy(v string) string { return viewableAs("m", "s", v) }

// viewableAs is viewableBy for the meme and source under other aliases.
func viewableAs(m, s, v string) string {
	public := `(` + m + `.status = 'published' AND ` + m + `.image_key IS NOT NULL AND ` + s + `.status = 'approved')`
	return `((` + public + ` OR ` + m + `.author_id = ` + v + `) AND (` + m + `.board_id IS NULL OR ` + isMember(m+".board_id", v) + `))`
}

// isMember is the condition for the user in placeholder v to be a member of
// the board whose ID is in column board.
func isMember(board, v string) string {
	return `EXISTS (SELECT 1 FROM board_members bm WHERE bm.board_id = ` + board + ` AND bm.user_id = ` + v + `)`
}

// detailSelect reads a Detail as the viewer in placeholder v sees it. The
// parent's short ID shows only when the viewer may see the parent: the same
// condition as for any meme, on the parent and its source. The last column is whether the viewer
// may see the meme at all, which only ListMine reads.
func detailSelect(v string) string { return detailSelectAs(v, false) }

// detailSelectAs is detailSelect, and with all set reads every meme whoever
// the viewer is, as a moderator does: nothing is restricted.
func detailSelectAs(v string, all bool) string {
	canView := viewableBy(v)
	if all {
		canView = "true"
	}
	return `SELECT m.id, m.short_id, m.width, m.height, coalesce(m.image_key, ''), coalesce(m.published_at, m.created_at), m.featured_at,
	s.short_id, s.title, s.artist, s.circa_year, s.source_url,
	m.content, m.author_id, u.handle,
	CASE WHEN ` + viewableAs("p", "ps", v) + ` THEN p.short_id END,
	m.status, m.hidden_reason, m.created_at,
	` + publicMeme + `, b.short_id, b.name, ` + canView + `,
	(m.image_key IS NOT NULL AND (m.status IN ('hidden', 'removed') OR s.status = 'approved')),
	` + likeColumns(v) + `,
	CASE WHEN m.author_id = ` + v + ` THEN sub.status END, CASE WHEN m.author_id = ` + v + ` THEN sub.reason END,
	CASE WHEN m.author_id = ` + v + ` THEN sub.created_at END,
	` + moderationColumns(v) + `
	FROM memes m JOIN sources s ON s.id = m.source_id
	LEFT JOIN users u ON u.id = m.author_id
	LEFT JOIN memes p ON p.id = m.parent_id
	LEFT JOIN sources ps ON ps.id = p.source_id
	LEFT JOIN boards b ON b.id = m.board_id
	LEFT JOIN submissions sub ON sub.meme_id = m.id
	LEFT JOIN moderation_actions la ON la.id = m.moderation_action_id AND m.status IN ('hidden', 'removed')
	LEFT JOIN appeals ap ON ap.action_id = la.id`
}

// moderationColumns are the latest hide, remove or auto_hide of a hidden or
// removed meme and its appeal, for the meme's author only.
func moderationColumns(v string) string {
	own := `m.author_id = ` + v
	return `CASE WHEN ` + own + ` THEN la.id END, CASE WHEN ` + own + ` THEN la.action END, CASE WHEN ` + own + ` THEN la.reason END,
	CASE WHEN ` + own + ` THEN la.created_at END, CASE WHEN ` + own + ` THEN ap.status END,
	CASE WHEN ` + own + ` THEN ap.decision_reason END, CASE WHEN ` + own + ` THEN ap.created_at END`
}

func scanDetail(row pgx.CollectableRow) (Detail, error) {
	var d Detail
	var boardID, boardName, subStatus, subReason *string
	var subAt, modAt, appealAt *time.Time
	var modAction, modReason, appealStatus, appealReason *string
	var modID *uuid.UUID
	var canView bool
	err := row.Scan(&d.ID, &d.ShortID, &d.Width, &d.Height, &d.ImageKey, &d.PublishedAt, &d.FeaturedAt,
		&d.Source.ShortID, &d.Source.Title, &d.Source.Artist, &d.Source.CircaYear, &d.Source.SourceURL,
		&d.Content, &d.AuthorID, &d.AuthorHandle, &d.ParentShortID, &d.Status, &d.HiddenReason, &d.CreatedAt, &d.Available,
		&boardID, &boardName, &canView, &d.ImageAvailable, &d.Likes, &d.Liked, &subStatus, &subReason, &subAt,
		&modID, &modAction, &modReason, &modAt, &appealStatus, &appealReason, &appealAt)
	if err != nil {
		return Detail{}, err
	}
	d.Meme.AuthorID = d.AuthorID
	if modID != nil && modAction != nil && modAt != nil {
		d.Moderation = &Moderation{ActionID: *modID, Action: *modAction, Reason: modReason, At: *modAt, CanAppeal: appealStatus == nil}
		if *modAction == ActionAutoHide {
			reason := AutoHideReason
			d.Moderation.Reason = &reason
		}
		if appealStatus != nil && appealAt != nil {
			d.Moderation.Appeal = &AppealInfo{Status: *appealStatus, DecisionReason: appealReason, CreatedAt: *appealAt}
		}
	}
	if subStatus != nil && subAt != nil {
		d.Submission = &Submission{Status: *subStatus, Reason: subReason, CreatedAt: *subAt}
	}
	if boardID != nil && boardName != nil {
		d.Board = &BoardRef{ShortID: *boardID, Name: *boardName}
	}
	if !canView {
		d = Detail{
			Meme:       Meme{ID: d.ID, ShortID: d.ShortID, Board: d.Board},
			Status:     d.Status,
			CreatedAt:  d.CreatedAt,
			Restricted: true,
		}
	}
	return d, nil
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// getDetail reads the one meme where selects, as the viewer in placeholder v
// sees it. The caller's where must keep out what the viewer may not see.
func getDetail(ctx context.Context, q querier, v, where string, args ...any) (Detail, error) {
	rows, err := q.Query(ctx, detailSelect(v)+` WHERE `+where, args...)
	if err != nil {
		return Detail{}, fmt.Errorf("get meme: %w", err)
	}
	d, err := pgx.CollectExactlyOneRow(rows, scanDetail)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("get meme: %w", err)
	}
	return d, nil
}

// GetDetail returns a meme by short ID as viewer may see it: a published meme
// of the link lane, a published meme of a board the viewer belongs to, and
// the viewer's own in every status while they still may see its lane. A nil
// viewer sees link memes only. A meme the viewer may not see is ErrNotFound.
func (r *Repo) GetDetail(ctx context.Context, shortID string, viewer *uuid.UUID) (Detail, error) {
	return getDetail(ctx, r.pool, "$2", `m.short_id = $1 AND `+viewableBy("$2"), shortID, viewer)
}

// GetByIdempotencyKey returns the author's meme saved under key as the author
// may see it now, or ErrNotFound when there is none. A board meme whose
// author has left the board is ErrBadBoard: it exists, and is not shown.
func (r *Repo) GetByIdempotencyKey(ctx context.Context, author, key uuid.UUID) (Detail, error) {
	var id uuid.UUID
	err := r.pool.QueryRow(ctx, `SELECT id FROM memes WHERE author_id = $1 AND idempotency_key = $2`, author, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("get meme by key: %w", err)
	}
	d, err := getDetail(ctx, r.pool, "$1", `m.id = $2 AND `+viewableBy("$1"), author, id)
	if errors.Is(err, ErrNotFound) {
		return Detail{}, ErrBadBoard
	}
	return d, err
}

// DetailPage is one page of ListMine.
type DetailPage struct {
	Items []Detail
	Next  string
}

// ListMine returns the author's memes, newest first, in every status. A board
// meme whose author is no longer a member of its board is a restricted item:
// its ID, status, creation time and board, and nothing of what it shows.
func (r *Repo) ListMine(ctx context.Context, author uuid.UUID, cursor string, limit int) (DetailPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return DetailPage{}, err
	}
	rows, err := r.pool.Query(ctx, detailSelect("$1")+`
		WHERE m.author_id = $1
		  AND ($2::timestamptz IS NULL OR (m.created_at, m.id) < ($2, $3))
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT $4`, author, after, id, limit+1)
	if err != nil {
		return DetailPage{}, fmt.Errorf("list my memes: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanDetail)
	if err != nil {
		return DetailPage{}, fmt.Errorf("list my memes: %w", err)
	}
	var page DetailPage
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		page.Next = encodeCursor(last.CreatedAt, last.ID)
	}
	page.Items = items
	return page, nil
}

// NewMeme is a meme to save: rendered, its image already stored.
type NewMeme struct {
	AuthorID uuid.UUID
	SourceID uuid.UUID
	// ParentID is the meme this one remixes; nil for none.
	ParentID *uuid.UUID
	// BoardID is the board to save to; nil for the link lane.
	BoardID        *uuid.UUID
	Content        Content
	IdempotencyKey uuid.UUID
	RenderVersion  string
	ImageKey       string
	Width, Height  int
}

// lockAuthor serializes the saves and deletes of one author for the rest of
// the transaction, across replicas.
func lockAuthor(ctx context.Context, tx pgx.Tx, author uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('memes.author:' || $1::text, 0))`, author.String())
	return err
}

// RecentSaves counts the author's saves in the last SaveWindow, including
// those of memes since deleted.
func (r *Repo) RecentSaves(ctx context.Context, author uuid.UUID) (int, error) {
	return recentSaves(ctx, r.pool, author, r.now())
}

func recentSaves(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, author uuid.UUID, now time.Time,
) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM meme_saves WHERE author_id = $1 AND created_at > $2`,
		author, now.Add(-SaveWindow)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count saves: %w", err)
	}
	return n, nil
}

// Create saves a meme as published, not featured. It returns the meme and
// whether this call made it: a second call with the same author and
// idempotency key returns the first meme and false. The quota (SaveQuota per
// SaveWindow) is counted in the insert's transaction under a lock on the
// author, so concurrent saves cannot pass it. It locks the board and the
// author's member row, and the parent, in the transaction. It returns
// ErrQuota, ErrBadBoard (not a member), ErrBadParent (the parent is gone or
// not visible to the author), ErrParentBoard (a remix of a board meme outside
// its board; checked after ErrBadParent), or ErrAuthorGone for an author
// deleted since the request began.
// An error that wraps ErrCommitted came after the commit: the meme exists. Any
// other error that is not one of these may have rolled back or not: the
// caller cannot tell, except for a *pgconn.PgError, which the database
// rejected.
func (r *Repo) Create(ctx context.Context, n NewMeme) (Detail, bool, error) {
	var id uuid.UUID
	created := false
	now := r.now()
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockAuthor(ctx, tx, n.AuthorID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT id FROM memes WHERE author_id = $1 AND idempotency_key = $2`,
			n.AuthorID, n.IdempotencyKey).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		used, err := recentSaves(ctx, tx, n.AuthorID, now)
		if err != nil {
			return err
		}
		if used >= SaveQuota {
			return ErrQuota
		}
		// The board and the member row are locked for the rest of the
		// transaction, so a removal or a deletion cannot land between this
		// check and the insert. Board, member, then parent: the order every
		// locker of these rows takes.
		if n.BoardID != nil {
			if err := lockMember(ctx, tx, *n.BoardID, n.AuthorID); err != nil {
				return err
			}
		}
		if n.ParentID != nil {
			parentBoard, err := lockParent(ctx, tx, *n.ParentID, n.AuthorID)
			if err != nil {
				return err
			}
			if parentBoard != nil && (n.BoardID == nil || *parentBoard != *n.BoardID) {
				return ErrParentBoard
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO meme_saves (author_id, created_at) VALUES ($1, $2)`, n.AuthorID, now); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO memes (author_id, source_id, parent_id, board_id, content, render_version, image_key, width, height,
			                   status, published_at, idempotency_key, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'published', $10, $11, $10, $10)
			RETURNING id`,
			n.AuthorID, n.SourceID, n.ParentID, n.BoardID, n.Content, n.RenderVersion, n.ImageKey, n.Width, n.Height,
			now, n.IdempotencyKey).Scan(&id)
		created = err == nil
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation {
		switch pgErr.ConstraintName {
		case parentConstraint:
			return Detail{}, false, ErrBadParent
		case authorConstraint, ledgerAuthorConstraint:
			return Detail{}, false, ErrAuthorGone
		}
	}
	for _, refusal := range []error{ErrQuota, ErrBadBoard, ErrBadParent, ErrParentBoard} {
		if errors.Is(err, refusal) {
			return Detail{}, false, refusal
		}
	}
	if err != nil {
		return Detail{}, false, fmt.Errorf("save meme: %w", err)
	}
	// The row is committed. Whatever fails reading it back, the caller must
	// not take the save for rolled back. The read applies the author's
	// visibility: a board meme whose author was removed since is not shown.
	d, err := getDetail(ctx, r.pool, "$1", `m.id = $2 AND `+viewableBy("$1"), n.AuthorID, id)
	if errors.Is(err, ErrNotFound) {
		return Detail{}, created, fmt.Errorf("%w: %w", ErrCommitted, ErrBadBoard)
	}
	if err != nil {
		return Detail{}, created, fmt.Errorf("%w: %w", ErrCommitted, err)
	}
	return d, created, nil
}

// lockMember takes the board row and the user's member row FOR SHARE, so
// neither can be deleted until the transaction ends. A board the user does
// not belong to, or that is gone, is ErrBadBoard.
func lockMember(ctx context.Context, tx pgx.Tx, board, user uuid.UUID) error {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM boards WHERE id = $1 FOR SHARE`, board).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBadBoard
	}
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT 1 FROM board_members WHERE board_id = $1 AND user_id = $2 FOR SHARE`, board, user).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBadBoard
	}
	return err
}

// lockParent takes the parent meme FOR SHARE if the user may see it, and
// returns its board. A hide or delete of the parent waits for the
// transaction; one that came first is ErrBadParent.
func lockParent(ctx context.Context, tx pgx.Tx, parent, user uuid.UUID) (*uuid.UUID, error) {
	var board *uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT m.board_id FROM memes m JOIN sources s ON s.id = m.source_id
		WHERE m.id = $1 AND `+viewableBy("$2")+`
		FOR SHARE OF m`, parent, user).Scan(&board)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrBadParent
	}
	return board, err
}

// Delete removes the author's meme, in any status, and its reports. It
// returns the key of the meme's stored image, which no other meme uses, so
// the caller can delete the objects. A meme that is not the author's is
// ErrNotFound.
func (r *Repo) Delete(ctx context.Context, shortID string, author uuid.UUID) (imageKey string, err error) {
	key, _, err := r.DeleteInLane(ctx, shortID, author)
	return key, err
}

// DeleteInLane is Delete, and also says whether the meme was in a board: only
// a link meme has public cached copies to purge.
func (r *Repo) DeleteInLane(ctx context.Context, shortID string, author uuid.UUID) (imageKey string, inBoard bool, err error) {
	var key *string
	err = r.pool.QueryRow(ctx, `DELETE FROM memes WHERE short_id = $1 AND author_id = $2 RETURNING image_key, board_id IS NOT NULL`,
		shortID, author).Scan(&key, &inBoard)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, fmt.Errorf("delete meme: %w", err)
	}
	if key == nil {
		return "", inBoard, nil
	}
	return *key, inBoard, nil
}

// ImageKeys returns the keys of the stored images of the author's memes, for
// deleting them with the account.
func (r *Repo) ImageKeys(ctx context.Context, author uuid.UUID) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT image_key FROM memes WHERE author_id = $1 AND image_key IS NOT NULL`, author)
	if err != nil {
		return nil, fmt.Errorf("image keys: %w", err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("image keys: %w", err)
	}
	return keys, nil
}

// DeleteAccount deletes a user, and by cascade their memes, reports, save
// ledger, memberships and the boards they own with those boards' memes, and
// returns the keys of all those memes' stored images. The keys are read
// after taking the lock Create holds, in the transaction that deletes the
// user, so a save that commits first is in the list and one that comes later
// finds no author. The caller deletes the objects once this returns. A user
// that does not exist deletes nothing and returns no keys.
func (r *Repo) DeleteAccount(ctx context.Context, user uuid.UUID) ([]string, error) {
	keys, _, err := r.DeleteAccountPurge(ctx, user)
	return keys, err
}

// DeleteAccountPurge is DeleteAccount, and also returns the user's memes of the
// link lane, whose public cached copies the caller drops once this returns.
func (r *Repo) DeleteAccountPurge(ctx context.Context, user uuid.UUID) ([]string, []Affected, error) {
	var keys []string
	var public []Affected
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockAuthor(ctx, tx, user); err != nil {
			return err
		}
		// The boards the user owns go with them, and with the memes of every
		// member. Locked first, so a save to one waits for the delete and its
		// image is in the list or the save is refused.
		if _, err := tx.Exec(ctx, `SELECT id FROM boards WHERE owner_id = $1 ORDER BY id FOR UPDATE`, user); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT image_key FROM memes
			WHERE image_key IS NOT NULL
			  AND (author_id = $1 OR board_id IN (SELECT id FROM boards WHERE owner_id = $1))`, user)
		if err != nil {
			return err
		}
		if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			SELECT short_id, image_key FROM memes WHERE author_id = $1 AND board_id IS NULL AND image_key IS NOT NULL`, user)
		if err != nil {
			return err
		}
		if public, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Affected, error) {
			var a Affected
			err := row.Scan(&a.ShortID, &a.ImageKey)
			return a, err
		}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("delete account: %w", err)
	}
	return keys, public, nil
}

// Report is one user's complaint about one meme.
type Report struct {
	// MemeShortID is the meme reported.
	MemeShortID string
	ReporterID  uuid.UUID
	// Moderator weighs the report ModeratorWeight instead of 1.
	Moderator bool
	// Reason is one of hateful, sexual, harassment, spam, other.
	Reason string
	// Note is required for other, at most MaxNote characters.
	Note string
}

// AddReport records a report. When the open reports of the meme then weigh
// ReportThreshold or more, the meme becomes hidden with the reason "reports".
// The reporter must be able to see the meme (ErrNotFound otherwise), must not
// be its author (ErrOwnMeme), and must have an account at least MinReporterAge
// old (ErrAccountTooNew) that has not reported the meme before
// (ErrAlreadyReported). A bad reason or note is ErrBadReport.
func (r *Repo) AddReport(ctx context.Context, rep Report) error {
	return r.addReport(ctx, rep, nil)
}

// addReport is AddReport; when the report hid the meme it sets *hidden.
func (r *Repo) addReport(ctx context.Context, rep Report, hidden **Affected) error {
	note := strings.TrimSpace(rep.Note)
	if !ValidReason(rep.Reason) || utf8.RuneCountInString(note) > MaxNote ||
		(rep.Reason == "other" && note == "") {
		return ErrBadReport
	}
	weight := 1
	if rep.Moderator {
		weight = ModeratorWeight
	}
	var hid *Affected
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// A board meme is reported by a member only, under the board and
		// member locks, so a removal or a deletion cannot interleave: if it
		// came first, the meme is not there for the reporter. Board, member,
		// then the meme row, which serializes the reports of one meme: two
		// arriving together both see the other's weight.
		var board *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT board_id FROM memes WHERE short_id = $1`, rep.MemeShortID).Scan(&board)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if board != nil {
			if err := lockMember(ctx, tx, *board, rep.ReporterID); errors.Is(err, ErrBadBoard) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
		}
		var memeID uuid.UUID
		var author *uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT m.id, m.author_id FROM memes m JOIN sources s ON s.id = m.source_id
			WHERE m.short_id = $1 AND `+viewableBy("$2")+`
			FOR UPDATE OF m`, rep.MemeShortID, rep.ReporterID).Scan(&memeID, &author)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if author != nil && *author == rep.ReporterID {
			return ErrOwnMeme
		}
		var joined time.Time
		if err := tx.QueryRow(ctx, `SELECT created_at FROM users WHERE id = $1`, rep.ReporterID).Scan(&joined); err != nil {
			return err
		}
		if r.now().Sub(joined) < MinReporterAge {
			return ErrAccountTooNew
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO reports (meme_id, reporter_id, reason, note, weight, created_at)
			VALUES ($1, $2, $3, nullif($4, ''), $5, $6)
			ON CONFLICT (meme_id, reporter_id) DO NOTHING`,
			memeID, rep.ReporterID, rep.Reason, note, weight, r.now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrAlreadyReported
		}
		// The hide, its log entry and the author's notification are one
		// transaction: all of them, or none.
		hid, err = autoHide(ctx, tx, memeID, r.now())
		return err
	})
	switch {
	case err == nil:
		// Only a committed report says it hid the meme.
		if hidden != nil {
			*hidden = hid
		}
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrOwnMeme), errors.Is(err, ErrAccountTooNew), errors.Is(err, ErrAlreadyReported):
		return err
	}
	return fmt.Errorf("report meme: %w", err)
}
