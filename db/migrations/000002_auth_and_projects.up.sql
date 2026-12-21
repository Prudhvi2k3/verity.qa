-- Add password hashing to users, server-side sessions with CSRF tokens,
-- and project archiving support.

ALTER TABLE users
    ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';

ALTER TABLE projects
    DROP CONSTRAINT IF EXISTS projects_status_check;

ALTER TABLE projects
    ADD CONSTRAINT projects_status_check
        CHECK (status IN ('Active', 'At risk', 'On hold', 'Completed', 'Archived')),
    ADD COLUMN archived_at TIMESTAMPTZ;

CREATE TABLE user_sessions (
    token_hash TEXT PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_user_sessions_user_id ON user_sessions(user_id);
CREATE INDEX idx_user_sessions_expires_at ON user_sessions(expires_at);
