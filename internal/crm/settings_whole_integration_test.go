//go:build db_integration

package crm_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// Each settings change broken at each of its statements, by a caller that gives up and by a connection
// that is lost, leaves nothing; then it is made whole.
func TestASettingsChangeIsWholeOrNothing(t *testing.T) {
	store, caller, pool, broken := settled(t)
	company := kind(t, "company")
	field := single(t, pool, "SELECT id FROM custom_fields WHERE entity_type = 'company' AND code = 'zona'")
	read := readStages(t, store, caller)
	changes := []struct {
		name string
		make func() error
	}{
		{"create", func() error {
			return second(store.CreateField(t.Context(), caller, byHand, company,
				crm.ParseNewField(map[string]any{"name": "Regione", "type": "select", "options": []any{"Nord", "Sud"}})))
		}},
		{"change", func() error {
			return second(store.ChangeField(t.Context(), caller, byHand, company, field, crm.ParseFieldChange(map[string]any{"active": false})))
		}},
		{"stages", func() error {
			return second(store.SetStages(t.Context(), caller, byHand, read.change("Sopralluogo", "Qualificazione", "Prospezione")))
		}},
		{"delete", func() error { return store.DeleteField(t.Context(), caller, byHand, company, field) }},
	}
	ways := brokenWays(t, pool)
	for _, change := range changes {
		before := crmtest.Rows(t, pool)
		for at, made := int64(1), false; !made; at++ {
			for _, how := range ways {
				broken.fault, broken.at = how, at
				broken.sent.Store(0)
				err := change.make()
				if broken.sent.Load() < at {
					if err != nil || maps.Equal(crmtest.Rows(t, pool), before) {
						t.Fatalf("%s, nothing broken: %v", change.name, err)
					}
					made = true
					break
				}
				if err == nil || at > 30 {
					t.Fatalf("%s broken at statement %d: %v", change.name, at, err)
				}
				if _, correctable := errors.AsType[*crm.InputError](err); correctable {
					t.Errorf("%s broken at statement %d, a person is told %v", change.name, at, err)
				}
				if !maps.Equal(crmtest.Rows(t, pool), before) {
					t.Fatalf("%s broken at statement %d, rows are left", change.name, at)
				}
			}
		}
		broken.at = 0
	}
}

func TestTwoFieldsOfOneNameAtOnce(t *testing.T) {
	store, caller, pool, _ := settled(t)
	company := kind(t, "company")
	done := make(chan error, 6)
	for range cap(done) {
		go func() {
			done <- second(store.CreateField(t.Context(), caller, byHand, company,
				crm.ParseNewField(map[string]any{"name": "Regione", "type": "text"})))
		}()
	}
	var made int
	for range cap(done) {
		if err := <-done; err == nil {
			made++
		} else {
			refusal(t, err)
		}
	}
	if count := single(t, pool, "SELECT count(*)::text FROM custom_fields WHERE name = 'Regione'"); made != 1 || count != "1" {
		t.Errorf("%d calls made it, %s fields", made, count)
	}
}
