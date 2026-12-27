-- An older sweep would read a run's id as a pause's, so the runs still to be told go: their results
-- are in the conversation. What waits for the person stays.
DELETE FROM aura.push_notices WHERE kind = 'run';
ALTER TABLE aura.push_notices
    DROP CONSTRAINT push_notices_kind_check,
    ADD CONSTRAINT push_notices_kind_check CHECK (kind = 'waiting');
