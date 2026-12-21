-- Expand defects.status check constraint to support Resolved and Reopened alongside existing statuses.

ALTER TABLE defects
    DROP CONSTRAINT IF EXISTS defects_status_check;

ALTER TABLE defects
    ADD CONSTRAINT defects_status_check
        CHECK (status IN ('Open', 'In progress', 'Resolved', 'Ready to retest', 'Closed', 'Reopened'));
