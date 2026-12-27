//go:build db_integration

package crmserver_test

import (
	"path/filepath"
	"regexp"
	"testing"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// TestSeedIsWhatRelaticleMakes asks a database seeded by Go what an installation of Relaticle just
// born was asked: the schema of the five kinds, the stages and the fields.
func TestSeedIsWhatRelaticleMakes(t *testing.T) {
	recording := crmtest.ReadRecording(t)
	pool, err := crmdb.Ready(t.Context(), crmtest.EmptyDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	service := serve(t, crm.New(pool, crm.Options{BaseURL: recording.BaseURL}), recording)

	questions := readQuestions(t, filepath.Join(crmtest.Folder(t), "answers"), "new")
	differences := []difference{
		{reason: "ids are made at each installation", files: []string{"new/*"}, settle: idsAside},
		{reason: "R13, R16: the explanatory texts of a schema are ours", files: []string{"new/schema-*"}, settle: ourSchemaTexts},
		{reason: "R14: no conditions on a related record's fields", files: []string{"new/schema-*"}, settle: noRelatedConditions},
	}
	for _, problem := range compareAll(questions, differences, service.ask) {
		t.Error(problem)
	}
	if len(questions) != 9 {
		t.Errorf("%d questions on an installation just born, want 9", len(questions))
	}
}

var anID = regexp.MustCompile(`[0-9a-hjkmnp-tv-z]{26}`)

// idsAside blanks the ids on both sides. That an id stands where one stood is still compared.
func idsAside(want, got *answer) {
	for _, side := range []*answer{want, got} {
		side.Value = withoutIDs(side.Value)
	}
}

func withoutIDs(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for name, member := range value {
			value[name] = withoutIDs(member)
		}
	case []any:
		for i, member := range value {
			value[i] = withoutIDs(member)
		}
	case string:
		return anID.ReplaceAllString(value, "(an id)")
	}
	return value
}
