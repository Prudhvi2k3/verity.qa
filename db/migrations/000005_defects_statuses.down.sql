ALTER TABLE defects
    DROP CONSTRAINT IF EXISTS defects_status_check;

ALTER TABLE defects
    ADD CONSTRAINT defects_status_check
        CHECK (status IN ('Open', 'In progress', 'Ready to retest', 'Closed'));
