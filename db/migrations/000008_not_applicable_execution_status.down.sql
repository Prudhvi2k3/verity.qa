UPDATE test_executions
SET status = 'Not run'
WHERE status = 'Not applicable';

ALTER TABLE test_executions
    DROP CONSTRAINT IF EXISTS test_executions_status_check;

ALTER TABLE test_executions
    ADD CONSTRAINT test_executions_status_check
        CHECK (status IN ('Passed', 'Failed', 'Blocked', 'In progress', 'Not run'));
