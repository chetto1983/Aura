-- The calendar recipe is gone (0185), and so are its tools: a scheduled agent_job's consent to a
-- calendar__ tool can never be used again. 0185 deleted the calendar__ grants and policies but
-- not these consents (0165), so they go here; 0185 was already applied on the lab VM.
-- A task that sent through the PIM now calls Gofer's mail__ tools, which its consent never
-- covered: its next run is refused as outside the consent until the person approves it again.
-- starts_with, not LIKE 'calendar__%': in a LIKE pattern _ matches any character.
DELETE FROM aura.scheduler_task_consents WHERE starts_with(tool, 'calendar__');
