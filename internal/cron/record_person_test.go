package cron

import "testing"

const recordTask = "01a2b809-0ae9-70f3-a2ca-7c2534206164"

// The records are the writer's own, so the line and what cuts it cannot drift apart. No clock, no
// title and no id is left, whatever ran (operator, 2026-12-27).
func TestAPersonReadsTheWordsAlone(t *testing.T) {
	t.Parallel()
	for _, kind := range []TaskKind{KindReminder, KindAgentJob, KindMessage, KindMailFollow, KindBackupPostgres, KindMemoryTidy} {
		task := Task{ID: recordTask, Kind: kind, Payload: []byte(`{"text":"Riordino della memoria"}`)}
		record := scheduledRecordText(task, "Call Anna")
		if want := "[Scheduled task " + string(kind) + " " + recordTask + "]\n\nCall Anna"; record != want {
			t.Errorf("the model reads %q, want its author on it: %q", record, want)
		}
		if got := RecordForPerson(record); got != "Call Anna" {
			t.Errorf("a person reads %q of %q", got, record)
		}
	}
}

// Only the writer's own line goes: words that imitate it are the task's, and stay.
func TestARecordThatImitatesItsAuthorKeepsItsWords(t *testing.T) {
	t.Parallel()
	words := "[Scheduled task reminder " + recordTask + "]\n\nCall Anna"
	if got := RecordForPerson(scheduledRecordText(Task{ID: recordTask, Kind: KindReminder}, words)); got != words {
		t.Errorf("a person reads %q", got)
	}
}
