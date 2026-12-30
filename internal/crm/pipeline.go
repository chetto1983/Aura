package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Amounts is how many deals, and what they are worth, to the cent.
type Amounts struct {
	Count       int         `json:"count"`
	TotalAmount json.Number `json:"total_amount"`
}

// PipelineRow is the deals of one stage or one company.
type PipelineRow struct {
	Label string `json:"label"`
	Amounts
}

// Aggregate is the pipeline, grouped one way.
type Aggregate struct {
	GroupBy     string        `json:"group_by"`
	Rows        []PipelineRow `json:"rows"`
	TotalCount  int           `json:"total_count"`
	TotalAmount json.Number   `json:"total_amount"`
	// Truncated is always false: every group is answered.
	Truncated bool `json:"truncated"`
}

// Count is how many live records of one kind there are.
type Count struct {
	Total int `json:"total"`
}

// TaskCounts are the tasks, and those not done that are late or due within seven days.
type TaskCounts struct {
	Total       int `json:"total"`
	Overdue     int `json:"overdue"`
	DueThisWeek int `json:"due_this_week"`
}

// SummaryDeals is the pipeline inside the summary.
type SummaryDeals struct {
	Total      int                `json:"total"`
	ByStage    map[string]Amounts `json:"by_stage"`
	TotalValue json.Number        `json:"total_pipeline_value"`
	Truncated  bool               `json:"truncated"`
}

// Today is the caller's day, and the time zone it was taken in.
type Today struct {
	Date     string `json:"date"`
	Timezone string `json:"timezone"`
}

// Summary is the CRM at a glance, on the caller's day.
type Summary struct {
	AsOf          Today        `json:"as_of"`
	Companies     Count        `json:"companies"`
	People        Count        `json:"people"`
	Opportunities SummaryDeals `json:"opportunities"`
	Tasks         TaskCounts   `json:"tasks"`
	Notes         Count        `json:"notes"`
}

// The labels of the deals that have no stage or no company, which the cockpit knows, and of those
// whose stage is gone: they are counted together, since the id of a stage is not for people to read.
const (
	noStage   = "Unspecified"
	goneStage = "Fase eliminata"
	noCompany = "No Company"
)

// Aggregate counts and sums the deals by `stage` or `company`, of those made from the day `from` to
// the day `to`, both whole days of the caller's.
func (s *Store) Aggregate(ctx context.Context, c Caller, by string, from, to *time.Time) (Aggregate, error) {
	if by != "stage" && by != "company" {
		return Aggregate{}, &InputError{"Si può raggruppare solo per stage o per company."}
	}
	if from != nil && to != nil && to.Before(*from) {
		return Aggregate{}, &InputError{"Il giorno date_to deve essere lo stesso di date_from, o venire dopo."}
	}
	zone, err := s.zone(c)
	if err != nil {
		return Aggregate{}, err
	}
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Aggregate{}, err
	}
	var since, before *time.Time
	if from != nil {
		begins, _ := dayIn(zone, *from)
		since = &begins
	}
	if to != nil {
		_, ends := dayIn(zone, *to)
		before = &ends
	}
	rows, total, err := s.deals(ctx, c, fields, by, since, before)
	if err != nil {
		return Aggregate{}, err
	}
	return Aggregate{GroupBy: by, Rows: rows, TotalCount: total.Count, TotalAmount: total.TotalAmount}, nil
}

// cents is a sum of amounts as it is written: added in numeric, to the cent, with no tail of zeros.
func cents(sum string) string { return "trim_scale(round(coalesce(" + sum + ", 0), 2))::text" }

