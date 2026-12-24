DROP INDEX IF EXISTS idx_test_cases_origin_project_id;

ALTER TABLE test_cases
    DROP COLUMN IF EXISTS origin_project_id;
