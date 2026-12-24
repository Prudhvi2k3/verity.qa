DROP INDEX IF EXISTS idx_test_cases_project_id;

ALTER TABLE test_cases
    DROP COLUMN IF EXISTS project_id;
