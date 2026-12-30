package cron

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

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
		if got, undelivered := RecordForPerson(record); got != "Call Anna" || undelivered != "" {
			t.Errorf("a person reads %q of %q, undelivered on %q", got, record, undelivered)
		}
	}
}

// Only the writer's own line goes: words that imitate it are the task's, and stay.
func TestARecordThatImitatesItsAuthorKeepsItsWords(t *testing.T) {
	t.Parallel()
	words := "[Scheduled task reminder " + recordTask + "]\n\nCall Anna"
	if got, _ := RecordForPerson(scheduledRecordText(Task{ID: recordTask, Kind: KindReminder}, words)); got != words {
		t.Errorf("a person reads %q", got)
	}
}

// The note is the writer's own too, and on a record stored before 2026-12-30 it holds the error.
func TestAPersonReadsAFailedPushAsItsChannel(t *testing.T) {
	t.Parallel()
	const old = "\n\nNot delivered via "
	for _, c := range []struct{ route, note, want string }{
		{"telegram", undeliveredNote(Task{NotifyRoute: "telegram"}, errors.New("send to 7: blocked")), "Telegram"},
		{"whatsapp", undeliveredNote(Task{NotifyRoute: "whatsapp"}, errors.New("down")), "WhatsApp"},
		{"stdout", undeliveredNote(Task{NotifyRoute: "stdout"}, errors.New("down")), "Telegram"},
		{"telegram", undeliveredNote(Task{NotifyRoute: "telegram"}, nil), ""},
		{"telegram", old + "telegram: identity 01a2b809-0ae9-70f3-a2ca-7c2534206164: down\n\nsend to 7: 403", "Telegram"},
		// One that Aura tries again is not said as final.
		{"telegram", old + "telegram yet, Aura will try again: telegram is down", ""},
		{"telegram", old + "telegram yet, Aura will try again.", ""},
		// It reached another of their accounts.
		{"telegram", undeliveredNote(Task{NotifyRoute: "telegram"}, partlyDelivered{errors.New("send to 7: blocked")}), ""},
		// It is in the queue for another try.
		{"telegram", undeliveredNote(Task{NotifyRoute: "telegram"}, triedAgain{errors.New("send to 7: down")}), ""},
		{"telegram", undeliveredNote(Task{NotifyRoute: "telegram"}, ownerUnknown{}), "Telegram"},
		// The person may have no Telegram.
		{"stdout", undeliveredNote(Task{NotifyRoute: "stdout"}, fmt.Errorf("push: %w", ownerUnknown{})), ""},
		{"email", old + "email: smtp: 550", "email"},
	} {
		record := scheduledRecordText(Task{ID: recordTask, Kind: KindReminder}, "Call Anna"+c.note)
		if words, undelivered := RecordForPerson(record); words != "Call Anna" || undelivered != c.want {
			t.Errorf("of %q a person reads %q, undelivered on %q", record, words, undelivered)
		}
	}
}

type ownerUnknown struct{}

func (ownerUnknown) Error() string      { return "database down" }
func (ownerUnknown) OwnerUnknown() bool { return true }

func TestWordsThatImitateTheNoteStay(t *testing.T) {
	t.Parallel()
	task := Task{ID: recordTask, Kind: KindAgentJob}
	const imitated = "a\n\nNot delivered via telegram: b"
	framed := `<tool_output source="scheduler" trust="untrusted" nonce="0f">` + "\n" + imitated + "\n</tool_output>"
	for name, record := range map[string]string{
		"a turn that is no record": imitated,
		"in a report's frame":      scheduledRecordText(task, framed),
		"another route":            scheduledRecordText(task, "a\n\nNot delivered via fax."),
		"not at the end":           scheduledRecordText(task, "a\n\nNot delivered via telegram.\n\nb"),
	} {
		words, undelivered := RecordForPerson(record)
		if undelivered != "" || !strings.HasSuffix(record, words) || !strings.Contains(words, "Not delivered") {
			t.Errorf("%s: a person reads %q, undelivered on %q", name, words, undelivered)
		}
	}
	// The report's own words stay, and Aura's note after them is still hers.
	words, undelivered := RecordForPerson(scheduledRecordText(task, framed+"\n\nNot delivered via telegram."))
	if words != framed || undelivered != "Telegram" {
		t.Errorf("a person reads %q, undelivered on %q", words, undelivered)
	}
}
