-- The accounts whose inbox the important-mail alerts already settled once. A tick that meets an
-- account not in the list settles its two days as seen instead of judging them: an account added
-- after the switch-on has a backlog, not news. An account empty at switch-on is listed too, so its
-- first mail is judged. Slot measured with `ls internal/db/migrations/ | tail -1`: 0175 was the head.
ALTER TABLE aura.mail_alert_settings
    ADD COLUMN known_accounts text[] NOT NULL DEFAULT '{}';
