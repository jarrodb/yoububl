-- +goose Up
-- A source is one comic panel. Seeded sources have no owner and carry
-- seed_ref, the stable key the seed import upserts on.
CREATE TABLE sources (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id     uuid,
    status       text NOT NULL CHECK (status IN (
                     'awaiting_upload', 'processing', 'marking', 'pending',
                     'approved', 'rejected', 'failed', 'withdrawn', 'taken_down')),
    original_key text NOT NULL,
    thumb_key    text,
    width        integer NOT NULL CHECK (width > 0),
    height       integer NOT NULL CHECK (height > 0),
    title        text NOT NULL,
    artist       text NOT NULL DEFAULT '',
    circa_year   integer,
    rights       text NOT NULL CHECK (rights IN ('public_domain', 'creative_commons', 'own_work', 'fair_use')),
    license      text,
    source_url   text NOT NULL DEFAULT '',
    seed_ref     text UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sources_approved_newest ON sources (created_at DESC, id DESC) WHERE status = 'approved';

-- An area is one balloon. outline and text_box stay null until outline
-- tracing lands; seeded areas are seed-and-tolerance fills.
CREATE TABLE areas (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id  uuid NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
    ord        integer NOT NULL,
    kind       text NOT NULL DEFAULT 'speech' CHECK (kind IN ('speech', 'thought', 'caption', 'free')),
    seed_x     double precision CHECK (seed_x >= 0 AND seed_x <= 1),
    seed_y     double precision CHECK (seed_y >= 0 AND seed_y <= 1),
    tolerance  double precision NOT NULL DEFAULT 0 CHECK (tolerance >= 0),
    outline    jsonb,
    text_box   jsonb,
    paper      text,
    ink        text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source_id, ord),
    CHECK ((seed_x IS NULL) = (seed_y IS NULL))
);

-- +goose Down
DROP TABLE areas;
DROP TABLE sources;
