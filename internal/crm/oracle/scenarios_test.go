//go:build crm_oracle

package oracle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
)

// scenario is a few calls made one after the other on the recorded rows. prepare is SQL for what no call
// of Aura's can make.
type scenario struct {
	name    string
	prepare []string
	steps   []step
}

type step struct {
	by      person
	headers map[string]string
	call    string
	args    m
	want    outcome
}

// savedScenario is one file of scenarios/, savedStep one of its calls: an answer as in answers/, with the
// headers sent beside the role and the rows it changed.
type savedScenario struct {
	Name    string      `json:"name"`
	Prepare []string    `json:"prepare"`
	Steps   []savedStep `json:"steps"`
}

type savedStep struct {
	Person    string            `json:"person"`
	Role      string            `json:"role"`
	Headers   map[string]string `json:"headers"`
	Call      string            `json:"call"`
	Arguments any               `json:"arguments"`
	IsError   bool              `json:"is_error"`
	Answer    any               `json:"answer"`
	Rows      []crmtest.Change  `json:"rows"`
	// Bucket is what the step put among the files or took from them, left out when that is nothing.
	Bucket []crmtest.ObjectChange `json:"bucket,omitempty"`
}

// scenarios gathers them. Its calls take the marks of crmtest.Names for what an earlier step made.
type scenarios struct {
	t    *testing.T
	db   database
	list []scenario
}

func allScenarios(t *testing.T, db database) []scenario {
	s := &scenarios{t: t, db: db}
	s.creates()
	s.updates()
	s.links()
	s.deletes()
	s.upserts()
	s.taskFields()
	s.settings()
	s.files()
	return s.list
}

func (s *scenarios) begin(name string, prepare ...string) {
	s.list = append(s.list, scenario{name: name, prepare: prepare})
}

func (s *scenarios) add(want outcome, by person, headers map[string]string, call string, args m) {
	if headers == nil {
		headers = map[string]string{}
	}
	last := &s.list[len(s.list)-1]
	last.steps = append(last.steps, step{by: by, headers: headers, call: call, args: args, want: want})
}

func (s *scenarios) ok(by person, headers map[string]string, call string, args m) {
	s.add(some, by, headers, call, args)
}

func (s *scenarios) refuse(by person, headers map[string]string, call string, args m) {
	s.add(refused, by, headers, call, args)
}

// one creates a record with one value of one field, not is refused to.
func (s *scenarios) one(by person, headers map[string]string, entity, code string, value any) {
	s.ok(by, headers, "create-"+entity+"-tool", withValue(entity, code, value))
}

func (s *scenarios) not(by person, headers map[string]string, entity, code string, value any) {
	s.refuse(by, headers, "create-"+entity+"-tool", withValue(entity, code, value))
}

func withValue(entity, code string, value any) m {
	return m{nameOf(entity): "Prova", "custom_fields": m{code: value}}
}

// nameOf is the field that names a record of an entity.
func nameOf(entity string) string {
	if entity == "task" || entity == "note" {
		return "title"
	}
	return "name"
}

// kept is a scenario that creates a record for each value, in turn from the cockpit and by the agent;
// refused is one where none of the values is taken.
func (s *scenarios) kept(name, entity, code string, values ...any) {
	s.begin(name)
	for i, value := range values {
		by, headers := inTurn(i)
		s.one(by, headers, entity, code, value)
	}
}

func (s *scenarios) refused(name, entity, code string, values ...any) {
	s.begin(name)
	for i, value := range values {
		by, headers := inTurn(i)
		s.not(by, headers, entity, code, value)
	}
}

func inTurn(i int) (person, map[string]string) {
	return askers[i%len(askers)], []map[string]string{nil, agent}[i%2]
}

func (s *scenarios) scalar(sql string, args ...any) string {
	s.t.Helper()
	return one[string](s.t, s.db, sql, args...)
}

// id is the recorded record of that name, the first made if there are more.
func (s *scenarios) id(table, name string) string {
	s.t.Helper()
	return s.scalar("SELECT id FROM "+table+" WHERE "+nameOf(strings.TrimSuffix(table, "s"))+" = $1 ORDER BY id LIMIT 1", name)
}

func (s *scenarios) user(p person) string {
	s.t.Helper()
	return s.scalar("SELECT id FROM users WHERE email = $1", p.Email)
}

func (s *scenarios) option(entity, code, name string) string {
	s.t.Helper()
	return s.scalar(`SELECT o.id FROM custom_field_options o JOIN custom_fields f ON f.id = o.custom_field_id
		WHERE f.entity_type = $1 AND f.code = $2 AND o.name = $3`, entity, code, name)
}

// lostStage is the id of the option that finishByHand deleted, which the deal on it still holds.
func (s *scenarios) lostStage() string {
	s.t.Helper()
	return s.scalar(`SELECT v.string_value FROM custom_field_values v JOIN custom_fields f ON f.id = v.custom_field_id
		WHERE f.code = 'stage' AND v.entity_id = $1`, s.id("opportunities", "Trattativa 26"))
}

