// Package memes reads and writes memes: a source, one text per area, and the
// renderer version that drew the stored image. A saved meme belongs to its
// author and has a link; the memes with featured_at set are Funnies.
package memes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jarrodb/yoububl/api/internal/render"
)

// Statuses of a meme.
const (
	StatusPublished = "published"
	StatusHidden    = "hidden"
	StatusRemoved   = "removed"
)

// Limits on saving and reporting.
const (
	// SaveQuota is how many memes a user may save per SaveWindow.
	SaveQuota  = 200
	SaveWindow = 24 * time.Hour
	// ReportThreshold is the summed weight of open reports that hides a meme.
	ReportThreshold = 3
	// ModeratorWeight is the weight of a moderator's or admin's report.
	ModeratorWeight = 3
	// MinReporterAge is how old an account must be to report.
	MinReporterAge = 24 * time.Hour
	// HiddenByReports is the hidden_reason of a meme the reports hid.
	HiddenByReports = "reports"
)

var reportReasons = []string{"hateful", "sexual", "harassment", "spam", "other"}

// ValidReason reports whether r is a reason a report may give.
func ValidReason(r string) bool { return slices.Contains(reportReasons, r) }

// MaxNote is the longest report note, in characters.
const MaxNote = 500

var (
	// ErrNotFound is a meme that does not exist or that the caller may not see.
	ErrNotFound = errors.New("meme not found")
	// ErrBadCursor is a cursor this package did not issue.
	ErrBadCursor = errors.New("bad cursor")
	// ErrQuota is a user at SaveQuota saves in the last SaveWindow.
	ErrQuota = errors.New("save quota reached")
	// ErrBadParent is a parent meme that is gone or that the author may not view.
	ErrBadParent = errors.New("parent meme not viewable")
	// ErrCommitted wraps an error from Create that came after its transaction
	// committed: the meme exists, so the caller must keep what the meme uses.
	ErrCommitted = errors.New("meme saved, then failed")
	// ErrBadBoard is a board the user does not belong to, or no longer does.
	ErrBadBoard = errors.New("not a member of the board")
	// ErrParentBoard is a remix of a board meme saved outside its board.
	ErrParentBoard = errors.New("a remix of a board meme stays in its board")
	// ErrNotOwner is an owner's operation by another member.
	ErrNotOwner = errors.New("only the board owner may do this")
	// ErrOwnerCannotLeave is the owner removing themself.
	ErrOwnerCannotLeave = errors.New("the owner cannot leave the board")
	// ErrBadName is a board name that is empty, too long, or holds control
	// characters.
	ErrBadName = errors.New("bad board name")
	// ErrBadExpiry is an invite expiry other than 1, 7 or 30 days.
	ErrBadExpiry = errors.New("bad invite expiry")
	// ErrBoardLimit is a user who owns MaxBoards boards.
	ErrBoardLimit = errors.New("board limit reached")
	// ErrBoardFull is a board with MaxMembers members.
	ErrBoardFull = errors.New("board is full")
	// ErrInviteLimit is a board with MaxOpenInvites open invites.
	ErrInviteLimit = errors.New("invite limit reached")
	// ErrInviteGone is an invite that is unknown, expired or revoked.
	ErrInviteGone = errors.New("invite is gone")
	// ErrNotAuthor is a submission by someone who did not make the meme.
	ErrNotAuthor = errors.New("only the author may submit a meme")
	// ErrBoardMeme is a submission of a board meme.
	ErrBoardMeme = errors.New("a board meme cannot go to Funnies")
	// ErrNotPublished is a submission of a meme that is hidden or removed.
	ErrNotPublished = errors.New("meme is not published")
	// ErrAlreadyFeatured is a submission of a meme already in Funnies.
	ErrAlreadyFeatured = errors.New("meme is already in Funnies")
	// ErrAlreadySubmitted is a second submission of a meme that is pending or
	// approved.
	ErrAlreadySubmitted = errors.New("meme is already submitted")
	// ErrSubmissionRejected is a submission of a meme that was rejected: one
	// submission per meme, ever.
	ErrSubmissionRejected = errors.New("meme was rejected")
	// ErrFiltered is a submission whose wording the word filter refuses.
	ErrFiltered = errors.New("wording is not taken in Funnies")
	// ErrSubmitLimit is a user who submitted MaxSubmissions memes in the last
	// SubmitWindow.
	ErrSubmitLimit = errors.New("submission limit reached")
	// ErrLikeLimit is a user who liked MaxLikes memes in the last LikeWindow.
	ErrLikeLimit = errors.New("like limit reached")
	// ErrAuthorGone is a save by a user whose account was deleted meanwhile.
	ErrAuthorGone = errors.New("author no longer exists")
	// ErrOwnMeme is a report of the reporter's own meme.
	ErrOwnMeme = errors.New("cannot report your own meme")
	// ErrAccountTooNew is a report from an account younger than MinReporterAge.
	ErrAccountTooNew = errors.New("account too new to report")
	// ErrAlreadyReported is a second report of one meme by one user.
	ErrAlreadyReported = errors.New("meme already reported")
	// ErrBadReport is a report with an unknown reason, a missing note for
	// other, or a note over MaxNote characters.
	ErrBadReport = errors.New("bad report")
)

