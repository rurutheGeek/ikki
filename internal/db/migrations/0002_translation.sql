-- Server-wide settings changed from the admin pages.
CREATE TABLE app_setting (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Machine translations of descriptions. source is the text that was
-- translated, so a changed description is translated again. An empty
-- description means the text needed no translation.
CREATE TABLE metadata_translation (
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    lang        TEXT NOT NULL,
    source      TEXT NOT NULL,
    description TEXT NOT NULL,
    created_on  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (metadata_id, lang)
);