// lines writes a scenario with each argument list, answer and row on a line of its own: indented as the
// answers are, the empty values that a new record gets would fill most of the recording.
func (s savedScenario) lines(t *testing.T) []byte {
	t.Helper()
	line := func(value any) string {
		var text bytes.Buffer
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(value); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(text.String())
	}
	list := func(entries []string, indent string) string {
		if len(entries) == 0 {
			return "[]"
		}
		return "[\n" + indent + " " + strings.Join(entries, ",\n"+indent+" ") + "\n" + indent + "]"
	}
	var steps []string
	for _, step := range s.Steps {
		var rows []string
		for _, row := range step.Rows {
			rows = append(rows, line(row))
		}
		bucket := ""
		if len(step.Bucket) > 0 {
			var files []string
			for _, file := range step.Bucket {
				files = append(files, line(file))
			}
			bucket = ",\n   \"bucket\": " + list(files, "   ")
		}
		steps = append(steps, fmt.Sprintf(`{"person": %s, "role": %s, "headers": %s, "call": %s,
   "arguments": %s,
   "is_error": %t,
   "answer": %s,
   "rows": %s%s}`, line(step.Person), line(step.Role), line(step.Headers), line(step.Call), line(step.Arguments), step.IsError, line(step.Answer), list(rows, "   "), bucket))
	}
	return fmt.Appendf(nil, "{\n \"name\": %s,\n \"prepare\": %s,\n \"steps\": %s\n}\n", line(s.Name), line(s.Prepare), list(steps, " "))
}

// runScenarios plays each scenario whose name begins so on the rows of a recording and returns its file.
func runScenarios(t *testing.T, c *client, db *pgx.Conn, rows, prefix string) map[string]any {
	t.Helper()
	files, steps := map[string]any{}, 0
	restore(t, db, rows)
	for _, one := range allScenarios(t, db) {
		if !strings.HasPrefix(one.name, prefix) {
			continue
		}
		file := filepath.Join("scenarios", one.name+".json")
		if files[file] != nil || len(one.steps) == 0 {
			t.Fatalf("two scenarios are called %s, or it has no step", one.name)
		}
		content := one.play(t, c, db, rows).lines(t)
		if bytes.Contains(content, []byte("$2y$")) {
			t.Fatalf("%s holds a password's hash", file)
		}
		files[file] = content
		steps += len(one.steps)
	}
	if len(files) == 0 {
		t.Fatalf("no scenario begins with %q", prefix)
	}
	t.Logf("%d scenarios, %d steps", len(files), steps)
	return files
}

// restore puts the 18 tables back to the recorded rows and empties what Relaticle keeps for a while, its
// count of a person's calls in the last minute included. The queue holds the jobs of its own migrations.
// The database counts its rows again, so that what is asked for in no order comes in the same one every time.
// The keys that tokens are checked with stay: fetched again for each scenario, one slow answer in 132 is a 503.
func restore(t *testing.T, db *pgx.Conn, rows string) {
	t.Helper()
	exec(t, db, "TRUNCATE "+strings.Join(tables, ", ")+" CASCADE")
	exec(t, db, rows)
	exec(t, db, "ANALYZE "+strings.Join(tables, ", "))
	exec(t, db, "DELETE FROM cache WHERE key NOT LIKE '%aura:jwks'")
	exec(t, db, "DELETE FROM jobs")
}

func (s scenario) play(t *testing.T, c *client, db *pgx.Conn, rows string) savedScenario {
	t.Helper()
	restore(t, db, rows)
	emptyBucket(t, c.bucket)
	for _, sql := range s.prepare {
		if exec(t, db, sql) == 0 {
			t.Fatalf("%s: nothing prepared by %s", s.name, sql)
		}
	}
	clear(c.calls)
	names, links := crmtest.NewNames(rows), crmtest.Links{}
	files := map[string]crmtest.Object{}
	recording := savedScenario{Name: s.name, Prepare: append([]string{}, s.prepare...)}
	before := crmtest.TakeSnapshot(t, db)
	for i, step := range s.steps {
		names.Know(string(pretty(t, step.args)))
		names.Know(string(pretty(t, step.headers)))
		if i > 0 && len(recording.Steps[i-1].Rows) > 0 {
			nextSecond()
		}
		from := time.Now()
		// A route names its record in the call itself, which an earlier step may have made.
		asked := step
		asked.call = links.Fill(t, names.Unmark(t, step.call)).(string)
		answered := asked.put(t, c, links.Fill(t, names.Unmark(t, step.args)).(m))
		checkQueue(t, db, step.call)
		names.Step(from, time.Now())
		after := crmtest.TakeSnapshot(t, db)
		answer := readTexts(t, answered.Answer)
		links.Learn(answer)
		saved := savedStep{
			Person: step.by.Email, Role: step.by.Role, Headers: step.headers, Call: step.call, Arguments: step.args,
			IsError: answered.IsError, Answer: names.Mark(answer), Rows: crmtest.Changes(t, before, after, names),
		}
		held := crmtest.TakeBucket(t, c.bucket, crmtest.Bucket)
		saved.Bucket = crmtest.BucketChanges(files, held, names)
		files = held
		recording.Steps = append(recording.Steps, saved)
		before = after
		changed := []string{}
		for _, row := range saved.Rows {
			changed = append(changed, row.Change+" "+row.Table)
		}
		t.Logf("%s #%d %-9s %s %.300v → %s", s.name, i+1, outcomeOf(answered), step.call, step.args, strings.Join(changed, ", "))
		if got := outcomeOf(answered); got != step.want {
			t.Errorf("%s #%d: %s %v answered %s, want %s: %.900v", s.name, i+1, step.call, step.args, got, step.want, answered.Answer)
		}
		// Past sixty files an hour every upload is refused in one sentence, which would hide the one asked for.
		if strings.Contains(string(pretty(t, saved.Answer)), "Limite di caricamenti raggiunto") {
			t.Fatalf("%s #%d is past Relaticle's hourly limit", s.name, i+1)
		}
		if answered.IsError && len(changed) > 0 {
			t.Errorf("%s #%d is refused and leaves %v", s.name, i+1, changed)
		}
	}
	return recording
}

