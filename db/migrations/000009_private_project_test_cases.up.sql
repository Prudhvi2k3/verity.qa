ALTER TABLE test_cases
    ADD COLUMN IF NOT EXISTS project_id BIGINT NULL REFERENCES projects(id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS idx_test_cases_project_id ON test_cases (project_id);
