//go:build crm_oracle

package oracle

import (
	"net/http"
	"slices"
	"time"
)

// edit writes the history: saves of a person's click and of the agent's (source `mcp`), and saves
// over REST as the cockpit's import makes them (source `api`).
func (d *dataset) edit() {
	d.t.Helper()
	agora, deal := d.id("company", "agora"), d.id("opportunity", "0")
	for _, save := range []struct {
		by      person
		tool    string
		args    m
		headers map[string]string
	}{
		{bruno, "update-company-tool", m{"id": agora, "custom_fields": m{"dipendenti": 43, "settore": "Quadri elettrici"}}, agent},
		{anna, "update-company-tool", m{"id": agora, "account_owner_id": d.user(anna), "custom_fields": m{
			"icp": false, "etichette": l{"Cliente", "vip", "2026"}, "interessi": l{"Luci"}, "contratto_firmato": false, "zona": "Centro",
			"domains": l{"agora.example"}, "ultima_visita": d.moment(-2, "08:15"), "cliente_dal": d.day(-399), "profilo": "<p>Nuovo <em>testo</em></p>",
		}}, nil},
		{carla, "update-company-tool", m{"id": agora, "account_owner_id": d.user(bruno), "custom_fields": m{"icp": true, "fatturato": nil, "contratto_firmato": true}}, nil},
		{carla, "update-company-tool", m{"id": agora, "custom_fields": m{"fatturato": 1234567.89}}, worker},
		{elena, "update-people-tool", m{"id": d.id("people", "4"), "name": "Łukasz Esempio-Prova", "company_id": d.id("company", "nord"), "custom_fields": m{"job_title": "Capo magazzino"}}, agent},
		{bruno, "update-opportunity-tool", m{"id": deal, "custom_fields": m{"stage": "Qualificazione", "amount": 0.4}}, agent},
		{anna, "update-opportunity-tool", m{"id": deal, "name": "Trattativa 00 (rinnovo)", "contact_id": d.id("people", "1"), "custom_fields": m{"stage": "Proposta di valore"}}, nil},
		{dario, "update-opportunity-tool", m{"id": d.id("opportunity", "3"), "custom_fields": m{"close_date": d.day(2)}}, nil},
		{anna, "update-task-tool", m{"id": d.id("task", "tre-giorni"), "assignee_ids": l{d.user(anna), d.user(bruno)}, "company_ids": d.idsOf("company", "agora"), "custom_fields": m{"priority": "Alta"}}, agent},
		{bruno, "attach-task-to-entities-tool", m{"id": d.id("task", "scaduta"), "opportunity_ids": d.idsOf("opportunity", "0", "2")}, agent},
		{bruno, "detach-task-from-entities-tool", m{"id": d.id("task", "scaduta"), "opportunity_ids": d.idsOf("opportunity", "2")}, agent},
		{elena, "update-note-tool", m{"id": d.id("note", "sola"), "title": "Nota sola, corretta", "custom_fields": m{"body": "Ancora **niente**"}}, nil},
		{elena, "attach-note-to-entities-tool", m{"id": d.id("note", "0"), "opportunity_ids": d.idsOf("opportunity", "0")}, worker},
	} {
		d.do(save.by, save.tool, save.args, save.headers)
	}
	// The same person twice, as an import that meets someone already there: created, then updated.
	for _, want := range []int{http.StatusCreated, http.StatusOK} {
		made := d.rest(carla, http.MethodPost, "people/upsert", m{
			"match": m{"field": "emails", "value": "importata@esempio.example"}, "merge": true, "name": "Importata Esempio", "company_id": d.id("company", "zeta"),
			"custom_fields": m{"emails": l{"importata@esempio.example", "seconda@esempio.example"}, "job_title": map[int]string{http.StatusCreated: "Tecnico", http.StatusOK: "Direttore"}[want]},
		}, want)
		if want == http.StatusCreated {
			d.keep("people", "importata", at(made, "data.id"))
		}
	}
	d.rest(bruno, http.MethodPost, "companies/upsert", m{
		"match": m{"field": "domains", "value": "acme-nord.example"}, "merge": true, "name": "Acme Nord", "custom_fields": m{"linkedin": l{"https://linkedin.example/nord"}},
	}, http.StatusOK)
}

// remove deletes one record of each kind, each one linked to records that stay.
func (d *dataset) remove() {
	d.t.Helper()
	d.do(anna, "delete-company-tool", m{"id": d.id("company", "cancellata")}, nil)
	d.do(bruno, "delete-people-tool", m{"id": d.id("people", "25")}, agent)
	d.do(carla, "delete-opportunity-tool", m{"id": d.id("opportunity", "19")}, nil)
	d.do(dario, "delete-task-tool", m{"id": d.id("task", "cancellata")}, nil)
	d.do(elena, "delete-note-tool", m{"id": d.id("note", "cancellata")}, agent)
}