func emptyBucket(t *testing.T, bucket objectstore.Store) {
	t.Helper()
	for key := range crmtest.TakeBucket(t, bucket, crmtest.Bucket) {
		if err := bucket.Delete(t.Context(), objectstore.ObjectRef{Bucket: crmtest.Bucket, Key: key}); err != nil {
			t.Fatal(err)
		}
	}
}

// nextSecond waits for the clock to pass to a second in which no earlier step wrote anything: Relaticle
// keeps no smaller part of a time.
func nextSecond() {
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second + 5*time.Millisecond)))
}

func (s step) put(t *testing.T, c *client, args m) reply {
	t.Helper()
	if crmtest.IsLinkCall(s.call) {
		status, answer := crmtest.AskLink(t, c.base, s.call, s.headers, args["body"])
		return reply{IsError: status >= http.StatusBadRequest, Answer: answer}
	}
	args = crmtest.WithSamples(t, args).(m)
	if method, route, ok := strings.Cut(s.call, " /api/v1/"); ok {
		return c.rest(t, s.by, method, route, args)
	}
	return c.tool(t, s.by, s.call, args, s.headers)
}

// checkQueue stops at work that a call leaves for later and that the scenarios do not know of: Relaticle
// runs here without the worker an installation has. The two jobs seen are the chat's, ten minutes after a
// first record, and the notice to who is given a task: run by hand, neither changed any of the 18 tables.
func checkQueue(t *testing.T, db *pgx.Conn, call string) {
	t.Helper()
	for _, job := range scalars[string](t, db, "SELECT substring(payload from '\"displayName\":\"([^\"]+)') FROM jobs") {
		if !strings.HasSuffix(job, "OpenDataArrivedTurn") && !strings.HasSuffix(job, "TaskAssignedNotification") {
			t.Errorf("%s left %s in the queue", call, job)
		}
	}
}

// readTexts puts the JSON that a tool writes as text in the text's place: its names have no fixed order.
func readTexts(t *testing.T, answer m) m {
	t.Helper()
	blocks, _ := answer["content"].(l)
	for _, block := range blocks {
		text, _ := at(block, "text").(string)
		if json.Valid([]byte(text)) {
			block.(m)["text"] = decode(t, []byte(text))
		}
	}
	return answer
}

// recordScenarios plays them on the rows already recorded, once Relaticle is seen to be the one that
// answered about them and to answer the same.
func recordScenarios(t *testing.T, c *client, db *pgx.Conn, out, image, prefix string) map[string]any {
	t.Helper()
	read := func(name string) []byte {
		content, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	if was := at(decode(t, read("recorded.json")), "image"); was != image {
		t.Fatalf("the rows are of %v, this is %s", was, image)
	}
	rows := string(read("rows.sql"))
	c.waitForKeys(t)
	restore(t, db, rows)
	for _, name := range []string{"records/list-companies", "records/list-people", "records/list-tasks", "records/schema-opportunity"} {
		recorded := decode(t, read(filepath.Join("answers", name+".json"))).(m)
		by := slices.IndexFunc(askers, func(p person) bool { return p.Email == recorded["person"] })
		answered := c.tool(t, askers[by], recorded["call"].(string), recorded["arguments"].(m), nil)
		if got, want := answered.Answer["structuredContent"], at(recorded, "answer.structuredContent"); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s is not answered as recorded: %.2000v\nwant %.2000v", name, got, want)
		}
	}
	files := runScenarios(t, c, db, rows, prefix)
	if t.Failed() {
		t.Fatal("nothing saved")
	}
	return files
}
