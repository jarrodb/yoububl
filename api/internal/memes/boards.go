package memes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Limits on boards.
const (
	// MaxBoards is how many boards one user owns.
	MaxBoards = 20
	// MaxMembers is how many members a board holds, the owner included.
	MaxMembers = 200
	// MaxOpenInvites is how many invites of one board are open: not revoked
	// and not expired.
	MaxOpenInvites = 20
	// MaxBoardName is the longest board name, in characters.
	MaxBoardName = 60
	// DefaultInviteDays is the expiry of an invite when none is asked for.
	DefaultInviteDays = 7
	// inviteTokenBytes is the random bytes of an invite token: 22 characters
	// of base64url.
	inviteTokenBytes = 16
)

// Roles of a board member.
const (
	RoleOwner  = "owner"
	RoleMember = "member"
)

// Board is a board as one of its members sees it.
type Board struct {
	ID      uuid.UUID
	ShortID string
	Name    string
	OwnerID uuid.UUID
	// OwnerHandle is nil while the owner has not chosen a handle.
	OwnerHandle *string
	MemberCount int
	CreatedAt   time.Time
	// Role and JoinedAt are the viewer's.
	Role     string
	JoinedAt time.Time
}

// Member is a member of a board.
type Member struct {
	Handle   *string
	Role     string
	JoinedAt time.Time
}

// Invite is a link that adds whoever opens it to a board. Token is set only on
// the invite just made: only its hash is stored.
type Invite struct {
	ID        uuid.UUID
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// InvitePreview is what an invite link shows before joining.
type InvitePreview struct {
	// BoardShortID is the board's public ID. The handler shows it to a member
	// only: a link is not a way to learn a board's ID.
	BoardShortID string
	BoardName    string
	OwnerHandle  *string
	MemberCount  int
	ExpiresAt    time.Time
	// Member is whether the viewer already belongs to the board.
	Member bool
}

// ValidBoardName trims name and reports whether it is 1 to MaxBoardName
// characters with no control characters.
func ValidBoardName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxBoardName {
		return "", ErrBadName
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrBadName
		}
	}
	return name, nil
}

// ValidExpiryDays reports whether days is an invite expiry that is offered.
func ValidExpiryDays(days int) bool { return days == 1 || days == 7 || days == 30 }

