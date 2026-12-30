-- An older sweep would read a job's id as a pause's, so the jobs still to be told go: their answers
-- are in the chat. The other notices stay.
DELETE FROM aura.push_notices WHERE kind = 'job';
ALTER TABLE aura.push_notices
    DROP CONSTRAINT push_notices_kind_check,
    ADD CONSTRAINT push_notices_kind_check CHECK (kind IN ('waiting', 'run'));
