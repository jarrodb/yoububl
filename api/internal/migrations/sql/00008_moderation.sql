-- +goose Up
-- Moderation. Every moderator action, and the automatic hide that three
-- reports cause, is a row here: the log. actor_id is null for the system.
-- References are set null so the log outlives the users and memes it names.
CREATE TABLE moderation_actions (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id       uuid REFERENCES users (id) ON DELETE SET NULL,
    action         text NOT NULL CHECK (action IN (
                       'approve', 'reject', 'hide', 'restore', 'remove', 'unfeature', 'suspend', 'unsuspend', 'auto_hide')),
    meme_id        uuid REFERENCES memes (id) ON DELETE SET NULL,
    target_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    submission_id  uuid REFERENCES submissions (id) ON DELETE SET NULL,
    reason         text,
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX moderation_actions_log ON moderation_actions (created_at DESC, id DESC);
CREATE INDEX moderation_actions_by_meme ON moderation_actions (meme_id, created_at DESC);

-- The action that put a hidden or removed meme in its state, written in the
-- transaction that does it. The appeal of a meme is of this action: which
-- action is current is decided by the lock on the meme, not by timestamps.
-- Restoring clears it.
ALTER TABLE memes
    ADD COLUMN moderation_action_id uuid REFERENCES moderation_actions (id) ON DELETE SET NULL;

-- An appeal asks a moderator to look again at one hide or remove. One per
-- action. It goes with the author's account and with the action it appeals.
CREATE TABLE appeals (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    action_id       uuid NOT NULL REFERENCES moderation_actions (id) ON DELETE CASCADE,
    author_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    note            text NOT NULL CHECK (char_length(note) BETWEEN 1 AND 500),
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'upheld', 'reversed')),
    decision_reason text,
    resolver_id     uuid REFERENCES users (id) ON DELETE SET NULL,
    resolved_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT appeals_action_key UNIQUE (action_id)
);

CREATE INDEX appeals_pending ON appeals (created_at) WHERE status = 'pending';

CREATE TABLE notifications (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN (
                   'submission_approved', 'submission_rejected', 'meme_hidden', 'meme_removed', 'meme_restored',
                   'meme_unfeatured', 'appeal_upheld', 'appeal_reversed', 'account_suspended', 'account_unsuspended')),
    meme_id    uuid REFERENCES memes (id) ON DELETE SET NULL,
    action_id  uuid REFERENCES moderation_actions (id) ON DELETE SET NULL,
    reason     text,
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX notifications_by_user ON notifications (user_id, created_at DESC, id DESC);
CREATE INDEX notifications_unread ON notifications (user_id) WHERE read_at IS NULL;

-- Memes that the reports hid before moderation existed have no action to
-- appeal. Phase B's automatic hide wrote hidden_reason 'reports', whether or not
-- the reports are still there (their reporters may have left). Give each such
-- meme an automatic hide, with no actor, dated when it was hidden, so its
-- author can appeal like any other.
WITH backfilled AS (
    INSERT INTO moderation_actions (action, meme_id, reason, created_at)
    SELECT 'auto_hide', m.id, 'reports', m.updated_at
    FROM memes m
    WHERE m.status = 'hidden'
      AND m.hidden_reason = 'reports'
      AND NOT EXISTS (SELECT 1 FROM moderation_actions a WHERE a.meme_id = m.id AND a.action IN ('hide', 'remove', 'auto_hide'))
    RETURNING id, meme_id
)
UPDATE memes SET moderation_action_id = backfilled.id FROM backfilled WHERE memes.id = backfilled.meme_id;

-- +goose Down
ALTER TABLE memes DROP COLUMN moderation_action_id;
DROP TABLE notifications;
DROP TABLE appeals;
DROP TABLE moderation_actions;
