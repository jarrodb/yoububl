// Package sources reads and writes comic panels (sources) and their
// balloons (areas).
package sources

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

// ErrNotFound is a source that does not exist or is not public.
var ErrNotFound = errors.New("source not found")

// ErrBadCursor is a cursor this package did not issue.
var ErrBadCursor = errors.New("bad cursor")

// Source is a public panel. ShortID is its public identifier; ID stays
// internal.
type Source struct {
	ID        uuid.UUID
	ShortID   string
	Title     string
	Artist    string
	CircaYear *int
	Rights    string
	License   *string
	SourceURL string
	Width     int
	Height    int
	CreatedAt time.Time
	Keys      Keys
	Areas     []Area
}

// Area is one balloon, as the renderer replays it.
type Area struct {
	ID        uuid.UUID
	Order     int
	Kind      string
	Seed      *[2]float64
	Tolerance float64
	Paper     *string
	Ink       *string
}

// Keys are a source's objects in the bucket.
type Keys struct {
	Original string
	Thumb    string
}

// Repo is the sources tables.
type Repo struct {
	pool *pgxpool.Pool
}

// New wraps pool.
func New(pool *pgxpool.Pool) *Repo { return &Repo{pool: pool} }

// Page is one page of List.
type Page struct {
	Items []Source
	Next  string // empty on the last page
}

// List returns approved sources newest first, with their areas. cursor is
// empty for the first page or a Next value from the page before.
func (r *Repo) List(ctx context.Context, cursor string, limit int) (Page, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return Page{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT `+sourceColumns+`
		FROM sources
		WHERE status = 'approved'
		  AND ($1::timestamptz IS NULL OR (created_at, id) < ($1, $2))
		ORDER BY created_at DESC, id DESC
		LIMIT $3`, after, id, limit+1)
	if err != nil {
		return Page{}, fmt.Errorf("list sources: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanSource)
	if err != nil {
		return Page{}, fmt.Errorf("list sources: %w", err)
	}
	var page Page
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		page.Next = encodeCursor(last.CreatedAt, last.ID)
	}
	if err := r.loadAreas(ctx, items); err != nil {
		return Page{}, err
	}
	page.Items = items
	return page, nil
}

// Get returns one approved source, by short ID, with its areas.
func (r *Repo) Get(ctx context.Context, shortID string) (Source, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+sourceColumns+` FROM sources WHERE short_id = $1 AND status = 'approved'`, shortID)
	if err != nil {
		return Source{}, fmt.Errorf("get source: %w", err)
	}
	s, err := pgx.CollectExactlyOneRow(rows, scanSource)
	if errors.Is(err, pgx.ErrNoRows) {
		return Source{}, ErrNotFound
	}
	if err != nil {
		return Source{}, fmt.Errorf("get source: %w", err)
	}
	items := []Source{s}
	if err := r.loadAreas(ctx, items); err != nil {
		return Source{}, err
	}
	return items[0], nil
}

// Keys returns the bucket keys of an approved source, by short ID.
func (r *Repo) Keys(ctx context.Context, shortID string) (Keys, error) {
	var k Keys
	var thumb *string
	err := r.pool.QueryRow(ctx, `SELECT original_key, thumb_key FROM sources WHERE short_id = $1 AND status = 'approved'`, shortID).
		Scan(&k.Original, &thumb)
	if errors.Is(err, pgx.ErrNoRows) {
		return Keys{}, ErrNotFound
	}
	if err != nil {
		return Keys{}, fmt.Errorf("source keys: %w", err)
	}
	if thumb != nil {
		k.Thumb = *thumb
	}
	return k, nil
}

// Seed is one source of the seed library.
type Seed struct {
	Ref       string
	Title     string
	Artist    string
	CircaYear *int
	SourceURL string
	Width     int
	Height    int
	Keys      Keys
	Areas     []Area
}

// Seeded is a seed source as written.
type Seeded struct {
	ID      uuid.UUID
	ShortID string
	AreaIDs []uuid.UUID
}

// UpsertSeed writes a seed source as approved, keyed by Ref, and replaces
// its areas by their order, keeping the IDs of those that remain. Running the
// import again updates sources in place.
func (r *Repo) UpsertSeed(ctx context.Context, s Seed) (Seeded, error) {
	var out Seeded
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO sources (status, original_key, thumb_key, width, height, title, artist, circa_year, rights, source_url, seed_ref)
			VALUES ('approved', $1, $2, $3, $4, $5, $6, $7, 'public_domain', $8, $9)
			ON CONFLICT (seed_ref) DO UPDATE SET
			    original_key = EXCLUDED.original_key, thumb_key = EXCLUDED.thumb_key,
			    width = EXCLUDED.width, height = EXCLUDED.height, title = EXCLUDED.title,
			    artist = EXCLUDED.artist, circa_year = EXCLUDED.circa_year,
			    source_url = EXCLUDED.source_url, updated_at = now()
			RETURNING id, short_id`,
			s.Keys.Original, nullIfEmpty(s.Keys.Thumb), s.Width, s.Height, s.Title, s.Artist, s.CircaYear, s.SourceURL, s.Ref).
			Scan(&out.ID, &out.ShortID)
		if err != nil {
			return err
		}
		id := out.ID
		out.AreaIDs = out.AreaIDs[:0]
		// Areas are kept by their place in the panel: memes name them by ID,
		// so a re-import updates each in place and only adds or drops the
		// ones past the old count.
		for i, a := range s.Areas {
			var sx, sy *float64
			if a.Seed != nil {
				sx, sy = &a.Seed[0], &a.Seed[1]
			}
			kind := a.Kind
			if kind == "" {
				kind = "speech"
			}
			var areaID uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO areas (source_id, ord, kind, seed_x, seed_y, tolerance, paper, ink)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (source_id, ord) DO UPDATE SET
				    kind = EXCLUDED.kind, seed_x = EXCLUDED.seed_x, seed_y = EXCLUDED.seed_y,
				    tolerance = EXCLUDED.tolerance, paper = EXCLUDED.paper, ink = EXCLUDED.ink,
				    updated_at = now()
				RETURNING id`,
				id, i, kind, sx, sy, a.Tolerance, a.Paper, a.Ink).Scan(&areaID); err != nil {
				return err
			}
			out.AreaIDs = append(out.AreaIDs, areaID)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM areas WHERE source_id = $1 AND ord >= $2`, id, len(s.Areas)); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return Seeded{}, fmt.Errorf("upsert seed %s: %w", s.Ref, err)
	}
	return out, nil
}

