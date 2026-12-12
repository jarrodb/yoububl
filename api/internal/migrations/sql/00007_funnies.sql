-- +goose Up
-- A submission asks for a meme to join Funnies. One per meme, ever: a
-- rejected meme stays a link meme. meme_id is set null when the meme is
-- deleted, so deleting it frees none of its owner's submission quota.
CREATE TABLE submissions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    meme_id      uuid REFERENCES memes (id) ON DELETE SET NULL,
    submitter_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    reason       text,
    reviewer_id  uuid REFERENCES users (id) ON DELETE SET NULL,
    reviewed_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT submissions_meme_key UNIQUE (meme_id)
);

CREATE INDEX submissions_by_submitter ON submissions (submitter_id, created_at);
CREATE INDEX submissions_pending ON submissions (created_at) WHERE status = 'pending';

-- A like is one user's heart on one meme. The count is read per row; there is
-- no counter to keep in step.
CREATE TABLE likes (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    meme_id    uuid NOT NULL REFERENCES memes (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, meme_id)
);

CREATE INDEX likes_by_meme ON likes (meme_id, created_at);
CREATE INDEX likes_by_user ON likes (user_id, created_at);

-- +goose Down
DROP TABLE likes;
DROP TABLE submissions;
