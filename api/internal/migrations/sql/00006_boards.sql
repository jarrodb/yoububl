-- +goose Up
-- A board is a named group of members that shares memes among themselves. A
-- meme's lane is fixed when it is saved: the link lane (board_id null) or one
-- board. The owner is a member row with role 'owner'. An invite is a link
-- anyone can open; only the SHA-256 of its token is stored.
CREATE TABLE boards (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    short_id   text NOT NULL UNIQUE DEFAULT short_id(),
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60 AND name = btrim(name)),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX boards_by_owner ON boards (owner_id);

CREATE TABLE board_members (
    board_id  uuid NOT NULL REFERENCES boards (id) ON DELETE CASCADE,
    user_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role      text NOT NULL CHECK (role IN ('owner', 'member')),
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (board_id, user_id)
);

CREATE INDEX board_members_by_user ON board_members (user_id, joined_at DESC);

CREATE TABLE board_invites (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    board_id   uuid NOT NULL REFERENCES boards (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);

CREATE INDEX board_invites_by_board ON board_invites (board_id, created_at DESC);

-- A board's memes go with the board. A board meme is never featured.
ALTER TABLE memes
    ADD COLUMN board_id uuid REFERENCES boards (id) ON DELETE CASCADE,
    ADD CONSTRAINT memes_board_not_featured CHECK (board_id IS NULL OR featured_at IS NULL);

CREATE INDEX memes_by_board ON memes (board_id, created_at DESC, id DESC) WHERE board_id IS NOT NULL;

-- +goose Down
-- Board memes are for their members only. Without board_id an older API would
-- serve them as link memes, so they go first (their reports with them; a
-- remix of one only loses its parent). Their stored images stay in the bucket.
DELETE FROM memes WHERE board_id IS NOT NULL;
DROP INDEX memes_by_board;
ALTER TABLE memes DROP CONSTRAINT memes_board_not_featured, DROP COLUMN board_id;
DROP TABLE board_invites;
DROP TABLE board_members;
DROP TABLE boards;
