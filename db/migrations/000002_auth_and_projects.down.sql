DROP TABLE IF EXISTS user_sessions;

ALTER TABLE projects
    DROP COLUMN IF EXISTS archived_at,
    DROP CONSTRAINT IF EXISTS projects_status_check;

ALTER TABLE projects
    ADD CONSTRAINT projects_status_check
        CHECK (status IN ('Active', 'At risk', 'On hold', 'Completed'));

ALTER TABLE users
    DROP COLUMN IF EXISTS password_hash;
