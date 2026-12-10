-- +goose Up
-- A user is an identity the token issuer vouches for: (issuer, subject). The
-- role mirrors the token's role claim on every sign-in; status is ours.
-- handle_changed_at is when the handle was last set, for the change cooldown.
-- Handles are stored lowercase, so the unique index on lower(handle) holds
-- whatever the writer sent.
CREATE TABLE users (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    issuer            text NOT NULL,
    subject           text NOT NULL,
    handle            text CHECK (handle ~ '^[a-z0-9_]{3,20}$'),
    handle_changed_at timestamptz,
    role              text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'moderator', 'admin')),
    status            text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_issuer_subject_key UNIQUE (issuer, subject)
);

CREATE UNIQUE INDEX users_handle_lower_key ON users (lower(handle));

-- Deleting an account deletes its memes.
ALTER TABLE memes
    ADD CONSTRAINT memes_author_id_fkey FOREIGN KEY (author_id) REFERENCES users (id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE memes DROP CONSTRAINT memes_author_id_fkey;
DROP TABLE users;
