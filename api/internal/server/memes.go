package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jarrodb/yoububl/api/internal/apispec"
	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/storage"
)

// MemeStore is what the handlers read and write memes through. *memes.Repo
// satisfies it.
type MemeStore interface {
	List(ctx context.Context, viewer *uuid.UUID, cursor string, limit int) (memes.Page, error)
	ListMix(ctx context.Context, viewer *uuid.UUID, seed int64, cursor string, limit int) (memes.Page, error)
	ListTop(ctx context.Context, viewer *uuid.UUID, cursor string, limit int) (memes.Page, error)
	Submit(ctx context.Context, user uuid.UUID, shortID string, filter func(texts []string) bool) (memes.Submission, error)
	Like(ctx context.Context, user uuid.UUID, shortID string) (memes.LikeState, error)
	Unlike(ctx context.Context, user uuid.UUID, shortID string) (memes.LikeState, error)
	Get(ctx context.Context, shortID string) (memes.Meme, error)
	GetForImage(ctx context.Context, shortID string) (memes.Meme, memes.ImageAccess, error)
	GetDetail(ctx context.Context, shortID string, viewer *uuid.UUID) (memes.Detail, error)
	GetByIdempotencyKey(ctx context.Context, author, key uuid.UUID) (memes.Detail, error)
	ListMine(ctx context.Context, author uuid.UUID, cursor string, limit int) (memes.DetailPage, error)
	RecentSaves(ctx context.Context, author uuid.UUID) (int, error)
	Create(ctx context.Context, n memes.NewMeme) (memes.Detail, bool, error)
	DeleteInLane(ctx context.Context, shortID string, author uuid.UUID) (imageKey string, inBoard bool, err error)
	DeleteAccountPurge(ctx context.Context, user uuid.UUID) (imageKeys []string, public []memes.Affected, err error)
	FileReport(ctx context.Context, r memes.Report) (hidden *memes.Affected, err error)
	HideMeme(ctx context.Context, mod uuid.UUID, shortID, reason string) (memes.Affected, error)
	RemoveMeme(ctx context.Context, mod uuid.UUID, shortID, reason string) (memes.Affected, error)
	RestoreMeme(ctx context.Context, mod uuid.UUID, shortID, from, reason string) error
	UnfeatureMeme(ctx context.Context, mod uuid.UUID, shortID, reason string) (memes.Affected, error)
	ApproveSubmission(ctx context.Context, mod, submission uuid.UUID) error
	RejectSubmission(ctx context.Context, mod, submission uuid.UUID, reason string) error
	SuspendUser(ctx context.Context, mod uuid.UUID, handle, reason string) error
	UnsuspendUser(ctx context.Context, mod uuid.UUID, handle, reason string) error
	Appeal(ctx context.Context, author uuid.UUID, shortID string, action uuid.UUID, note string) (memes.AppealState, error)
	DecideAppeal(ctx context.Context, mod, appeal uuid.UUID, reverse bool, reason string) error
	ListModSubmissions(ctx context.Context, mod uuid.UUID, cursor string, limit int) (memes.ModSubmissionPage, error)
	ListModReports(ctx context.Context, mod uuid.UUID, cursor string, limit int) (memes.ModReportPage, error)
	ListModAppeals(ctx context.Context, mod uuid.UUID, cursor string, limit int) (memes.ModAppealPage, error)
	ListModActions(ctx context.Context, cursor string, limit int) (memes.ModActionPage, error)
	ModCounts(ctx context.Context) (memes.ModCounts, error)
	ListNotifications(ctx context.Context, user uuid.UUID, cursor string, limit int) (memes.NotificationPage, error)
	UnreadNotifications(ctx context.Context, user uuid.UUID) (int, error)
	MarkNotificationsRead(ctx context.Context, user uuid.UUID, ids []uuid.UUID) error
}

