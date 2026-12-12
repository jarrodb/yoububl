package memes_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/users"
)

// person is a user with a handle.
type person struct {
	users.User
	handle string
}

func (e *env) person(ctx context.Context, t *testing.T) person {
	t.Helper()
	u, err := e.users.Resolve(ctx, "https://auth.test/", fmt.Sprintf("sub-%d", e.n.Add(1)), "user")
	require.NoError(t, err)
	handle := fmt.Sprintf("user_%d", e.n.Load())
	u, err = e.users.SetHandle(ctx, u.ID, handle)
	require.NoError(t, err)
	return person{User: u, handle: handle}
}

// board makes a board owned by owner and returns it with an open invite.
func (e *env) board(ctx context.Context, t *testing.T, repo *memes.Repo, owner person) memes.Board {
	t.Helper()
	b, err := repo.CreateBoard(ctx, owner.ID, "Board of "+owner.handle)
	require.NoError(t, err)
	return b
}

func (e *env) join(ctx context.Context, t *testing.T, repo *memes.Repo, b memes.Board, owner, joiner person) {
	t.Helper()
	inv, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
	require.NoError(t, err)
	_, err = repo.JoinInvite(ctx, joiner.ID, inv.Token)
	require.NoError(t, err)
}

// boardMeme saves a meme of author to the board.
func (e *env) boardMeme(t *testing.T, repo *memes.Repo, b memes.Board, author person) memes.Detail {
	t.Helper()
	n := e.meme(author.ID)
	n.BoardID = &b.ID
	d, _, err := repo.Create(t.Context(), n)
	require.NoError(t, err)
	return d
}

// waitBlocked waits until a statement is waiting on a lock another
// transaction holds.
func (e *env) waitBlocked(ctx context.Context, t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		require.NoError(t, e.pool.QueryRow(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n))
		return n > 0
	}, 10*time.Second, 5*time.Millisecond, "a statement waits on a lock")
}

