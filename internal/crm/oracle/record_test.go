//go:build crm_oracle

package oracle

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/crm/crmtest"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/testenv"
)

// saved is one answer file.
type saved struct {
	Person    string `json:"person"`
	Role      string `json:"role"`
	Call      string `json:"call"`
	Arguments m      `json:"arguments"`
	IsError   bool   `json:"is_error"`
	Answer    m      `json:"answer"`
}

// recorded is what a replay needs beside the answers. People carry what each one's token says.
type recorded struct {
	At      string   `json:"at"`
	Image   string   `json:"image"`
	BaseURL string   `json:"base_url"`
	Issuer  string   `json:"issuer"`
	People  []person `json:"people"`
}

func TestRecord(t *testing.T) {
	base, issuerURL := testenv.Require(t, "AURA_CRM_ORACLE_BASE_URL"), testenv.Require(t, "AURA_CRM_ORACLE_ISSUER")
	out := testenv.Require(t, "AURA_CRM_ORACLE_OUT")
	image := testenv.Require(t, "AURA_CRM_ORACLE_IMAGE")
	db, err := pgx.Connect(t.Context(), testenv.Require(t, "AURA_CRM_ORACLE_DB_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	started := time.Now()
	c := newClient(base, startIssuer(t, issuerURL, testenv.Require(t, "AURA_CRM_ORACLE_LISTEN"), base+"/mcp"))
	c.bucket, err = objectstore.NewS3(t.Context(), objectstore.S3Config{
		Endpoint: testenv.Require(t, "AURA_CRM_ORACLE_S3_ENDPOINT"), PathStyle: true,
		AccessKey: testenv.Require(t, "AURA_CRM_ORACLE_S3_ACCESS_KEY"), SecretKey: testenv.Require(t, "AURA_CRM_ORACLE_S3_SECRET_KEY"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// scripts/crm_oracle.sh scenarios: the writes on the rows already recorded, and no more.
	if os.Getenv("AURA_CRM_ORACLE_ONLY") == "scenarios" {
		prefix := os.Getenv("AURA_CRM_ORACLE_PREFIX")
		files := recordScenarios(t, c, db, out, image, prefix)
		replaced := []string{"scenarios"}
		if prefix != "" {
			replaced = withPrefix(t, out, prefix, files)
		}
		save(t, out, replaced, files)
		return
	}
	newborn := askNewInstallation(t, c, db)
	// scripts/crm_oracle.sh new: what an installation just born holds, and no more.
	if os.Getenv("AURA_CRM_ORACLE_ONLY") == "new" {
		save(t, out, []string{"answers/new", "new.sql"}, newborn)
		return
	}
	d := fillDataset(t, c, db)
	// Relaticle keeps its schema and its summary for a while: the questions meet none of what it kept
	// before the last writes.
	exec(t, db, "DELETE FROM cache")
	rows := readRows(t, db)
	if strings.Contains(rows, "$2y$") {
		t.Fatal("rows.sql holds a password's hash")
	}
	checkRowsLoad(t, db, rows)

	files := map[string]any{
		"rows.sql":       []byte(rows),
		"structure.json": crmtest.ReadStructure(t, db),
		"recorded.json":  recorded{At: time.Now().UTC().Format(time.RFC3339), Image: image, BaseURL: base, Issuer: issuerURL, People: askers},
	}
	maps.Copy(files, newborn)
	asked, schemas, summaries := allQuestions(d), map[string]any{}, []any{}
	for _, q := range asked {
		file := filepath.Join("answers", q.folder, q.name+".json")
		if files[file] != nil {
			t.Fatalf("two questions are called %s", file)
		}
		if q.call == summary {
			exec(t, db, "DELETE FROM cache WHERE key LIKE '%crm_summary_%'")
		}
		answered := q.put(t, c)
		if got := outcomeOf(answered); got != q.want {
			t.Errorf("%s: %s %v answered %s, want %s: %.600v", file, q.call, q.args, got, q.want, answered.Answer)
		}
		total := at(answered.Answer, "structuredContent.total")
		if q.fewerThan > 0 && total == json.Number(strconv.Itoa(q.fewerThan)) {
			t.Errorf("%s: %v finds all of the %d records", file, q.args, q.fewerThan)
		}
		if entity, _ := q.args["entity_type"].(string); q.call == schemaTool && !answered.IsError {
			schemas[entity] = answered.Answer
		}
		if q.call == summary && len(q.args) == 0 {
			summaries = append(summaries, at(answered.Answer, "structuredContent.tasks"))
		}
		t.Logf("%-10s total=%v %s", q.want, total, file)
		files[file] = saved{Person: q.by.Email, Role: q.by.Role, Call: q.call, Arguments: q.args, IsError: answered.IsError, Answer: answered.Answer}
	}
	checkEveryFilterAsked(t, asked, schemas)
	checkTimeZonesDiffer(t, summaries)
	if readRows(t, db) != rows {
		t.Error("the questions changed the rows they were asked about")
	}
	checkOneDay(t, started)
	maps.Copy(files, runScenarios(t, c, db, rows, ""))
	if t.Failed() {
		t.Fatal("nothing saved")
	}
	save(t, out, []string{"answers", "scenarios", "rows.sql", "new.sql", "structure.json", "recorded.json"}, files)
	t.Logf("%d questions, %s", len(asked)+len(newborn)-1, time.Since(started).Round(time.Second))
}

// withPrefix are the files of the scenarios whose name begins so, those there and those recorded now:
// one of them that is recorded no more goes, and every other file stays as it is.
func withPrefix(t *testing.T, out, prefix string, files map[string]any) []string {
	t.Helper()
	there, err := filepath.Glob(filepath.Join(out, "scenarios", prefix+"*.json"))
	if err != nil {
		t.Fatal(err)
	}
	names := slices.Collect(maps.Keys(files))
	for _, file := range there {
		if name := filepath.Join("scenarios", filepath.Base(file)); files[name] == nil {
			names = append(names, name)
		}
	}
	return names
}

// checkTimeZonesDiffer takes the summaries of the three time zones: a count that is the same in two of
// them would not show a day taken in the wrong one.
func checkTimeZonesDiffer(t *testing.T, summaries []any) {
	t.Helper()
	for _, count := range []string{"overdue", "due_this_week"} {
		seen := map[any]bool{}
		for _, tasks := range summaries {
			seen[at(tasks, count)] = true
		}
		if len(summaries) != 3 || len(seen) != 3 {
			t.Errorf("%s in the summaries of the three time zones: %v", count, summaries)
		}
	}
}

// checkOneDay holds the recording to one day everywhere somebody in it lives: the answers speak of
// today, and the replay has one clock.
func checkOneDay(t *testing.T, started time.Time) {
	t.Helper()
	now := time.Now()
	if now.Sub(started) > time.Hour {
		t.Errorf("the recording took %s", now.Sub(started))
	}
	zones := []string{"UTC"}
	for _, p := range askers {
		if p.Timezone != "" && !slices.Contains(zones, p.Timezone) {
			zones = append(zones, p.Timezone)
		}
	}
	for _, zone := range zones {
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := started.In(location).Format(time.DateOnly), now.In(location).Format(time.DateOnly); a != b {
			t.Errorf("the recording went from %s to %s in %s", a, b, zone)
		}
	}
}

// save writes the files beside the old recording, then puts each of the replaced files and folders in
// its place. What cannot take it, as a folder that another program has open on a Windows drive, leaves
// the old recording where it was. A value of bytes is written as it is, any other as JSON.
func save(t *testing.T, out string, replaced []string, files map[string]any) {
	t.Helper()
	fresh, err := os.MkdirTemp(out, ".new-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(fresh) }()
	for name, value := range files {
		content, raw := value.([]byte)
		if !raw {
			content = pretty(t, value)
		}
		write(t, filepath.Join(fresh, name), content)
	}
	old := filepath.Join(fresh, "old")
	moves := [][2]string{}
	for _, name := range replaced {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(old, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, name)); err == nil {
			moves = append(moves, [2]string{filepath.Join(out, name), filepath.Join(old, name)})
		}
		// One that is replaced by nothing has nothing to move in.
		if _, err := os.Stat(filepath.Join(fresh, name)); err == nil {
			moves = append(moves, [2]string{filepath.Join(fresh, name), filepath.Join(out, name)})
		}
	}
	for i, move := range moves {
		err := os.Rename(move[0], move[1])
		if err == nil {
			continue
		}
		for _, done := range slices.Backward(moves[:i]) {
			if back := os.Rename(done[1], done[0]); back != nil {
				t.Errorf("%s has to be taken from git: %v", done[0], back)
			}
		}
		t.Fatalf("nothing saved: %v", err)
	}
}

func write(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// pretty indents, sorts the names of an object and leaves <, > and & readable.
func pretty(t *testing.T, value any) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", " ")
	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
