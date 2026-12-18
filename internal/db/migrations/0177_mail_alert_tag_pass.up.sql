-- When the important-mail alerts last read the person's `avviso` tags. A tick reads them at most
-- once a day: a tick never re-reads two months of mail. NULL is never, so the first tick with the
-- decision model on reads them. Slot measured with `ls internal/db/migrations/ | tail -1`: 0176
-- was the head.
ALTER TABLE aura.mail_alert_settings ADD COLUMN tags_read_at timestamptz;