// PruneSeeds withdraws approved seed sources whose ref is not in keep, so a
// smaller seed bundle takes panels out of the library. It returns how many
// were withdrawn. Uploaded sources (no seed_ref) are never touched.
func (r *Repo) PruneSeeds(ctx context.Context, keep []string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE sources SET status = 'withdrawn', updated_at = now()
		WHERE seed_ref IS NOT NULL AND status = 'approved' AND NOT (seed_ref = ANY($1))`, keep)
	if err != nil {
		return 0, fmt.Errorf("prune seeds: %w", err)
	}
	return tag.RowsAffected(), nil
}

const sourceColumns = `id, short_id, title, artist, circa_year, rights, license, source_url, width, height, created_at, original_key, coalesce(thumb_key, '')`

func scanSource(row pgx.CollectableRow) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.ShortID, &s.Title, &s.Artist, &s.CircaYear, &s.Rights, &s.License, &s.SourceURL, &s.Width, &s.Height, &s.CreatedAt, &s.Keys.Original, &s.Keys.Thumb)
	return s, err
}

func (r *Repo) loadAreas(ctx context.Context, items []Source) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	index := make(map[uuid.UUID]int, len(items))
	for i, s := range items {
		ids[i] = s.ID
		index[s.ID] = i
	}
	rows, err := r.pool.Query(ctx, `
		SELECT source_id, id, ord, kind, seed_x, seed_y, tolerance, paper, ink
		FROM areas WHERE source_id = ANY($1) ORDER BY source_id, ord`, ids)
	if err != nil {
		return fmt.Errorf("load areas: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sid uuid.UUID
		var a Area
		var sx, sy *float64
		if err := rows.Scan(&sid, &a.ID, &a.Order, &a.Kind, &sx, &sy, &a.Tolerance, &a.Paper, &a.Ink); err != nil {
			return fmt.Errorf("load areas: %w", err)
		}
		if sx != nil && sy != nil {
			a.Seed = &[2]float64{*sx, *sy}
		}
		i := index[sid]
		items[i].Areas = append(items[i].Areas, a)
	}
	return rows.Err()
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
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
