package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jarrodb/yoububl/api/internal/auth"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/problem"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/sources"
)

const (
	// maxText is the most characters one bubble's text may hold.
	maxText = 2000
	// DefaultRenderBudget is how many saves render at once in one process.
	DefaultRenderBudget = 2
	// busyRetryAfter is the Retry-After, in seconds, of a save refused for
	// want of render budget.
	busyRetryAfter = 2
	// preparedPanels is how many cleared panels one process keeps. Each holds
	// the panel twice as RGBA, so the cache is a few tens of megabytes.
	preparedPanels = 6
)

// CreateMemeRequest is a meme to save.
type CreateMemeRequest struct {
	SourceID       string      `json:"source_id" required:"true" pattern:"^[A-Za-z0-9_-]{8}$" description:"The panel's short ID."`
	Content        MemeContent `json:"content" required:"true"`
	ParentID       *string     `json:"parent_id,omitempty" pattern:"^[A-Za-z0-9_-]{8}$" description:"The meme this one remixes, which the caller may view."`
	BoardID        *string     `json:"board_id,omitempty" pattern:"^[A-Za-z0-9_-]{8}$" description:"The board to save to, which the caller belongs to; absent for the link lane. A remix of a board meme goes to that board."`
	IdempotencyKey string      `json:"idempotency_key" required:"true" format:"uuid" description:"Made by the client for each draft; saving it again returns the meme it made the first time."`
}

// saveLimits holds the process-local limits on saving. Both are per replica:
// each API pod counts its own, so a user's saves across pods can run in
// parallel up to the pod count, and the quota (counted in the database) is
// what holds across all of them.
type saveLimits struct {
	mu       sync.Mutex
	inFlight map[uuid.UUID]struct{}
	// budget holds one token for each render allowed at once.
	budget chan struct{}
}

func newSaveLimits(renders int) *saveLimits {
	if renders <= 0 {
		renders = DefaultRenderBudget
	}
	return &saveLimits{inFlight: map[uuid.UUID]struct{}{}, budget: make(chan struct{}, renders)}
}

// begin claims the user's one save slot and a render slot. It returns the
// problem to answer with when either is taken, and otherwise a release.
func (l *saveLimits) begin(user uuid.UUID) (release func(), refusal *problem.Problem) {
	l.mu.Lock()
	if _, busy := l.inFlight[user]; busy {
		l.mu.Unlock()
		return nil, problem.TooManyRequests("save_in_flight", "A save is already running for this account. Wait for it to finish.")
	}
	l.inFlight[user] = struct{}{}
	l.mu.Unlock()

	free := func() {
		l.mu.Lock()
		delete(l.inFlight, user)
		l.mu.Unlock()
	}
	select {
	case l.budget <- struct{}{}:
	default:
		free()
		return nil, problem.Unavailable("busy", "The server is lettering other memes. Try again in a moment.").
			WithHeader("Retry-After", strconv.Itoa(busyRetryAfter))
	}
	return func() {
		<-l.budget
		free()
	}, nil
}

// preparedPanel is one cleared panel. Compose is not safe for concurrent use
// on a Prepared (its typeface keeps caches), so uses take mu.
type preparedPanel struct {
	once sync.Once
	prep *render.Prepared
	err  error
	mu   sync.Mutex
}

// preparedCache keeps cleared panels by source, renderer version and image
// and area fingerprint, so the next save on the same panel skips decoding and
// clearing it.
type preparedCache struct {
	lru *lru.Cache[string, *preparedPanel]
}

func newPreparedCache() *preparedCache {
	c, err := lru.New[string, *preparedPanel](preparedPanels)
	if err != nil { // only for a size below 1
		panic(err)
	}
	return &preparedCache{lru: c}
}

// compose renders texts and added over the source's panel, preparing the
// panel with load when no process-local copy is cached.
func (c *preparedCache) compose(key string, load func() (*render.Prepared, error), texts []string, added []render.Added) (*render.Result, error) {
	pp, ok := c.lru.Get(key)
	if !ok {
		fresh := &preparedPanel{}
		if prev, loaded, _ := c.lru.PeekOrAdd(key, fresh); loaded {
			pp = prev
		} else {
			pp = fresh
		}
	}
	pp.once.Do(func() { pp.prep, pp.err = load() })
	if pp.err != nil {
		// Leave no failed entry behind, and no one else's fresh one removed.
		if cur, ok := c.lru.Peek(key); ok && cur == pp {
			c.lru.Remove(key)
		}
		return nil, pp.err
	}
	pp.mu.Lock()
	defer pp.mu.Unlock()
	return pp.prep.Compose(texts, added)
}

