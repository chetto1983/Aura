//go:build arcadedb_integration

package docfields_test

import (
	"testing"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfields/docfieldstest"
	"github.com/google/uuid"
)

// The store the trash's unit tests use keeps the same contract as this one.
func TestTheStoreKeepsTheTrashContract(t *testing.T) {
	docfieldstest.RunTrashContract(t, func(t *testing.T) (docfieldstest.TrashStore, string) {
		s, _ := docfields.LiveStore(t)
		return s, uuid.NewString()
	})
}
