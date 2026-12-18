-- ikki schema. Modeled on Ryot's tables (GPL-3.0), adapted for SQLite.

CREATE TABLE user (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE,
    password      TEXT,
    lot           TEXT NOT NULL DEFAULT 'normal',      -- admin | normal
    preferences   TEXT NOT NULL DEFAULT '{}',          -- JSON
    oidc_issuer_id TEXT UNIQUE,
    is_disabled   INTEGER NOT NULL DEFAULT 0,
    created_on    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_login_on TEXT
);

CREATE TABLE session (
    token_hash  TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    expires_on  TEXT NOT NULL,
    user_agent  TEXT
);
CREATE INDEX session_user ON session(user_id);

CREATE TABLE metadata (
    id                TEXT PRIMARY KEY,
    lot               TEXT NOT NULL,       -- anime | manga | video_game | movie | show | book | ...
    source            TEXT NOT NULL,       -- anilist | igdb | custom | ...
    identifier        TEXT NOT NULL,       -- id at the source
    title             TEXT NOT NULL,
    original_title    TEXT,
    description       TEXT,
    publish_year      INTEGER,
    publish_date      TEXT,
    production_status TEXT,
    provider_rating   REAL,
    is_nsfw           INTEGER NOT NULL DEFAULT 0,
    is_partial        INTEGER NOT NULL DEFAULT 1,  -- only search result data is stored
    original_language TEXT,
    source_url        TEXT,
    images            TEXT NOT NULL DEFAULT '[]',  -- JSON array of URLs
    free_creators     TEXT NOT NULL DEFAULT '[]',  -- JSON [{name, role}]
    specifics         TEXT NOT NULL DEFAULT '{}',  -- JSON, per lot
    external_ids      TEXT NOT NULL DEFAULT '{}',  -- JSON
    created_by_user_id TEXT REFERENCES user(id) ON DELETE SET NULL,
    created_on        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_updated_on   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (source, lot, identifier)
);
CREATE INDEX metadata_lot ON metadata(lot);

CREATE TABLE metadata_group (
    id              TEXT PRIMARY KEY,
    lot             TEXT NOT NULL,
    source          TEXT NOT NULL,
    identifier      TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT,
    parts           INTEGER NOT NULL DEFAULT 0,
    images          TEXT NOT NULL DEFAULT '[]',
    source_url      TEXT,
    is_partial      INTEGER NOT NULL DEFAULT 1,
    created_by_user_id TEXT REFERENCES user(id) ON DELETE SET NULL,
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (source, lot, identifier)
);

CREATE TABLE metadata_to_metadata_group (
    metadata_id       TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    metadata_group_id TEXT NOT NULL REFERENCES metadata_group(id) ON DELETE CASCADE,
    part              INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (metadata_id, metadata_group_id)
);

CREATE TABLE metadata_to_metadata (
    from_metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    to_metadata_id   TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    relation         TEXT NOT NULL,   -- suggestion | ...
    PRIMARY KEY (from_metadata_id, relation, to_metadata_id)
);

CREATE TABLE person (
    id              TEXT PRIMARY KEY,
    source          TEXT NOT NULL,
    identifier      TEXT NOT NULL,
    name            TEXT NOT NULL,
    description     TEXT,
    gender          TEXT,
    birth_date      TEXT,
    death_date      TEXT,
    place           TEXT,
    website         TEXT,
    images          TEXT NOT NULL DEFAULT '[]',
    source_url      TEXT,
    is_partial      INTEGER NOT NULL DEFAULT 1,
    created_by_user_id TEXT REFERENCES user(id) ON DELETE SET NULL,
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (source, identifier)
);

CREATE TABLE metadata_to_person (
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    person_id   TEXT NOT NULL REFERENCES person(id) ON DELETE CASCADE,
    role        TEXT NOT NULL,
    character   TEXT,
    idx         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (metadata_id, person_id, role)
);
CREATE INDEX metadata_to_person_person ON metadata_to_person(person_id);

