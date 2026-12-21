DROP INDEX IF EXISTS idx_test_cases_module;

ALTER TABLE test_case_versions
    DROP COLUMN IF EXISTS description;

ALTER TABLE test_cases
    DROP COLUMN IF EXISTS updated_by;
