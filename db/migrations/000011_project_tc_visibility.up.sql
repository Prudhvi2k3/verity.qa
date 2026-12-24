ALTER TABLE projects
    ADD COLUMN IF NOT EXISTS test_cases_visibility VARCHAR(20) NOT NULL DEFAULT 'public';
