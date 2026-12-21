-- Extend test_cases with updated_by and test_case_versions with description,
-- and seed default test categories matching the QA reference workspace.

ALTER TABLE test_cases
    ADD COLUMN updated_by BIGINT REFERENCES users(id) ON DELETE RESTRICT;

ALTER TABLE test_case_versions
    ADD COLUMN description TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_test_cases_module ON test_cases(module);

INSERT INTO test_categories (name, description) VALUES
    ('Core workflows', 'End-to-end primary product workflows'),
    ('Access & permissions', 'Role-based access, invitations, and membership'),
    ('Search & filters', 'Querying, filtering, and sorting behavior'),
    ('Account security', 'Authentication, password recovery, and sessions'),
    ('Data & exports', 'Reporting, CSV/Excel exports, and data integrity')
ON CONFLICT (name) DO NOTHING;
