package memes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Limits on submitting and liking.
const (
	// MaxSubmissions is how many memes a user submits per SubmitWindow.
	MaxSubmissions = 3
	SubmitWindow   = 24 * time.Hour
	// MinSubmitterAge is how old an account must be to submit.
	MinSubmitterAge = 24 * time.Hour
	// MaxLikes is how many memes a user likes per LikeWindow.
	MaxLikes   = 1000
	LikeWindow = 24 * time.Hour
	// TopWindow is how far back Top counts likes from its anchor.
	TopWindow = 7 * 24 * time.Hour
)

// Submission statuses.
const (
	SubmissionPending  = "pending"
	SubmissionApproved = "approved"
	SubmissionRejected = "rejected"
)

func lockUser(ctx context.Context, tx pgx.Tx, kind string, user uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2::text, 0))`, kind, user.String())
	return err
}

// TextOf returns every text of a content: its balloons' and its added
// bubbles'.
func TextOf(c Content) []string {
	out := make([]string, 0, len(c.Areas)+len(c.Added))
	for _, a := range c.Areas {
		out = append(out, a.Text)
	}
	for _, a := range c.Added {
		out = append(out, a.Text)
	}
	return out
}

// Submit asks for the user's meme to join Funnies, in this order: the
// account must be MinSubmitterAge old (ErrAccountTooNew); the user must be
// able to see the meme (ErrNotFound) and be its author (ErrNotAuthor); it
// must be a published meme of the link lane (ErrBoardMeme, ErrNotPublished)
// that is not in Funnies already (ErrAlreadyFeatured) and has no submission
// (ErrAlreadySubmitted while pending or approved, ErrSubmissionRejected
// after a rejection: one per meme, ever); filter must not refuse its texts
// (ErrFiltered); and the user must have made fewer than MaxSubmissions in
// the last SubmitWindow (ErrSubmitLimit), counted in this transaction under a
// lock on the user.
func (r *Repo) Submit(ctx context.Context, user uuid.UUID, shortID string, filter func(texts []string) bool) (Submission, error) {
	var out Submission
	now := r.now()
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockUser(ctx, tx, "submissions.user", user); err != nil {
			return err
		}
		var joined time.Time
		if err := tx.QueryRow(ctx, `SELECT created_at FROM users WHERE id = $1`, user).Scan(&joined); err != nil {
			return err
		}
		if now.Sub(joined) < MinSubmitterAge {
			return ErrAccountTooNew
		}
		var id uuid.UUID
		var author *uuid.UUID
		var board *uuid.UUID
		var status string
		var featured *time.Time
		var content Content
		err := tx.QueryRow(ctx, `
			SELECT m.id, m.author_id, m.board_id, m.status, m.featured_at, m.content
			FROM memes m JOIN sources s ON s.id = m.source_id
			WHERE m.short_id = $1 AND `+viewableBy("$2")+`
			FOR SHARE OF m`, shortID, user).Scan(&id, &author, &board, &status, &featured, &content)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case author == nil || *author != user:
			return ErrNotAuthor
		case board != nil:
			return ErrBoardMeme
		case status != StatusPublished:
			return ErrNotPublished
		case featured != nil:
			return ErrAlreadyFeatured
		}
		var existing string
		err = tx.QueryRow(ctx, `SELECT status FROM submissions WHERE meme_id = $1`, id).Scan(&existing)
		switch {
		case err == nil && existing == SubmissionRejected:
			return ErrSubmissionRejected
		case err == nil:
			return ErrAlreadySubmitted
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if filter != nil && filter(TextOf(content)) {
			return ErrFiltered
		}
		var used int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM submissions WHERE submitter_id = $1 AND created_at > $2`,
			user, now.Add(-SubmitWindow)).Scan(&used); err != nil {
			return err
		}
		if used >= MaxSubmissions {
			return ErrSubmitLimit
		}
		out = Submission{Status: SubmissionPending, CreatedAt: now}
		_, err = tx.Exec(ctx, `INSERT INTO submissions (meme_id, submitter_id, status, created_at) VALUES ($1, $2, 'pending', $3)`,
			id, user, now)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return Submission{}, ErrAlreadySubmitted
	}
	for _, refusal := range []error{
		ErrAccountTooNew, ErrNotFound, ErrNotAuthor, ErrBoardMeme, ErrNotPublished, ErrAlreadyFeatured,
		ErrAlreadySubmitted, ErrSubmissionRejected, ErrFiltered, ErrSubmitLimit,
	} {
		if errors.Is(err, refusal) {
			return Submission{}, refusal
		}
	}
	if err != nil {
		return Submission{}, fmt.Errorf("submit meme: %w", err)
	}
	return out, nil
}

// uniqueViolation is the SQLSTATE of a unique index refusing a row.
const uniqueViolation = "23505"

// LikeState is a meme's likes after a like or an unlike, and whether the user
// likes it.
type LikeState struct {
	Likes int
	Liked bool
}

// likeable finds a Funnies meme by short ID: featured, published, in the link
// lane, from an approved panel, with an image. Anything else is ErrNotFound.
func likeable(ctx context.Context, tx pgx.Tx, shortID string) (id uuid.UUID, author *uuid.UUID, err error) {
	err = tx.QueryRow(ctx, `
		SELECT m.id, m.author_id FROM memes m JOIN sources s ON s.id = m.source_id
		WHERE m.short_id = $1 AND `+funnies+`
		FOR SHARE OF m`, shortID).Scan(&id, &author)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil, ErrNotFound
	}
	return id, author, err
}

func likeState(ctx context.Context, tx pgx.Tx, meme, user uuid.UUID) (LikeState, error) {
	var s LikeState
	err := tx.QueryRow(ctx, `
		SELECT count(*), coalesce(bool_or(user_id = $2), false) FROM likes WHERE meme_id = $1`, meme, user).Scan(&s.Likes, &s.Liked)
	return s, err
}

