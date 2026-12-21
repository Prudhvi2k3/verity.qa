-- Initial relational schema for Verity QA Management System.
-- Supports ~50 projects, users/roles, reusable versioned test cases,
-- test plans, testing instances, execution history, defects, evidence,
-- requirements traceability, and audit logging.

CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    initials VARCHAR(4) NOT NULL,
    avatar_tone VARCHAR(20) NOT NULL DEFAULT 'indigo',
    role VARCHAR(30) NOT NULL DEFAULT 'qa_engineer'
        CHECK (role IN ('admin', 'qa_lead', 'qa_engineer', 'developer', 'viewer')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE projects (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(20) NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    owner_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status VARCHAR(20) NOT NULL DEFAULT 'Active'
        CHECK (status IN ('Active', 'At risk', 'On hold', 'Completed')),
    initials VARCHAR(4) NOT NULL DEFAULT '',
    avatar_tone VARCHAR(20) NOT NULL DEFAULT 'indigo',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_projects_status ON projects(status);
CREATE INDEX idx_projects_owner_id ON projects(owner_id);
CREATE INDEX idx_projects_updated_at ON projects(updated_at DESC);

CREATE TABLE project_members (
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    project_role VARCHAR(30) NOT NULL DEFAULT 'qa_engineer'
        CHECK (project_role IN ('project_owner', 'qa_lead', 'qa_engineer', 'developer', 'viewer')),
    added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, user_id)
);

CREATE INDEX idx_project_members_user_id ON project_members(user_id);

CREATE TABLE test_categories (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE test_cases (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(20) NOT NULL UNIQUE,
    category_id BIGINT NOT NULL REFERENCES test_categories(id) ON DELETE RESTRICT,
    module TEXT NOT NULL DEFAULT '',
    priority VARCHAR(20) NOT NULL DEFAULT 'Medium'
        CHECK (priority IN ('Critical', 'High', 'Medium', 'Low')),
    status VARCHAR(20) NOT NULL DEFAULT 'Draft'
        CHECK (status IN ('Draft', 'In review', 'Approved', 'Archived')),
    current_version_number INT NOT NULL DEFAULT 1 CHECK (current_version_number >= 1),
    created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_test_cases_category_id ON test_cases(category_id);
CREATE INDEX idx_test_cases_status ON test_cases(status);
CREATE INDEX idx_test_cases_priority ON test_cases(priority);
CREATE INDEX idx_test_cases_updated_at ON test_cases(updated_at DESC);

-- Immutable version snapshots so updating a reusable test case never alters historical executions.
CREATE TABLE test_case_versions (
    id BIGSERIAL PRIMARY KEY,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    version_number INT NOT NULL CHECK (version_number >= 1),
    title TEXT NOT NULL,
    preconditions TEXT NOT NULL DEFAULT '',
    test_inputs TEXT NOT NULL DEFAULT '',
    steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    expected_result TEXT NOT NULL DEFAULT '',
    created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (test_case_id, version_number)
);

CREATE INDEX idx_test_case_versions_test_case_id ON test_case_versions(test_case_id);

CREATE TABLE test_plans (
    id BIGSERIAL PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    release_version TEXT NOT NULL DEFAULT '',
    target_date DATE,
    status VARCHAR(20) NOT NULL DEFAULT 'Draft'
        CHECK (status IN ('Draft', 'In progress', 'Completed', 'Archived')),
    created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_test_plans_project_id ON test_plans(project_id);
CREATE INDEX idx_test_plans_status ON test_plans(status);

CREATE TABLE testing_instances (
    id BIGSERIAL PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    test_plan_id BIGINT REFERENCES test_plans(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    build_version TEXT NOT NULL DEFAULT '',
    environment TEXT NOT NULL DEFAULT '',
    cycle_label TEXT NOT NULL DEFAULT '',
    owner_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status VARCHAR(20) NOT NULL DEFAULT 'In progress'
        CHECK (status IN ('Not started', 'In progress', 'Completed', 'Blocked')),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_testing_instances_project_id ON testing_instances(project_id);
CREATE INDEX idx_testing_instances_test_plan_id ON testing_instances(test_plan_id);
CREATE INDEX idx_testing_instances_status ON testing_instances(status);

CREATE TABLE test_instance_cases (
    id BIGSERIAL PRIMARY KEY,
    testing_instance_id BIGINT NOT NULL REFERENCES testing_instances(id) ON DELETE CASCADE,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE RESTRICT,
    test_case_version_id BIGINT NOT NULL REFERENCES test_case_versions(id) ON DELETE RESTRICT,
    assignee_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    display_order INT NOT NULL DEFAULT 0,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (testing_instance_id, test_case_id)
);

CREATE INDEX idx_test_instance_cases_instance_id ON test_instance_cases(testing_instance_id);
CREATE INDEX idx_test_instance_cases_test_case_id ON test_instance_cases(test_case_id);
CREATE INDEX idx_test_instance_cases_assignee_id ON test_instance_cases(assignee_id);

CREATE TABLE test_executions (
    id BIGSERIAL PRIMARY KEY,
    test_instance_case_id BIGINT NOT NULL REFERENCES test_instance_cases(id) ON DELETE CASCADE,
    test_case_version_id BIGINT NOT NULL REFERENCES test_case_versions(id) ON DELETE RESTRICT,
    executed_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status VARCHAR(20) NOT NULL
        CHECK (status IN ('Passed', 'Failed', 'Blocked', 'In progress', 'Not run')),
    notes TEXT NOT NULL DEFAULT '',
    executed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_test_executions_instance_case_id ON test_executions(test_instance_case_id);
CREATE INDEX idx_test_executions_status ON test_executions(status);
CREATE INDEX idx_test_executions_executed_at ON test_executions(executed_at DESC);

CREATE TABLE defects (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(20) NOT NULL UNIQUE,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    test_execution_id BIGINT REFERENCES test_executions(id) ON DELETE SET NULL,
    test_case_id BIGINT REFERENCES test_cases(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    expected_behavior TEXT NOT NULL DEFAULT '',
    actual_behavior TEXT NOT NULL DEFAULT '',
    reproduction_steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    severity VARCHAR(20) NOT NULL DEFAULT 'Medium'
        CHECK (severity IN ('Critical', 'High', 'Medium', 'Low')),
    priority VARCHAR(10) NOT NULL DEFAULT 'P2'
        CHECK (priority IN ('P1', 'P2', 'P3', 'P4')),
    status VARCHAR(25) NOT NULL DEFAULT 'Open'
        CHECK (status IN ('Open', 'In progress', 'Ready to retest', 'Closed')),
    assignee_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reported_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_defects_project_id ON defects(project_id);
CREATE INDEX idx_defects_status ON defects(status);
CREATE INDEX idx_defects_severity ON defects(severity);
CREATE INDEX idx_defects_assignee_id ON defects(assignee_id);
CREATE INDEX idx_defects_test_case_id ON defects(test_case_id);

CREATE TABLE evidence_attachments (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(20) NOT NULL UNIQUE,
    test_execution_id BIGINT REFERENCES test_executions(id) ON DELETE CASCADE,
    defect_id BIGINT REFERENCES defects(id) ON DELETE CASCADE,
    file_name TEXT NOT NULL,
    content_type TEXT NOT NULL,
    file_size_bytes BIGINT NOT NULL CHECK (file_size_bytes >= 0),
    storage_key TEXT NOT NULL,
    uploaded_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (test_execution_id IS NOT NULL OR defect_id IS NOT NULL)
);

CREATE INDEX idx_evidence_execution_id ON evidence_attachments(test_execution_id);
CREATE INDEX idx_evidence_defect_id ON evidence_attachments(defect_id);

CREATE TABLE requirements (
    id BIGSERIAL PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    code VARCHAR(20) NOT NULL,
    description TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, code)
);

CREATE INDEX idx_requirements_project_id ON requirements(project_id);

CREATE TABLE requirement_test_cases (
    requirement_id BIGINT NOT NULL REFERENCES requirements(id) ON DELETE CASCADE,
    test_case_id BIGINT NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,
    PRIMARY KEY (requirement_id, test_case_id)
);

CREATE INDEX idx_requirement_test_cases_test_case_id ON requirement_test_cases(test_case_id);

CREATE TABLE audit_logs (
    id BIGSERIAL PRIMARY KEY,
    actor_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    project_id BIGINT REFERENCES projects(id) ON DELETE SET NULL,
    entity_type VARCHAR(50) NOT NULL,
    entity_id BIGINT NOT NULL,
    action VARCHAR(50) NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_entity ON audit_logs(entity_type, entity_id);
CREATE INDEX idx_audit_logs_project_id ON audit_logs(project_id);
CREATE INDEX idx_audit_logs_created_at ON audit_logs(created_at DESC);
