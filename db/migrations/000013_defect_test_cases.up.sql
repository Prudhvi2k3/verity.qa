CREATE TABLE IF NOT EXISTS defect_test_cases (
    defect_id    BIGINT NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    added_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (defect_id, test_case_id)
);

CREATE INDEX IF NOT EXISTS idx_defect_test_cases_tc ON defect_test_cases (test_case_id);

INSERT INTO defect_test_cases (defect_id, test_case_id)
SELECT id, test_case_id
FROM defects
WHERE test_case_id IS NOT NULL
ON CONFLICT (defect_id, test_case_id) DO NOTHING;
