-- Extend testing_instances with description, target_date, and Paused status;
-- extend test_executions with actual_result.

ALTER TABLE testing_instances
    ADD COLUMN description TEXT NOT NULL DEFAULT '',
    ADD COLUMN target_date DATE;

ALTER TABLE testing_instances
    DROP CONSTRAINT IF EXISTS testing_instances_status_check;

ALTER TABLE testing_instances
    ADD CONSTRAINT testing_instances_status_check
        CHECK (status IN ('Not started', 'In progress', 'Paused', 'Completed', 'Blocked'));

ALTER TABLE test_executions
    ADD COLUMN actual_result TEXT NOT NULL DEFAULT '';
