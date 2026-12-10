package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
)

// MemeStore is what the handlers read memes from. *memes.Repo satisfies it.
type MemeStore interface {
	List(ctx context.Context, cursor string, limit int) (memes.Page, error)
	ListMix(ctx context.Context, seed int64, cursor string, limit int) (memes.Page, error)
	Get(ctx context.Context, shortID string) (memes.Meme, error)
}

// MemeList is one page of published memes, newest first.
type MemeList struct {
	Items      []MemeView `json:"items" required:"true"`
	NextCursor *string    `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// MemeView is a published meme and the credit of the panel it was made from.
type MemeView struct {
	ID     string        `json:"id" required:"true" description:"Short public ID; the meme's page is /m/{id}."`
	Image  string        `json:"image" required:"true" description:"Path of the rendered PNG."`
	Width  int           `json:"width" required:"true"`
	Height int           `json:"height" required:"true"`
	Source MemeSourceRef `json:"source" required:"true"`
}

// MemeSourceRef is the panel a meme was made from: its credit and its page
// in the builder.
type MemeSourceRef struct {
	ID        string `json:"id" required:"true" description:"The panel's short ID; make your own at /make/{id}."`
	Title     string `json:"title" required:"true"`
	Artist    string `json:"artist" required:"true"`
	CircaYear *int   `json:"circa_year"`
	SourceURL string `json:"source_url" required:"true"`
}

type listMemesQuery struct {
	Cursor *string `query:"cursor" description:"A next_cursor from the previous page, with the same order and seed."`
	Limit  *int    `query:"limit" minimum:"1" maximum:"100" description:"Page size, 24 when absent."`
	Order  *string `query:"order" enum:"new,mix" description:"new: newest first (the default). mix: a shuffle that leans to recent memes, fixed by seed."`
	Seed   *int64  `query:"seed" description:"Shuffle key for order=mix; the same seed gives the same order. Required with mix."`
}

type memePath struct {
	ID string `path:"id" pattern:"^[A-Za-z0-9_-]{8}$" description:"Short public ID."`
}

func (h *handlers) listMemes(ctx context.Context, q listMemesQuery) (MemeList, error) {
	limit := defaultPageSize
	if q.Limit != nil {
		limit = min(max(*q.Limit, 1), maxPageSize)
	}
	cursor := ""
	if q.Cursor != nil {
		cursor = *q.Cursor
	}
	var page memes.Page
	var err error
	switch {
	case q.Order == nil || *q.Order == "new":
		page, err = h.memes.List(ctx, cursor, limit)
	case *q.Order == "mix":
		if q.Seed == nil {
			return MemeList{}, problem.BadRequest("order=mix needs a seed.")
		}
		page, err = h.memes.ListMix(ctx, *q.Seed, cursor, limit)
	default:
		return MemeList{}, problem.BadRequest("order is new or mix.")
	}
	if errors.Is(err, memes.ErrBadCursor) {
		return MemeList{}, problem.BadRequest("The cursor is not one this API issued.")
	}
	if err != nil {
		return MemeList{}, err
	}
	out := MemeList{Items: make([]MemeView, 0, len(page.Items))}
	for _, m := range page.Items {
		out.Items = append(out.Items, memeView(m))
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

func (h *handlers) getMeme(ctx context.Context, p memePath) (MemeView, error) {
	m, err := h.memes.Get(ctx, p.ID)
	if errors.Is(err, memes.ErrNotFound) {
		return MemeView{}, problem.NotFound()
	}
	if err != nil {
		return MemeView{}, err
	}
	return memeView(m), nil
}

// getMemeImage serves the stored render. Like source images, a versioned
// request must name the current version and is cached as immutable.
func (h *handlers) getMemeImage(ctx context.Context, p memePath, q imageQuery) (apispec.Blob, error) {
	m, err := h.memes.Get(ctx, p.ID)
	if errors.Is(err, memes.ErrNotFound) {
		return apispec.Blob{}, problem.NotFound()
	}
	if err != nil {
		return apispec.Blob{}, err
	}
	cache := revalidate
	if q.V != nil {
		if *q.V != keyVersion(m.ImageKey) {
			return apispec.Blob{}, problem.NotFound()
		}
		cache = immutable
	}
	obj, err := h.objects.Get(ctx, m.ImageKey)
	if err != nil {
		return apispec.Blob{}, fmt.Errorf("meme %s: %w", p.ID, err)
	}
	return apispec.Blob{ContentType: obj.ContentType, Size: obj.Size, ETag: obj.ETag, CacheControl: cache, Body: obj.Body}, nil
}

func memeView(m memes.Meme) MemeView {
	return MemeView{
		ID:     m.ShortID,
		Image:  "/api/v1/memes/" + m.ShortID + "/image?v=" + keyVersion(m.ImageKey),
		Width:  m.Width,
		Height: m.Height,
		Source: MemeSourceRef{
			ID: m.Source.ShortID, Title: m.Source.Title, Artist: m.Source.Artist,
			CircaYear: m.Source.CircaYear, SourceURL: m.Source.SourceURL,
		},
	}
}