func TestCreateBoard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner := e.person(ctx, t)

	tests := []struct {
		name     string
		in       string
		wantName string
		wantErr  error
	}{
		{name: "plain", in: "Mutt fans", wantName: "Mutt fans"},
		{name: "trimmed", in: "  Jeff fans \n", wantName: "Jeff fans"},
		{name: "sixty characters", in: strings.Repeat("é", 60), wantName: strings.Repeat("é", 60)},
		{name: "empty", in: "", wantErr: memes.ErrBadName},
		{name: "blank", in: " \t ", wantErr: memes.ErrBadName},
		{name: "sixty one", in: strings.Repeat("a", 61), wantErr: memes.ErrBadName},
		{name: "control character", in: "bad\x07name", wantErr: memes.ErrBadName},
		{name: "newline inside", in: "two\nlines", wantErr: memes.ErrBadName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := repo.CreateBoard(ctx, owner.ID, tt.in)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantName, b.Name)
			assert.Regexp(t, `^[A-Za-z0-9_-]{8}$`, b.ShortID)
			assert.Equal(t, memes.RoleOwner, b.Role)
			assert.Equal(t, 1, b.MemberCount)
			require.NotNil(t, b.OwnerHandle)
			assert.Equal(t, owner.handle, *b.OwnerHandle)
		})
	}

	t.Run("the owner is a member row", func(t *testing.T) {
		b, err := repo.CreateBoard(ctx, owner.ID, "rows")
		require.NoError(t, err)
		var role string
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT role FROM board_members WHERE board_id = $1 AND user_id = $2`, b.ID, owner.ID).Scan(&role))
		assert.Equal(t, "owner", role)
	})
}

func TestBoardLimitHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner := e.person(ctx, t)

	var made, refused atomic.Int32
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			_, err := repo.CreateBoard(ctx, owner.ID, fmt.Sprintf("board %d", i))
			switch {
			case err == nil:
				made.Add(1)
			case assert.ErrorIs(t, err, memes.ErrBoardLimit):
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(memes.MaxBoards), made.Load())
	assert.Equal(t, int32(30-memes.MaxBoards), refused.Load())

	other := e.person(ctx, t)
	_, err := repo.CreateBoard(ctx, other.ID, "mine")
	require.NoError(t, err, "the limit is per owner")
}

func TestBoardListAndGet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member, stranger := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)

	first := e.board(ctx, t, repo, owner)
	second := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, first, owner, member)

	got, err := repo.GetBoard(ctx, member.ID, first.ShortID)
	require.NoError(t, err)
	assert.Equal(t, memes.RoleMember, got.Role)
	assert.Equal(t, 2, got.MemberCount)
	_, err = repo.GetBoard(ctx, stranger.ID, first.ShortID)
	require.ErrorIs(t, err, memes.ErrNotFound, "a board the caller does not belong to is not found")
	_, err = repo.GetBoard(ctx, stranger.ID, "nOsUcH00")
	require.ErrorIs(t, err, memes.ErrNotFound, "whether it exists or not")

	var order []string
	cursor := ""
	for {
		page, err := repo.ListBoards(ctx, owner.ID, cursor, 1)
		require.NoError(t, err)
		for _, b := range page.Items {
			order = append(order, b.ShortID)
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	assert.Equal(t, []string{second.ShortID, first.ShortID}, order, "most recently joined first")
	_, err = repo.ListBoards(ctx, owner.ID, "%%%", 5)
	require.ErrorIs(t, err, memes.ErrBadCursor)

	page, err := repo.ListBoards(ctx, member.ID, "", 5)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, first.ShortID, page.Items[0].ShortID)
}

func TestBoardMemeVisibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, author, member, removed, stranger := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	for _, p := range []person{author, member, removed} {
		e.join(ctx, t, repo, b, owner, p)
	}
	m := e.boardMeme(t, repo, b, author)
	require.NotNil(t, m.Board)
	assert.Equal(t, b.ShortID, m.Board.ShortID)
	assert.Equal(t, b.Name, m.Board.Name)
	require.NoError(t, repo.RemoveMember(ctx, owner.ID, b.ShortID, removed.handle))

	// A hidden board meme: its author sees it while still a member.
	hidden := e.boardMeme(t, repo, b, author)
	e.exec(t, `UPDATE memes SET status = 'hidden', hidden_reason = 'reports' WHERE id = $1`, hidden.ID)

	tests := []struct {
		name    string
		viewer  *uuid.UUID
		meme    string
		visible bool
	}{
		{name: "member", viewer: &member.ID, meme: m.ShortID, visible: true},
		{name: "author", viewer: &author.ID, meme: m.ShortID, visible: true},
		{name: "owner", viewer: &owner.ID, meme: m.ShortID, visible: true},
		{name: "removed member", viewer: &removed.ID, meme: m.ShortID},
		{name: "non-member", viewer: &stranger.ID, meme: m.ShortID},
		{name: "signed out", viewer: nil, meme: m.ShortID},
		{name: "author sees their hidden meme", viewer: &author.ID, meme: hidden.ShortID, visible: true},
		{name: "member does not see a hidden meme", viewer: &member.ID, meme: hidden.ShortID},
		{name: "owner does not see a hidden meme", viewer: &owner.ID, meme: hidden.ShortID},
	}
	for _, tt := range tests {
		t.Run("GetDetail "+tt.name, func(t *testing.T) {
			d, err := repo.GetDetail(ctx, tt.meme, tt.viewer)
			if tt.visible {
				require.NoError(t, err)
				assert.Equal(t, b.ShortID, d.Board.ShortID)
				return
			}
			require.ErrorIs(t, err, memes.ErrNotFound)
		})
	}

	t.Run("the board list shows published memes and the caller's own hidden ones", func(t *testing.T) {
		ids := func(viewer uuid.UUID) []string {
			page, err := repo.ListBoardMemes(ctx, viewer, b.ShortID, "", 10)
			require.NoError(t, err)
			var out []string
			for _, d := range page.Items {
				out = append(out, d.ShortID)
			}
			return out
		}
		assert.Equal(t, []string{hidden.ShortID, m.ShortID}, ids(author.ID))
		assert.Equal(t, []string{m.ShortID}, ids(member.ID))
		_, err := repo.ListBoardMemes(ctx, removed.ID, b.ShortID, "", 10)
		require.ErrorIs(t, err, memes.ErrNotFound)
		_, err = repo.ListBoardMemes(ctx, stranger.ID, b.ShortID, "", 10)
		require.ErrorIs(t, err, memes.ErrNotFound)
		_, err = repo.ListBoardMemes(ctx, member.ID, b.ShortID, "%%%", 10)
		require.ErrorIs(t, err, memes.ErrBadCursor)
	})

	t.Run("Funnies never lists a board meme", func(t *testing.T) {
		page, err := repo.List(ctx, nil, "", 10)
		require.NoError(t, err)
		assert.Empty(t, page.Items)
		mix, err := repo.ListMix(ctx, nil, 1, "", 10)
		require.NoError(t, err)
		assert.Empty(t, mix.Items)
		_, err = e.pool.Exec(ctx, `UPDATE memes SET featured_at = now() WHERE id = $1`, m.ID)
		require.Error(t, err, "the database refuses a featured board meme")
	})

	t.Run("a report needs membership", func(t *testing.T) {
		repo := memes.New(e.pool).WithClock(afterAccountAge)
		for name, p := range map[string]person{"removed": removed, "stranger": stranger} {
			err := repo.AddReport(ctx, memes.Report{MemeShortID: m.ShortID, ReporterID: p.ID, Reason: "spam"})
			require.ErrorIs(t, err, memes.ErrNotFound, name)
		}
		require.NoError(t, repo.AddReport(ctx, memes.Report{MemeShortID: m.ShortID, ReporterID: member.ID, Reason: "spam"}))
	})

	t.Run("a remix needs the parent to be visible", func(t *testing.T) {
		for name, p := range map[string]person{"removed": removed, "stranger": stranger} {
			n := e.meme(p.ID)
			n.ParentID = &m.ID
			_, _, err := repo.Create(ctx, n)
			require.ErrorIs(t, err, memes.ErrBadParent, name)
		}
	})

	t.Run("a parent a viewer cannot open is not named", func(t *testing.T) {
		// A link meme with a board parent cannot be saved, but the column
		// can hold one; the viewer must not learn the parent's ID.
		child, _, err := repo.Create(ctx, e.meme(member.ID))
		require.NoError(t, err)
		_, err = e.pool.Exec(ctx, `UPDATE memes SET parent_id = $1 WHERE id = $2`, m.ID, child.ID)
		require.NoError(t, err)
		for name, viewer := range map[string]*uuid.UUID{"member": &member.ID, "stranger": &stranger.ID, "signed out": nil} {
			d, err := repo.GetDetail(ctx, child.ShortID, viewer)
			require.NoError(t, err, name)
			if viewer == &member.ID {
				require.NotNil(t, d.ParentShortID)
				continue
			}
			assert.Nil(t, d.ParentShortID, name)
		}
	})
}

func TestRestrictedItemForARemovedAuthor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, author := e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, author)
	n := e.meme(author.ID)
	n.BoardID = &b.ID
	m, _, err := repo.Create(ctx, n)
	require.NoError(t, err)
	link, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	mine := func() map[string]memes.Detail {
		page, err := repo.ListMine(ctx, author.ID, "", 10)
		require.NoError(t, err)
		out := map[string]memes.Detail{}
		for _, d := range page.Items {
			out[d.ShortID] = d
		}
		return out
	}
	items := mine()
	assert.False(t, items[m.ShortID].Restricted)
	assert.Equal(t, "hello", items[m.ShortID].Content.Areas[0].Text)

	require.NoError(t, repo.RemoveMember(ctx, owner.ID, b.ShortID, author.handle))
	items = mine()
	r := items[m.ShortID]
	assert.True(t, r.Restricted, "the author's own board meme is restricted once they are out")
	assert.Equal(t, memes.StatusPublished, r.Status)
	require.NotNil(t, r.Board)
	assert.Equal(t, b.ShortID, r.Board.ShortID)
	assert.Empty(t, r.Content.Areas, "no content")
	assert.Empty(t, r.ImageKey, "no image")
	assert.Zero(t, r.Width)
	assert.Empty(t, r.Source.ShortID, "no source")
	assert.Nil(t, r.ParentShortID)
	assert.Nil(t, r.AuthorHandle)
	assert.False(t, r.CreatedAt.IsZero(), "the creation time stays")
	assert.False(t, items[link.ShortID].Restricted, "link memes are unaffected")

	_, err = repo.GetDetail(ctx, m.ShortID, &author.ID)
	require.ErrorIs(t, err, memes.ErrNotFound, "the author cannot read it any more")
	_, err = repo.Delete(ctx, m.ShortID, author.ID)
	require.NoError(t, err, "but can delete it")
	assert.NotContains(t, mine(), m.ShortID)
}

func TestSaveToABoard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member, stranger := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	a, other := e.board(ctx, t, repo, owner), e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, a, owner, member)
	e.join(ctx, t, repo, other, owner, member)

	save := func(p person, board *memes.Board, parent *memes.Detail) error {
		n := e.meme(p.ID)
		if board != nil {
			n.BoardID = &board.ID
		}
		if parent != nil {
			n.ParentID = &parent.ID
		}
		_, _, err := repo.Create(ctx, n)
		return err
	}
	inBoard := e.boardMeme(t, repo, a, member)
	linkMeme, _, err := repo.Create(ctx, e.meme(owner.ID))
	require.NoError(t, err)

	tests := []struct {
		name   string
		person person
		board  *memes.Board
		parent *memes.Detail
		want   error
	}{
		{name: "a member to their board", person: member, board: &a},
		{name: "a non-member", person: stranger, board: &a, want: memes.ErrBadBoard},
		{name: "a board that is gone", person: member, board: &memes.Board{ID: uuid.New()}, want: memes.ErrBadBoard},
		{name: "a remix of a board meme in the same board", person: member, board: &a, parent: &inBoard},
		{name: "a remix of a board meme in the link lane", person: member, parent: &inBoard, want: memes.ErrParentBoard},
		{name: "a remix of a board meme in another board", person: member, board: &other, parent: &inBoard, want: memes.ErrParentBoard},
		{name: "a remix of a link meme into a board", person: member, board: &a, parent: &linkMeme},
		{name: "a remix of a link meme in the link lane", person: member, parent: &linkMeme},
		{name: "a non-member of the target board", person: stranger, board: &other, parent: &inBoard, want: memes.ErrBadBoard},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := save(tt.person, tt.board, tt.parent)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				return
			}
			require.NoError(t, err)
		})
	}
	t.Run("bad_parent before parent_board", func(t *testing.T) {
		// The stranger belongs to board other (joined), cannot see the
		// parent in board a, and saves to the link lane: the parent is what
		// is wrong first.
		e.join(ctx, t, repo, other, owner, stranger)
		require.ErrorIs(t, save(stranger, nil, &inBoard), memes.ErrBadParent)
	})
}

func TestSaveRacingRemovalAndDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)

	tests := []struct {
		name string
		// win is what the other transaction does while it holds the board.
		win string
	}{
		{name: "member removal", win: `DELETE FROM board_members WHERE board_id = $1 AND role = 'member'`},
		{name: "board deletion", win: `DELETE FROM boards WHERE id = $1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner, member := e.person(ctx, t), e.person(ctx, t)
			b := e.board(ctx, t, repo, owner)
			e.join(ctx, t, repo, b, owner, member)

			tx, err := e.pool.Begin(ctx)
			require.NoError(t, err)
			_, err = tx.Exec(ctx, `SELECT 1 FROM boards WHERE id = $1 FOR UPDATE`, b.ID)
			require.NoError(t, err)

			n := e.meme(member.ID)
			n.BoardID = &b.ID
			done := make(chan error, 1)
			go func() {
				_, _, err := repo.Create(ctx, n)
				done <- err
			}()
			e.waitBlocked(ctx, t)
			_, err = tx.Exec(ctx, tt.win, b.ID)
			require.NoError(t, err)
			require.NoError(t, tx.Commit(ctx))

			require.ErrorIs(t, <-done, memes.ErrBadBoard, "the save that waited finds the board or the member gone")
			var saved int
			require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM memes WHERE idempotency_key = $1`, n.IdempotencyKey).Scan(&saved))
			assert.Zero(t, saved)
			var ledger int
			require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM meme_saves WHERE author_id = $1`, member.ID).Scan(&ledger))
			assert.Zero(t, ledger, "a refused save spends no quota")
		})
	}
}

