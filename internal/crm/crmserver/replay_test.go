//go:build db_integration

package crmserver_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// replayed are the folders of the recording a test asks on the recorded rows, seeded those
// asked of an installation just born.
var (
	replayed = []string{"account", "records", "filters", "overview"}
	seeded   = []string{"new"}
)

func TestReplayAccount(t *testing.T) { replay(t, "account") }

func TestReplayRecords(t *testing.T) { replay(t, "records") }

func TestReplayFilters(t *testing.T) { replay(t, "filters") }

func TestReplayOverview(t *testing.T) { replay(t, "overview") }

// A folder added to the recording must not go unasked without anybody noticing.
func TestEveryRecordedFolderIsAccountedFor(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(filepath.Join(crmtest.Folder(t), "answers"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !slices.Contains(replayed, entry.Name()) && !slices.Contains(seeded, entry.Name()) {
			t.Errorf("answers/%s is neither replayed nor seeded", entry.Name())
		}
	}
}

// question is one recorded call, with what Relaticle answered.
type question struct {
	Person    string          `json:"person"`
	Role      string          `json:"role"`
	Call      string          `json:"call"`
	Arguments json.RawMessage `json:"arguments"`
	IsError   bool            `json:"is_error"`
	Answer    any             `json:"answer"`
	// Headers are those sent beside the role, Rows what the call changed and Bucket the files it stored or
	// took away: only a scenario has them.
	Headers map[string]string `json:"headers"`
	Rows    []any             `json:"rows"`
	Bucket  []any             `json:"bucket"`
	name    string
}

// answer is what either side said: a tool's `content` and `structuredContent`, a JSON-RPC `error`, or
// a route's `status` and `body`. A text that holds JSON is that JSON.
type answer struct {
	IsError bool
	Value   any
	Rows    []any
	Bucket  []any
}

// replay asks the service what Relaticle was asked in one folder of the recording, over HTTP, on the
// recorded rows and at the recorded moment, and compares every answer.
func replay(t *testing.T, folder string) {
	t.Helper()
	t.Parallel()
	if !slices.Contains(replayed, folder) {
		t.Fatalf("%s is replayed but not listed in replayed", folder)
	}
	recording := crmtest.ReadRecording(t)
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	service := serve(t, crm.New(pool, crm.Options{
		Now: func() time.Time { return recording.At }, BaseURL: recording.BaseURL,
	}), recording)
	before := crmtest.Rows(t, pool)

	questions := readQuestions(t, filepath.Join(crmtest.Folder(t), "answers"), folder)
	problems := compareAll(questions, accepted, service.ask)
	for _, problem := range problems {
		t.Error(problem)
	}
	if !maps.Equal(crmtest.Rows(t, pool), before) {
		t.Error("the questions changed the rows")
	}
	t.Logf("%s: %d recorded answers compared, %d problems", folder, len(questions), len(problems))
}

// readQuestions reads every file of a folder, by folder/name.
func readQuestions(t *testing.T, root, folder string) map[string]question {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, folder))
	if err != nil {
		t.Fatal(err)
	}
	questions := make(map[string]question, len(entries))
	for _, entry := range entries {
		raw, err := os.ReadFile(filepath.Join(root, folder, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var read question
		if err := decode(raw, &read); err != nil || read.Call == "" || read.Person == "" || read.Answer == nil {
			t.Fatalf("%s/%s is not a recorded answer: %v", folder, entry.Name(), err)
		}
		questions[folder+"/"+strings.TrimSuffix(entry.Name(), ".json")] = read
	}
	return questions
}

// compareAll says what is wrong: an answer that differs, one that could not be had, a folder with
// nothing in it, a pattern of the accepted differences that explains nothing.
func compareAll(questions map[string]question, accepted []difference, ask func(question) (answer, error)) []string {
	if len(questions) == 0 {
		return []string{"no recorded answer to compare"}
	}
	var problems []string
	folders, explained := map[string]bool{}, map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(questions)) {
		folders[path.Dir(name)] = true
		asked := questions[name]
		got, err := ask(asked)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %s was not compared: %v", name, asked.Call, err))
			continue
		}
		want := answer{IsError: asked.IsError, Value: readTexts(asked.Answer), Rows: asked.Rows, Bucket: asked.Bucket}
		got.Value = readTexts(got.Value)
		for _, accept := range accepted {
			for _, pattern := range accept.files {
				if matched, _ := path.Match(pattern, name); !matched {
					continue
				}
				apart := len(diff(want, got))
				accept.settle(&want, &got)
				explained[pattern+accept.reason] = explained[pattern+accept.reason] || len(diff(want, got)) < apart
			}
		}
		if found := diff(want, got); len(found) > 0 {
			var arguments bytes.Buffer
			_ = json.Compact(&arguments, asked.Arguments)
			problems = append(problems, fmt.Sprintf("%s: %s %s\n    %s", name, asked.Call, &arguments, strings.Join(found[:min(len(found), 12)], "\n    ")))
		}
	}
	for _, accept := range accepted {
		for _, pattern := range accept.files {
			if folders[path.Dir(pattern)] && !explained[pattern+accept.reason] {
				problems = append(problems, fmt.Sprintf("the accepted difference %q explains nothing in %s", accept.reason, pattern))
			}
		}
	}
	return problems
}

