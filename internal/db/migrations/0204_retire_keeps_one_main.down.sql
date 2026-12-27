-- 0204 down: the function as 0144 wrote it.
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
