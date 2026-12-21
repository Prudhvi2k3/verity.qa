ALTER TABLE test_executions
    DROP COLUMN IF EXISTS actual_result;

ALTER TABLE testing_instances
    DROP CONSTRAINT IF EXISTS testing_instances_status_check;

ALTER TABLE testing_instances
    ADD CONSTRAINT testing_instances_status_check
        CHECK (status IN ('Not started', 'In progress', 'Completed', 'Blocked'));

ALTER TABLE testing_instances
    DROP COLUMN IF EXISTS target_date,
    DROP COLUMN IF EXISTS description;
