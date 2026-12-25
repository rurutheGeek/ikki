-- What a plugin keeps for a user, or with no user for itself. The plugins
-- themselves are files.
CREATE TABLE plugin_data (
    plugin_id  TEXT NOT NULL,
    user_id    TEXT REFERENCES user(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    value      TEXT NOT NULL, -- JSON
    updated_on TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE UNIQUE INDEX plugin_data_key ON plugin_data (coalesce(user_id, ''), plugin_id, key);

-- Integrations and notification platforms became plugins that an administrator
-- turns on. Those that somebody has set up stay on.
INSERT OR IGNORE INTO app_setting(key, value)
SELECT DISTINCT 'plugin.' || replace(replace(provider, '_sink', ''), '_', '-'), '{"on":true}' FROM integration
UNION SELECT DISTINCT 'plugin.' || replace(lot, '_', '-'), '{"on":true}' FROM notification_platform;