// fingerprint identifies the panel image and balloons a Prepared was made from.
func fingerprint(src sources.Source, areas []sources.Area) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s", src.ShortID, render.Version, src.Keys.Original)
	for _, a := range areas {
		_, _ = fmt.Fprintf(h, "\x00%s:%v:%v", a.ID, *a.Seed, a.Tolerance)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (h *handlers) createMeme(ctx context.Context, body CreateMemeRequest) (MemeDetail, error) {
	user, err := auth.RequireActive(ctx)
	if err != nil {
		return MemeDetail{}, err
	}
	key, err := uuid.Parse(body.IdempotencyKey)
	if err != nil {
		return MemeDetail{}, problem.BadRequest("idempotency_key is not a UUID.")
	}
	// A retry of a save that went through returns the meme it made, before
	// anything is checked again: its quota may be spent and its panel gone.
	if d, ok, err := h.replayOf(ctx, user.UserID, key); err != nil || ok {
		return d, err
	}

	src, err := h.sources.Get(ctx, body.SourceID) // 1
	if errors.Is(err, sources.ErrNotFound) {
		return MemeDetail{}, problem.NotFound()
	}
	if err != nil {
		return MemeDetail{}, err
	}
	areas := renderable(src.Areas)
	content, texts, refusal := checkContent(body.Content, areas, src.Width, src.Height) // 2 to 6
	if refusal != nil {
		return MemeDetail{}, refusal
	}
	var parentID *uuid.UUID // 7
	var parentBoard *memes.BoardRef
	if body.ParentID != nil {
		parent, err := h.memes.GetDetail(ctx, *body.ParentID, &user.UserID)
		if errors.Is(err, memes.ErrNotFound) {
			return MemeDetail{}, problem.Unprocessable("bad_parent", "The meme to remix does not exist or you may not view it.")
		}
		if err != nil {
			return MemeDetail{}, err
		}
		parentID = &parent.ID
		parentBoard = parent.Board
	}
	var boardID *uuid.UUID // 7a
	if body.BoardID != nil {
		b, err := h.boards.GetBoard(ctx, user.UserID, *body.BoardID)
		if errors.Is(err, memes.ErrNotFound) {
			return MemeDetail{}, badBoard()
		}
		if err != nil {
			return MemeDetail{}, err
		}
		boardID = &b.ID
	}
	if parentBoard != nil && (body.BoardID == nil || *body.BoardID != parentBoard.ShortID) { // 7b
		return MemeDetail{}, parentBoardProblem()
	}
	// Counted again in Create's transaction, which is what holds under
	// concurrent saves; this early refusal spares a render.
	used, err := h.memes.RecentSaves(ctx, user.UserID) // 8
	if err != nil {
		return MemeDetail{}, err
	}
	if used >= memes.SaveQuota {
		// A save with this key may have landed since the first look, and the
		// quota it spent is why this one is refused.
		if d, ok, err := h.replayOf(ctx, user.UserID, key); err != nil || ok {
			return d, err
		}
		return MemeDetail{}, quotaProblem()
	}
	release, refusal := h.saves.begin(user.UserID) // 9
	if refusal != nil {
		return MemeDetail{}, refusal
	}
	defer release()

	imageKey, w, hgt, refusal, err := h.renderAndStore(ctx, user.UserID, src, areas, content, texts) // 10
	if err != nil {
		return MemeDetail{}, err
	}
	if refusal != nil {
		return MemeDetail{}, refusal
	}
	d, created, err := h.memes.Create(ctx, memes.NewMeme{
		AuthorID: user.UserID, SourceID: src.ID, ParentID: parentID, BoardID: boardID, Content: content,
		IdempotencyKey: key, RenderVersion: render.Version, ImageKey: imageKey, Width: w, Height: hgt,
	})
	switch {
	case errors.Is(err, memes.ErrCommitted):
		// A meme is saved, and only reading it back failed. If this request
		// made it, it names the object, which stays whatever kind of error
		// it was. If a concurrent save with the same key made it, its meme
		// has an image of its own and this one is no one's.
		if !created {
			h.deleteImages(ctx, imageKey)
		}
		// A board meme whose author left the board meanwhile is saved, and
		// not shown.
		if errors.Is(err, memes.ErrBadBoard) {
			return MemeDetail{}, badBoard()
		}
		return MemeDetail{}, err
	case errors.Is(err, memes.ErrQuota):
		h.deleteImages(ctx, imageKey) // no meme was made: the render is no one's
		return MemeDetail{}, quotaProblem()
	case errors.Is(err, memes.ErrBadBoard):
		h.deleteImages(ctx, imageKey)
		return MemeDetail{}, badBoard()
	case errors.Is(err, memes.ErrBadParent):
		h.deleteImages(ctx, imageKey)
		return MemeDetail{}, problem.Unprocessable("bad_parent", "The meme to remix does not exist or you may not view it.")
	case errors.Is(err, memes.ErrParentBoard):
		h.deleteImages(ctx, imageKey)
		return MemeDetail{}, parentBoardProblem()
	case errors.Is(err, memes.ErrAuthorGone):
		h.deleteImages(ctx, imageKey)
		return MemeDetail{}, problem.Unauthorized()
	case err != nil:
		// A *PgError is the database refusing the statement: the transaction
		// rolled back and the render is no one's. Any other error (a lost
		// connection, a commit that may have landed) leaves the outcome
		// unknown, so the object stays.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			h.deleteImages(ctx, imageKey)
		}
		return MemeDetail{}, err
	}
	if !created {
		// A concurrent save with this key won; its meme has its own image.
		h.deleteImages(ctx, imageKey)
	}
	out := h.memeDetail(d, &user.UserID)
	out.replay = !created
	return out, nil
}

