-- A private note about a work: how far one got, or anything else.
CREATE TABLE memo (
    user_id     TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    text        TEXT NOT NULL,
    updated_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (user_id, metadata_id)
);
