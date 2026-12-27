package cron

import "testing"

// The records are the writer's own, so the line and what cuts it cannot drift apart.
func TestAPersonReadsWhatTheRunSaidWithoutItsAuthorLine(t *testing.T) {
	t.Parallel()
	const id = "01a2b809-0ae9-70f3-a2ca-7c2534206164"
	for _, kind := range []TaskKind{KindReminder, KindAgentJob, KindMessage, KindMailAlert, KindMailFollow, KindBackupPostgres, KindMemoryTidy} {
		want := "Call Anna"
		if kind == KindReminder {
			want = "⏰ Call Anna"
		}
		record := scheduledRecordText(Task{ID: id, Kind: kind}, "Call Anna")
		if got := RecordForPerson(record); got != want {
			t.Errorf("a person reads %q of %q, want %q", got, record, want)
		}
	}

	tidy := Task{ID: id, Kind: KindMemoryTidy, Payload: []byte(`{"text":"Riordino della memoria"}`)}
	record := scheduledRecordText(tidy, "Two entries joined.")
	if got := RecordForPerson(record); got != "Riordino della memoria\n\nTwo entries joined." {
		t.Errorf("a person reads %q of a titled tidy, want its title kept", got)
	}
}
