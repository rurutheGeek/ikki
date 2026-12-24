-- A database made by running ikki 0.1.2: two people, invented works and records.
BEGIN TRANSACTION;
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
CREATE TABLE cache (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    expires_on TEXT NOT NULL
);
CREATE TABLE calendar_event (
    id          TEXT PRIMARY KEY,
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    date        TEXT NOT NULL,
    extra       TEXT NOT NULL DEFAULT '{}',   -- JSON: season/episode/chapter
    UNIQUE (metadata_id, date, extra)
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
INSERT INTO "collection" VALUES('col_8cd457fa6611b667edb9','usr_04617fa2c2cc923449db','Watchlist',NULL,'watchlist','[]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.472Z');
INSERT INTO "collection" VALUES('col_92ed0a1f4d61d1dc95d5','usr_04617fa2c2cc923449db','In Progress',NULL,'in_progress','[]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.613Z');
INSERT INTO "collection" VALUES('col_c64454fd52331cb60c06','usr_04617fa2c2cc923449db','Completed',NULL,'completed','[]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.566Z');
INSERT INTO "collection" VALUES('col_98965afb23ade54ff6dc','usr_04617fa2c2cc923449db','Monitoring',NULL,'monitoring','[]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.472Z');
INSERT INTO "collection" VALUES('col_15de2d3f643fce19545d','usr_04617fa2c2cc923449db','Owned',NULL,'owned','[]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.472Z');
INSERT INTO "collection" VALUES('col_2e063e64bf44b3efcc75','usr_04617fa2c2cc923449db','Reminders',NULL,'reminders','[{"name":"Reminder","type":"date","required":true},{"name":"Text","type":"string"}]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.472Z');
INSERT INTO "collection" VALUES('col_ff07e3ca85af7bf52201','usr_04617fa2c2cc923449db','Custom',NULL,'custom','[]','2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.472Z');
INSERT INTO "collection" VALUES('col_2c0aedfd6925dde183fe','usr_6e64dde9d9d35c478f74','Watchlist',NULL,'watchlist','[]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_e0b45f1c2c99a94caf71','usr_6e64dde9d9d35c478f74','In Progress',NULL,'in_progress','[]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_628e0463984106652fbd','usr_6e64dde9d9d35c478f74','Completed',NULL,'completed','[]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_249d07d9d68a2768c60a','usr_6e64dde9d9d35c478f74','Monitoring',NULL,'monitoring','[]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_b66519947b14031a9676','usr_6e64dde9d9d35c478f74','Owned',NULL,'owned','[]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_c3df09c2b1a2889c5ad1','usr_6e64dde9d9d35c478f74','Reminders',NULL,'reminders','[{"name":"Reminder","type":"date","required":true},{"name":"Text","type":"string"}]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_fd44722f26c05f672738','usr_6e64dde9d9d35c478f74','Custom',NULL,'custom','[]','2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
INSERT INTO "collection" VALUES('col_6f720eab4b48a51333ba','usr_04617fa2c2cc923449db','Favourites',NULL,NULL,'[]','2026-12-24T14:17:07.623Z','2026-12-24T14:17:07.623Z');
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
INSERT INTO "collection_entity" VALUES('cen_19a2d8ed1554d9023dbc','col_c64454fd52331cb60c06','metadata','met_463f723c678232891c3e','usr_04617fa2c2cc923449db','{}',1.0,'2026-12-24T14:17:07.566Z','2026-12-24T14:17:07.566Z');
INSERT INTO "collection_entity" VALUES('cen_94d0b7a781e7c4e86503','col_92ed0a1f4d61d1dc95d5','metadata','met_d6e39e7fbafa567e68b9','usr_04617fa2c2cc923449db','{}',1.0,'2026-12-24T14:17:07.604Z','2026-12-24T14:17:07.604Z');
INSERT INTO "collection_entity" VALUES('cen_17a7127f09562b4ff212','col_92ed0a1f4d61d1dc95d5','metadata','met_8c154ed8132be4ead390','usr_04617fa2c2cc923449db','{}',2.0,'2026-12-24T14:17:07.613Z','2026-12-24T14:17:07.613Z');
CREATE TABLE genre (
    id   TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);
INSERT INTO "genre" VALUES('gen_30065a38a47db81d4d11','Fantasy');
CREATE TABLE import_report (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    source      TEXT NOT NULL,
    started_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    finished_on TEXT,
    was_success INTEGER,
    details     TEXT NOT NULL DEFAULT '{}'
);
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
INSERT INTO "metadata" VALUES('met_463f723c678232891c3e','anime','custom','cus_f495c44012dbb7b198a3','Example Anime',NULL,'An example.',NULL,NULL,NULL,NULL,0,0,NULL,NULL,'[]','[{"name":"Example Studio","role":"Creator"}]','{"episodes":12}','{}','usr_04617fa2c2cc923449db','2026-12-24T14:17:07.539Z','2026-12-24T14:17:07.539Z');
INSERT INTO "metadata" VALUES('met_d6e39e7fbafa567e68b9','manga','custom','cus_541a714baf4cf221dbe2','Example Manga',NULL,NULL,NULL,NULL,NULL,NULL,0,0,NULL,NULL,'[]','[]','{"chapters":40,"volumes":5}','{}','usr_04617fa2c2cc923449db','2026-12-24T14:17:07.548Z','2026-12-24T14:17:07.548Z');
INSERT INTO "metadata" VALUES('met_8c154ed8132be4ead390','video_game','custom','cus_18a1871928ce6df9d472','Example Game',NULL,NULL,NULL,NULL,NULL,NULL,0,0,NULL,NULL,'[]','[]','{"platforms":["PC"]}','{}','usr_04617fa2c2cc923449db','2026-12-24T14:17:07.557Z','2026-12-24T14:17:07.557Z');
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
CREATE TABLE metadata_to_genre (
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    genre_id    TEXT NOT NULL REFERENCES genre(id) ON DELETE CASCADE,
    PRIMARY KEY (metadata_id, genre_id)
);
INSERT INTO "metadata_to_genre" VALUES('met_463f723c678232891c3e','gen_30065a38a47db81d4d11');
CREATE TABLE metadata_to_metadata (
    from_metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    to_metadata_id   TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    relation         TEXT NOT NULL,   -- suggestion | ...
    PRIMARY KEY (from_metadata_id, relation, to_metadata_id)
);
CREATE TABLE metadata_to_metadata_group (
    metadata_id       TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    metadata_group_id TEXT NOT NULL REFERENCES metadata_group(id) ON DELETE CASCADE,
    part              INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (metadata_id, metadata_group_id)
);
CREATE TABLE metadata_to_person (
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    person_id   TEXT NOT NULL REFERENCES person(id) ON DELETE CASCADE,
    role        TEXT NOT NULL,
    character   TEXT,
    idx         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (metadata_id, person_id, role)
);
CREATE TABLE notification (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    lot         TEXT NOT NULL,
    message     TEXT NOT NULL,
    is_sent     INTEGER NOT NULL DEFAULT 0,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
INSERT INTO "notification" VALUES('msg_9db7867a16c3f7018fe4','usr_04617fa2c2cc923449db','info','ikki
bob reviewed Example Anime
http://127.0.0.1:8391/item/met_463f723c678232891c3e',0,'2026-12-24T14:17:07.594Z');
CREATE TABLE notification_platform (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    lot         TEXT NOT NULL,      -- discord | ntfy | apprise | gotify | telegram | ...
    description TEXT,
    settings    TEXT NOT NULL DEFAULT '{}',
    is_disabled INTEGER NOT NULL DEFAULT 0,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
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
INSERT INTO "review" VALUES('rev_c7be20b20da76f21b401','usr_04617fa2c2cc923449db','metadata','met_463f723c678232891c3e',80.0,'A public review',0,'public','{}','2026-12-24T14:17:07.576Z','2026-12-24T14:17:07.576Z');
INSERT INTO "review" VALUES('rev_0927f549ec925ed4bf90','usr_04617fa2c2cc923449db','metadata','met_d6e39e7fbafa567e68b9',40.0,'A private review',0,'private','{}','2026-12-24T14:17:07.585Z','2026-12-24T14:17:07.585Z');
INSERT INTO "review" VALUES('rev_d84bfaed436b44d3f4a7','usr_6e64dde9d9d35c478f74','metadata','met_463f723c678232891c3e',100.0,'From bob',0,'public','{}','2026-12-24T14:17:07.594Z','2026-12-24T14:17:07.594Z');
CREATE TABLE review_comment (
    id         TEXT PRIMARY KEY,
    review_id  TEXT NOT NULL REFERENCES review(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    text       TEXT NOT NULL,
    posted_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE TABLE review_comment_like (
    comment_id TEXT NOT NULL REFERENCES review_comment(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    PRIMARY KEY (comment_id, user_id)
);
CREATE TABLE schema_migration (name TEXT PRIMARY KEY, applied_on TEXT NOT NULL);
INSERT INTO "schema_migration" VALUES('0001_init.sql','2026-12-24T14:17:05.434Z');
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
INSERT INTO "seen" VALUES('see_379e8404deb5a81b1623','usr_04617fa2c2cc923449db','met_463f723c678232891c3e','completed',100.0,NULL,'2026-12-24','{}',NULL,NULL,NULL,'2026-12-24T14:17:07.566Z','2026-12-24T14:17:07.566Z');
INSERT INTO "seen" VALUES('see_92b33e002090658b8019','usr_04617fa2c2cc923449db','met_d6e39e7fbafa567e68b9','in_progress',40.0,'2026-12-24',NULL,'{"volume":2}',NULL,NULL,NULL,'2026-12-24T14:17:07.603Z','2026-12-24T14:17:07.603Z');
INSERT INTO "seen" VALUES('see_e7edadbdabda0a6f738b','usr_04617fa2c2cc923449db','met_8c154ed8132be4ead390','on_a_hold',0.0,NULL,NULL,'{}',NULL,NULL,NULL,'2026-12-24T14:17:07.613Z','2026-12-24T14:17:07.613Z');
CREATE TABLE session (
    token_hash  TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    expires_on  TEXT NOT NULL,
    user_agent  TEXT
);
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
INSERT INTO "user" VALUES('usr_04617fa2c2cc923449db','alice','$argon2id$v=19$m=19456,t=2,p=1$ZtF9OZnswBF7nQz/5G0FQw$FBoYAgxkODCVn3YAZdOlkvahEzhkLZs0DDDG9cVTx7I','admin','{"language":"en","color_scheme":"auto","review_scale":"out_of_five","default_visibility":"public","date_format":"2006-01-02","notifications":{"new_episode":true,"status_changed":true,"release_date":true,"new_review":true,"review_reply":true,"reminder_due":true}}',NULL,0,'2026-12-24T14:17:07.472Z','2026-12-24T14:17:07.472Z');
INSERT INTO "user" VALUES('usr_6e64dde9d9d35c478f74','bob','$argon2id$v=19$m=19456,t=2,p=1$5ZUh2ry6pmtdDjOptYcqLQ$nY24V16q8+xBNxYh5/J32njbAzEFXXEyS9HXFus1nZ8','normal','{"language":"en","color_scheme":"auto","review_scale":"out_of_five","default_visibility":"public","date_format":"2006-01-02","notifications":{"new_episode":true,"status_changed":true,"release_date":true,"new_review":true,"review_reply":true,"reminder_due":true}}',NULL,0,'2026-12-24T14:17:07.528Z','2026-12-24T14:17:07.528Z');
CREATE TABLE user_to_entity (
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    entity_lot  TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    reasons     TEXT NOT NULL DEFAULT '[]',   -- JSON: seen, reviewed, collection, owned, monitoring...
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (user_id, entity_lot, entity_id)
);
INSERT INTO "user_to_entity" VALUES('usr_04617fa2c2cc923449db','metadata','met_463f723c678232891c3e','[]','2026-12-24T14:17:07.539Z','2026-12-24T14:17:07.576Z');
INSERT INTO "user_to_entity" VALUES('usr_04617fa2c2cc923449db','metadata','met_d6e39e7fbafa567e68b9','[]','2026-12-24T14:17:07.548Z','2026-12-24T14:17:07.604Z');
INSERT INTO "user_to_entity" VALUES('usr_04617fa2c2cc923449db','metadata','met_8c154ed8132be4ead390','[]','2026-12-24T14:17:07.557Z','2026-12-24T14:17:07.613Z');
INSERT INTO "user_to_entity" VALUES('usr_6e64dde9d9d35c478f74','metadata','met_463f723c678232891c3e','[]','2026-12-24T14:17:07.594Z','2026-12-24T14:17:07.594Z');
CREATE INDEX session_user ON session(user_id);
CREATE INDEX metadata_lot ON metadata(lot);
CREATE INDEX metadata_to_person_person ON metadata_to_person(person_id);
CREATE INDEX metadata_to_genre_genre ON metadata_to_genre(genre_id);
CREATE INDEX seen_user_metadata ON seen(user_id, metadata_id);
CREATE INDEX seen_user_updated ON seen(user_id, last_updated_on);
CREATE INDEX review_entity ON review(entity_lot, entity_id);
CREATE INDEX review_user ON review(user_id);
CREATE INDEX review_posted ON review(posted_on);
CREATE INDEX review_comment_review ON review_comment(review_id);
CREATE INDEX collection_entity_entity ON collection_entity(entity_lot, entity_id);
CREATE INDEX user_to_entity_entity ON user_to_entity(entity_lot, entity_id);
CREATE INDEX calendar_event_date ON calendar_event(date);
CREATE INDEX integration_log_integration ON integration_log(integration_id, created_on);
COMMIT;