// ContentVersion is the schema version of Content. Version 2 added Added;
// version 1 content has none and reads the same.
const ContentVersion = 2

// Content is a meme's text, one entry per area of its source, and the
// bubbles it draws over the panel, painted in order after the areas.
type Content struct {
	Version int            `json:"version"`
	Areas   []AreaText     `json:"areas"`
	Added   []render.Added `json:"added,omitempty"`
}

// AreaText is the text set into one area.
type AreaText struct {
	AreaID uuid.UUID `json:"area_id"`
	Text   string    `json:"text"`
}

// Meme is a meme with its source's credit.
type Meme struct {
	ID          uuid.UUID
	ShortID     string
	Width       int
	Height      int
	ImageKey    string
	PublishedAt time.Time
	// FeaturedAt is when the meme joined Funnies; nil for a meme only its
	// link shows.
	FeaturedAt *time.Time
	// Board is the board the meme belongs to; nil for a meme of the link lane.
	Board  *BoardRef
	Source SourceRef
	// Likes counts every like of the meme; Liked is whether the viewer the
	// read was made for has liked it, false for none.
	Likes int
	Liked bool
	// AuthorID is who made the meme; nil once they are gone. Read as Meme's,
	// in Detail it is the field of the same name beside it.
	AuthorID *uuid.UUID
}

// BoardRef names the board a meme belongs to.
type BoardRef struct {
	ShortID string
	Name    string
}

// Detail is a meme with its content and standing, for its page and its
// author's list.
type Detail struct {
	Meme
	Content Content
	// AuthorID is nil only for a meme whose author has gone.
	AuthorID     *uuid.UUID
	AuthorHandle *string
	// ParentShortID is the meme this one remixes, when it still exists.
	ParentShortID *string
	Status        string
	HiddenReason  *string
	CreatedAt     time.Time
	// Submission is the author's request to join Funnies, set only when the
	// read was made for the author.
	Submission *Submission
	// Moderation is what a moderator did to a hidden or removed meme, set
	// only when the read was made for the author.
	Moderation *Moderation
	// Restricted marks an item of ListMine for a board meme whose author is no
	// longer a member: only ShortID, Status, CreatedAt and Board are set.
	Restricted bool
	// Available is whether anyone can see the meme and its image: it is
	// published, has an image, and its panel is still approved. An author
	// still reads a meme that is not.
	Available bool
	// ImageAvailable is whether the image of the meme can be fetched by the
	// reader the read was made for, with the URL the API gives them: it has one,
	// and its panel is approved, unless the meme is hidden or removed, whose
	// author and moderators read it all the same. False for a published meme
	// whose panel was withdrawn.
	ImageAvailable bool
}

// SourceRef is the credit and link a meme carries from its source.
type SourceRef struct {
	ShortID   string
	Title     string
	Artist    string
	CircaYear *int
	SourceURL string
}

// Moderation is the latest hide, removal or automatic hide of a meme, and the
// appeal made against it.
type Moderation struct {
	// ActionID identifies the action, which an appeal names.
	ActionID  uuid.UUID
	Action    string
	Reason    *string
	At        time.Time
	Appeal    *AppealInfo
	CanAppeal bool
}

// AppealInfo is an author's appeal of a moderation action.
type AppealInfo struct {
	Status         string
	DecisionReason *string
	CreatedAt      time.Time
}

