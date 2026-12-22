-- Project-level reusable test case suite.
-- Test cases assigned to a project are automatically copied into every new
-- testing instance for that project in the plain ('Not run') state.

CREATE TABLE project_test_cases (
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    added_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, test_case_id)
);

CREATE INDEX idx_project_test_cases_test_case_id ON project_test_cases(test_case_id);

-- Backfill existing project-to-test-case associations from existing testing instances.
INSERT INTO project_test_cases (project_id, test_case_id)
SELECT DISTINCT ti.project_id, tic.test_case_id
FROM test_instance_cases tic
JOIN testing_instances ti ON ti.id = tic.testing_instance_id
ON CONFLICT DO NOTHING;
