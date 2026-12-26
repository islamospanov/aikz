-- Site statistics: page views and catalog searches. Visits by administrators
-- and bots are not recorded. A visitor is an (ip, user_agent) pair.
CREATE TABLE events (
    id           bigserial PRIMARY KEY,
    kind         text NOT NULL CHECK (kind IN ('view', 'search')),
    at           timestamptz NOT NULL DEFAULT now(),
    ip           text NOT NULL,
    user_agent   text NOT NULL DEFAULT '',
    user_id      bigint REFERENCES users ON DELETE SET NULL,
    -- view: path without parameters; only the first view of a visit has a source and utm tags
    path         text NOT NULL DEFAULT '',
    referrer     text NOT NULL DEFAULT '', -- domain
    utm_source   text NOT NULL DEFAULT '',
    utm_medium   text NOT NULL DEFAULT '',
    utm_campaign text NOT NULL DEFAULT '',
    entry        boolean NOT NULL DEFAULT false, -- first view of a visit
    -- search
    query        text NOT NULL DEFAULT '',
    category     text NOT NULL DEFAULT '', -- service slug
    city         text NOT NULL DEFAULT '',
    results      int NOT NULL DEFAULT 0
);
CREATE INDEX events_at ON events (at);
CREATE INDEX events_user ON events (user_id);
