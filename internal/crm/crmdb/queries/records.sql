-- name: WorkspaceFields :many
-- The custom fields in use, one row per option, a field without options once. Options of one rank
-- come the first made first: Relaticle has no order for them.
SELECT f.id, f.entity_type, f.code, f.name, f.type, f.validation_rules, f.settings AS field_settings,
       o.id AS option_id, o.name AS option_name, o.settings AS option_settings
  FROM custom_fields f
  LEFT JOIN custom_field_options o ON o.custom_field_id = f.id AND o.tenant_id = f.tenant_id
 WHERE f.tenant_id = sqlc.arg(workspace_id) AND f.active
 ORDER BY f.sort_order, f.id, o.sort_order, o.id;

-- name: EncryptedFields :many
-- Hidden ones too: what was saved in them stays in the history.
SELECT id, entity_type, code
  FROM custom_fields
 WHERE tenant_id = sqlc.arg(workspace_id) AND settings ->> 'encrypted' = 'true';

-- name: RecordValues :many
-- Those of hidden fields too: a record with one still says which fields are empty.
SELECT entity_type, entity_id, custom_field_id, string_value, text_value, boolean_value,
       integer_value, float_value, date_value, datetime_value, json_value
  FROM custom_field_values
 WHERE tenant_id = sqlc.arg(workspace_id) AND entity_id = ANY (sqlc.arg(ids)::char(26)[]);

-- name: FieldSettings :many
-- Every field of a kind of record, hidden ones too.
SELECT id, code, name, type, active, system_defined, settings
  FROM custom_fields
 WHERE tenant_id = sqlc.arg(workspace_id) AND entity_type = sqlc.arg(entity_type)
 ORDER BY sort_order, id;