// Submission is a request for a meme to join Funnies.
type Submission struct {
	Status    string
	Reason    *string
	CreatedAt time.Time
}

// Repo is the memes and reports tables.
type Repo struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New wraps pool.
func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool, now: time.Now} }

// WithClock returns a Repo that reads the time from now: the save quota,
// new memes' timestamps and the reporter's account age follow it. For tests.
func (r *Repo) WithClock(now func() time.Time) *Repo {
	return &Repo{pool: r.pool, now: now}
}

// Page is one page of List.
type Page struct {
	Items []Meme
	Next  string
}

// funnies is the filter of Funnies: featured, published, with an image, from
// an approved panel.
const funnies = `m.status = 'published' AND m.featured_at IS NOT NULL AND m.board_id IS NULL AND m.image_key IS NOT NULL AND s.status = 'approved'`

// List returns Funnies, the featured memes, newest featured first.
func (r *Repo) List(ctx context.Context, viewer *uuid.UUID, cursor string, limit int) (Page, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return Page{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+memeColumns("$4")+`
		FROM memes m JOIN sources s ON s.id = m.source_id
		WHERE `+funnies+`
		  AND ($1::timestamptz IS NULL OR (m.featured_at, m.id) < ($1, $2))
		ORDER BY m.featured_at DESC, m.id DESC
		LIMIT $3`, after, id, limit+1, viewer)
	if err != nil {
		return Page{}, fmt.Errorf("list memes: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanMeme)
	if err != nil {
		return Page{}, fmt.Errorf("list memes: %w", err)
	}
	var page Page
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		page.Next = encodeCursor(*last.FeaturedAt, last.ID)
	}
	page.Items = items
	return page, nil
}

// mixScore is a meme's place in the Mix feed: a pseudo-random value in
// [0, 1) keyed by the visit's seed and the meme, plus up to recencyBonus for
// a meme featured in the last few weeks (decaying with a two-week time
// constant, measured from a reference time, $5). The first page takes the
// newest meme's featured time as the reference and the cursor carries it, so
// a meme featured or hidden mid-scroll cannot shift the scores of the rest.
// Random so Funnies is different on each visit; the bonus keeps new memes
// near the top.
const mixScore = `(('x' || substr(md5($1::bigint::text || m.id::text), 1, 8))::bit(32)::bigint / 4294967296.0
	+ 0.6 * exp(-greatest(0, extract(epoch FROM ($5::timestamptz - m.featured_at))) / 1209600.0))`

// ListMix returns published memes in the Mix order for seed, a page at a
// time. The same seed gives the same order.
func (r *Repo) ListMix(ctx context.Context, viewer *uuid.UUID, seed int64, cursor string, limit int) (Page, error) {
	var after *float64
	var afterID uuid.UUID
	var ref time.Time
	if strings.TrimSpace(cursor) != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return Page{}, ErrBadCursor
		}
		var c mixCursor
		if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
			return Page{}, ErrBadCursor
		}
		after, afterID, ref = &c.Score, c.ID, c.Ref
	} else {
		var newest *time.Time
		if err := r.pool.QueryRow(ctx, `SELECT max(featured_at) FROM memes WHERE status = 'published'`).Scan(&newest); err != nil {
			return Page{}, fmt.Errorf("list memes mix: %w", err)
		}
		ref = time.Now()
		if newest != nil {
			ref = *newest
		}
	}
	rows, err := r.pool.Query(ctx, `
		SELECT * FROM (
			SELECT `+memeColumns("$6")+`, `+mixScore+` AS score
			FROM memes m JOIN sources s ON s.id = m.source_id
			WHERE `+funnies+`
		) q
		WHERE $2::float8 IS NULL OR (q.score, q.id) < ($2, $3)
		ORDER BY q.score DESC, q.id DESC
		LIMIT $4`, seed, after, afterID, limit+1, ref, viewer)
	if err != nil {
		return Page{}, fmt.Errorf("list memes mix: %w", err)
	}
	defer rows.Close()
	var items []Meme
	var scores []float64
	for rows.Next() {
		var m Meme
		var score float64
		if err := rows.Scan(&m.ID, &m.ShortID, &m.Width, &m.Height, &m.ImageKey, &m.PublishedAt, &m.FeaturedAt,
			&m.Source.ShortID, &m.Source.Title, &m.Source.Artist, &m.Source.CircaYear, &m.Source.SourceURL, &m.Likes, &m.Liked, &m.AuthorID, &score); err != nil {
			return Page{}, fmt.Errorf("list memes mix: %w", err)
		}
		items = append(items, m)
		scores = append(scores, score)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list memes mix: %w", err)
	}
	var page Page
	if len(items) > limit {
		items = items[:limit]
		b, _ := json.Marshal(mixCursor{Score: scores[limit-1], ID: items[limit-1].ID, Ref: ref}) //nolint:errchkjson // fixed struct
		page.Next = base64.RawURLEncoding.EncodeToString(b)
	}
	page.Items = items
	return page, nil
}

