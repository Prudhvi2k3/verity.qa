ALTER TABLE test_cases
    ADD COLUMN IF NOT EXISTS origin_project_id BIGINT NULL REFERENCES projects(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_test_cases_origin_project_id ON test_cases (origin_project_id);

-- Backfill origin_project_id for already-private test cases and for test cases
-- belonging exclusively to a single project currently marked 'private'.
UPDATE test_cases
SET origin_project_id = project_id
WHERE project_id IS NOT NULL AND origin_project_id IS NULL;

UPDATE test_cases tc
SET origin_project_id = ptc.project_id,
    project_id = ptc.project_id
FROM project_test_cases ptc
JOIN projects p ON p.id = ptc.project_id
WHERE tc.id = ptc.test_case_id
  AND tc.origin_project_id IS NULL
  AND p.test_cases_visibility = 'private'
  AND NOT EXISTS (
      SELECT 1 FROM project_test_cases ptc2
      WHERE ptc2.test_case_id = tc.id AND ptc2.project_id <> ptc.project_id
  );