func TestReportRacingRemoval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool).WithClock(afterAccountAge)
	owner, author, reporter := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, author)
	e.join(ctx, t, repo, b, owner, reporter)
	m := e.boardMeme(t, repo, b, author)

	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM boards WHERE id = $1 FOR UPDATE`, b.ID)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		done <- repo.AddReport(ctx, memes.Report{MemeShortID: m.ShortID, ReporterID: reporter.ID, Reason: "spam"})
	}()
	e.waitBlocked(ctx, t)
	_, err = tx.Exec(ctx, `DELETE FROM board_members WHERE board_id = $1 AND user_id = $2`, b.ID, reporter.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	require.ErrorIs(t, <-done, memes.ErrNotFound, "a report that waited on a removal is a report of a meme the reporter cannot see")
	var n int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports`).Scan(&n))
	assert.Zero(t, n)
}

func TestParentHiddenWhileSaving(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	author, remixer := e.person(ctx, t), e.person(ctx, t)
	parent, _, err := repo.Create(ctx, e.meme(author.ID))
	require.NoError(t, err)

	// A hide that holds the parent's row while the remix waits for it: the
	// parent was visible when the request began.
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM memes WHERE id = $1 FOR UPDATE`, parent.ID)
	require.NoError(t, err)
	n := e.meme(remixer.ID)
	n.ParentID = &parent.ID
	done := make(chan error, 1)
	go func() {
		_, _, err := repo.Create(ctx, n)
		done <- err
	}()
	e.waitBlocked(ctx, t)
	_, err = tx.Exec(ctx, `UPDATE memes SET status = 'hidden' WHERE id = $1`, parent.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	require.ErrorIs(t, <-done, memes.ErrBadParent, "the remix sees the hide that committed first")
}

func TestJoinRacingRevocation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, joiner := e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	inv, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
	require.NoError(t, err)

	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM boards WHERE id = $1 FOR UPDATE`, b.ID)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := repo.JoinInvite(ctx, joiner.ID, inv.Token)
		done <- err
	}()
	e.waitBlocked(ctx, t)
	_, err = tx.Exec(ctx, `UPDATE board_invites SET revoked_at = now() WHERE id = $1`, inv.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	require.ErrorIs(t, <-done, memes.ErrInviteGone, "the join that waited rechecks the invite under the board's lock")
	_, err = repo.GetBoard(ctx, joiner.ID, b.ShortID)
	require.ErrorIs(t, err, memes.ErrNotFound)
}

