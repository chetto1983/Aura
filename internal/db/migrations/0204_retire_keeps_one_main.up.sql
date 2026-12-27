-- 0204: the legacy `local` retirement of 0144 moves its conversations to a person who may
-- already have a main chat, which 0203's unique index refuses.
CREATE OR REPLACE FUNCTION aura.retire_legacy_local_rows(target uuid) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog
    AS $$
DECLARE
    source uuid;
BEGIN
    SELECT id INTO source FROM aura.identities WHERE name = 'local' AND kind = 'system';
    IF source IS NULL THEN
        RETURN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM aura.identities WHERE id = target AND kind = 'user') THEN
        RAISE EXCEPTION 'retire_legacy_local_rows: % is not a user identity', target
            USING ERRCODE = 'invalid_parameter_value';
    END IF;

    -- A person has one main chat (0203). Where both have one, the person's own stays it and
    -- local's moves as an ordinary chat, with everything in it.
    UPDATE aura.conversations SET kind = 'chat'
     WHERE identity_id = source AND kind = 'main'
       AND EXISTS (SELECT 1 FROM aura.conversations
                    WHERE identity_id = target AND kind = 'main');

    UPDATE aura.conversations SET identity_id = target WHERE identity_id = source;

    WITH moved_assets AS (
        UPDATE aura.assets SET identity_id = target WHERE identity_id = source
    ), moved_jobs AS (
        UPDATE aura.ingestion_jobs SET identity_id = target WHERE identity_id = source
    )
    UPDATE aura.ingestion_events SET identity_id = target WHERE identity_id = source;

    UPDATE aura.assets
       SET object_key = replace(object_key, source::text, target::text)
     WHERE identity_id = target
       AND object_key LIKE '%' || source::text || '%'
       AND status IN ('deleted', 'canceled', 'failed', 'refused');

    UPDATE aura.telegram_accounts SET identity_id = target WHERE identity_id = source;
END;
$$;
