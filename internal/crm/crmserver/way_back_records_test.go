//go:build crm_oracle && db_integration

package crmserver_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// writtenKind is one kind of record the Go service writes, as the calls that read it name it.
type writtenKind struct {
	entity, table, label, list string
	update                     string
	include                    []string
}

var writtenKinds = []writtenKind{
	{"company", "companies", "name", "list-companies-tool", "update-company-tool",
		[]string{"creator", "accountOwner", "people", "opportunities", "tasksCount", "notesCount"}},
	{"people", "people", "name", "list-people-tool", "update-people-tool", []string{"creator", "company", "tasksCount", "notesCount"}},
	{"opportunity", "opportunities", "name", "list-opportunities-tool", "update-opportunity-tool",
		[]string{"creator", "company", "contact", "tasksCount", "notesCount"}},
	{"task", "tasks", "title", "list-tasks-tool", "update-task-tool", []string{"creator", "assignees", "companies", "people", "opportunities"}},
	{"note", "notes", "title", "list-notes-tool", "update-note-tool", []string{"creator", "companies", "people", "opportunities"}},
}

// written is one record a call to the Go service made or changed.
type written struct {
	kind    writtenKind
	id      string
	label   string
	deleted bool
	// history says whether the writes left a line about it.
	history bool
}

// bothSides holds the questions of the way back with what each server answered them.
type bothSides struct {
	s         *service
	questions map[string]question
	ours      map[string]answer
	paced     map[string][]time.Time
}

// theRecordsComeBack plays on one database, on the recorded rows loaded again, every scenario whose name
// begins with one of the prefixes, asks the Go service what it now holds, and asks Relaticle the same on the
// same database. The scenarios are recorded each on a
// database of its own, so what is compared here is the two servers, not the recording.
func theRecordsComeBack(t *testing.T, s *service, pool *pgxpool.Pool, database, relaticle, goService, base string, prefixes ...string) {
	recording := crmtest.ReadRecording(t)
	tables := strings.Join(crmtest.Tables, ", ")
	// cache: what Relaticle keeps of the fields, for 60 s; on an installation it forgets it by itself.
	for _, sql := range []string{"TRUNCATE " + tables + " CASCADE", "TRUNCATE cache"} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	crmtest.LoadRows(t, database)
	swap(t, relaticle, goService, base+"/health")
	for _, person := range recording.People {
		s.meet(t, person.Email, map[string]any{"sub": person.Subject, "email": person.Email, "name": person.Name})
		waitForAccount(t, s, person.Email, person.Role)
	}

	before := crmtest.TakeSnapshot(t, pool)
	playOnOneDatabase(t, s, pool, prefixes)
	records := writtenBetween(t, before, crmtest.TakeSnapshot(t, pool))

	both := &bothSides{s: s, questions: map[string]question{}, ours: map[string]answer{}, paced: map[string][]time.Time{}}
	both.tellApart(t, records, recording)
	both.askOfTheWritten(t, records, recording)
	both.askTheRecorded(t)
	rows := crmtest.Rows(t, pool)

	swap(t, goService, relaticle, base+"/up")
	for _, person := range recording.People {
		waitForAccount(t, s, person.Email, person.Role)
	}
	theirs := both.askAgain(t)
	if !maps.Equal(crmtest.Rows(t, pool), rows) {
		t.Error("the read questions changed the rows")
	}
	listedSearchedAndTold(t, records, theirs)
	both.compare(t, pool, theirs)
}

