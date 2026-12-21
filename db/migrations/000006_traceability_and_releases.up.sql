-- Extend requirements with title, priority, status, and created_by;
-- add releases and release_testing_instances for release readiness assessments.

ALTER TABLE requirements
    ADD COLUMN title TEXT NOT NULL DEFAULT '',
    ADD COLUMN priority VARCHAR(20) NOT NULL DEFAULT 'Medium'
        CHECK (priority IN ('Critical', 'High', 'Medium', 'Low')),
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'Active'
        CHECK (status IN ('Draft', 'Active', 'Deprecated')),
    ADD COLUMN created_by BIGINT REFERENCES users(id) ON DELETE RESTRICT;

CREATE INDEX idx_requirements_status ON requirements(status);

CREATE TABLE releases (
    id BIGSERIAL PRIMARY KEY,
    project_id BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version VARCHAR(80) NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    target_date DATE,
    created_by BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, version)
);

CREATE INDEX idx_releases_project_id ON releases(project_id);
CREATE INDEX idx_releases_target_date ON releases(target_date);

CREATE TABLE release_testing_instances (
    release_id BIGINT NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
    testing_instance_id BIGINT NOT NULL REFERENCES testing_instances(id) ON DELETE CASCADE,
    PRIMARY KEY (release_id, testing_instance_id)
);

CREATE INDEX idx_release_instances_instance_id ON release_testing_instances(testing_instance_id);