// deals counts and sums the live deals made in [since, before), in one statement: a row for each
// stage or company, the most numerous first, and the total of all.
func (s *Store) deals(ctx context.Context, c Caller, fields customFields, by string, since, before *time.Time) ([]PipelineRow, Amounts, error) {
	q := &statement{}
	// An amount that is no finite number cannot be added, nor written in JSON.
	amount := "sum(a.float_value::numeric) FILTER (WHERE a.float_value > '-Infinity' AND a.float_value < 'Infinity')"
	joins := q.valueJoin("a", c.WorkspaceID, "opportunity", fields.coded("opportunity", "amount").ID)
	var label, group string
	if by == "company" {
		label, group = "coalesce(g.name, "+q.arg(noCompany)+"::text)", "g.id, g.name"
		joins += " LEFT JOIN companies g ON g.id = r.company_id AND " + q.live("g", "companies", c.WorkspaceID)
	} else {
		stage := fields.coded("opportunity", "stage").ID
		label = "CASE WHEN coalesce(v.string_value, '') = '' THEN " + q.arg(noStage) +
			"::text ELSE coalesce(g.name, " + q.arg(goneStage) + "::text) END"
		group = "1"
		joins += q.valueJoin("v", c.WorkspaceID, "opportunity", stage) +
			" LEFT JOIN custom_field_options g ON g.id = v.string_value AND g.custom_field_id = " + q.arg(stage)
	}
	made := ""
	if since != nil {
		made += " AND r.created_at >= " + q.arg(*since) + "::timestamp"
	}
	if before != nil {
		made += " AND r.created_at < " + q.arg(*before) + "::timestamp"
	}
	sql := "SELECT " + label + " AS label, count(*), " + cents(amount) + ", sum(count(*)) OVER ()::bigint, " +
		cents("sum("+amount+") OVER ()") + " FROM opportunities r" + joins + " WHERE " +
		q.live("r", "opportunities", c.WorkspaceID) + made + " GROUP BY " + group + " ORDER BY count(*) DESC, label, min(r.id)"
	found, err := s.db.Query(ctx, sql, q.args...)
	if err != nil {
		return nil, Amounts{}, fmt.Errorf("sum the deals: %w", err)
	}
	rows, total := []PipelineRow{}, Amounts{TotalAmount: "0"}
	var row PipelineRow
	var sum, all string
	_, err = pgx.ForEachRow(found, []any{&row.Label, &row.Count, &sum, &total.Count, &all}, func() error {
		row.TotalAmount, total.TotalAmount = json.Number(sum), json.Number(all)
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, Amounts{}, fmt.Errorf("sum the deals: %w", err)
	}
	return rows, total, nil
}

// doneNames are the names of the status that marks a task done, in the languages an installation may have been made in;
// the cockpit reads the same (web/src/crm/myTasks.ts).
var doneNames = []string{"Done", "Erledigt", "Hecha", "Terminé", "Completata"}

// Summary answers the CRM at a glance, with one statement for the counts and one for the pipeline.
func (s *Store) Summary(ctx context.Context, c Caller) (Summary, error) {
	zone, err := s.zone(c)
	if err != nil {
		return Summary{}, err
	}
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Summary{}, err
	}
	now := s.options.Now().In(zone)
	summary := Summary{AsOf: Today{Date: now.Format(time.DateOnly), Timezone: zone.String()}}
	if err := s.countRecords(ctx, c, fields, now, &summary); err != nil {
		return Summary{}, err
	}
	rows, total, err := s.deals(ctx, c, fields, "stage", nil, nil)
	if err != nil {
		return Summary{}, err
	}
	summary.Opportunities = SummaryDeals{Total: total.Count, TotalValue: total.TotalAmount, ByStage: map[string]Amounts{}}
	for _, row := range rows {
		summary.Opportunities.ByStage[row.Label] = row.Amounts
	}
	return summary, nil
}

// countRecords counts the live companies, people, notes and tasks. A task not done is late when its
// due day is before today in the caller's zone, and of the week when it falls in the seven days from
// today.
func (s *Store) countRecords(ctx context.Context, c Caller, fields customFields, now time.Time, into *Summary) error {
	today, _ := dayIn(now.Location(), now)
	week, _ := dayIn(now.Location(), now.AddDate(0, 0, 7))
	status := fields.coded("task", "status")
	done := []string{}
	for _, o := range status.Options {
		if slices.Contains(doneNames, o.Name) {
			done = append(done, o.ID)
		}
	}
	q := &statement{}
	live := func(table string) string {
		return "(SELECT count(*) FROM " + table + " t WHERE " + q.live("t", table, c.WorkspaceID) + ")"
	}
	counts := "SELECT " + live("companies") + ", " + live("people") + ", " + live("notes") + ", count(*)"
	open := "(s.string_value IS NULL OR s.string_value <> ALL (" + q.arg(done) + "::text[]))"
	from, until := q.arg(today)+"::timestamp", q.arg(week)+"::timestamp"
	sql := counts + ", count(*) FILTER (WHERE d.datetime_value < " + from + " AND " + open + ")" +
		", count(*) FILTER (WHERE d.datetime_value >= " + from + " AND d.datetime_value < " + until + " AND " + open + ")" +
		" FROM tasks r" + q.valueJoin("d", c.WorkspaceID, "task", fields.coded("task", "due_date").ID) +
		q.valueJoin("s", c.WorkspaceID, "task", status.ID) + " WHERE " + q.live("r", "tasks", c.WorkspaceID)
	err := s.db.QueryRow(ctx, sql, q.args...).Scan(&into.Companies.Total, &into.People.Total, &into.Notes.Total,
		&into.Tasks.Total, &into.Tasks.Overdue, &into.Tasks.DueThisWeek)
	if err != nil {
		return fmt.Errorf("count the records: %w", err)
	}
	return nil
}