func TestInviteJoin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	clock := time.Now()
	repo := memes.New(e.pool).WithClock(func() time.Time { return clock })
	owner, joiner, late := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)

	inv, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
	require.NoError(t, err)
	assert.Regexp(t, `^[A-Za-z0-9_-]{22}$`, inv.Token, "16 random bytes, base64url without padding")
	assert.WithinDuration(t, clock.Add(7*24*time.Hour), inv.ExpiresAt, time.Second)

	var stored int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM board_invites WHERE token_hash = $1`, sha256sum(inv.Token)).Scan(&stored))
	assert.Equal(t, 1, stored, "only the SHA-256 of the token is stored")
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM board_invites WHERE encode(token_hash, 'escape') = $1`, inv.Token).Scan(&stored))
	assert.Zero(t, stored)

	t.Run("preview", func(t *testing.T) {
		p, err := repo.PreviewInvite(ctx, inv.Token, nil)
		require.NoError(t, err)
		assert.Equal(t, b.Name, p.BoardName)
		assert.Equal(t, 1, p.MemberCount)
		assert.False(t, p.Member)
		require.NotNil(t, p.OwnerHandle)
		p, err = repo.PreviewInvite(ctx, inv.Token, &owner.ID)
		require.NoError(t, err)
		assert.True(t, p.Member)
		p, err = repo.PreviewInvite(ctx, inv.Token, &joiner.ID)
		require.NoError(t, err)
		assert.False(t, p.Member)
	})

	t.Run("join, and again", func(t *testing.T) {
		joined, err := repo.JoinInvite(ctx, joiner.ID, inv.Token)
		require.NoError(t, err)
		assert.Equal(t, b.ShortID, joined.ShortID)
		assert.Equal(t, memes.RoleMember, joined.Role)
		assert.Equal(t, 2, joined.MemberCount)
		again, err := repo.JoinInvite(ctx, joiner.ID, inv.Token)
		require.NoError(t, err)
		assert.Equal(t, 2, again.MemberCount, "joining twice adds nobody")
		p, err := repo.PreviewInvite(ctx, inv.Token, &joiner.ID)
		require.NoError(t, err)
		assert.True(t, p.Member)
		// The owner opening their own link is already a member.
		own, err := repo.JoinInvite(ctx, owner.ID, inv.Token)
		require.NoError(t, err)
		assert.Equal(t, memes.RoleOwner, own.Role, "an owner stays the owner")
	})

	t.Run("an unknown token", func(t *testing.T) {
		_, err := repo.PreviewInvite(ctx, "AAAAAAAAAAAAAAAAAAAAAA", nil)
		require.ErrorIs(t, err, memes.ErrInviteGone)
		_, err = repo.JoinInvite(ctx, late.ID, "AAAAAAAAAAAAAAAAAAAAAA")
		require.ErrorIs(t, err, memes.ErrInviteGone)
	})

	t.Run("expired", func(t *testing.T) {
		clock = inv.ExpiresAt.Add(time.Second)
		defer func() { clock = time.Now() }()
		_, err := repo.PreviewInvite(ctx, inv.Token, nil)
		require.ErrorIs(t, err, memes.ErrInviteGone)
		_, err = repo.JoinInvite(ctx, late.ID, inv.Token)
		require.ErrorIs(t, err, memes.ErrInviteGone)
	})

	t.Run("revoked, and its members stay", func(t *testing.T) {
		fresh, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 1)
		require.NoError(t, err)
		require.NoError(t, repo.RevokeInvite(ctx, owner.ID, b.ShortID, fresh.ID))
		require.NoError(t, repo.RevokeInvite(ctx, owner.ID, b.ShortID, fresh.ID), "revoking twice is the same")
		_, err = repo.JoinInvite(ctx, late.ID, fresh.Token)
		require.ErrorIs(t, err, memes.ErrInviteGone)
		_, err = repo.GetBoard(ctx, joiner.ID, b.ShortID)
		require.NoError(t, err, "revoking removes no one")
	})

	t.Run("the board is deleted", func(t *testing.T) {
		gone := e.board(ctx, t, repo, owner)
		i, err := repo.CreateInvite(ctx, owner.ID, gone.ShortID, 7)
		require.NoError(t, err)
		_, err = repo.DeleteBoard(ctx, owner.ID, gone.ShortID)
		require.NoError(t, err)
		_, err = repo.JoinInvite(ctx, late.ID, i.Token)
		require.ErrorIs(t, err, memes.ErrInviteGone)
	})
}