// ask puts a recorded question to the service, as the person and in the role of then.
func (s *service) ask(asked question) (answer, error) {
	if method, route, isRoute := strings.Cut(asked.Call, " "); isRoute {
		var sent []byte
		if method != http.MethodGet {
			sent = asked.Arguments
		}
		status, body, err := s.sendWith(asked.Headers, method, route, sent, asked.Person, asked.Role)
		if err != nil {
			return answer{}, err
		}
		var read any
		// A delete answers with no body, as it was recorded.
		if err := decode(body, &read); err != nil && status != http.StatusNoContent {
			return answer{}, fmt.Errorf("%d without JSON: %s", status, body)
		}
		return answer{IsError: status >= http.StatusBadRequest, Value: map[string]any{"status": json.Number(fmt.Sprint(status)), "body": read}}, nil
	}
	call, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": asked.Call, "arguments": asked.Arguments},
	})
	if err != nil {
		return answer{}, err
	}
	status, body, err := s.sendWith(asked.Headers, http.MethodPost, "/mcp", call, asked.Person, asked.Role)
	if err != nil {
		return answer{}, err
	}
	if status != http.StatusOK {
		return answer{}, fmt.Errorf("%d: %s", status, body)
	}
	return readToolAnswer(body)
}

// readToolAnswer opens the JSON-RPC envelope, sent as JSON or as one server-sent event.
func readToolAnswer(body []byte) (answer, error) {
	if _, data, isEvent := bytes.Cut(body, []byte("data: ")); isEvent && !bytes.HasPrefix(body, []byte("{")) {
		body = data
	}
	var envelope struct {
		Result map[string]any `json:"result"`
		Error  any            `json:"error"`
	}
	if err := decode(body, &envelope); err != nil {
		return answer{}, fmt.Errorf("%w: %s", err, body)
	}
	if envelope.Error != nil {
		return answer{IsError: true, Value: map[string]any{"error": envelope.Error}}, nil
	}
	if envelope.Result == nil {
		return answer{}, fmt.Errorf("neither a result nor an error: %s", body)
	}
	failed, _ := envelope.Result["isError"].(bool)
	delete(envelope.Result, "isError")
	return answer{IsError: failed, Value: envelope.Result}, nil
}

// readTexts puts the JSON a tool wrote as text in the text's place, so that it is compared by meaning.
func readTexts(value any) any {
	object, _ := value.(map[string]any)
	blocks, _ := object["content"].([]any)
	for _, block := range blocks {
		block, _ := block.(map[string]any)
		text, _ := block["text"].(string)
		var read any
		if decode([]byte(text), &read) == nil {
			block["text"] = read
		}
	}
	return value
}

// decode keeps numbers as they were written and refuses anything after the value.
func decode(raw []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(into); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("more than one JSON value")
	}
	return nil
}

func diff(want, got answer) []string {
	var found []string
	if want.IsError != got.IsError {
		found = append(found, fmt.Sprintf("is_error: got %t, want %t", got.IsError, want.IsError))
	}
	found = append(found, diffValues("answer", want.Value, got.Value)...)
	if len(want.Rows)+len(got.Rows) > 0 {
		found = append(found, diffValues("rows", want.Rows, got.Rows)...)
	}
	if len(want.Bucket)+len(got.Bucket) > 0 {
		found = append(found, diffValues("bucket", want.Bucket, got.Bucket)...)
	}
	return found
}

// diffValues compares two JSON values by meaning: names in any order, 10 the same as 10.0.
func diffValues(at string, want, got any) []string {
	switch want := want.(type) {
	case map[string]any:
		got, ok := got.(map[string]any)
		if !ok {
			break
		}
		names := maps.Clone(want)
		maps.Copy(names, got)
		var found []string
		for _, name := range slices.Sorted(maps.Keys(names)) {
			wanted, inWant := want[name]
			gotten, inGot := got[name]
			switch {
			case !inGot:
				found = append(found, fmt.Sprintf("%s.%s: missing, want %.200v", at, name, wanted))
			case !inWant:
				found = append(found, fmt.Sprintf("%s.%s: not in the recording, got %.200v", at, name, gotten))
			default:
				found = append(found, diffValues(at+"."+name, wanted, gotten)...)
			}
		}
		return found
	case []any:
		got, ok := got.([]any)
		if !ok {
			break
		}
		var found []string
		if len(got) != len(want) {
			found = append(found, fmt.Sprintf("%s: %d entries, want %d", at, len(got), len(want)))
		}
		for i := range min(len(want), len(got)) {
			found = append(found, diffValues(fmt.Sprintf("%s[%d]", at, i), want[i], got[i])...)
		}
		return found
	case json.Number:
		got, ok := got.(json.Number)
		if ok && sameNumber(want, got) {
			return nil
		}
	default:
		if want == got {
			return nil
		}
	}
	return []string{fmt.Sprintf("%s: got %#.200v, want %#.200v", at, got, want)}
}

func sameNumber(a, b json.Number) bool {
	x, okX := new(big.Rat).SetString(a.String())
	y, okY := new(big.Rat).SetString(b.String())
	return okX && okY && x.Cmp(y) == 0
}