func lockOwner(ctx context.Context, tx pgx.Tx, owner uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('boards.owner:' || $1::text, 0))`, owner.String())
	return err
}

const boardSelect = `
	SELECT b.id, b.short_id, b.name, b.owner_id, ou.handle, b.created_at,
	       (SELECT count(*) FROM board_members c WHERE c.board_id = b.id), bm.role, bm.joined_at
	FROM boards b
	JOIN board_members bm ON bm.board_id = b.id AND bm.user_id = $1
	LEFT JOIN users ou ON ou.id = b.owner_id`

func scanBoard(row pgx.CollectableRow) (Board, error) {
	var b Board
	err := row.Scan(&b.ID, &b.ShortID, &b.Name, &b.OwnerID, &b.OwnerHandle, &b.CreatedAt, &b.MemberCount, &b.Role, &b.JoinedAt)
	return b, err
}

// getBoard reads a board by short ID as a member; ErrNotFound when the viewer
// is not one.
func getBoard(ctx context.Context, q querier, viewer uuid.UUID, shortID string) (Board, error) {
	rows, err := q.Query(ctx, boardSelect+` WHERE b.short_id = $2`, viewer, shortID)
	if err != nil {
		return Board{}, fmt.Errorf("get board: %w", err)
	}
	b, err := pgx.CollectExactlyOneRow(rows, scanBoard)
	if errors.Is(err, pgx.ErrNoRows) {
		return Board{}, ErrNotFound
	}
	if err != nil {
		return Board{}, fmt.Errorf("get board: %w", err)
	}
	return b, nil
}

// GetBoard returns a board the viewer belongs to. Any other board is
// ErrNotFound, whether it exists or not.
func (r *Repo) GetBoard(ctx context.Context, viewer uuid.UUID, shortID string) (Board, error) {
	return getBoard(ctx, r.pool, viewer, shortID)
}

// CreateBoard makes a board owned by owner, who becomes its first member. A
// lock on the owner serializes the count of their boards. It returns
// ErrBadName or ErrBoardLimit.
func (r *Repo) CreateBoard(ctx context.Context, owner uuid.UUID, name string) (Board, error) {
	name, err := ValidBoardName(name)
	if err != nil {
		return Board{}, err
	}
	var short string
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, owner); err != nil {
			return err
		}
		var owned int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boards WHERE owner_id = $1`, owner).Scan(&owned); err != nil {
			return err
		}
		if owned >= MaxBoards {
			return ErrBoardLimit
		}
		var id uuid.UUID
		now := r.now()
		if err := tx.QueryRow(ctx, `
			INSERT INTO boards (owner_id, name, created_at, updated_at) VALUES ($1, $2, $3, $3)
			RETURNING id, short_id`, owner, name, now).Scan(&id, &short); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO board_members (board_id, user_id, role, joined_at) VALUES ($1, $2, 'owner', $3)`, id, owner, now)
		return err
	})
	if errors.Is(err, ErrBoardLimit) {
		return Board{}, ErrBoardLimit
	}
	if err != nil {
		return Board{}, fmt.Errorf("create board: %w", err)
	}
	return getBoard(ctx, r.pool, owner, short)
}

// BoardPage is one page of ListBoards.
type BoardPage struct {
	Items []Board
	Next  string
}

// ListBoards returns the boards the user belongs to, most recently joined first.
func (r *Repo) ListBoards(ctx context.Context, user uuid.UUID, cursor string, limit int) (BoardPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return BoardPage{}, err
	}
	rows, err := r.pool.Query(ctx, boardSelect+`
		WHERE ($2::timestamptz IS NULL OR (bm.joined_at, b.id) < ($2, $3))
		ORDER BY bm.joined_at DESC, b.id DESC
		LIMIT $4`, user, after, id, limit+1)
	if err != nil {
		return BoardPage{}, fmt.Errorf("list boards: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanBoard)
	if err != nil {
		return BoardPage{}, fmt.Errorf("list boards: %w", err)
	}
	var page BoardPage
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		page.Next = encodeCursor(last.JoinedAt, last.ID)
	}
	page.Items = items
	return page, nil
}

// lockBoard takes the board's row FOR UPDATE and returns its ID and owner,
// and the user's role in it: "" when the user is not a member. A board that is
// not there is ErrNotFound, as is one the user does not belong to.
func lockBoard(ctx context.Context, tx pgx.Tx, shortID string, user uuid.UUID) (board uuid.UUID, role string, err error) {
	err = tx.QueryRow(ctx, `SELECT id FROM boards WHERE short_id = $1 FOR UPDATE`, shortID).Scan(&board)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", ErrNotFound
	}
	if err != nil {
		return uuid.Nil, "", err
	}
	err = tx.QueryRow(ctx, `SELECT role FROM board_members WHERE board_id = $1 AND user_id = $2`, board, user).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", ErrNotFound
	}
	return board, role, err
}

// DeleteBoard deletes the owner's board with its memes, members and invites,
// and returns the keys of the memes' stored images for the caller to delete.
// The keys are read after the board is locked, so a save that committed first
// is in the list. ErrNotFound for a board the user does not belong to,
// ErrNotOwner for a member who does not own it.
func (r *Repo) DeleteBoard(ctx context.Context, user uuid.UUID, shortID string) ([]string, error) {
	var keys []string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		board, role, err := lockBoard(ctx, tx, shortID, user)
		if err != nil {
			return err
		}
		if role != RoleOwner {
			return ErrNotOwner
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT image_key FROM memes WHERE board_id = $1 AND image_key IS NOT NULL`, board)
		if err != nil {
			return err
		}
		if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM boards WHERE id = $1`, board)
		return err
	})
	return keys, wrapBoardErr("delete board", err)
}

// wrapBoardErr passes this package's refusals through and wraps the rest.
func wrapBoardErr(what string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNotOwner), errors.Is(err, ErrOwnerCannotLeave),
		errors.Is(err, ErrBoardLimit), errors.Is(err, ErrBoardFull), errors.Is(err, ErrInviteLimit),
		errors.Is(err, ErrInviteGone), errors.Is(err, ErrBadExpiry):
		return err
	}
	return fmt.Errorf("%s: %w", what, err)
}

// ListBoardMemes returns a board's memes for a member, newest first: the
// published ones and the member's own in any status. A board the viewer does
// not belong to is ErrNotFound.
func (r *Repo) ListBoardMemes(ctx context.Context, viewer uuid.UUID, shortID, cursor string, limit int) (DetailPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return DetailPage{}, err
	}
	var page DetailPage
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		b, err := getBoard(ctx, tx, viewer, shortID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, detailSelect("$1")+`
			WHERE m.board_id = $2 AND `+viewableBy("$1")+`
			  AND ($3::timestamptz IS NULL OR (m.created_at, m.id) < ($3, $4))
			ORDER BY m.created_at DESC, m.id DESC
			LIMIT $5`, viewer, b.ID, after, id, limit+1)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, scanDetail)
		if err != nil {
			return err
		}
		if len(items) > limit {
			items = items[:limit]
			last := items[len(items)-1]
			page.Next = encodeCursor(last.CreatedAt, last.ID)
		}
		page.Items = items
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return DetailPage{}, ErrNotFound
	}
	if err != nil {
		return DetailPage{}, fmt.Errorf("list board memes: %w", err)
	}
	return page, nil
}

// ListMembers returns a board's members for a member: the owner first, then
// by when they joined.
func (r *Repo) ListMembers(ctx context.Context, viewer uuid.UUID, shortID string) ([]Member, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT u.handle, bm.role, bm.joined_at
		FROM boards b
		JOIN board_members bm ON bm.board_id = b.id
		JOIN users u ON u.id = bm.user_id
		WHERE b.short_id = $1
		  AND EXISTS (SELECT 1 FROM board_members me WHERE me.board_id = b.id AND me.user_id = $2)
		ORDER BY (bm.role = 'owner') DESC, bm.joined_at, u.id`, shortID, viewer)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	members, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Member, error) {
		var m Member
		err := row.Scan(&m.Handle, &m.Role, &m.JoinedAt)
		return m, err
	})
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	if len(members) == 0 {
		return nil, ErrNotFound
	}
	return members, nil
}

