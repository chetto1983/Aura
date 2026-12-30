-- name: ColumnTypes :many
SELECT c.relname::text AS table_name, a.attname::text AS column_name,
       format_type(a.atttypid, a.atttypmod)::text AS kind
  FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
 WHERE c.relname = ANY (sqlc.arg(tables)::text[]) AND c.relkind = 'r'
   AND pg_table_is_visible(c.oid) AND a.attnum > 0 AND NOT a.attisdropped;

-- name: Tables :many
SELECT c.relname::text AS table_name
  FROM pg_catalog.pg_class c
 WHERE c.relkind IN ('r', 'p') AND c.relnamespace <> 'pg_catalog'::regnamespace AND pg_table_is_visible(c.oid)
 ORDER BY c.relname;
