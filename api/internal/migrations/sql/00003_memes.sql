-- +goose Up
-- Public IDs are short: 6 random bytes, URL-safe base64, 8 characters. The
-- UUID stays the internal key. The bytes are the first 6 of a v4 UUID, all
-- random, so no extension is needed.
-- +goose StatementBegin
CREATE FUNCTION short_id() RETURNS text LANGUAGE sql VOLATILE AS $$
    SELECT translate(left(encode(uuid_send(gen_random_uuid()), 'base64'), 8), '+/', '-_')
$$;
-- +goose StatementEnd

ALTER TABLE sources ADD COLUMN short_id text;
UPDATE sources SET short_id = short_id();
ALTER TABLE sources ALTER COLUMN short_id SET NOT NULL, ALTER COLUMN short_id SET DEFAULT short_id();
ALTER TABLE sources ADD CONSTRAINT sources_short_id_key UNIQUE (short_id);

-- A meme is data: the source, one text per area, and the renderer version
-- that drew image_key. Seeded examples have no author and carry seed_ref.
CREATE TABLE memes (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    short_id        text NOT NULL UNIQUE DEFAULT short_id(),
    author_id       uuid,
    source_id       uuid NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
    content         jsonb NOT NULL,
    render_version  text NOT NULL,
    image_key       text,
    width           integer NOT NULL CHECK (width > 0),
    height          integer NOT NULL CHECK (height > 0),
    status          text NOT NULL CHECK (status IN ('draft', 'published', 'hidden', 'removed')),
    seed_ref        text UNIQUE,
    published_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX memes_published_newest ON memes (published_at DESC, id DESC) WHERE status = 'published';

-- +goose Down
DROP TABLE memes;
ALTER TABLE sources DROP COLUMN short_id;
DROP FUNCTION short_id();
