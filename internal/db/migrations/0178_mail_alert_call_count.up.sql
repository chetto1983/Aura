-- The important-mail alerts' decision calls of the person's day: every call started, answered or
-- not, counted since model_calls_since, the midnight that began the day in their zone. A tick takes
-- each call with one upsert before making it, and past 200 the baseline decides. Slot measured with `ls internal/db/migrations/ | tail -1`: 0177 was the head.
ALTER TABLE aura.mail_alert_settings
    ADD COLUMN model_calls integer NOT NULL DEFAULT 0 CHECK (model_calls >= 0),
    ADD COLUMN model_calls_since timestamptz;