// replayOf is the meme the user saved under key, marked as a replay; false
// when there is none.
func (h *handlers) replayOf(ctx context.Context, user, key uuid.UUID) (MemeDetail, bool, error) {
	prior, err := h.memes.GetByIdempotencyKey(ctx, user, key)
	if errors.Is(err, memes.ErrNotFound) {
		return MemeDetail{}, false, nil
	}
	if errors.Is(err, memes.ErrBadBoard) {
		// The earlier save exists, in a board the caller has left.
		return MemeDetail{}, false, badBoard()
	}
	if err != nil {
		return MemeDetail{}, false, err
	}
	d := h.memeDetail(prior, &user)
	d.replay = true
	return d, true, nil
}

func badBoard() *problem.Problem {
	return problem.Unprocessable("bad_board", "You do not belong to that board.")
}

func parentBoardProblem() *problem.Problem {
	return problem.Unprocessable("parent_board", "A remix of a board meme is saved to the same board.")
}

func quotaProblem() *problem.Problem {
	return problem.TooManyRequests("save_quota", fmt.Sprintf("You can save %d memes in 24 hours.", memes.SaveQuota))
}

// renderable is the balloons the renderer can set text into: those with a
// seed, in reading order.
func renderable(areas []sources.Area) []sources.Area {
	out := make([]sources.Area, 0, len(areas))
	for _, a := range areas {
		if a.Seed != nil {
			out = append(out, a)
		}
	}
	return out
}

// checkContent applies steps 2 to 6 of the save validation. It returns the
// content in its stored form (areas in the panel's order), the area texts in
// that order, or the problem to answer with.
func checkContent(c MemeContent, areas []sources.Area, w, h int) (memes.Content, []string, *problem.Problem) {
	if c.Version != 1 && c.Version != 2 {
		return memes.Content{}, nil, problem.Unprocessable("bad_version", "content.version is 1 or 2.")
	}
	byID := make(map[uuid.UUID]string, len(c.Areas))
	for _, a := range c.Areas {
		id, err := uuid.Parse(a.AreaID)
		if err != nil {
			return memes.Content{}, nil, problem.Unprocessable("bad_areas", "An area_id is not a UUID.")
		}
		if _, dup := byID[id]; dup {
			return memes.Content{}, nil, problem.Unprocessable("bad_areas", "An area appears twice.")
		}
		byID[id] = a.Text
	}
	if len(byID) != len(areas) {
		return memes.Content{}, nil, problem.Unprocessable("bad_areas", fmt.Sprintf("The panel has %d balloons and the content has %d.", len(areas), len(byID)))
	}
	out := memes.Content{Version: c.Version}
	texts := make([]string, len(areas))
	for i, a := range areas {
		text, ok := byID[a.ID]
		if !ok {
			return memes.Content{}, nil, problem.Unprocessable("bad_areas", "The areas are not the panel's balloons.")
		}
		texts[i] = text
		out.Areas = append(out.Areas, memes.AreaText{AreaID: a.ID, Text: text})
	}
	all := make([]string, 0, len(c.Areas)+len(c.Added))
	for _, a := range c.Areas {
		all = append(all, a.Text)
	}
	for _, a := range c.Added {
		all = append(all, a.Text)
	}
	for _, t := range all {
		if utf8.RuneCountInString(t) > maxText {
			return memes.Content{}, nil, problem.Unprocessable("text_too_long", fmt.Sprintf("A text is at most %d characters.", maxText))
		}
		// PostgreSQL stores no NUL in jsonb.
		if strings.ContainsRune(t, 0) {
			return memes.Content{}, nil, problem.Unprocessable("bad_text", "A text contains a null character. Remove it and save again.")
		}
	}
	added, err := addedBubbles(c.Added)
	if err == nil && c.Version == 1 && len(added) > 0 {
		err = errors.New("content version 1 has no added bubbles")
	}
	if err == nil {
		err = render.ValidateAdded(added, w, h)
	}
	if err != nil {
		return memes.Content{}, nil, problem.Unprocessable("bad_added", "The added bubbles are not valid: "+err.Error()+".")
	}
	out.Added = added
	blank := true
	for _, t := range texts {
		blank = blank && strings.TrimSpace(t) == ""
	}
	if blank && len(added) == 0 {
		return memes.Content{}, nil, problem.Unprocessable("empty", "Type something into at least one bubble.")
	}
	return out, texts, nil
}