type mixCursor struct {
	Score float64   `json:"s"`
	ID    uuid.UUID `json:"i"`
	Ref   time.Time `json:"r"` // the recency reference of the first page
}

// Get returns one published meme by short ID with a stored image and an
// approved source, featured or not, whichever lane it is in. It checks no
// viewer: the image handler decides who may have a board meme's image (a
// signed URL), and callers that show content use GetDetail.
func (r *Repo) Get(ctx context.Context, shortID string) (Meme, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+memeColumns("NULL::uuid")+`, b.short_id, b.name
		FROM memes m JOIN sources s ON s.id = m.source_id
		LEFT JOIN boards b ON b.id = m.board_id
		WHERE m.short_id = $1 AND m.status = 'published' AND m.image_key IS NOT NULL AND s.status = 'approved'`, shortID)
	if err != nil {
		return Meme{}, fmt.Errorf("get meme: %w", err)
	}
	m, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (Meme, error) {
		var m Meme
		var boardID, boardName *string
		err := row.Scan(&m.ID, &m.ShortID, &m.Width, &m.Height, &m.ImageKey, &m.PublishedAt, &m.FeaturedAt,
			&m.Source.ShortID, &m.Source.Title, &m.Source.Artist, &m.Source.CircaYear, &m.Source.SourceURL, &m.Likes, &m.Liked, &m.AuthorID, &boardID, &boardName)
		if boardID != nil && boardName != nil {
			m.Board = &BoardRef{ShortID: *boardID, Name: *boardName}
		}
		return m, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Meme{}, ErrNotFound
	}
	if err != nil {
		return Meme{}, fmt.Errorf("get meme: %w", err)
	}
	return m, nil
}

// ImageAccess is who may fetch a meme's image.
type ImageAccess int

// What a meme's image needs of the request.
const (
	// ImageNone is a meme with no image to serve: its panel was withdrawn.
	ImageNone ImageAccess = iota
	// ImageSigned is a meme only some readers may see (a board meme, a hidden
	// or removed one): the request must carry the signature those readers get.
	ImageSigned
	// ImagePublic is a published meme of the link lane.
	ImagePublic
)

// GetForImage returns a meme by short ID with a stored image, whatever its
// status or lane, and what its image needs of a request. It checks no viewer:
// the image handler serves a public image to anyone and a signed one to a
// request that carries the signature the meme's reader was given.
func (r *Repo) GetForImage(ctx context.Context, shortID string) (Meme, ImageAccess, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+memeColumns("NULL::uuid")+`, b.short_id, b.name,
		       CASE WHEN m.status NOT IN ('published', 'hidden', 'removed') THEN 0
		            WHEN m.status = 'published' AND s.status <> 'approved' THEN 0
		            WHEN m.status = 'published' AND m.board_id IS NULL THEN 2
		            ELSE 1 END
		FROM memes m JOIN sources s ON s.id = m.source_id
		LEFT JOIN boards b ON b.id = m.board_id
		WHERE m.short_id = $1 AND m.image_key IS NOT NULL`, shortID)
	if err != nil {
		return Meme{}, ImageNone, fmt.Errorf("get meme for image: %w", err)
	}
	type row struct {
		m      Meme
		access ImageAccess
	}
	got, err := pgx.CollectExactlyOneRow(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		var boardID, boardName *string
		var access int
		err := r.Scan(&x.m.ID, &x.m.ShortID, &x.m.Width, &x.m.Height, &x.m.ImageKey, &x.m.PublishedAt, &x.m.FeaturedAt,
			&x.m.Source.ShortID, &x.m.Source.Title, &x.m.Source.Artist, &x.m.Source.CircaYear, &x.m.Source.SourceURL,
			&x.m.Likes, &x.m.Liked, &x.m.AuthorID, &boardID, &boardName, &access)
		x.access = ImageAccess(access)
		if boardID != nil && boardName != nil {
			x.m.Board = &BoardRef{ShortID: *boardID, Name: *boardName}
		}
		return x, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Meme{}, ImageNone, ErrNotFound
	}
	if err != nil {
		return Meme{}, ImageNone, fmt.Errorf("get meme for image: %w", err)
	}
	return got.m, got.access, nil
}