CREATE TABLE genre (
    id   TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE metadata_to_genre (
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    genre_id    TEXT NOT NULL REFERENCES genre(id) ON DELETE CASCADE,
    PRIMARY KEY (metadata_id, genre_id)
);
CREATE INDEX metadata_to_genre_genre ON metadata_to_genre(genre_id);

-- One row per consumption (watch, read, playthrough).
CREATE TABLE seen (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    metadata_id     TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    state           TEXT NOT NULL DEFAULT 'in_progress', -- in_progress | on_a_hold | dropped | completed
    progress        REAL NOT NULL DEFAULT 0,             -- percent 0..100
    started_on      TEXT,
    finished_on     TEXT,
    extra           TEXT NOT NULL DEFAULT '{}',          -- JSON: episode, chapter, volume, season, platform...
    manual_time_spent_minutes INTEGER,
    provider_watched_on TEXT,                            -- e.g. "Netflix"
    review_id       TEXT REFERENCES review(id) ON DELETE SET NULL,
    created_on      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX seen_user_metadata ON seen(user_id, metadata_id);
CREATE INDEX seen_user_updated ON seen(user_id, last_updated_on);

-- entity_lot: metadata | metadata_group | person | collection
CREATE TABLE review (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    entity_lot  TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    rating      REAL,                 -- 0..100, NULL = text only
    text        TEXT,
    is_spoiler  INTEGER NOT NULL DEFAULT 0,
    visibility  TEXT NOT NULL DEFAULT 'public',  -- public | private
    extra       TEXT NOT NULL DEFAULT '{}',      -- JSON: season/episode/chapter the review is about
    posted_on   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX review_entity ON review(entity_lot, entity_id);
CREATE INDEX review_user ON review(user_id);
CREATE INDEX review_posted ON review(posted_on);

CREATE TABLE review_comment (
    id         TEXT PRIMARY KEY,
    review_id  TEXT NOT NULL REFERENCES review(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    text       TEXT NOT NULL,
    posted_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX review_comment_review ON review_comment(review_id);

CREATE TABLE review_comment_like (
    comment_id TEXT NOT NULL REFERENCES review_comment(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    PRIMARY KEY (comment_id, user_id)
);

CREATE TABLE collection (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    description     TEXT,
    system_name     TEXT,          -- watchlist | in_progress | completed | monitoring | owned | reminders | custom
    information_template TEXT NOT NULL DEFAULT '[]',  -- JSON field definitions
    created_on      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (user_id, name)
);

CREATE TABLE collection_collaborator (
    collection_id TEXT NOT NULL REFERENCES collection(id) ON DELETE CASCADE,
    user_id       TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    PRIMARY KEY (collection_id, user_id)
);

CREATE TABLE collection_entity (
    id            TEXT PRIMARY KEY,
    collection_id TEXT NOT NULL REFERENCES collection(id) ON DELETE CASCADE,
    entity_lot    TEXT NOT NULL,
    entity_id     TEXT NOT NULL,
    added_by_user_id TEXT REFERENCES user(id) ON DELETE SET NULL,
    information   TEXT NOT NULL DEFAULT '{}',
    rank          REAL NOT NULL DEFAULT 0,
    created_on    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (collection_id, entity_lot, entity_id)
);
CREATE INDEX collection_entity_entity ON collection_entity(entity_lot, entity_id);

-- What a user has interacted with (for "my media" lists and monitoring).
CREATE TABLE user_to_entity (
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    entity_lot  TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    reasons     TEXT NOT NULL DEFAULT '[]',   -- JSON: seen, reviewed, collection, owned, monitoring...
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (user_id, entity_lot, entity_id)
);
CREATE INDEX user_to_entity_entity ON user_to_entity(entity_lot, entity_id);

CREATE TABLE calendar_event (
    id          TEXT PRIMARY KEY,
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    date        TEXT NOT NULL,
    extra       TEXT NOT NULL DEFAULT '{}',   -- JSON: season/episode/chapter
    UNIQUE (metadata_id, date, extra)
);
CREATE INDEX calendar_event_date ON calendar_event(date);

CREATE TABLE integration (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    lot         TEXT NOT NULL,     -- sink | yank | push
    provider    TEXT NOT NULL,     -- jellyfin_sink | plex_sink | emby | kodi | komga | ...
    name        TEXT,
    settings    TEXT NOT NULL DEFAULT '{}',
    is_disabled INTEGER NOT NULL DEFAULT 0,
    minimum_progress REAL NOT NULL DEFAULT 2,
    maximum_progress REAL NOT NULL DEFAULT 95,
    last_triggered_on TEXT,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE integration_log (
    id             TEXT PRIMARY KEY,
    integration_id TEXT NOT NULL REFERENCES integration(id) ON DELETE CASCADE,
    ok             INTEGER NOT NULL,
    message        TEXT,
    created_on     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX integration_log_integration ON integration_log(integration_id, created_on);

CREATE TABLE notification_platform (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    lot         TEXT NOT NULL,      -- discord | ntfy | apprise | gotify | telegram | ...
    description TEXT,
    settings    TEXT NOT NULL DEFAULT '{}',
    is_disabled INTEGER NOT NULL DEFAULT 0,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE notification (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    lot         TEXT NOT NULL,
    message     TEXT NOT NULL,
    is_sent     INTEGER NOT NULL DEFAULT 0,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE import_report (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    source      TEXT NOT NULL,
    started_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    finished_on TEXT,
    was_success INTEGER,
    details     TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE access_link (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    entity_lot   TEXT,          -- NULL = whole profile
    entity_id    TEXT,
    is_revoked   INTEGER NOT NULL DEFAULT 0,
    expires_on   TEXT,
    times_used   INTEGER NOT NULL DEFAULT 0,
    created_on   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE api_token (
    token_hash  TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_used_on TEXT
);

-- Small key/value cache for provider tokens and search results.
CREATE TABLE cache (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    expires_on TEXT NOT NULL
);
