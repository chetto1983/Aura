UPDATE aura.mail_follows SET state = 'answered' WHERE state = 'undelivered';
ALTER TABLE aura.mail_follows DROP CONSTRAINT mail_follows_state_check;
ALTER TABLE aura.mail_follows ADD CONSTRAINT mail_follows_state_check
    CHECK (state IN ('open', 'answered', 'expired', 'dropped'));
