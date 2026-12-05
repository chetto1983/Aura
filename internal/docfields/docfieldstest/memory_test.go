package docfieldstest

import "testing"

func TestMemoryKeepsTheTrashContract(t *testing.T) {
	t.Parallel()
	RunTrashContract(t, func(*testing.T) (TrashStore, string) { return NewMemory(), "owner-1" })
}