func sha256sum(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func TestInviteIssuing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	clock := time.Now()
	repo := memes.New(e.pool).WithClock(func() time.Time { return clock })
	owner, member, stranger := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, member)
	other := e.board(ctx, t, repo, owner)

	expiry := []struct {
		days    int
		wantErr error
	}{
		{days: 1}, {days: 7}, {days: 30},
		{days: 0, wantErr: memes.ErrBadExpiry}, {days: 2, wantErr: memes.ErrBadExpiry},
		{days: 365, wantErr: memes.ErrBadExpiry}, {days: -7, wantErr: memes.ErrBadExpiry},
	}
	for _, tt := range expiry {
		t.Run(fmt.Sprintf("%d days", tt.days), func(t *testing.T) {
			inv, err := repo.CreateInvite(ctx, owner.ID, other.ShortID, tt.days)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.WithinDuration(t, clock.Add(time.Duration(tt.days)*24*time.Hour), inv.ExpiresAt, time.Second)
		})
	}

	t.Run("who may", func(t *testing.T) {
		_, err := repo.CreateInvite(ctx, member.ID, b.ShortID, 7)
		require.ErrorIs(t, err, memes.ErrNotOwner)
		_, err = repo.CreateInvite(ctx, stranger.ID, b.ShortID, 7)
		require.ErrorIs(t, err, memes.ErrNotFound)
		_, err = repo.ListInvites(ctx, member.ID, b.ShortID)
		require.ErrorIs(t, err, memes.ErrNotOwner)
		_, err = repo.ListInvites(ctx, stranger.ID, b.ShortID)
		require.ErrorIs(t, err, memes.ErrNotFound)
		inv, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
		require.NoError(t, err)
		require.ErrorIs(t, repo.RevokeInvite(ctx, member.ID, b.ShortID, inv.ID), memes.ErrNotOwner)
		require.ErrorIs(t, repo.RevokeInvite(ctx, stranger.ID, b.ShortID, inv.ID), memes.ErrNotFound)
		require.ErrorIs(t, repo.RevokeInvite(ctx, owner.ID, other.ShortID, inv.ID), memes.ErrNotFound, "an invite of another board")
		require.ErrorIs(t, repo.RevokeInvite(ctx, owner.ID, b.ShortID, uuid.New()), memes.ErrNotFound)
	})

	t.Run("the list holds open invites only", func(t *testing.T) {
		fresh := e.board(ctx, t, repo, owner)
		open, err := repo.CreateInvite(ctx, owner.ID, fresh.ShortID, 30)
		require.NoError(t, err)
		revoked, err := repo.CreateInvite(ctx, owner.ID, fresh.ShortID, 30)
		require.NoError(t, err)
		require.NoError(t, repo.RevokeInvite(ctx, owner.ID, fresh.ShortID, revoked.ID))
		_, err = repo.CreateInvite(ctx, owner.ID, fresh.ShortID, 1)
		require.NoError(t, err)

		list, err := repo.ListInvites(ctx, owner.ID, fresh.ShortID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		for _, i := range list {
			assert.Empty(t, i.Token, "no tokens in the list")
		}
		clock = clock.Add(48 * time.Hour)
		defer func() { clock = time.Now() }()
		list, err = repo.ListInvites(ctx, owner.ID, fresh.ShortID)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, open.ID, list[0].ID)
	})
}

func TestInviteLimitHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner := e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)

	var made, refused atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			_, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
			switch {
			case err == nil:
				made.Add(1)
			case assert.ErrorIs(t, err, memes.ErrInviteLimit):
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(memes.MaxOpenInvites), made.Load())
	assert.Equal(t, int32(30-memes.MaxOpenInvites), refused.Load())

	// A revoked invite is not open: it frees its place.
	list, err := repo.ListInvites(ctx, owner.ID, b.ShortID)
	require.NoError(t, err)
	require.NoError(t, repo.RevokeInvite(ctx, owner.ID, b.ShortID, list[0].ID))
	_, err = repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
	require.NoError(t, err)
}

func TestMemberLimitHoldsUnderConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member := e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, member)
	// 189 more users: with the owner and member the board holds 191.
	e.exec(t, `
		WITH made AS (
		    INSERT INTO users (issuer, subject) SELECT 'https://fill/', 'f' || g FROM generate_series(1, 189) g RETURNING id
		)
		INSERT INTO board_members (board_id, user_id, role) SELECT $1::uuid, id, 'member' FROM made`, b.ID)
	inv, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
	require.NoError(t, err)

	joiners := make([]person, 15)
	for i := range joiners {
		joiners[i] = e.person(ctx, t)
	}
	var joined, full atomic.Int32
	var wg sync.WaitGroup
	for _, j := range joiners {
		wg.Go(func() {
			_, err := repo.JoinInvite(ctx, j.ID, inv.Token)
			switch {
			case err == nil:
				joined.Add(1)
			case assert.ErrorIs(t, err, memes.ErrBoardFull):
				full.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(memes.MaxMembers-191), joined.Load())
	assert.Equal(t, int32(15-(memes.MaxMembers-191)), full.Load())
	var members int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM board_members WHERE board_id = $1`, b.ID).Scan(&members))
	assert.Equal(t, memes.MaxMembers, members)

	// A member of a full board joining again is no new member.
	again, err := repo.JoinInvite(ctx, member.ID, inv.Token)
	require.NoError(t, err)
	assert.Equal(t, memes.MaxMembers, again.MemberCount)
}

func TestRemoveMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, a, b2, stranger := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	board := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, board, owner, a)
	e.join(ctx, t, repo, board, owner, b2)
	kept := e.boardMeme(t, repo, board, a)

	tests := []struct {
		name   string
		actor  person
		handle string
		want   error
	}{
		{name: "a member removes another", actor: a, handle: b2.handle, want: memes.ErrNotOwner},
		{name: "a member removes the owner", actor: a, handle: owner.handle, want: memes.ErrNotOwner},
		{name: "a member removes an unknown handle", actor: a, handle: "nobody_here", want: memes.ErrNotOwner},
		{name: "a stranger removes a member", actor: stranger, handle: a.handle, want: memes.ErrNotFound},
		{name: "the owner cannot leave", actor: owner, handle: owner.handle, want: memes.ErrOwnerCannotLeave},
		{name: "the owner removes an unknown handle", actor: owner, handle: "nobody_here", want: memes.ErrNotFound},
		{name: "the owner removes a non-member", actor: owner, handle: stranger.handle, want: memes.ErrNotFound},
		{name: "the owner removes a member, by handle in any case", actor: owner, handle: strings.ToUpper(a.handle)},
		{name: "a member leaves", actor: b2, handle: b2.handle},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.RemoveMember(ctx, tt.actor.ID, board.ShortID, tt.handle)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				return
			}
			require.NoError(t, err)
		})
	}
	members, err := repo.ListMembers(ctx, owner.ID, board.ShortID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	assert.Equal(t, memes.RoleOwner, members[0].Role)

	// The removed member's memes stay in the board, for the others.
	d, err := repo.GetDetail(ctx, kept.ShortID, &owner.ID)
	require.NoError(t, err)
	assert.Equal(t, board.ShortID, d.Board.ShortID)
	_, err = repo.ListMembers(ctx, a.ID, board.ShortID)
	require.ErrorIs(t, err, memes.ErrNotFound, "a removed member sees no member list")
}

func TestMemberListOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	clock := time.Now()
	repo := memes.New(e.pool).WithClock(func() time.Time { clock = clock.Add(time.Minute); return clock })
	owner, first, second := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, second)
	e.join(ctx, t, repo, b, owner, first)

	members, err := repo.ListMembers(ctx, first.ID, b.ShortID)
	require.NoError(t, err)
	var handles []string
	for _, m := range members {
		handles = append(handles, *m.Handle)
	}
	assert.Equal(t, []string{owner.handle, second.handle, first.handle}, handles, "the owner first, then by join time")
}

func TestDeleteBoard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member, stranger := e.person(ctx, t), e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, member)
	keep := e.board(ctx, t, repo, owner)
	inv, err := repo.CreateInvite(ctx, owner.ID, b.ShortID, 7)
	require.NoError(t, err)
	byOwner := e.boardMeme(t, repo, b, owner)
	byMember := e.boardMeme(t, repo, b, member)
	elsewhere := e.boardMeme(t, repo, keep, owner)
	link, _, err := repo.Create(ctx, e.meme(member.ID))
	require.NoError(t, err)
	require.NoError(t, memes.New(e.pool).WithClock(afterAccountAge).AddReport(ctx,
		memes.Report{MemeShortID: byOwner.ShortID, ReporterID: member.ID, Reason: "spam"}))

	_, err = repo.DeleteBoard(ctx, stranger.ID, b.ShortID)
	require.ErrorIs(t, err, memes.ErrNotFound)
	_, err = repo.DeleteBoard(ctx, member.ID, b.ShortID)
	require.ErrorIs(t, err, memes.ErrNotOwner)

	keys, err := repo.DeleteBoard(ctx, owner.ID, b.ShortID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{byOwner.ImageKey, byMember.ImageKey}, keys, "the board's images, and no other")

	for table, q := range map[string]string{
		"boards":        `SELECT count(*) FROM boards WHERE id = $1`,
		"board_members": `SELECT count(*) FROM board_members WHERE board_id = $1`,
		"board_invites": `SELECT count(*) FROM board_invites WHERE board_id = $1`,
		"memes":         `SELECT count(*) FROM memes WHERE board_id = $1`,
	} {
		var n int
		require.NoError(t, e.pool.QueryRow(ctx, q, b.ID).Scan(&n))
		assert.Zero(t, n, table)
	}
	var reports int
	require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM reports`).Scan(&reports))
	assert.Zero(t, reports)
	_, err = repo.PreviewInvite(ctx, inv.Token, nil)
	require.ErrorIs(t, err, memes.ErrInviteGone)
	_, err = repo.GetDetail(ctx, elsewhere.ShortID, &owner.ID)
	require.NoError(t, err, "another board's memes stay")
	_, err = repo.GetDetail(ctx, link.ShortID, &member.ID)
	require.NoError(t, err, "and link memes")
}

