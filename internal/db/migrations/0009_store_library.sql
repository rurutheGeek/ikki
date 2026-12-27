-- The games an integration has put into a user's library, by their number in
-- the store. Each is added once: what the user takes out stays out.
CREATE TABLE store_item (
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    store       TEXT NOT NULL,      -- steam | gog | epic
    item        TEXT NOT NULL,
    metadata_id TEXT REFERENCES metadata(id) ON DELETE SET NULL,
    added_on    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (user_id, store, item)
);
CREATE INDEX store_item_metadata ON store_item(metadata_id);

-- Works a user deleted from their library.
CREATE TABLE forgotten (
    user_id      TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    metadata_id  TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    forgotten_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (user_id, metadata_id)
);
CREATE INDEX forgotten_metadata ON forgotten(metadata_id);