// playOnOneDatabase makes the calls of every scenario to the Go service. A call that the recording
// shows saving may be refused here, where an earlier scenario holds the same email: it is counted and
// said, and so is a call that names a record such a refusal did not make.
func playOnOneDatabase(t *testing.T, s *service, pool *pgxpool.Pool, prefixes []string) {
	rows := string(crmtest.File(t, "rows.sql"))
	counts := map[string]int{}
	// The deletions come last: the others are about the records they take away.
	links := crmtest.Links{}
	for _, prefix := range prefixes {
		for _, name := range scenarioNames(t, prefix) {
			counts["scenarios"]++
			played := readScenario(t, name)
			restore := prepared(t, pool, played.Prepare)
			names, pairs := crmtest.NewNames(rows), crmtest.NewPairs()
			before := crmtest.TakeSnapshot(t, pool)
			for i, step := range played.Steps {
				counts["calls"]++
				headers, err := json.Marshal(step.Headers)
				if err != nil {
					t.Fatal(err)
				}
				names.Know(string(headers))
				names.Know(string(step.Arguments))
				ours, missing := markedOrNot(t, step, names, pairs, links)
				if missing != "" {
					counts["calls not made, their record was not"]++
					t.Logf("%s#%02d not made: %s", name, i+1, missing)
					continue
				}
				from := time.Now()
				got, err := s.askStep(t, ours)
				if err != nil {
					t.Fatalf("%s#%02d: %s was not answered: %v", name, i+1, step.Call, err)
				}
				names.Step(from, time.Now())
				after := crmtest.TakeSnapshot(t, pool)
				read := readTexts(got.Value)
				links.Learn(read)
				value := names.Mark(read)
				changed := asJSON(t, crmtest.Changes(t, before, after, names))
				before = after
				pairs.Bind(step.Answer, value)
				pairs.BindRows(step.Rows, changed)
				said := toldBy(&got)
				switch {
				case len(changed) > 0:
					counts["calls that wrote"]++
				case got.IsError && !step.IsError:
					counts["calls Relaticle took and Go refuses"]++
					t.Logf("%s#%02d refused here only: %s", name, i+1, said)
				case got.IsError:
					counts["calls refused as alone"]++
				default:
					counts["calls that changed nothing"]++
				}
				// A refusal on a signed link is its status alone.
				if got.IsError && (said == "" && !crmtest.IsLinkCall(step.Call) || len(changed) > 0) {
					t.Errorf("%s#%02d: the service failed, or saved what it refused: %.500v", name, i+1, got.Value)
				}
			}
			restore()
		}
	}
	for _, what := range slices.Sorted(maps.Keys(counts)) {
		t.Logf("%s: %d", what, counts[what])
	}
}

