DROP TABLE IF EXISTS release_testing_instances;
DROP TABLE IF EXISTS releases;

DROP INDEX IF EXISTS idx_requirements_status;

ALTER TABLE requirements
    DROP COLUMN IF EXISTS created_by,
    DROP COLUMN IF EXISTS status,
    DROP COLUMN IF EXISTS priority,
    DROP COLUMN IF EXISTS title;