func addedBubbles(in []AddedBubble) ([]render.Added, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]render.Added, len(in))
	for i, b := range in {
		if len(b.Box) != 4 || (b.Tail != nil && len(b.Tail) != 2) {
			return nil, fmt.Errorf("added %d: a box has 4 numbers and a tail 2", i)
		}
		a := render.Added{Kind: b.Kind, Box: [4]float64(b.Box), Style: b.Style, Text: b.Text}
		if b.Tail != nil {
			t := [2]float64(b.Tail)
			a.Tail = &t
		}
		out[i] = a
	}
	return out, nil
}

// renderAndStore letters the meme with the server's renderer and stores the
// PNG under a key made from the author, a nonce, the content and the renderer
// version. The nonce is new for every render, so every render has an object
// of its own: a retry after the meme was deleted cannot write over, or be
// deleted by the cleanup of, an earlier one. A bubble whose text does not fit
// is refused (step 10); nothing is stored then.
func (h *handlers) renderAndStore(ctx context.Context, author uuid.UUID, src sources.Source, areas []sources.Area,
	content memes.Content, texts []string,
) (imageKey string, width, height int, refusal *problem.Problem, err error) {
	load := func() (*render.Prepared, error) {
		obj, err := h.objects.Get(ctx, src.Keys.Original)
		if err != nil {
			return nil, fmt.Errorf("source %s image: %w", src.ShortID, err)
		}
		img, decErr := png.Decode(obj.Body)
		_ = obj.Body.Close()
		if decErr != nil {
			return nil, fmt.Errorf("source %s image: %w", src.ShortID, decErr)
		}
		spec := render.Spec{SourceID: src.ShortID}
		for _, a := range areas {
			spec.Areas = append(spec.Areas, render.Area{Seed: *a.Seed, Tolerance: a.Tolerance})
		}
		return render.Prepare(img, spec)
	}
	res, err := h.prepared.compose(fingerprint(src, areas), load, texts, content.Added)
	if err != nil {
		return "", 0, 0, nil, fmt.Errorf("render meme: %w", err)
	}
	for i, a := range res.Areas {
		// The areas are the panel's balloons, then the added bubbles.
		text := ""
		if i < len(texts) {
			text = texts[i]
		} else {
			text = content.Added[i-len(texts)].Text
		}
		if a.Leak && strings.TrimSpace(text) != "" {
			return "", 0, 0, problem.Unprocessable("area_unusable", "This balloon cannot take text: its fill ran out of the balloon.").WithArea(i), nil
		}
		if a.Overflow {
			return "", 0, 0, problem.Unprocessable("text_overflow", "The text does not fit its bubble.").WithArea(i), nil
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, res.Rendered); err != nil {
		return "", 0, 0, nil, fmt.Errorf("encode meme: %w", err)
	}
	stored, err := json.Marshal(content)
	if err != nil {
		return "", 0, 0, nil, err
	}
	sum := sha256.Sum256(append([]byte(uuid.NewString()+"\x00"+src.ShortID+"\x00"+src.Keys.Original+"\x00"), stored...))
	imageKey = "renders/memes/" + author.String() + "/" + hex.EncodeToString(sum[:8]) + "-" + render.Version + ".png"
	// The object is stored before the row. A save that then fails leaves an
	// object no meme names; createMeme removes it when it can.
	if err := h.objects.Put(ctx, imageKey, "image/png", bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil {
		return "", 0, 0, nil, err
	}
	b := res.Rendered.Bounds()
	return imageKey, b.Dx(), b.Dy(), nil, nil
}