func TestAccountDeletionWithBoards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member := e.person(ctx, t), e.person(ctx, t)
	owned := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, owned, owner, member)
	theirs := e.board(ctx, t, repo, member)
	e.join(ctx, t, repo, theirs, member, owner)
	ownerMeme := e.boardMeme(t, repo, owned, owner)
	memberMeme := e.boardMeme(t, repo, owned, member)
	ownerInTheirs := e.boardMeme(t, repo, theirs, owner)
	memberInTheirs := e.boardMeme(t, repo, theirs, member)

	t.Run("a member", func(t *testing.T) {
		// Memberships go, the board stays, and so do others' memes; the
		// member's own go with the account, in every board.
		keys, err := repo.DeleteAccount(ctx, member.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{memberMeme.ImageKey, memberInTheirs.ImageKey, ownerInTheirs.ImageKey}, keys,
			"their memes, and those of the board they owned")
		_, err = repo.GetBoard(ctx, owner.ID, owned.ShortID)
		require.NoError(t, err)
		got, err := repo.GetBoard(ctx, owner.ID, owned.ShortID)
		require.NoError(t, err)
		assert.Equal(t, 1, got.MemberCount)
		_, err = repo.GetDetail(ctx, ownerMeme.ShortID, &owner.ID)
		require.NoError(t, err)
		_, err = repo.GetBoard(ctx, owner.ID, theirs.ShortID)
		require.ErrorIs(t, err, memes.ErrNotFound, "the board the member owned is gone")
		_, err = repo.GetDetail(ctx, ownerInTheirs.ShortID, &owner.ID)
		require.ErrorIs(t, err, memes.ErrNotFound, "with its memes")
	})

	t.Run("an owner", func(t *testing.T) {
		keys, err := repo.DeleteAccount(ctx, owner.ID)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{ownerMeme.ImageKey}, keys)
		var boards int
		require.NoError(t, e.pool.QueryRow(ctx, `SELECT count(*) FROM boards`).Scan(&boards))
		assert.Zero(t, boards)
	})
}

