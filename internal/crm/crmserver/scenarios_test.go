//go:build db_integration

package crmserver_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
)

// scenariosReplayed are the beginnings of the scenarios' names that a test here replays.
var scenariosReplayed = []string{"create-", "update-", "link-", "delete-", "upsert-", "settings-", "files-"}

func TestReplayCreates(t *testing.T)  { replayScenarios(t, "create-") }
func TestReplayUpdates(t *testing.T)  { replayScenarios(t, "update-") }
func TestReplayLinks(t *testing.T)    { replayScenarios(t, "link-") }
func TestReplayDeletes(t *testing.T)  { replayScenarios(t, "delete-") }
func TestReplayUpserts(t *testing.T)  { replayScenarios(t, "upsert-") }
func TestReplayFiles(t *testing.T)    { replayScenarios(t, "files-") }
func TestReplaySettings(t *testing.T) { checkRefusedSettings(t, replayScenarios(t, "settings-")) }

// A recorded scenario must not go unplayed without anybody noticing.
func TestEveryScenarioIsAccountedFor(t *testing.T) {
	t.Parallel()
	for _, name := range scenarioNames(t, "") {
		played := 0
		for _, prefix := range scenariosReplayed {
			if strings.HasPrefix(name, prefix) {
				played++
			}
		}
		if played != 1 {
			t.Errorf("%s is replayed %d times, want once", name, played)
		}
	}
	// ofScenarios leaves to each replay its own differences: one of no replayed prefix nobody would check.
	for _, one := range accepted {
		for _, pattern := range one.files {
			rest, ofScenario := strings.CutPrefix(pattern, "scenarios/")
			if ofScenario && !slices.ContainsFunc(scenariosReplayed, func(prefix string) bool { return strings.HasPrefix(rest, prefix) }) {
				t.Errorf("the accepted difference %q is for %s, which no replay compares", one.reason, pattern)
			}
		}
	}
}

// An entry is called unused only by the replay of its own scenarios, and there it still is.
func TestAReplayAsksOnlyItsOwnDifferencesToBeUsed(t *testing.T) {
	t.Parallel()
	list := []difference{{reason: "r", files: []string{"scenarios/create-a#01", "scenarios/update-b#01"}, settle: ourRefusal}}
	one := map[string]question{"scenarios/update-b#01": {Call: "t", Answer: map[string]any{}}}
	same := func(question) (answer, error) { return answer{Value: map[string]any{}}, nil }
	problems := compareAll(one, ofScenarios(list, "update-"), same)
	if len(problems) != 1 || !strings.Contains(problems[0], "explains nothing in scenarios/update-b#01") {
		t.Errorf("problems: %v", problems)
	}
}

// scenario is a file of scenarios/: a few calls played one after the other on the recorded rows, once
// prepare has run.
type scenario struct {
	Name    string     `json:"name"`
	Prepare []string   `json:"prepare"`
	Steps   []question `json:"steps"`
}

func scenarioNames(t *testing.T, prefix string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(crmtest.Folder(t), "scenarios", prefix+"*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no scenario begins with %q: %v", prefix, err)
	}
	for i, file := range files {
		files[i] = strings.TrimSuffix(filepath.Base(file), ".json")
	}
	return files
}

func readScenario(t *testing.T, name string) scenario {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(crmtest.Folder(t), "scenarios", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var read scenario
	if err := decode(raw, &read); err != nil || read.Name != name || len(read.Steps) == 0 {
		t.Fatalf("%s is not a scenario: %v", name, err)
	}
	return read
}

// replayScenarios plays the scenarios whose name begins so, each on its own copy of the recorded rows, and
// compares every step: what is answered and the rows it changes. It answers ours, by step. A step is named scenarios/<its
// scenario>#<its number of two digits>, and a difference is accepted for steps, never for a file.
func replayScenarios(t *testing.T, prefix string) map[string]answer {
	t.Helper()
	t.Parallel()
	recording := crmtest.ReadRecording(t)
	recorded := crmtest.RecordedDatabase(t)
	rows := string(crmtest.File(t, "rows.sql"))
	steps, answers := map[string]question{}, map[string]answer{}
	var mutex sync.Mutex
	t.Run("play", func(t *testing.T) {
		for _, name := range scenarioNames(t, prefix) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				pool := crmtest.Open(t, crmtest.CopyOf(t, recorded))
				played := readScenario(t, name)
				answered := play(t, played, pool, recording, rows)
				mutex.Lock()
				defer mutex.Unlock()
				for i, step := range played.Steps {
					step.name = fmt.Sprintf("scenarios/%s#%02d", name, i+1)
					steps[step.name], answers[step.name] = step, answered[i]
				}
			})
		}
	})
	if t.Failed() {
		return nil
	}
	problems := compareAll(steps, ofScenarios(accepted, prefix), func(step question) (answer, error) { return answers[step.name], nil })
	for _, problem := range problems {
		t.Error(problem)
	}
	t.Logf("%s: %d recorded steps compared, %d problems", prefix, len(steps), len(problems))
	return answers
}