// prepared runs a scenario's own SQL, and returns what puts the fields' settings back: a field marked
// encrypted would stay so for every scenario after, over values that are not.
func prepared(t *testing.T, pool *pgxpool.Pool, statements []string) func() {
	if len(statements) == 0 {
		return func() {}
	}
	var settings string
	if err := pool.QueryRow(t.Context(), "SELECT json_object_agg(id, settings)::text FROM custom_fields").Scan(&settings); err != nil {
		t.Fatal(err)
	}
	for _, sql := range statements {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	return func() {
		if _, err := pool.Exec(t.Context(), `UPDATE custom_fields f SET settings = was.value
			FROM json_each($1::json) was WHERE was.key = f.id`, settings); err != nil {
			t.Fatal(err)
		}
	}
}

// stopped is a test that says what a call lacks instead of failing.
type stopped struct {
	testing.TB
	said string
}

func (s *stopped) Fatalf(format string, args ...any) {
	s.said = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// markedOrNot is withOurMarks, or what this run has not made that the call names.
func markedOrNot(t *testing.T, step question, names *crmtest.Names, pairs *crmtest.Pairs, links crmtest.Links) (question, string) {
	seen := &stopped{TB: t}
	var ours question
	done := make(chan struct{})
	go func() {
		defer close(done)
		ours = withOurMarks(seen, step, names, pairs, links)
	}()
	<-done
	if seen.said != "" {
		return step, seen.said
	}
	return ours, ""
}

// writtenBetween are the records the writes made or changed: their own rows, their values and the
// history lines about them.
func writtenBetween(t *testing.T, before, after crmtest.Snapshot) []written {
	read := func(row string) map[string]any {
		var columns map[string]any
		if err := decode([]byte(row), &columns); err != nil {
			t.Fatal(err)
		}
		return columns
	}
	touched, told := map[string]bool{}, map[string]bool{}
	for table, rows := range after {
		for id, row := range rows {
			if before[table][id] == row {
				continue
			}
			columns := read(row)
			switch table {
			case "custom_field_values":
				touched[fmt.Sprint(columns["entity_type"], "/", columns["entity_id"])] = true
			case "activity_log":
				about := fmt.Sprint(columns["subject_type"], "/", columns["subject_id"])
				touched[about], told[about] = true, true
			default:
				for _, kind := range writtenKinds {
					if kind.table == table {
						touched[kind.entity+"/"+id] = true
					}
				}
			}
		}
	}
	var records []written
	counts := map[string]int{}
	for _, about := range slices.Sorted(maps.Keys(touched)) {
		entity, id, _ := strings.Cut(about, "/")
		// A change of the settings is told of the field or of its option, which are no records to open.
		if strings.HasPrefix(entity, "custom_field") {
			continue
		}
		at := slices.IndexFunc(writtenKinds, func(kind writtenKind) bool { return kind.entity == entity })
		if at < 0 {
			t.Fatalf("a write is about %s, which no question reads", about)
		}
		kind := writtenKinds[at]
		row, there := after[kind.table][id]
		if !there {
			t.Fatalf("a write is about %s, which has no row", about)
		}
		columns := read(row)
		label, _ := columns[kind.label].(string)
		records = append(records, written{kind, id, label, columns["deleted_at"] != nil, told[about]})
		counts[entity]++
		if columns["deleted_at"] != nil {
			counts["of them deleted"]++
		}
	}
	t.Logf("records written by Go: %d %v", len(records), counts)
	return records
}

// ask puts a question to the service that is up, at a pace Relaticle allows.
func (b *bothSides) ask(t *testing.T, asked question) answer {
	recent := slices.DeleteFunc(b.paced[asked.Person], func(at time.Time) bool { return time.Since(at) > time.Minute })
	if len(recent) >= 100 {
		time.Sleep(time.Until(recent[0].Add(time.Minute + time.Second)))
	}
	b.paced[asked.Person] = append(recent, time.Now())
	got, err := b.s.ask(asked)
	if err != nil {
		t.Fatalf("%s: %s %s was not answered: %v", asked.name, asked.Call, asked.Arguments, err)
	}
	got.Value = readTexts(got.Value)
	return got
}

// put asks the Go service one question and keeps it for Relaticle.
func (b *bothSides) put(t *testing.T, asked question) answer {
	got := b.ask(t, asked)
	b.questions[asked.name], b.ours[asked.name] = asked, got
	return got
}

// pages asks a question page by page until there is no more, and says whether it was answered.
func (b *bothSides) pages(t *testing.T, name string, asked question, arguments map[string]any) bool {
	for page := 1; ; page++ {
		arguments["page"] = page
		asked.name, asked.Arguments = fmt.Sprintf("%s-%03d", name, page), jsonOf(t, arguments)
		got := b.put(t, asked)
		if got.IsError {
			return false
		}
		object, _ := got.Value.(map[string]any)
		found, _ := object["structuredContent"].(map[string]any)
		if more, _ := found["has_more"].(bool); !more {
			return true
		}
	}
}

func jsonOf(t *testing.T, value any) json.RawMessage {
	written, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return written
}

// searchFor is the search for a record's name, which finds it unless more than twenty of its kind
// answer to it.
func searchFor(t *testing.T, label string) json.RawMessage {
	return jsonOf(t, map[string]any{"query": label, "limit": 20})
}

func found(a answer, record written) bool {
	object, _ := a.Value.(map[string]any)
	structured, _ := object["structuredContent"].(map[string]any)
	results, _ := structured["results"].([]any)
	return slices.ContainsFunc(results, func(result any) bool {
		hit, _ := result.(map[string]any)
		url, _ := hit["url"].(string)
		return strings.HasSuffix(url, record.id)
	})
}

// tellApart renames, on Go, the records that share a name with too many others for a search to
// reach them, so that each record written can be looked for by name.
func (b *bothSides) tellApart(t *testing.T, records []written, recording crmtest.Recording) {
	admin := recording.People[0]
	renamed := 0
	for i, record := range records {
		if record.deleted {
			continue
		}
		asked := question{name: record.id, Person: admin.Email, Role: admin.Role, Call: "search", Arguments: searchFor(t, record.label)}
		if found(b.ask(t, asked), record) {
			continue
		}
		runes := []rune(record.label)
		label := string(runes[:min(len(runes), 150)]) + " " + record.id
		asked.Call, asked.Arguments = record.kind.update, jsonOf(t, map[string]any{"id": record.id, record.kind.label: label})
		if got := b.ask(t, asked); got.IsError {
			t.Fatalf("%s %s is not renamed: %v", record.kind.entity, record.id, got.Value)
		}
		records[i].label, records[i].history = label, true
		renamed++
	}
	t.Logf("renamed to be told apart by the search: %d", renamed)
}

// askOfTheWritten opens every written record, finds it by its name, reads its history and lists its
// kind. The recorded people take turns, each in their own role and time zone.
func (b *bothSides) askOfTheWritten(t *testing.T, records []written, recording crmtest.Recording) {
	by := func(i int) question {
		person := recording.People[i%len(recording.People)]
		return question{Person: person.Email, Role: person.Role}
	}
	for i, kind := range writtenKinds {
		asked := by(i)
		asked.Call = kind.list
		if !b.pages(t, "records/written-list-"+kind.entity, asked, map[string]any{"per_page": 25, "include": []string{"creator"}}) {
			t.Fatalf("Go does not list what it wrote: %s", kind.list)
		}
	}
	for i, record := range records {
		asked := by(i)
		asked.name, asked.Call = "records/written-"+record.kind.entity+"-"+record.id, "get-"+record.kind.entity+"-tool"
		asked.Arguments = jsonOf(t, map[string]any{"id": record.id, "include": record.kind.include})
		if got := b.put(t, asked); got.IsError != record.deleted {
			t.Errorf("Go opens %s, deleted %t: %.500v", asked.name, record.deleted, got.Value)
		}
		asked.name, asked.Call = "filters/written-"+record.kind.entity+"-"+record.id, "search"
		asked.Arguments = searchFor(t, record.label)
		b.put(t, asked)
		asked.Call = "list-activity-tool"
		// A deleted record is not found, by its history either.
		if !b.pages(t, "overview/written-history-"+record.kind.entity+"-"+record.id, asked,
			map[string]any{"record_type": record.kind.entity, "record_id": record.id, "days": 30}) && !record.deleted {
			t.Errorf("Go does not tell the history of %s %s", record.kind.entity, record.id)
		}
	}
}

// askTheRecorded asks the questions of the recording about what is there now.
func (b *bothSides) askTheRecorded(t *testing.T) {
	for _, folder := range replayed {
		questions := readQuestions(t, filepath.Join(crmtest.Folder(t), "answers"), folder)
		for _, name := range slices.Sorted(maps.Keys(questions)) {
			asked := questions[name]
			asked.name = name
			b.put(t, asked)
		}
	}
	// What HTML writes for an apostrophe: in the text of a note that has one, and in no word of it.
	asked := b.questions["filters/search-apostrophe"]
	asked.name, asked.Arguments = "filters/search-an-escape", json.RawMessage(`{"query":"039"}`)
	b.put(t, asked)
}

// logSearch says what each side found of one search.
func (b *bothSides) logSearch(t *testing.T, name string, theirs map[string]answer) {
	for side, one := range map[string]answer{"Relaticle": theirs[name], "Go": b.ours[name]} {
		var found []string
		if all := answers(&one); len(all) > 0 {
			results, _ := all[0]["results"].([]any)
			for _, result := range results {
				hit, _ := result.(map[string]any)
				found = append(found, fmt.Sprint(hit["type"], " ", hit["title"]))
			}
		}
		t.Logf("%s, %s finds %d: %.600q", name, side, len(found), found)
	}
}

func (b *bothSides) askAgain(t *testing.T) map[string]answer {
	theirs := make(map[string]answer, len(b.questions))
	for _, name := range slices.Sorted(maps.Keys(b.questions)) {
		theirs[name] = b.ask(t, b.questions[name])
	}
	return theirs
}

// listedSearchedAndTold checks of Relaticle's own answers that every written record that is not deleted
// is opened, listed and found, and that one with history has it.
func listedSearchedAndTold(t *testing.T, records []written, theirs map[string]answer) {
	structured := func(name string) map[string]any {
		object, _ := theirs[name].Value.(map[string]any)
		found, _ := object["structuredContent"].(map[string]any)
		return found
	}
	listed := map[string]bool{}
	for name := range theirs {
		if strings.HasPrefix(name, "records/written-list-") {
			items, _ := structured(name)["items"].([]any)
			for _, item := range items {
				entry, _ := item.(map[string]any)
				id, _ := entry["id"].(string)
				listed[id] = true
			}
		}
	}
	counts := map[string]int{}
	for _, record := range records {
		about := record.kind.entity + "-" + record.id
		history, _ := structured("overview/written-history-" + about + "-001")["items"].([]any)
		if record.history && !record.deleted {
			counts["with history"]++
			if len(history) == 0 {
				t.Errorf("%s %q has no history in Relaticle", about, record.label)
			}
		}
		if record.deleted {
			counts["deleted, absent"]++
			if !theirs["records/written-"+about].IsError || listed[record.id] {
				t.Errorf("%s %q is deleted and Relaticle still shows it", about, record.label)
			}
			continue
		}
		if theirs["records/written-"+about].IsError {
			t.Errorf("Relaticle does not open %s %q: %.500v", about, record.label, theirs["records/written-"+about].Value)
		} else {
			counts["opened"]++
		}
		if !listed[record.id] {
			t.Errorf("Relaticle does not list %s %q", about, record.label)
		} else {
			counts["listed"]++
		}
		if found(theirs["filters/written-"+about], record) {
			counts["found by the search"]++
		} else {
			t.Errorf("Relaticle does not find %s %q by its name: %.500v", about, record.label, structured("filters/written-"+about))
		}
	}
	t.Logf("in Relaticle: %v", counts)
}

// compare says where the two differ, and which accepted differences explain the rest.
func (b *bothSides) compare(t *testing.T, pool *pgxpool.Pool, theirs map[string]answer) {
	searches := map[string]string{}
	for name, one := range b.questions {
		var arguments struct{ Query string }
		if one.Call == "search" && json.Unmarshal(one.Arguments, &arguments) == nil && arguments.Query != "" {
			searches[name] = arguments.Query
		}
	}
	b.logSearch(t, "filters/search-an-escape", theirs)
	allowed := append(slices.Clone(accepted), onTheWayBack(t, pool, searches)...)
	fresh := func(a answer) answer {
		var value any
		if err := decode(jsonOf(t, a.Value), &value); err != nil {
			t.Fatal(err)
		}
		return answer{IsError: a.IsError, Value: value}
	}
	asked := map[string]question{}
	explained := map[string][]string{}
	for name, one := range b.questions {
		one.IsError, one.Answer = theirs[name].IsError, fresh(theirs[name]).Value
		asked[name] = one
		want, got := fresh(theirs[name]), fresh(b.ours[name])
		for _, accept := range allowed {
			for _, pattern := range accept.files {
				if matched, _ := path.Match(pattern, name); matched {
					apart := len(diff(want, got))
					accept.settle(&want, &got)
					if len(diff(want, got)) < apart {
						explained[accept.reason] = append(explained[accept.reason], name)
					}
				}
			}
		}
	}
	problems := compareAll(asked, allowed, func(one question) (answer, error) { return fresh(b.ours[one.name]), nil })
	// A difference of the recording that these answers do not happen to show is no problem of this run.
	problems = slices.DeleteFunc(problems, func(problem string) bool { return strings.HasPrefix(problem, "the accepted difference") })
	for _, problem := range problems {
		t.Error(problem)
	}
	for _, reason := range slices.Sorted(maps.Keys(explained)) {
		names := explained[reason]
		slices.Sort(names)
		short := anID.ReplaceAllString(strings.Join(names[:min(len(names), 6)], " "), "…")
		t.Logf("accepted, %d answers (%s): %s", len(names), reason, short)
	}
	calls := map[string]int{}
	for _, one := range b.questions {
		calls[one.Call]++
	}
	t.Logf("questions asked of both: %d, %d that differ beyond what is accepted; by call %v", len(b.questions), len(problems), calls)
}