// RemoveMember removes the member with handle from a board. The owner may
// remove anyone but themself; any member may remove themself, except the
// owner, who deletes the board instead. A board the actor does not belong to,
// or a handle that is not a member, is ErrNotFound; another member's removal
// by a member who is not the owner is ErrNotOwner. The member's memes stay.
func (r *Repo) RemoveMember(ctx context.Context, actor uuid.UUID, shortID, handle string) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		board, role, err := lockBoard(ctx, tx, shortID, actor)
		if err != nil {
			return err
		}
		var target uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(handle) = lower($1)`, handle).Scan(&target)
		if errors.Is(err, pgx.ErrNoRows) {
			if role != RoleOwner {
				return ErrNotOwner
			}
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case target == actor && role == RoleOwner:
			return ErrOwnerCannotLeave
		case target != actor && role != RoleOwner:
			return ErrNotOwner
		}
		tag, err := tx.Exec(ctx, `DELETE FROM board_members WHERE board_id = $1 AND user_id = $2`, board, target)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	return wrapBoardErr("remove member", err)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CreateInvite makes an invite to the owner's board that expires in days (1,
// 7 or 30) and returns it with its token, which is not stored. It returns
// ErrBadExpiry, ErrNotFound, ErrNotOwner or ErrInviteLimit.
func (r *Repo) CreateInvite(ctx context.Context, actor uuid.UUID, shortID string, days int) (Invite, error) {
	if !ValidExpiryDays(days) {
		return Invite{}, ErrBadExpiry
	}
	raw := make([]byte, inviteTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return Invite{}, fmt.Errorf("invite token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := r.now()
	inv := Invite{Token: token, CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour)}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		board, role, err := lockBoard(ctx, tx, shortID, actor)
		if err != nil {
			return err
		}
		if role != RoleOwner {
			return ErrNotOwner
		}
		var open int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM board_invites WHERE board_id = $1 AND revoked_at IS NULL AND expires_at > $2`,
			board, now).Scan(&open); err != nil {
			return err
		}
		if open >= MaxOpenInvites {
			return ErrInviteLimit
		}
		return tx.QueryRow(ctx, `
			INSERT INTO board_invites (board_id, token_hash, created_by, created_at, expires_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			board, hashToken(token), actor, now, inv.ExpiresAt).Scan(&inv.ID)
	})
	if err := wrapBoardErr("create invite", err); err != nil {
		return Invite{}, err
	}
	return inv, nil
}

// ListInvites returns the board's open invites, newest first, without their
// tokens, for its owner.
func (r *Repo) ListInvites(ctx context.Context, actor uuid.UUID, shortID string) ([]Invite, error) {
	var out []Invite
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var board uuid.UUID
		var role string
		err := tx.QueryRow(ctx, `
			SELECT b.id, bm.role FROM boards b JOIN board_members bm ON bm.board_id = b.id AND bm.user_id = $2
			WHERE b.short_id = $1`, shortID, actor).Scan(&board, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if role != RoleOwner {
			return ErrNotOwner
		}
		rows, err := tx.Query(ctx, `
			SELECT id, created_at, expires_at FROM board_invites
			WHERE board_id = $1 AND revoked_at IS NULL AND expires_at > $2
			ORDER BY created_at DESC, id DESC`, board, r.now())
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Invite, error) {
			var i Invite
			err := row.Scan(&i.ID, &i.CreatedAt, &i.ExpiresAt)
			return i, err
		})
		return err
	})
	if err := wrapBoardErr("list invites", err); err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeInvite revokes an invite of the owner's board. Revoking again changes
// nothing. An invite of another board is ErrNotFound. Members stay.
func (r *Repo) RevokeInvite(ctx context.Context, actor uuid.UUID, shortID string, invite uuid.UUID) error {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		board, role, err := lockBoard(ctx, tx, shortID, actor)
		if err != nil {
			return err
		}
		if role != RoleOwner {
			return ErrNotOwner
		}
		tag, err := tx.Exec(ctx, `
			UPDATE board_invites SET revoked_at = coalesce(revoked_at, $3) WHERE id = $1 AND board_id = $2`,
			invite, board, r.now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	return wrapBoardErr("revoke invite", err)
}

// PreviewInvite is what an invite link shows. A token that is unknown,
// expired or revoked is ErrInviteGone. viewer may be nil.
func (r *Repo) PreviewInvite(ctx context.Context, token string, viewer *uuid.UUID) (InvitePreview, error) {
	var p InvitePreview
	err := r.pool.QueryRow(ctx, `
		SELECT b.short_id, b.name, ou.handle, (SELECT count(*) FROM board_members c WHERE c.board_id = b.id), i.expires_at,
		       `+isMember("b.id", "$3")+`
		FROM board_invites i
		JOIN boards b ON b.id = i.board_id
		LEFT JOIN users ou ON ou.id = b.owner_id
		WHERE i.token_hash = $1 AND i.revoked_at IS NULL AND i.expires_at > $2`,
		hashToken(token), r.now(), viewer).Scan(&p.BoardShortID, &p.BoardName, &p.OwnerHandle, &p.MemberCount, &p.ExpiresAt, &p.Member)
	if errors.Is(err, pgx.ErrNoRows) {
		return InvitePreview{}, ErrInviteGone
	}
	if err != nil {
		return InvitePreview{}, fmt.Errorf("preview invite: %w", err)
	}
	return p, nil
}

// JoinInvite adds the user to the board the invite is for. Under the board's
// lock it rechecks that the invite is open, then whether the user is already
// a member (they are returned the board, and the board's size does not
// matter), then the board's size, then inserts. ErrInviteGone or ErrBoardFull.
func (r *Repo) JoinInvite(ctx context.Context, user uuid.UUID, token string) (Board, error) {
	var short string
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var invite, board uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id, board_id FROM board_invites WHERE token_hash = $1`, hashToken(token)).Scan(&invite, &board)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInviteGone
		}
		if err != nil {
			return err
		}
		// Joins, revokes, removals and deletes of this board take turns.
		err = tx.QueryRow(ctx, `SELECT short_id FROM boards WHERE id = $1 FOR UPDATE`, board).Scan(&short)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInviteGone
		}
		if err != nil {
			return err
		}
		var open bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM board_invites WHERE id = $1 AND revoked_at IS NULL AND expires_at > $2)`,
			invite, r.now()).Scan(&open); err != nil {
			return err
		}
		if !open {
			return ErrInviteGone
		}
		var member bool
		if err := tx.QueryRow(ctx, `SELECT `+isMember("$1::uuid", "$2")+``, board, user).Scan(&member); err != nil {
			return err
		}
		if member {
			return nil
		}
		var size int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM board_members WHERE board_id = $1`, board).Scan(&size); err != nil {
			return err
		}
		if size >= MaxMembers {
			return ErrBoardFull
		}
		_, err = tx.Exec(ctx, `INSERT INTO board_members (board_id, user_id, role, joined_at) VALUES ($1, $2, 'member', $3)`,
			board, user, r.now())
		return err
	})
	if err := wrapBoardErr("join board", err); err != nil {
		return Board{}, err
	}
	return getBoard(ctx, r.pool, user, short)
}