// MemeList is one page of Funnies.
type MemeList struct {
	Items      []MemeView `json:"items" required:"true"`
	NextCursor *string    `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// MemeView is a published meme and the credit of the panel it was made from.
type MemeView struct {
	ID     string        `json:"id" required:"true" description:"Short public ID; the meme's page is /m/{id}."`
	Image  string        `json:"image" required:"true" description:"Path of the rendered PNG. Add &w=480, 960 or 1200 for a JPEG of that width."`
	Width  int           `json:"width" required:"true"`
	Height int           `json:"height" required:"true"`
	Source MemeSourceRef `json:"source" required:"true"`
	Mine   bool          `json:"mine" required:"true" description:"The caller made it; false when signed out."`
	Likes  int           `json:"likes" required:"true" description:"Every like the meme has had, all time."`
	Liked  bool          `json:"liked" required:"true" description:"The caller likes it; false when signed out."`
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

// MemeDetail is a meme with its content and standing.
type MemeDetail struct {
	MemeView
	Content        MemeContent     `json:"content" required:"true"`
	Author         MemeAuthor      `json:"author" required:"true"`
	ParentID       *string         `json:"parent_id" required:"true" description:"The meme this one remixes; null for none, or when that meme is no longer published."`
	Featured       bool            `json:"featured" required:"true" description:"The meme is in Funnies."`
	Moderation     *MemeModeration `json:"moderation" required:"true" description:"What a moderator did to the meme and the appeal against it; set only for the author of a hidden or removed meme."`
	Submission     *MemeSubmission `json:"submission" required:"true" description:"The author's request to join Funnies; null for everyone else and when none was made."`
	Board          *MemeBoard      `json:"board" required:"true" description:"The board the meme was saved to; null for a meme of the link lane. A board meme is visible to the board's members only, and its image URL is signed and expires after about 10 minutes."`
	Status         string          `json:"status" required:"true" enum:"published,hidden,removed" description:"Hidden and removed memes answer 404 to everyone but their author."`
	ImageAvailable bool            `json:"image_available" required:"true" description:"The image URL in this response can be fetched: the meme has an image and, unless it is hidden or removed, its panel is still approved. False for a published meme whose panel was withdrawn."`
	Available      bool            `json:"available" required:"true" description:"Anyone can open the meme's link and image: it is published and its panel is still approved. False for a meme only its author still reads, such as one whose panel was withdrawn."`
	HiddenReason   *string         `json:"hidden_reason" required:"true" description:"Why the meme is hidden or removed; set only when mine is true."`
	CreatedAt      time.Time       `json:"created_at" required:"true"`

	// replay marks a save answered from an earlier one: 200, not 201.
	replay bool
}

// ResponseStatus is 200 for a save the idempotency key had made before.
func (m MemeDetail) ResponseStatus() int {
	if m.replay {
		return http.StatusOK
	}
	return 0
}

// MemeSubmission is a request for a meme to join Funnies.
type MemeSubmission struct {
	Status    string    `json:"status" required:"true" enum:"pending,approved,rejected"`
	Reason    *string   `json:"reason" required:"true" description:"Why it was rejected; null otherwise."`
	CreatedAt time.Time `json:"created_at" required:"true"`
}

// MemeModeration is the latest hide or removal of a meme, for its author.
type MemeModeration struct {
	ActionID  string      `json:"action_id" required:"true" format:"uuid" description:"The action, which an appeal names: it must still be the current one."`
	Action    string      `json:"action" required:"true" enum:"hide,remove,auto_hide" description:"auto_hide: the reports hid it, with no moderator."`
	Reason    *string     `json:"reason" required:"true"`
	At        time.Time   `json:"at" required:"true"`
	Appeal    *MemeAppeal `json:"appeal" required:"true" description:"The author's appeal of this action; null before one is made."`
	CanAppeal bool        `json:"can_appeal" required:"true" description:"No appeal was made of this action yet."`
}

// MemeAppeal is an appeal of a moderation action.
type MemeAppeal struct {
	Status         string    `json:"status" required:"true" enum:"pending,upheld,reversed"`
	DecisionReason *string   `json:"decision_reason" required:"true"`
	CreatedAt      time.Time `json:"created_at" required:"true"`
}

// MemeBoard is the board a meme belongs to.
type MemeBoard struct {
	ID   string `json:"id" required:"true" description:"The board's short ID."`
	Name string `json:"name" required:"true"`
}

// RestrictedMeme is a board meme of the caller's that the caller can no longer
// open, since they left or were removed from its board. They can still delete it.
type RestrictedMeme struct {
	ID         string     `json:"id" required:"true" description:"Short public ID."`
	Status     string     `json:"status" required:"true" enum:"published,hidden,removed"`
	CreatedAt  time.Time  `json:"created_at" required:"true"`
	Board      *MemeBoard `json:"board" required:"true"`
	Restricted bool       `json:"restricted" required:"true" description:"Always true: tells this item from a MemeDetail."`
}

// MyMemeItem is an item of the caller's memes: a MemeDetail, or a RestrictedMeme
// for a board meme they can no longer open.
type MyMemeItem struct {
	detail     *MemeDetail
	restricted *RestrictedMeme
}

// JSONSchemaOneOf documents the item as either shape.
func (MyMemeItem) JSONSchemaOneOf() []any { return []any{MemeDetail{}, RestrictedMeme{}} }

// Detail is the full meme, nil for a restricted item.
func (m MyMemeItem) Detail() *MemeDetail { return m.detail }

// Restricted is the short item, nil for a full meme.
func (m MyMemeItem) Restricted() *RestrictedMeme { return m.restricted }

// MarshalJSON writes the shape the item holds.
func (m MyMemeItem) MarshalJSON() ([]byte, error) {
	if m.restricted != nil {
		return json.Marshal(m.restricted)
	}
	return json.Marshal(m.detail)
}

// UnmarshalJSON reads either shape, told apart by restricted.
func (m *MyMemeItem) UnmarshalJSON(b []byte) error {
	var probe struct {
		Restricted bool `json:"restricted"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return err
	}
	*m = MyMemeItem{}
	if probe.Restricted {
		m.restricted = new(RestrictedMeme)
		return json.Unmarshal(b, m.restricted)
	}
	m.detail = new(MemeDetail)
	return json.Unmarshal(b, m.detail)
}

