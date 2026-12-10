// Package memes reads and writes memes: a source, one text per area, and the
// renderer version that drew the stored image.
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
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is a meme that does not exist or is not published.
var ErrNotFound = errors.New("meme not found")

// ErrBadCursor is a cursor this package did not issue.
var ErrBadCursor = errors.New("bad cursor")

// ContentVersion is the schema version of Content.
const ContentVersion = 1

// Content is a meme's text, one entry per area of its source.
type Content struct {
	Version int        `json:"version"`
	Areas   []AreaText `json:"areas"`
}

// AreaText is the text set into one area.
type AreaText struct {
	AreaID uuid.UUID `json:"area_id"`
	Text   string    `json:"text"`
}

// Meme is a published meme with its source's credit.
type Meme struct {
	ID          uuid.UUID
	ShortID     string
	Width       int
	Height      int
	ImageKey    string
	PublishedAt time.Time
	Source      SourceRef
}

// SourceRef is the credit and link a meme carries from its source.
type SourceRef struct {
	ShortID   string
	Title     string
	Artist    string
	CircaYear *int
	SourceURL string
}

// Repo is the memes table.
type Repo struct {
	pool *pgxpool.Pool
}

// New wraps pool.
func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Page is one page of List.
type Page struct {
	Items []Meme
	Next  string
}

// List returns published memes with a stored image, newest first.
func (r *Repo) List(ctx context.Context, cursor string, limit int) (Page, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return Page{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+memeColumns+`
		FROM memes m JOIN sources s ON s.id = m.source_id
		WHERE m.status = 'published' AND m.image_key IS NOT NULL AND s.status = 'approved'
		  AND ($1::timestamptz IS NULL OR (m.published_at, m.id) < ($1, $2))
		ORDER BY m.published_at DESC, m.id DESC
		LIMIT $3`, after, id, limit+1)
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
		page.Next = encodeCursor(last.PublishedAt, last.ID)
	}
	page.Items = items
	return page, nil
}

// Get returns one published meme by short ID.
func (r *Repo) Get(ctx context.Context, shortID string) (Meme, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+memeColumns+`
		FROM memes m JOIN sources s ON s.id = m.source_id
		WHERE m.short_id = $1 AND m.status = 'published' AND m.image_key IS NOT NULL AND s.status = 'approved'`, shortID)
	if err != nil {
		return Meme{}, fmt.Errorf("get meme: %w", err)
	}
	m, err := pgx.CollectExactlyOneRow(rows, scanMeme)
	if errors.Is(err, pgx.ErrNoRows) {
		return Meme{}, ErrNotFound
	}
	if err != nil {
		return Meme{}, fmt.Errorf("get meme: %w", err)
	}
	return m, nil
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

// UpsertSeed writes a seed meme as published, keyed by Ref. A re-import
// updates its content and image and keeps its short ID and publish time.
func (r *Repo) UpsertSeed(ctx context.Context, s Seed) (string, error) {
	content, err := json.Marshal(s.Content)
	if err != nil {
		return "", err
	}
	var short string
	err = r.pool.QueryRow(ctx, `
		INSERT INTO memes (source_id, content, render_version, image_key, width, height, status, seed_ref, published_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'published', $7, now())
		ON CONFLICT (seed_ref) DO UPDATE SET
		    source_id = EXCLUDED.source_id, content = EXCLUDED.content,
		    render_version = EXCLUDED.render_version, image_key = EXCLUDED.image_key,
		    width = EXCLUDED.width, height = EXCLUDED.height, updated_at = now()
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

const memeColumns = `m.id, m.short_id, m.width, m.height, m.image_key, m.published_at,
	s.short_id, s.title, s.artist, s.circa_year, s.source_url`

func scanMeme(row pgx.CollectableRow) (Meme, error) {
	var m Meme
	err := row.Scan(&m.ID, &m.ShortID, &m.Width, &m.Height, &m.ImageKey, &m.PublishedAt,
		&m.Source.ShortID, &m.Source.Title, &m.Source.Artist, &m.Source.CircaYear, &m.Source.SourceURL)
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
