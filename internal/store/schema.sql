CREATE TABLE users (
    id INTEGER PRIMARY KEY, handle BLOB NOT NULL UNIQUE CHECK(length(handle) = 32),
    name TEXT NOT NULL, disabled INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL
);
CREATE TABLE credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id),
    credential_id BLOB NOT NULL UNIQUE, public_key BLOB NOT NULL,
    sign_count INTEGER NOT NULL DEFAULT 0, transports TEXT, backup_eligible INTEGER NOT NULL,
    backup_state INTEGER NOT NULL, aaguid BLOB, label TEXT, created_at INTEGER NOT NULL, last_used_at INTEGER
);
CREATE TABLE sessions (
    id_hash BLOB PRIMARY KEY NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id),
    host TEXT NOT NULL, created_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL, ip TEXT, user_agent TEXT
);
CREATE TABLE invites (
    id INTEGER PRIMARY KEY AUTOINCREMENT, token_hash BLOB NOT NULL UNIQUE, name TEXT,
    target_user INTEGER REFERENCES users(id), created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL, used_at INTEGER, revoked_at INTEGER,
    CHECK ((name IS NULL) != (target_user IS NULL))
);
CREATE INDEX idx_credentials_user ON credentials(user_id);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);