func TestDeleteAccountWaitsForASaveToAnOwnedBoard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member := e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, member)

	// A save to the owner's board holds the board while the owner's account
	// is deleted: the delete waits, and the save's image is in its list.
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM boards WHERE id = $1 FOR SHARE`, b.ID)
	require.NoError(t, err)
	type result struct {
		keys []string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		keys, err := repo.DeleteAccount(ctx, owner.ID)
		done <- result{keys, err}
	}()
	e.waitBlocked(ctx, t)
	_, err = tx.Exec(ctx, `
		INSERT INTO memes (author_id, board_id, source_id, content, render_version, image_key, width, height, status)
		VALUES ($1, $2, $3, '{"version":2,"areas":[]}', 'v', 'late-board.png', 1, 1, 'published')`, member.ID, b.ID, e.src.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	r := <-done
	require.NoError(t, r.err)
	assert.Contains(t, r.keys, "late-board.png", "a save that committed before the delete is in the list")
}

func TestBoardMemeReplayAfterRemoval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newEnv(t)
	repo := memes.New(e.pool)
	owner, member := e.person(ctx, t), e.person(ctx, t)
	b := e.board(ctx, t, repo, owner)
	e.join(ctx, t, repo, b, owner, member)
	n := e.meme(member.ID)
	n.BoardID = &b.ID
	_, _, err := repo.Create(ctx, n)
	require.NoError(t, err)

	require.NoError(t, repo.RemoveMember(ctx, owner.ID, b.ShortID, member.handle))
	_, err = repo.GetByIdempotencyKey(ctx, member.ID, n.IdempotencyKey)
	require.ErrorIs(t, err, memes.ErrBadBoard, "the earlier save exists, in a board the caller left")
	_, _, err = repo.Create(ctx, n)
	require.ErrorIs(t, err, memes.ErrCommitted, "so does a replay of it through Create")
	require.ErrorIs(t, err, memes.ErrBadBoard)
}
