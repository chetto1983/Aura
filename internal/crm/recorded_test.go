package crm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// recordedWrite is a step of the scenarios in testdata/relaticle that gave a value to a custom field.
type recordedWrite struct {
	// at is the scenario and the step, as create-phones/3.
	at      string
	refused bool
	given   any
	// stored is what the row of the field holds after it, nil when the call made no such row.
	stored any
}

// recordedWrites are the steps that gave a value to the custom field of this code, which is kept in
// this column. Those that changed a row already there are told by their given value alone.
func recordedWrites(t *testing.T, code, column string) []recordedWrite {
	t.Helper()
	rows, err := os.ReadFile("testdata/relaticle/rows.sql")
	if err != nil {
		t.Fatal(err)
	}
	id := regexp.MustCompile(`\('(\w{26})', NULL, NULL, '\w{26}', '` + code + `'`).FindSubmatch(rows)
	files, err := filepath.Glob("testdata/relaticle/scenarios/*.json")
	if err != nil || len(files) == 0 || id == nil {
		t.Fatalf("no scenario or no field %s: %v", code, err)
	}
	var writes []recordedWrite
	for _, file := range files {
		content, err := os.ReadFile(file) // #nosec G304 -- a file of the recording
		if err != nil {
			t.Fatal(err)
		}
		var scenario struct {
			Name  string
			Steps []struct {
				Arguments map[string]any
				IsError   bool `json:"is_error"`
				Rows      []struct{ After map[string]any }
			}
		}
		if err := json.Unmarshal(content, &scenario); err != nil {
			t.Fatal(file, err)
		}
		for i, step := range scenario.Steps {
			fields, _ := step.Arguments["custom_fields"].(map[string]any)
			given, ok := fields[code]
			if !ok {
				continue
			}
			write := recordedWrite{at: fmt.Sprintf("%s/%d", scenario.Name, i), refused: step.IsError, given: given}
			for _, row := range step.Rows {
				if row.After["custom_field_id"] == string(id[1]) {
					write.stored = row.After[column]
				}
			}
			writes = append(writes, write)
		}
	}
	return writes
}
