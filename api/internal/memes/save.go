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

// A viewer sees a meme anyone sees (published, with an image, from an
// approved panel) and every meme of their own, in any status.
const viewable = `((m.status = 'published' AND m.image_key IS NOT NULL AND s.status = 'approved') OR m.author_id = `

// detailColumns and detailFrom read a Detail. The parent's short ID shows
// only while the parent is published.
const (
	detailColumns = `m.id, m.short_id, m.width, m.height, coalesce(m.image_key, ''), coalesce(m.published_at, m.created_at), m.featured_at,
	s.short_id, s.title, s.artist, s.circa_year, s.source_url,
	m.content, m.author_id, u.handle, CASE WHEN p.status = 'published' THEN p.short_id END, m.status, m.hidden_reason, m.created_at,
	(m.status = 'published' AND m.image_key IS NOT NULL AND s.status = 'approved')`
	detailFrom = `FROM memes m JOIN sources s ON s.id = m.source_id
	LEFT JOIN users u ON u.id = m.author_id
	LEFT JOIN memes p ON p.id = m.parent_id`
)

func scanDetail(row pgx.CollectableRow) (Detail, error) {
	var d Detail
	err := row.Scan(&d.ID, &d.ShortID, &d.Width, &d.Height, &d.ImageKey, &d.PublishedAt, &d.FeaturedAt,
		&d.Source.ShortID, &d.Source.Title, &d.Source.Artist, &d.Source.CircaYear, &d.Source.SourceURL,
		&d.Content, &d.AuthorID, &d.AuthorHandle, &d.ParentShortID, &d.Status, &d.HiddenReason, &d.CreatedAt, &d.Available)
	return d, err
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func getDetail(ctx context.Context, q querier, where string, args ...any) (Detail, error) {
	rows, err := q.Query(ctx, `SELECT `+detailColumns+` `+detailFrom+` WHERE `+where, args...)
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

// GetDetail returns a meme by short ID as viewer may see it: any published
// meme, and the viewer's own in every status. A nil viewer sees only the
// published ones. A meme the viewer may not see is ErrNotFound.
func (r *Repo) GetDetail(ctx context.Context, shortID string, viewer *uuid.UUID) (Detail, error) {
	return getDetail(ctx, r.pool, `m.short_id = $1 AND `+viewable+`$2)`, shortID, viewer)
}

// GetByIdempotencyKey returns the author's meme saved under key, or ErrNotFound.
func (r *Repo) GetByIdempotencyKey(ctx context.Context, author, key uuid.UUID) (Detail, error) {
	return getDetail(ctx, r.pool, `m.author_id = $1 AND m.idempotency_key = $2`, author, key)
}

// DetailPage is one page of ListMine.
type DetailPage struct {
	Items []Detail
	Next  string
}

// ListMine returns the author's memes, newest first, in every status.
func (r *Repo) ListMine(ctx context.Context, author uuid.UUID, cursor string, limit int) (DetailPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return DetailPage{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+detailColumns+` `+detailFrom+`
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
	ParentID       *uuid.UUID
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
// author, so concurrent saves cannot pass it. It returns ErrQuota,
// ErrBadParent, or ErrAuthorGone for an author deleted since the request began.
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
		if _, err := tx.Exec(ctx, `INSERT INTO meme_saves (author_id, created_at) VALUES ($1, $2)`, n.AuthorID, now); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO memes (author_id, source_id, parent_id, content, render_version, image_key, width, height,
			                   status, published_at, idempotency_key, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'published', $9, $10, $9, $9)
			RETURNING id`,
			n.AuthorID, n.SourceID, n.ParentID, n.Content, n.RenderVersion, n.ImageKey, n.Width, n.Height,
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
	if errors.Is(err, ErrQuota) {
		return Detail{}, false, ErrQuota
	}
	if err != nil {
		return Detail{}, false, fmt.Errorf("save meme: %w", err)
	}
	d, err := getDetail(ctx, r.pool, `m.id = $1`, id)
	if err != nil {
		// The row is committed. Whatever failed reading it back, the caller
		// must not take the save for rolled back.
		return Detail{}, created, fmt.Errorf("%w: %w", ErrCommitted, err)
	}
	return d, created, nil
}

// Delete removes the author's meme, in any status, and its reports. It
// returns the key of the meme's stored image, which no other meme uses, so
// the caller can delete the objects. A meme that is not the author's is
// ErrNotFound.
func (r *Repo) Delete(ctx context.Context, shortID string, author uuid.UUID) (imageKey string, err error) {
	var key *string
	err = r.pool.QueryRow(ctx, `DELETE FROM memes WHERE short_id = $1 AND author_id = $2 RETURNING image_key`,
		shortID, author).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("delete meme: %w", err)
	}
	if key == nil {
		return "", nil
	}
	return *key, nil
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

// DeleteAccount deletes a user, and by cascade their memes, reports and save
// ledger, and returns the keys of the memes' stored images. The keys are read
// after taking the lock Create holds, in the transaction that deletes the
// user, so a save that commits first is in the list and one that comes later
// finds no author. The caller deletes the objects once this returns. A user
// that does not exist deletes nothing and returns no keys.
func (r *Repo) DeleteAccount(ctx context.Context, user uuid.UUID) ([]string, error) {
	var keys []string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockAuthor(ctx, tx, user); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT image_key FROM memes WHERE author_id = $1 AND image_key IS NOT NULL`, user)
		if err != nil {
			return err
		}
		if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("delete account: %w", err)
	}
	return keys, nil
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
	note := strings.TrimSpace(rep.Note)
	if !ValidReason(rep.Reason) || utf8.RuneCountInString(note) > MaxNote ||
		(rep.Reason == "other" && note == "") {
		return ErrBadReport
	}
	weight := 1
	if rep.Moderator {
		weight = ModeratorWeight
	}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// The meme row lock serializes reports of one meme, so two reports
		// arriving together both see the other's weight.
		var memeID uuid.UUID
		var author *uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT m.id, m.author_id FROM memes m JOIN sources s ON s.id = m.source_id
			WHERE m.short_id = $1 AND `+viewable+`$2)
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
		_, err = tx.Exec(ctx, `
			UPDATE memes SET status = 'hidden', hidden_reason = $2, updated_at = $3
			WHERE id = $1 AND status = 'published'
			  AND (SELECT coalesce(sum(weight), 0) FROM reports WHERE meme_id = $1 AND status = 'open') >= $4`,
			memeID, HiddenByReports, r.now(), ReportThreshold)
		return err
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrOwnMeme), errors.Is(err, ErrAccountTooNew), errors.Is(err, ErrAlreadyReported):
		return err
	}
	return fmt.Errorf("report meme: %w", err)
}