// entities are the five kinds: the table, the type its history rows carry, and how long before the
// one made next each record is put.
var entities = []struct {
	table, subject string
	step           time.Duration
}{
	{"companies", "company", 4*24*time.Hour + 67*time.Minute},
	{"people", "people", 41*time.Hour + 61*time.Second},
	{"opportunities", "opportunity", 4*24*time.Hour + 71*time.Minute},
	{"tasks", "task", 53*time.Hour + 67*time.Second},
	{"notes", "note", 44*time.Hour + 71*time.Second},
}

// setDates spreads the records over the months before now, in an order that is neither the ids' nor
// the names', and each record's saves between its creation and its last change. No two records of a
// kind share a moment. The last made is written first, so that the order of the rows on disk is not
// the ids' either, and an answer in the order of the ids is one Relaticle asked for.
func (d *dataset) setDates() {
	d.t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	for _, entity := range entities {
		ids := scalars[string](d.t, d.db, "SELECT id FROM "+entity.table+" ORDER BY id")
		stride := 7
		if len(ids)%stride == 0 {
			stride = 5
		}
		for i, id := range slices.Backward(ids) {
			created := now.Add(-time.Duration(i*stride%len(ids))*entity.step - 47*time.Minute)
			saves := scalars[string](d.t, d.db, "SELECT batch_uuid::text FROM activity_log WHERE subject_type = $1 AND subject_id = $2 GROUP BY batch_uuid ORDER BY min(id)", entity.subject, id)
			last := created
			for n, save := range saves {
				last = created.Add(now.Sub(created) / 2 * time.Duration(n) / time.Duration(max(len(saves)-1, 1))).Truncate(time.Second)
				exec(d.t, d.db, "UPDATE activity_log SET created_at = $1, updated_at = $1 WHERE batch_uuid = $2::text::uuid", last, save)
			}
			exec(d.t, d.db, "UPDATE "+entity.table+" SET created_at = $1, updated_at = $2, deleted_at = CASE WHEN deleted_at IS NULL THEN NULL ELSE $2::timestamp END WHERE id = $3", created, last, id)
		}
	}
	old := d.today.AddDate(0, 0, -75).Add(9 * time.Hour)
	recent := d.today.AddDate(0, 0, -2).Add(9 * time.Hour)
	// What counts as activity on a deal: each of the three has one of the dates against the others.
	d.dateDeal("10", old, recent.Add(time.Minute), old)
	d.dateDeal("11", old.Add(time.Minute), old.Add(time.Hour), recent)
	d.dateDeal("12", recent.Add(2*time.Minute), recent.Add(2*time.Minute), old)
	// Created on one day in UTC and on the next in Rome.
	late := d.today.AddDate(0, 0, -20).Add(23*time.Hour + 30*time.Minute)
	d.dateDeal("13", late, late, late)
	// The deal on the stage that finishByHand deletes, whose history is asked within its thirty days.
	stranded := d.today.AddDate(0, 0, -9).Add(14 * time.Hour)
	d.dateDeal("26", stranded, stranded, stranded)
	for _, entity := range entities {
		for _, column := range []string{"created_at", "updated_at"} {
			if n := one[int64](d.t, d.db, "SELECT count(*) - count(DISTINCT "+column+") FROM "+entity.table); n != 0 {
				d.t.Fatalf("%d %s share a %s", n, entity.table, column)
			}
		}
	}
	// A save on the edge of what a question asks for would fall out of it while the questions run.
	if n := one[int64](d.t, d.db, `SELECT count(*) FROM activity_log, unnest(ARRAY[1, 7, 30]) days
		WHERE created_at BETWEEN $1::timestamp - make_interval(days => days) - interval '5 minutes' AND $1::timestamp - make_interval(days => days) + interval '65 minutes'`, now); n != 0 {
		d.t.Fatalf("%d saves are on the edge of 1, 7 or 30 days", n)
	}
}

func (d *dataset) dateDeal(key string, created, updated, saved time.Time) {
	d.t.Helper()
	id := d.id("opportunity", key)
	exec(d.t, d.db, "UPDATE opportunities SET created_at = $1, updated_at = $2 WHERE id = $3", created, updated, id)
	exec(d.t, d.db, "UPDATE activity_log SET created_at = $1, updated_at = $1 WHERE subject_id = $2", saved, id)
}

// finishByHand is what no call of Aura's can make: the time zones Relaticle reads and nobody sets,
// a stage deleted while a deal is on it, and a choice left as an empty text. The passwords are Relaticle's random ones.
func (d *dataset) finishByHand() {
	d.t.Helper()
	exec(d.t, d.db, "UPDATE users SET password = ''")
	for _, p := range askers {
		if p.Timezone != "" {
			exec(d.t, d.db, "UPDATE users SET timezone = $1 WHERE id = $2", p.Timezone, d.user(p))
		}
	}
	if n := exec(d.t, d.db, "DELETE FROM custom_field_options WHERE id = $1", d.option("opportunity", "stage", lostStage)); n != 1 {
		d.t.Fatalf("deleted %d options, want the lost stage", n)
	}
	if n := exec(d.t, d.db, "UPDATE custom_field_values SET string_value = '' WHERE entity_id = $1 AND custom_field_id = $2",
		d.id("company", "rossi"), d.field("company", "pagamento")); n != 1 {
		d.t.Fatalf("emptied %d choices, want one", n)
	}
}
