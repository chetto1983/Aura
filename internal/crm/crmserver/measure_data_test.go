//go:build db_integration && crm_measure

package crmserver_test

// largeCRM fills a database the service has just seeded with 20,000 companies, 50,000 people, 10,000
// deals, 5,000 tasks, 20,000 notes of about 2 KB and 200,000 rows of history, the same at every run.
// Every record is linked and every seeded field filled, so that no list or search reads less than it
// would on a CRM in use. The notes are made of fifty words, so each of these is in almost all of them;
// "pressostato" is in one note in five hundred.
var largeCRM = []string{
	`CREATE TEMP TABLE w AS SELECT id AS workspace, user_id AS owner FROM workspaces`,
	`CREATE TEMP TABLE f AS SELECT id, entity_type || '.' || code AS name FROM custom_fields`,
	`CREATE TEMP TABLE o AS SELECT o.id, f.code, o.sort_order AS place FROM custom_field_options o JOIN custom_fields f ON f.id = o.custom_field_id`,
	`CREATE TEMP TABLE words AS SELECT ARRAY['offerta','preventivo','consegna','macchina','ricambio','collaudo','fattura',
		'cliente','fornitore','riunione','telefonata','sopralluogo','impianto','manutenzione','garanzia','contratto','rinnovo',
		'sconto','pagamento','scadenza','magazzino','spedizione','installazione','assistenza','campione','listino','agente',
		'fiera','catalogo','brochure','trasferta','verbale','progetto','disegno','tornio','fresa','pressa','nastro','motore',
		'quadro','sensore','valvola','pompa','compressore','filtro','cuscinetto','ingranaggio','riduttore','inverter','trasmettitore'] AS w`,
	// A paragraph of 40 words picked by the note and the place, so that texts differ.
	`CREATE FUNCTION pg_temp.paragraph(n int, p int) RETURNS text LANGUAGE sql AS $$
		SELECT '<p>' || string_agg((SELECT w FROM words)[1 + ('x' || substr(md5(n || '-' || p || '-' || i), 1, 6))::bit(24)::int % 50], ' ' ORDER BY i)
			|| '.</p>' FROM generate_series(1, 40) i $$`,

	`INSERT INTO companies (id, workspace_id, creator_id, account_owner_id, name, creation_source, created_at, updated_at)
		SELECT 'mc' || lpad(n::text, 24, '0'), workspace, owner, owner, 'Azienda ' || initcap(substr(md5(n::text), 1, 8)) || ' ' || n || ' Srl',
			'web', timestamp '2026-01-01' + n * interval '20 minutes', timestamp '2026-01-01' + n * interval '20 minutes'
		FROM w, generate_series(1, 20000) n`,
	`INSERT INTO people (id, workspace_id, creator_id, company_id, name, creation_source, created_at, updated_at)
		SELECT 'mp' || lpad(n::text, 24, '0'), workspace, owner, 'mc' || lpad((1 + n % 20000)::text, 24, '0'),
			'Persona ' || initcap(substr(md5('p' || n), 1, 10)), 'web', timestamp '2026-01-01' + n * interval '8 minutes',
			timestamp '2026-01-01' + n * interval '8 minutes'
		FROM w, generate_series(1, 50000) n`,
	`INSERT INTO opportunities (id, workspace_id, creator_id, company_id, contact_id, name, creation_source, created_at, updated_at)
		SELECT 'mo' || lpad(n::text, 24, '0'), workspace, owner, 'mc' || lpad((1 + n % 20000)::text, 24, '0'),
			'mp' || lpad((1 + n * 3 % 50000)::text, 24, '0'), 'Trattativa ' || n, 'web',
			timestamp '2026-01-01' + n * interval '40 minutes', timestamp '2026-01-01' + n * interval '40 minutes'
		FROM w, generate_series(1, 10000) n`,
	`INSERT INTO tasks (id, workspace_id, creator_id, title, creation_source, created_at, updated_at)
		SELECT 'mt' || lpad(n::text, 24, '0'), workspace, owner, 'Richiamare ' || n, 'web',
			timestamp '2026-01-01' + n * interval '80 minutes', timestamp '2026-01-01' + n * interval '80 minutes'
		FROM w, generate_series(1, 5000) n`,
	`INSERT INTO notes (id, workspace_id, creator_id, title, creation_source, created_at, updated_at)
		SELECT 'mn' || lpad(n::text, 24, '0'), workspace, owner, 'Nota di visita ' || n, 'web',
			timestamp '2026-01-01' + n * interval '20 minutes', timestamp '2026-01-01' + n * interval '20 minutes'
		FROM w, generate_series(1, 20000) n`,
	`INSERT INTO noteables (note_id, noteable_type, noteable_id)
		SELECT 'mn' || lpad(n::text, 24, '0'), 'company', 'mc' || lpad(n::text, 24, '0') FROM generate_series(1, 20000) n`,
	`INSERT INTO taskables (task_id, taskable_type, taskable_id)
		SELECT 'mt' || lpad(n::text, 24, '0'), 'company', 'mc' || lpad(n::text, 24, '0') FROM generate_series(1, 5000) n`,
	`INSERT INTO task_user (task_id, user_id) SELECT 'mt' || lpad(n::text, 24, '0'), owner FROM w, generate_series(1, 5000) n`,

	`CREATE TEMP TABLE v (entity_type text, entity_id text, field text, string_value text, text_value text,
		boolean_value boolean, float_value float8, date_value date, datetime_value timestamp, json_value json)`,
	`INSERT INTO v (entity_type, entity_id, field, json_value) SELECT 'company', 'mc' || lpad(n::text, 24, '0'), 'company.domains',
		json_build_array('azienda' || n || '.example') FROM generate_series(1, 20000) n`,
	`INSERT INTO v (entity_type, entity_id, field, boolean_value) SELECT 'company', 'mc' || lpad(n::text, 24, '0'), 'company.icp', n % 3 = 0
		FROM generate_series(1, 20000) n`,
	`INSERT INTO v (entity_type, entity_id, field, json_value) SELECT 'people', 'mp' || lpad(n::text, 24, '0'), 'people.emails',
		json_build_array('persona' || n || '@azienda' || (1 + n % 20000) || '.example') FROM generate_series(1, 50000) n`,
	`INSERT INTO v (entity_type, entity_id, field, json_value) SELECT 'people', 'mp' || lpad(n::text, 24, '0'), 'people.phone_number',
		json_build_array('+39 02 ' || lpad((n * 7919 % 10000000)::text, 7, '0')) FROM generate_series(1, 50000) n`,
	`INSERT INTO v (entity_type, entity_id, field, text_value) SELECT 'people', 'mp' || lpad(n::text, 24, '0'), 'people.job_title',
		(ARRAY['Responsabile acquisti','Titolare','Direttore di produzione','Ufficio tecnico','Amministrazione'])[1 + n % 5]
		FROM generate_series(1, 50000) n`,
	`INSERT INTO v (entity_type, entity_id, field, float_value) SELECT 'opportunity', 'mo' || lpad(n::text, 24, '0'), 'opportunity.amount',
		(n * 137 % 90000) + 0.5 FROM generate_series(1, 10000) n`,
	`INSERT INTO v (entity_type, entity_id, field, date_value) SELECT 'opportunity', 'mo' || lpad(n::text, 24, '0'), 'opportunity.close_date',
		date '2026-01-01' + n % 500 FROM generate_series(1, 10000) n`,
	`INSERT INTO v (entity_type, entity_id, field, string_value) SELECT 'opportunity', 'mo' || lpad(n::text, 24, '0'), 'opportunity.stage', o.id
		FROM generate_series(1, 10000) n JOIN o ON o.code = 'stage' AND o.place = n % 10`,
	`INSERT INTO v (entity_type, entity_id, field, string_value) SELECT 'task', 'mt' || lpad(n::text, 24, '0'), 'task.status', o.id
		FROM generate_series(1, 5000) n JOIN o ON o.code = 'status' AND o.place = n % 3`,
	`INSERT INTO v (entity_type, entity_id, field, datetime_value) SELECT 'task', 'mt' || lpad(n::text, 24, '0'), 'task.due_date',
		timestamp '2026-10-01' + n * interval '1 hour' FROM generate_series(1, 5000) n`,
	`INSERT INTO v (entity_type, entity_id, field, text_value) SELECT 'note', 'mn' || lpad(n::text, 24, '0'), 'note.body',
		pg_temp.paragraph(n, 1) || pg_temp.paragraph(n, 2) || pg_temp.paragraph(n, 3) || pg_temp.paragraph(n, 4) || pg_temp.paragraph(n, 5)
			|| CASE WHEN n % 500 = 0 THEN '<p>pressostato</p>' ELSE '' END
		FROM generate_series(1, 20000) n`,
	`INSERT INTO custom_field_values (id, tenant_id, entity_type, entity_id, custom_field_id, string_value, text_value,
			boolean_value, float_value, date_value, datetime_value, json_value)
		SELECT 'mv' || lpad(row_number() OVER ()::text, 24, '0'), w.workspace, v.entity_type, v.entity_id, f.id, v.string_value,
			v.text_value, v.boolean_value, v.float_value, v.date_value, v.datetime_value, v.json_value
		FROM w, v JOIN f ON f.name = v.field`,

	`INSERT INTO activity_log (workspace_id, log_name, description, subject_type, subject_id, event, causer_type, causer_id,
			attribute_changes, properties, created_at, updated_at, batch_uuid)
		SELECT workspace, 'crm', 'custom_field_changes', 'company', 'mc' || lpad((1 + n % 20000)::text, 24, '0'), 'custom_field_changes',
			'user', owner, '[]', '{"custom_field_changes":[{"code":"icp","label":"ICP","type":"toggle","old":{"value":null,"label":"-"},"new":{"value":true,"label":"Si"}}],"source":"mcp"}',
			now() - (200000 - n) * interval '2 minutes', now() - (200000 - n) * interval '2 minutes', md5(n::text)::uuid
		FROM w, generate_series(1, 200000) n`,
}
