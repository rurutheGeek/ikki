-- A second step for password logins: codes from an authenticator app.
-- last_step is the time step of the last code used, so no code works twice.
CREATE TABLE totp (
    user_id   TEXT PRIMARY KEY REFERENCES user(id) ON DELETE CASCADE,
    secret    TEXT NOT NULL,
    confirmed INTEGER NOT NULL DEFAULT 0,
    last_step INTEGER NOT NULL DEFAULT 0
);

-- One-time codes for when the app is lost, kept only as hashes.
CREATE TABLE recovery_code (
    user_id   TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

-- Passkeys (WebAuthn credentials). id is the credential ID, data the rest of
-- what is needed to verify it.
CREATE TABLE passkey (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    data         TEXT NOT NULL,
    created_on   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_used_on TEXT NOT NULL DEFAULT ''
);
CREATE INDEX passkey_user ON passkey(user_id);
