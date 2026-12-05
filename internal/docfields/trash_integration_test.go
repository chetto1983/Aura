//go:build arcadedb_integration

package docfields

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The trash marks ride on the record the file manager's move carries, and a restore takes them
// back with the values still there.
func TestTheTrashMarkTravelsWithTheRecordAndClears(t *testing.T) {
	s, ctx := liveStore(t)
	id := uuid.NewString()
	rec, err := s.Record(ctx, id, "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyDiff(ctx, id, []string{rec.RecordID}, Diff{Set: []Value{{Field: FieldType, ValueKey: "lbl-fattura"}}}, SetByOperator); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	trashed, err := s.MarkTrashed(ctx, id, "chat/a.pdf", "Contratto ACME.pdf", now, now.Add(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if trashed.RecordID != rec.RecordID || trashed.TrashKey != ".aura-trash/"+rec.RecordID+"/chat/a.pdf" || trashed.FileName != "Contratto ACME.pdf" {
		t.Fatalf("trashed = %+v", trashed)
	}
	if list, err := s.TrashList(ctx, id); err != nil || len(list) != 0 {
		t.Fatalf("trash before the move = %v, %v; a marked record still on its key is not in the trash", list, err)
	}
	if err := s.Move(ctx, id, "chat/a.pdf", trashed.TrashKey); err != nil {
		t.Fatal(err)
	}
	got, err := s.Trashed(ctx, id, rec.RecordID)
	if err != nil {
		t.Fatal(err)
	}
	if got.OriginalKey != "chat/a.pdf" || got.FileName != "Contratto ACME.pdf" || !got.TrashedAt.Equal(now) || !got.PurgeAfter.Equal(now.Add(30*24*time.Hour)) {
		t.Fatalf("trashed record = %+v", got)
	}
	if expired, err := s.ExpiredTrash(ctx, id, now.Add(29*24*time.Hour)); err != nil || len(expired) != 0 {
		t.Fatalf("expired at day 29 = %v, %v", expired, err)
	}
	if expired, err := s.ExpiredTrash(ctx, id, now.Add(30*24*time.Hour)); err != nil || len(expired) != 1 {
		t.Fatalf("expired at day 30 = %v, %v", expired, err)
	}
	if err := s.Move(ctx, id, trashed.TrashKey, "chat/a.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearTrashed(ctx, id, rec.RecordID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Trashed(ctx, id, rec.RecordID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restored record still trashed: %v", err)
	}
	back, err := s.Record(ctx, id, "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if back.RecordID != rec.RecordID || len(back.Values) != 1 || back.Values[0].ValueKey != "lbl-fattura" {
		t.Fatalf("restored record = %+v, want its id and its type back", back)
	}
}

// A file someone put under .aura-trash/ by another road carries no mark: the trash neither lists nor
// purges it.
func TestTheTrashListsOnlyMarkedRecords(t *testing.T) {
	s, ctx := liveStore(t)
	id := uuid.NewString()
	if _, err := s.Record(ctx, id, ".aura-trash/x/chat/b.pdf"); err != nil {
		t.Fatal(err)
	}
	if list, err := s.TrashList(ctx, id); err != nil || len(list) != 0 {
		t.Fatalf("trash = %v, %v; want nothing", list, err)
	}
	if expired, err := s.ExpiredTrash(ctx, id, time.Now().Add(100*365*24*time.Hour)); err != nil || len(expired) != 0 {
		t.Fatalf("expired = %v, %v; want nothing", expired, err)
	}
}

// An object that carries no filename metadata is shown in the trash by its key's last part.
func TestATrashedDocumentWithoutANameShowsItsKeys(t *testing.T) {
	s, ctx := liveStore(t)
	id := uuid.NewString()
	if _, err := s.Record(ctx, id, "chat/c.pdf"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	trashed, err := s.MarkTrashed(ctx, id, "chat/c.pdf", "", now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(ctx, id, "chat/c.pdf", trashed.TrashKey); err != nil {
		t.Fatal(err)
	}
	if list, err := s.TrashList(ctx, id); err != nil || len(list) != 1 || list[0].FileName != "c.pdf" {
		t.Fatalf("trash = %+v, %v; want c.pdf", list, err)
	}
}
