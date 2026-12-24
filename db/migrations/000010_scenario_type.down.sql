ALTER TABLE test_case_versions
    DROP COLUMN IF EXISTS scenario_type;

ALTER TABLE test_cases
    DROP COLUMN IF EXISTS scenario_type;
