ALTER TABLE test_cases
    ADD COLUMN IF NOT EXISTS scenario_type VARCHAR(40) NOT NULL DEFAULT 'Positive';

ALTER TABLE test_case_versions
    ADD COLUMN IF NOT EXISTS scenario_type VARCHAR(40) NOT NULL DEFAULT 'Positive';