// Seed is one example meme of the seed library.
type Seed struct {
	Ref           string
	SourceID      uuid.UUID
	Content       Content
	RenderVersion string
	ImageKey      string
	Width, Height int
}

// UpsertSeed writes a seed meme as published and featured, keyed by Ref, and
// owned by the system user. A re-import updates its content and image and
// keeps its short ID, publish time and featured time as they are: one a
// moderator took out of Funnies stays out.
func (r *Repo) UpsertSeed(ctx context.Context, s Seed) (string, error) {
	content, err := json.Marshal(s.Content)
	if err != nil {
		return "", err
	}
	var short string
	err = r.pool.QueryRow(ctx, `
		INSERT INTO memes (source_id, content, render_version, image_key, width, height, status, seed_ref, published_at,
		                   author_id, featured_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'published', $7, now(),
		        (SELECT id FROM users WHERE issuer = 'yoububl' AND subject = 'system'), now())
		ON CONFLICT (seed_ref) DO UPDATE SET
		    source_id = EXCLUDED.source_id, content = EXCLUDED.content,
		    render_version = EXCLUDED.render_version, image_key = EXCLUDED.image_key,
		    width = EXCLUDED.width, height = EXCLUDED.height,
		    author_id = EXCLUDED.author_id,
		    updated_at = now()
		RETURNING short_id`,
		s.SourceID, content, s.RenderVersion, s.ImageKey, s.Width, s.Height, s.Ref).Scan(&short)
	if err != nil {
		return "", fmt.Errorf("upsert seed meme %s: %w", s.Ref, err)
	}
	return short, nil
}

// PruneSeeds hides published seed memes whose ref is not in keep.
func (r *Repo) PruneSeeds(ctx context.Context, keep []string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE memes SET status = 'hidden', updated_at = now()
		WHERE seed_ref IS NOT NULL AND status = 'published' AND NOT (seed_ref = ANY($1))`, keep)
	if err != nil {
		return 0, fmt.Errorf("prune seed memes: %w", err)
	}
	return tag.RowsAffected(), nil
}

// memeColumns are the columns of a Meme, with its likes and whether the user
// in placeholder v has liked it.
func memeColumns(v string) string {
	return `m.id, m.short_id, m.width, m.height, m.image_key, m.published_at, m.featured_at,
	s.short_id, s.title, s.artist, s.circa_year, s.source_url,
	` + likeColumns(v) + `, m.author_id`
}

// likeColumns are a meme m's like count, and whether the user in placeholder v
// has liked it.
func likeColumns(v string) string {
	return `(SELECT count(*) FROM likes lk WHERE lk.meme_id = m.id),
	EXISTS (SELECT 1 FROM likes lk WHERE lk.meme_id = m.id AND lk.user_id = ` + v + `)`
}

func scanMeme(row pgx.CollectableRow) (Meme, error) {
	var m Meme
	err := row.Scan(&m.ID, &m.ShortID, &m.Width, &m.Height, &m.ImageKey, &m.PublishedAt, &m.FeaturedAt,
		&m.Source.ShortID, &m.Source.Title, &m.Source.Artist, &m.Source.CircaYear, &m.Source.SourceURL, &m.Likes, &m.Liked, &m.AuthorID)
	return m, err
}

type cursor struct {
	At time.Time `json:"t"`
	ID uuid.UUID `json:"i"`
}

func encodeCursor(at time.Time, id uuid.UUID) string {
	b, _ := json.Marshal(cursor{At: at, ID: id}) //nolint:errchkjson // fixed struct
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (*time.Time, uuid.UUID, error) {
	if strings.TrimSpace(s) == "" {
		return nil, uuid.Nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, uuid.Nil, ErrBadCursor
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
		return nil, uuid.Nil, ErrBadCursor
	}
	return &c.At, c.ID, nil
}