// MyMemeList is a page of the caller's memes.
type MyMemeList struct {
	Items      []MyMemeItem `json:"items" required:"true"`
	NextCursor *string      `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

// MemeAuthor is who made a meme.
type MemeAuthor struct {
	Handle *string `json:"handle" required:"true" description:"Null until the author chooses one."`
}

// MemeContent is what a meme says: one text per balloon of its panel, and the
// bubbles it adds over the panel.
type MemeContent struct {
	Version int            `json:"version" required:"true" enum:"1,2" description:"2 adds added; 1 has none."`
	Areas   []MemeAreaText `json:"areas" required:"true" description:"Exactly the panel's balloons, each once."`
	Added   []AddedBubble  `json:"added" required:"true"`
}

// MemeAreaText is the text set into one balloon.
type MemeAreaText struct {
	AreaID string `json:"area_id" required:"true" format:"uuid"`
	Text   string `json:"text" required:"true" maxLength:"2000"`
}

// AddedBubble is a bubble a meme draws over the panel.
type AddedBubble struct {
	Kind  string    `json:"kind" required:"true" enum:"oval,box"`
	Box   []float64 `json:"box" required:"true" minItems:"4" maxItems:"4" description:"x0, y0, x1, y1, each from 0 to 1 across the panel."`
	Tail  []float64 `json:"tail,omitempty" minItems:"2" maxItems:"2" description:"The tail tip, x then y from 0 to 1; drawn for the balloon style only."`
	Style string    `json:"style" required:"true" enum:"blend,balloon"`
	Text  string    `json:"text" required:"true" maxLength:"2000"`
}

// MemeDetailList is a page of the caller's memes.
type MemeDetailList struct {
	Items      []MemeDetail `json:"items" required:"true"`
	NextCursor *string      `json:"next_cursor" description:"Pass as cursor for the next page; absent on the last page."`
}

type listMemesQuery struct {
	Cursor *string `query:"cursor" description:"A next_cursor from the previous page, with the same order and seed."`
	Limit  *int    `query:"limit" minimum:"1" maximum:"100" description:"Page size, 24 when absent."`
	Order  *string `query:"order" enum:"new,mix,top" description:"new: newest featured first (the default). mix: a shuffle that leans to recent memes, fixed by seed. top: the most liked in the last 7 days, then newest; the first page fixes the time the likes are counted to."`
	Seed   *int64  `query:"seed" description:"Shuffle key for order=mix; the same seed gives the same order. Required with mix."`
}

type listMyMemesQuery struct {
	Cursor *string `query:"cursor" description:"A next_cursor from the previous page."`
	Limit  *int    `query:"limit" minimum:"1" maximum:"100" description:"Page size, 24 when absent."`
}

type memePath struct {
	ID string `path:"id" pattern:"^[A-Za-z0-9_-]{8}$" description:"Short public ID."`
}

// memeImageQuery adds the width to the version of imageQuery.
type memeImageQuery struct {
	V   *string `query:"v" description:"Content version from the image URL; a version that is not the current one answers 404."`
	W   *int    `query:"w" description:"480, 960 or 1200: a JPEG scaled to this width, never upscaled. Without it the PNG."`
	Exp *string `query:"exp" description:"A board meme's image only: the expiry, in Unix seconds, from the signed URL in the meme."`
	Sig *string `query:"sig" description:"A board meme's image only: the signature from the signed URL in the meme. A link meme's image ignores exp and sig."`
}

func pageParams(limit *int, cursor *string) (int, string) {
	n := defaultPageSize
	if limit != nil {
		n = min(max(*limit, 1), maxPageSize)
	}
	c := ""
	if cursor != nil {
		c = *cursor
	}
	return n, c
}

func (h *handlers) listMemes(ctx context.Context, q listMemesQuery) (MemeList, error) {
	limit, cursor := pageParams(q.Limit, q.Cursor)
	viewer := viewerID(ctx)
	var page memes.Page
	var err error
	switch {
	case q.Order == nil || *q.Order == "new":
		page, err = h.memes.List(ctx, viewer, cursor, limit)
	case *q.Order == "mix":
		if q.Seed == nil {
			return MemeList{}, problem.BadRequest("order=mix needs a seed.")
		}
		page, err = h.memes.ListMix(ctx, viewer, *q.Seed, cursor, limit)
	case *q.Order == "top":
		page, err = h.memes.ListTop(ctx, viewer, cursor, limit)
	default:
		return MemeList{}, problem.BadRequest("order is new, mix or top.")
	}
	if errors.Is(err, memes.ErrBadCursor) {
		return MemeList{}, problem.BadRequest("The cursor is not one this API issued.")
	}
	if err != nil {
		return MemeList{}, err
	}
	out := MemeList{Items: make([]MemeView, 0, len(page.Items))}
	for _, m := range page.Items {
		out.Items = append(out.Items, h.memeView(m, viewer, m.Board != nil))
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

// viewerID is the signed-in user of the request, nil when anonymous.
func viewerID(ctx context.Context) *uuid.UUID {
	if p, ok := auth.FromContext(ctx); ok {
		return &p.UserID
	}
	return nil
}

func (h *handlers) getMeme(ctx context.Context, p memePath) (MemeDetail, error) {
	viewer := viewerID(ctx)
	d, err := h.memes.GetDetail(ctx, p.ID, viewer)
	if errors.Is(err, memes.ErrNotFound) {
		return MemeDetail{}, problem.NotFound()
	}
	if err != nil {
		return MemeDetail{}, err
	}
	return h.memeDetail(d, viewer), nil
}

func (h *handlers) listMyMemes(ctx context.Context, q listMyMemesQuery) (MyMemeList, error) {
	p, err := auth.RequireUser(ctx)
	if err != nil {
		return MyMemeList{}, err
	}
	limit, cursor := pageParams(q.Limit, q.Cursor)
	page, err := h.memes.ListMine(ctx, p.UserID, cursor, limit)
	if errors.Is(err, memes.ErrBadCursor) {
		return MyMemeList{}, problem.BadRequest("The cursor is not one this API issued.")
	}
	if err != nil {
		return MyMemeList{}, err
	}
	out := MyMemeList{Items: make([]MyMemeItem, 0, len(page.Items))}
	for _, d := range page.Items {
		if d.Restricted {
			out.Items = append(out.Items, MyMemeItem{restricted: &RestrictedMeme{
				ID: d.ShortID, Status: d.Status, CreatedAt: d.CreatedAt, Board: boardRef(d.Board), Restricted: true,
			}})
			continue
		}
		md := h.memeDetail(d, &p.UserID)
		out.Items = append(out.Items, MyMemeItem{detail: &md})
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

func (h *handlers) deleteMeme(ctx context.Context, p memePath) (apispec.NoContent, error) {
	// A suspended user may delete, as they may delete the account.
	user, err := auth.RequireUser(ctx)
	if err != nil {
		return apispec.NoContent{}, err
	}
	imageKey, inBoard, err := h.memes.DeleteInLane(ctx, p.ID, user.UserID)
	if errors.Is(err, memes.ErrNotFound) {
		return apispec.NoContent{}, problem.NotFound()
	}
	if err != nil {
		return apispec.NoContent{}, err
	}
	if imageKey != "" {
		h.deleteImages(ctx, imageKey)
		if !inBoard { // a board meme is never cached publicly
			h.purge(ctx, memes.Affected{ShortID: p.ID, ImageKey: imageKey})
		}
	}
	return apispec.NoContent{}, nil
}

// imageCache lets a CDN or browser keep a link meme's image for an hour: a
// meme hidden or deleted stops showing within that time. The URL's version (v)
// does not make it immutable, since the meme's standing can change under it.
const imageCache = "public, max-age=3600"

// privateImage is for a board meme's image, and for every refusal, so that no
// cache replays one viewer's answer to another.
const privateImage = "private, no-store"

// getMemeImage serves the stored render, or a JPEG of it at a given width.
// A published meme of the link lane is public. Any other meme's image (a board
// meme's, or a hidden or removed meme's, which only its author and the
// moderators read) needs the signed expiry its meme's URL carries, which
// stands for the right of whoever fetched the meme to read it. A versioned
// request must name the current version. Anything wrong with the signature is
// the same 404 as no meme, so a refusal does not show the meme exists. Every one
// of those checks runs before a conditional request can be answered 304.
func (h *handlers) getMemeImage(ctx context.Context, p memePath, q memeImageQuery) (apispec.Blob, error) {
	m, access, err := h.memes.GetForImage(ctx, p.ID)
	if errors.Is(err, memes.ErrNotFound) || (err == nil && access == memes.ImageNone) {
		return apispec.Blob{}, problem.NotFound()
	}
	if err != nil {
		return apispec.Blob{}, err
	}
	version := keyVersion(m.ImageKey)
	if q.V != nil && *q.V != version {
		return apispec.Blob{}, problem.NotFound()
	}
	cache := imageCache
	if access == memes.ImageSigned {
		exp, err := strconv.ParseInt(deref(q.Exp), 10, 64)
		if err != nil || q.Sig == nil || !h.signer.valid(m.ShortID, version, exp, *q.Sig) {
			return apispec.Blob{}, problem.NotFound()
		}
		cache = privateImage
	}
	// A CDN keys its cache on the raw query string. The public lifetime goes
	// only to the forms the API emits, which the purge names; any other
	// spelling (another order, an extra parameter) is served uncached, so a
	// URL nobody can purge is never kept.
	if cache == imageCache && rawQueryOf(ctx) != canonicalImageQuery(q.V, q.W) {
		cache = privateImage
	}
	key := m.ImageKey
	if q.W != nil {
		if !validWidth(*q.W) {
			return apispec.Blob{}, problem.BadRequest("w is 480, 960 or 1200.")
		}
		key = widthKey(m.ImageKey, *q.W)
	}
	obj, err := h.objects.Get(ctx, key)
	generated := false
	if errors.Is(err, storage.ErrNotFound) && q.W != nil {
		if err = h.makeWidth(ctx, p.ID, m.ImageKey, *q.W); err == nil {
			generated = true
			obj, err = h.objects.Get(ctx, key)
		}
	}
	if errors.Is(err, memes.ErrNotFound) {
		return apispec.Blob{}, problem.NotFound()
	}
	if err != nil {
		return apispec.Blob{}, fmt.Errorf("meme %s: %w", p.ID, err)
	}
	if generated && !h.stillServable(ctx, p.ID, access) {
		// Making the width took long enough for a takedown, and its purge, to
		// come in between: answering now, with the public lifetime, would fill
		// the cache the purge just emptied.
		_ = obj.Body.Close()
		return apispec.Blob{}, problem.NotFound()
	}
	return apispec.Blob{ContentType: obj.ContentType, Size: obj.Size, ETag: obj.ETag, CacheControl: cache, Body: obj.Body}, nil
}

// memeView is m as the link lane shows it. A board meme's image URL is signed
// (h.memeView).
// canonicalImageQuery is the query string of an image URL as the API writes it:
// the version, then the width, each only when given.
// stillServable rechecks a meme's image access, after work that took time: the
// access the request was given must still hold.
func (h *handlers) stillServable(ctx context.Context, shortID string, was memes.ImageAccess) bool {
	_, now, err := h.memes.GetForImage(ctx, shortID)
	if err != nil {
		return false
	}
	if was == memes.ImagePublic {
		return now == memes.ImagePublic
	}
	return now != memes.ImageNone
}

func canonicalImageQuery(v *string, w *int) string {
	var parts []string
	if v != nil {
		parts = append(parts, "v="+*v)
	}
	if w != nil {
		parts = append(parts, "w="+strconv.Itoa(*w))
	}
	return strings.Join(parts, "&")
}

func memeView(m memes.Meme) MemeView {
	return MemeView{
		ID:     m.ShortID,
		Image:  "/api/v1/memes/" + m.ShortID + "/image?v=" + keyVersion(m.ImageKey),
		Width:  m.Width,
		Height: m.Height,
		Likes:  m.Likes,
		Liked:  m.Liked,
		Source: MemeSourceRef{
			ID: m.Source.ShortID, Title: m.Source.Title, Artist: m.Source.Artist,
			CircaYear: m.Source.CircaYear, SourceURL: m.Source.SourceURL,
		},
	}
}

// memeView is m with its image URL signed when signed is set: for a meme whose
// image is not public, which is only ever shown to a reader who may see it.
func (h *handlers) memeView(m memes.Meme, viewer *uuid.UUID, signed bool) MemeView {
	v := memeView(m)
	v.Mine = viewer != nil && m.AuthorID != nil && *viewer == *m.AuthorID
	if signed {
		v.Image = "/api/v1/memes/" + m.ShortID + "/image?" + h.signer.query(m.ShortID, keyVersion(m.ImageKey))
	}
	return v
}

func moderationView(m *memes.Moderation) *MemeModeration {
	if m == nil {
		return nil
	}
	out := &MemeModeration{ActionID: m.ActionID.String(), Action: m.Action, Reason: m.Reason, At: m.At, CanAppeal: m.CanAppeal}
	if m.Appeal != nil {
		out.Appeal = &MemeAppeal{Status: m.Appeal.Status, DecisionReason: m.Appeal.DecisionReason, CreatedAt: m.Appeal.CreatedAt}
	}
	return out
}

func submissionView(s *memes.Submission) *MemeSubmission {
	if s == nil {
		return nil
	}
	return &MemeSubmission{Status: s.Status, Reason: s.Reason, CreatedAt: s.CreatedAt}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func boardRef(b *memes.BoardRef) *MemeBoard {
	if b == nil {
		return nil
	}
	return &MemeBoard{ID: b.ShortID, Name: b.Name}
}

// memeDetail is d as viewer sees it. The reason a meme is hidden is for its
// author only.
func (h *handlers) memeDetail(d memes.Detail, viewer *uuid.UUID) MemeDetail {
	mine := viewer != nil && d.AuthorID != nil && *viewer == *d.AuthorID
	out := MemeDetail{
		// A board meme, and any meme not public (hidden, removed, its panel
		// withdrawn), is read by its author, its board or a moderator: its image
		// URL is signed.
		MemeView:       h.memeView(d.Meme, viewer, d.Board != nil || d.Status != memes.StatusPublished),
		Content:        contentView(d.Content),
		Author:         MemeAuthor{Handle: d.AuthorHandle},
		ParentID:       d.ParentShortID,
		Board:          boardRef(d.Board),
		Submission:     submissionView(d.Submission),
		Moderation:     moderationView(d.Moderation),
		Featured:       d.FeaturedAt != nil,
		Status:         d.Status,
		Available:      d.Available,
		ImageAvailable: d.ImageAvailable,
		CreatedAt:      d.CreatedAt,
	}
	if mine {
		out.HiddenReason = d.HiddenReason
	}
	return out
}

func contentView(c memes.Content) MemeContent {
	out := MemeContent{Version: c.Version, Areas: make([]MemeAreaText, 0, len(c.Areas)), Added: make([]AddedBubble, 0, len(c.Added))}
	for _, a := range c.Areas {
		out.Areas = append(out.Areas, MemeAreaText{AreaID: a.AreaID.String(), Text: a.Text})
	}
	for _, a := range c.Added {
		b := AddedBubble{Kind: a.Kind, Box: a.Box[:], Style: a.Style, Text: a.Text}
		if a.Tail != nil {
			b.Tail = a.Tail[:]
		}
		out.Added = append(out.Added, b)
	}
	return out
}
