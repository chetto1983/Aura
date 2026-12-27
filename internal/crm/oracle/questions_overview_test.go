//go:build crm_oracle

package oracle

const (
	aggregate = "aggregate-opportunities-tool"
	activity  = "list-activity-tool"
	summary   = "get-crm-summary-tool"
)

func (q *questions) overview() {
	q.totals()
	q.histories()
	q.settings()
}

func (q *questions) totals() {
	d := q.d
	q.ask("summary-in-rome", summary, nil, bruno)
	q.ask("summary-in-utc", summary, nil, carla)
	q.ask("summary-in-the-far-east", summary, nil, dario)
	q.ask("summary-argument-nobody-declared", summary, m{"verbose": true})
	q.ask("pipeline-by-stage", aggregate, m{"group_by": "stage"})
	q.ask("pipeline-by-company", aggregate, m{"group_by": "company"})
	q.ask("pipeline-from-a-day", aggregate, m{"group_by": "stage", "date_from": d.day(-45)})
	q.ask("pipeline-to-a-day", aggregate, m{"group_by": "company", "date_to": d.day(-45)})
	// The deal created at 23:30 UTC of that day, which in Rome is the next.
	q.ask("pipeline-of-a-day-in-rome", aggregate, m{"group_by": "stage", "date_from": d.day(-20), "date_to": d.day(-20)}, bruno)
	q.ask("pipeline-of-a-day-in-utc", aggregate, m{"group_by": "stage", "date_from": d.day(-20), "date_to": d.day(-20)}, elena)
	q.none("pipeline-of-the-next-day-in-rome", aggregate, m{"group_by": "stage", "date_from": d.day(-19), "date_to": d.day(-19)}, bruno)
	q.none("pipeline-of-days-with-nothing", aggregate, m{"group_by": "company", "date_from": "2020-01-01", "date_to": "2020-12-31"})
	q.refuse("pipeline-ending-before-it-starts", aggregate, m{"group_by": "stage", "date_from": d.day(-1), "date_to": d.day(-2)})
	q.refuse("pipeline-from-a-day-that-does-not-exist", aggregate, m{"group_by": "stage", "date_from": "2026-02-30"})
	q.ask("pipeline-argument-nobody-declared", aggregate, m{"group_by": "stage", "stage": "Prospezione"})
	q.refuse("pipeline-from-a-moment", aggregate, m{"group_by": "stage", "date_from": d.moment(-20, "10:00")})
	q.refuse("pipeline-by-nothing", aggregate, nil)
	q.refuse("pipeline-by-unknown", aggregate, m{"group_by": "contact"})
}

func (q *questions) histories() {
	d := q.d
	// The cockpit's (internal/agent/mcptools/crm_caller.go): thirty days of one record.
	of := func(kind, key string) m {
		return m{"record_type": kind, "record_id": d.id(kind, key), "days": 30, "page": 1}
	}
	q.ask("history", activity, nil, anna)
	q.ask("history-last-page", activity, m{"days": 30, "page": 4}, dario)
	q.none("history-past-the-end", activity, m{"days": 30, "page": 50}, anna)
	q.refuse("history-for-a-member", activity, nil, bruno)
	q.refuse("history-of-a-kind-for-a-member", activity, m{"record_type": "opportunity"}, carla)
	q.refuse("history-of-thirty-one-days", activity, m{"days": 31})
	q.refuse("history-of-no-days", activity, m{"days": 0})
	q.ask("history-of-a-day", activity, m{"days": 1}, anna)
	q.refuse("history-page-zero", activity, m{"page": 0}, anna)
	q.ask("history-argument-nobody-declared", activity, m{"record_type": "note", "record_id": d.id("note", "sola"), "days": 30, "event": "created"})
	q.refuse("history-of-an-id-nobody-has", activity, m{"record_type": "company", "record_id": "01zzzzzzzzzzzzzzzzzzzzzzzz"})
	q.ask("history-of-a-kind", activity, m{"record_type": "opportunity", "days": 30}, dario)
	q.ask("history-of-a-company", activity, of("company", "agora"), anna)
	q.ask("history-of-a-company-made-over-rest", activity, of("company", "zeta"))
	q.ask("history-of-a-company-updated-over-rest", activity, of("company", "nord"))
	q.ask("history-of-a-person", activity, of("people", "4"))
	q.ask("history-of-a-person-made-over-rest", activity, of("people", "importata"))
	q.ask("history-of-a-deal", activity, of("opportunity", "0"))
	q.ask("history-of-a-deal-on-a-deleted-stage", activity, of("opportunity", "26"))
	q.ask("history-of-a-task", activity, of("task", "tre-giorni"))
	q.ask("history-of-a-task-linked-and-unlinked", activity, of("task", "scaduta"))
	q.ask("history-of-a-note", activity, of("note", "sola"))
	q.refuse("history-of-a-deleted-company", activity, of("company", "cancellata"))
	q.refuse("history-of-an-id-of-another-kind", activity, m{"record_type": "people", "record_id": d.id("company", "agora")})
	q.refuse("history-of-an-id-without-its-kind", activity, m{"record_id": d.id("company", "agora")})
	q.refuse("history-of-an-unknown-kind", activity, m{"record_type": "deal"})
}

func (q *questions) settings() {
	d := q.d
	get := func(route string) string { return "GET /api/v1/aura/" + route }
	options := func(entity, code string) string {
		return get("fields/" + entity + "/" + d.field(entity, code) + "/options")
	}
	q.ask("stages-for-an-administrator", get("stages"), nil, anna)
	q.ask("stages-for-a-member", get("stages"), nil, bruno)
	q.ask("fields-of-people", get("fields/people"), nil, anna)
	q.ask("fields-of-companies", get("fields/company"), nil, dario)
	q.ask("fields-of-deals-for-a-member", get("fields/opportunity"), nil, elena)
	q.refuse("fields-of-tasks", get("fields/task"), nil, anna)
	q.ask("options-of-a-choice", options("company", "zona"), nil, anna)
	q.ask("options-of-a-multiple-choice-for-a-member", options("company", "interessi"), nil, bruno)
	q.ask("options-of-a-hidden-field", options("opportunity", "origine"), nil, dario)
	q.ask("options-of-the-stage-field", options("opportunity", "stage"), nil, anna)
	q.ask("options-of-a-field-without-choices", options("people", "job_title"), nil, elena)
	q.refuse("options-of-a-field-nobody-has", get("fields/company/01zzzzzzzzzzzzzzzzzzzzzzzz/options"), nil, anna)
	q.refuse("options-of-a-field-of-another-kind", get("fields/people/"+d.field("company", "zona")+"/options"), nil, bruno)
}