// ofScenarios are the differences without the patterns of the other scenarios, which have nothing to
// explain among these.
func ofScenarios(all []difference, prefix string) []difference {
	kept := make([]difference, 0, len(all))
	for _, one := range all {
		var files []string
		for _, pattern := range one.files {
			if !strings.HasPrefix(pattern, "scenarios/") || strings.HasPrefix(pattern, "scenarios/"+prefix) {
				files = append(files, pattern)
			}
		}
		one.files = files
		kept = append(kept, one)
	}
	return kept
}

// play makes the calls of a scenario to a service of its own on the pool's database, which holds the
// recorded rows, and answers what each got and changed, with the recorded marks for what it made. It needs
// nothing of the database but its rows.
func play(t *testing.T, played scenario, pool *pgxpool.Pool, recording crmtest.Recording, rows string) []answer {
	t.Helper()
	for _, sql := range played.Prepare {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// A second for each step, all after the recorded rows were made.
	now := recording.At.Truncate(time.Second).Add(time.Hour)
	bucket := objectstore.NewFake()
	service := serve(t, crm.New(pool, crm.Options{
		Now: func() time.Time { return now }, BaseURL: recording.BaseURL, Files: filesIn(t, bucket),
	}), recording)
	names, pairs, links := crmtest.NewNames(rows), crmtest.NewPairs(), crmtest.Links{}
	files := map[string]crmtest.Object{}
	home := strings.TrimPrefix(recording.BaseURL, "http://")
	before := crmtest.TakeSnapshot(t, pool)
	answered := make([]answer, len(played.Steps))
	for i, step := range played.Steps {
		now = now.Add(time.Second)
		names.Step(now, now)
		headers, err := json.Marshal(step.Headers)
		if err != nil {
			t.Fatal(err)
		}
		names.Know(string(headers))
		names.Know(string(step.Arguments))
		if step.Headers["Host"] == "" {
			// A link is to the address the call arrived at: the recorded one, not that of the test's own server.
			step.Headers = maps.Clone(step.Headers)
			step.Headers["Host"] = home
		}
		got, err := service.askStep(t, withOurMarks(t, step, names, pairs, links))
		if err != nil {
			t.Fatalf("step %d: %s was not answered: %v", i+1, step.Call, err)
		}
		after := crmtest.TakeSnapshot(t, pool)
		read := readTexts(got.Value)
		links.Learn(read)
		value := names.Mark(read)
		changed := asJSON(t, crmtest.Changes(t, before, after, names))
		held := crmtest.TakeBucket(t, bucket, crmtest.Bucket)
		stored := asJSON(t, crmtest.BucketChanges(files, held, names))
		before, files = after, held
		if got.IsError && len(changed) > 0 {
			t.Errorf("step %d is refused and leaves %v", i+1, changed)
		}
		pairs.Bind(step.Answer, value)
		pairs.BindRows(step.Rows, changed)
		answered[i] = answer{IsError: got.IsError, Value: pairs.Recorded(value), Rows: pairs.Recorded(changed).([]any), Bucket: pairs.Recorded(stored).([]any)}
	}
	return answered
}

// withOurMarks is the recorded call with the ids of this run where it names what an earlier step made.
func withOurMarks(t testing.TB, step question, names *crmtest.Names, pairs *crmtest.Pairs, links crmtest.Links) question {
	t.Helper()
	var arguments any
	if err := decode(step.Arguments, &arguments); err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal(links.Fill(t, names.Unmark(t, pairs.Ours(t, arguments))))
	if err != nil {
		t.Fatal(err)
	}
	step.Arguments = written
	// A route names its record in the call itself.
	step.Call, _ = links.Fill(t, names.Unmark(t, pairs.Ours(t, step.Call))).(string)
	return step
}

// askStep is ask for a step of a scenario, which may send a file or open one on its link.
func (s *service) askStep(t *testing.T, step question) (answer, error) {
	t.Helper()
	var arguments map[string]any
	if err := decode(step.Arguments, &arguments); err != nil {
		return s.ask(step)
	}
	if crmtest.IsLinkCall(step.Call) {
		status, value := crmtest.AskLink(t, s.url, step.Call, step.Headers, arguments["body"])
		return answer{IsError: status >= http.StatusBadRequest, Value: value}, nil
	}
	if bytes.Contains(step.Arguments, []byte("<base64 of ")) || bytes.Contains(step.Arguments, []byte(`\u003cbase64 of `)) {
		written, err := json.Marshal(crmtest.WithSamples(t, arguments))
		if err != nil {
			return answer{}, err
		}
		step.Arguments = written
	}
	return s.ask(step)
}

// filesIn are the CRM's files in a bucket of the test's own.
func filesIn(t *testing.T, bucket objectstore.Store) *crm.Files {
	t.Helper()
	signer, err := crm.NewSigner("base64:" + strings.Repeat("A", 43) + "=")
	if err != nil {
		t.Fatal(err)
	}
	return crm.NewFiles(bucket, crmtest.Bucket, signer)
}

// asJSON is the changes as a file of the recording keeps them.
func asJSON(t *testing.T, changes any) []any {
	t.Helper()
	written, err := json.Marshal(changes)
	if err != nil {
		t.Fatal(err)
	}
	var read []any
	if err := decode(written, &read); err != nil {
		t.Fatal(err)
	}
	return read
}
