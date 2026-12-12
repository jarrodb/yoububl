-- +goose Up
-- Sharing: a saved meme belongs to its author and has a link. Funnies lists
-- the memes with featured_at set; seed memes are featured and belong to the
-- system user, which no token can sign in as (its issuer is not a URL).
ALTER TABLE memes
    ADD COLUMN featured_at      timestamptz,
    ADD COLUMN parent_id        uuid REFERENCES memes (id) ON DELETE SET NULL,
    ADD COLUMN hidden_reason    text,
    ADD COLUMN idempotency_key  uuid,
    ADD CONSTRAINT memes_author_idempotency_key UNIQUE (author_id, idempotency_key);

CREATE INDEX memes_funnies ON memes (featured_at DESC, id DESC)
    WHERE status = 'published' AND featured_at IS NOT NULL;
CREATE INDEX memes_by_author ON memes (author_id, created_at DESC, id DESC);

INSERT INTO users (issuer, subject, handle) VALUES ('yoububl', 'system', 'yoububl');

UPDATE memes
SET author_id = (SELECT id FROM users WHERE issuer = 'yoububl' AND subject = 'system'),
    featured_at = published_at
WHERE seed_ref IS NOT NULL;

-- One row per save, kept when the meme is deleted: the save quota counts
-- these, so deleting memes frees none of it. A user's rows go with the user.
CREATE TABLE meme_saves (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    author_id  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX meme_saves_by_author ON meme_saves (author_id, created_at);

INSERT INTO meme_saves (author_id, created_at)
SELECT author_id, created_at FROM memes WHERE author_id IS NOT NULL AND seed_ref IS NULL;

-- A report is one user's complaint about one meme. weight is 1, or 3 for a
-- moderator or admin; the open reports of a meme hide it when they sum to 3.
CREATE TABLE reports (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    meme_id     uuid NOT NULL REFERENCES memes (id) ON DELETE CASCADE,
    reporter_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reason      text NOT NULL CHECK (reason IN ('hateful', 'sexual', 'harassment', 'spam', 'other')),
    note        text CHECK (note IS NULL OR char_length(note) <= 500),
    weight      integer NOT NULL CHECK (weight IN (1, 3)),
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    resolver_id uuid REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT reports_meme_reporter_key UNIQUE (meme_id, reporter_id),
    CONSTRAINT reports_other_has_note CHECK (reason <> 'other' OR (note IS NOT NULL AND btrim(note) <> ''))
);

CREATE INDEX reports_open_by_meme ON reports (meme_id) WHERE status = 'open';

-- +goose Down
DROP TABLE reports;
DROP TABLE meme_saves;
UPDATE memes SET author_id = NULL
WHERE author_id = (SELECT id FROM users WHERE issuer = 'yoububl' AND subject = 'system');
DELETE FROM users WHERE issuer = 'yoububl' AND subject = 'system';
DROP INDEX memes_by_author;
DROP INDEX memes_funnies;
ALTER TABLE memes
    DROP CONSTRAINT memes_author_idempotency_key,
    DROP COLUMN idempotency_key,
    DROP COLUMN hidden_reason,
    DROP COLUMN parent_id,
    DROP COLUMN featured_at;