// Like adds the user's like to a Funnies meme; liking again changes nothing.
// A meme that is not in Funnies is ErrNotFound, the user's own meme
// ErrOwnMeme. A user may like MaxLikes memes per LikeWindow (ErrLikeLimit),
// counted in this transaction under a lock on the user; a like already made
// is not counted again.
func (r *Repo) Like(ctx context.Context, user uuid.UUID, shortID string) (LikeState, error) {
	var out LikeState
	now := r.now()
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockUser(ctx, tx, "likes.user", user); err != nil {
			return err
		}
		meme, author, err := likeable(ctx, tx, shortID)
		if err != nil {
			return err
		}
		if author != nil && *author == user {
			return ErrOwnMeme
		}
		var has bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM likes WHERE user_id = $1 AND meme_id = $2)`, user, meme).Scan(&has); err != nil {
			return err
		}
		if !has {
			var used int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM likes WHERE user_id = $1 AND created_at > $2`,
				user, now.Add(-LikeWindow)).Scan(&used); err != nil {
				return err
			}
			if used >= MaxLikes {
				return ErrLikeLimit
			}
			if _, err := tx.Exec(ctx, `INSERT INTO likes (user_id, meme_id, created_at) VALUES ($1, $2, $3)`, user, meme, now); err != nil {
				return err
			}
		}
		out, err = likeState(ctx, tx, meme, user)
		return err
	})
	for _, refusal := range []error{ErrNotFound, ErrOwnMeme, ErrLikeLimit} {
		if errors.Is(err, refusal) {
			return LikeState{}, refusal
		}
	}
	if err != nil {
		return LikeState{}, fmt.Errorf("like meme: %w", err)
	}
	return out, nil
}

// Unlike removes the user's like of a Funnies meme; there is nothing to
// remove for a meme not liked. It has no quota. A meme that is not in Funnies
// is ErrNotFound.
func (r *Repo) Unlike(ctx context.Context, user uuid.UUID, shortID string) (LikeState, error) {
	var out LikeState
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockUser(ctx, tx, "likes.user", user); err != nil {
			return err
		}
		meme, _, err := likeable(ctx, tx, shortID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM likes WHERE user_id = $1 AND meme_id = $2`, user, meme); err != nil {
			return err
		}
		out, err = likeState(ctx, tx, meme, user)
		return err
	})
	if errors.Is(err, ErrNotFound) {
		return LikeState{}, ErrNotFound
	}
	if err != nil {
		return LikeState{}, fmt.Errorf("unlike meme: %w", err)
	}
	return out, nil
}

// topCursor is where a Top page ends. Anchor is the time the first page fixed:
// every page counts the likes made up to it, so a like made later moves
// nothing.
type topCursor struct {
	Anchor time.Time `json:"a"`
	Score  int64     `json:"s"`
	At     time.Time `json:"t"`
	ID     uuid.UUID `json:"i"`
}

// ListTop returns Funnies ranked by the likes made in the TopWindow ending at
// the anchor, then newest featured first. Every Funnies meme is listed, those
// without likes last. The first page takes the anchor from the clock; the
// cursor carries it, with the last score, featured time and ID, so scores do
// not shift while scrolling. A meme featured after the anchor is not on later
// pages.
func (r *Repo) ListTop(ctx context.Context, viewer *uuid.UUID, cursor string, limit int) (Page, error) {
	anchor := r.now()
	var score *int64
	var at *time.Time
	var id uuid.UUID
	if strings.TrimSpace(cursor) != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return Page{}, ErrBadCursor
		}
		var c topCursor
		if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil || c.Anchor.IsZero() {
			return Page{}, ErrBadCursor
		}
		anchor, score, at, id = c.Anchor, &c.Score, &c.At, c.ID
	}
	rows, err := r.pool.Query(ctx, `
		SELECT * FROM (
			SELECT `+memeColumns("$6")+`,
			       (SELECT count(*) FROM likes tk
			        WHERE tk.meme_id = m.id AND tk.created_at > $1::timestamptz - $7::interval AND tk.created_at <= $1) AS score
			FROM memes m JOIN sources s ON s.id = m.source_id
			WHERE `+funnies+` AND m.featured_at <= $1
		) q
		WHERE $2::bigint IS NULL OR (q.score, q.featured_at, q.id) < ($2, $3, $4)
		ORDER BY q.score DESC, q.featured_at DESC, q.id DESC
		LIMIT $5`, anchor, score, at, id, limit+1, viewer, TopWindow)
	if err != nil {
		return Page{}, fmt.Errorf("list top: %w", err)
	}
	defer rows.Close()
	var items []Meme
	var scores []int64
	for rows.Next() {
		var m Meme
		var sc int64
		if err := rows.Scan(&m.ID, &m.ShortID, &m.Width, &m.Height, &m.ImageKey, &m.PublishedAt, &m.FeaturedAt,
			&m.Source.ShortID, &m.Source.Title, &m.Source.Artist, &m.Source.CircaYear, &m.Source.SourceURL, &m.Likes, &m.Liked, &m.AuthorID, &sc); err != nil {
			return Page{}, fmt.Errorf("list top: %w", err)
		}
		items = append(items, m)
		scores = append(scores, sc)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list top: %w", err)
	}
	var page Page
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		b, _ := json.Marshal(topCursor{Anchor: anchor, Score: scores[limit-1], At: *last.FeaturedAt, ID: last.ID}) //nolint:errchkjson // fixed struct
		page.Next = base64.RawURLEncoding.EncodeToString(b)
	}
	page.Items = items
	return page, nil
}
