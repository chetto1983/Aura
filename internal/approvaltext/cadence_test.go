package approvaltext

import "testing"

// Telegram reads a task's schedule the way the cockpit does: a cron in Italian words with its
// expression beside them, an interval in minutes, and anything else as the tool wrote it.
func TestTheCadenceReadsInItalian(t *testing.T) {
	t.Parallel()
	for schedule, want := range map[string]string{
		`cron "0 21 * * *"`:    "Alle 21:00, ogni giorno (0 21 * * *)",
		`cron "30 22 * * 1-5"`: "Alle 22:30, lunedì al venerdì (30 22 * * 1-5)",
		"every 30m":            "ogni 30 minuti",
		"every 1m":             "ogni minuto",
		"once":                 "una volta",
		"at":                   "at",
		`cron "not a cron"`:    `cron "not a cron"`,
		"":                     "",
	} {
		if got := italianCadence(schedule); got != want {
			t.Errorf("italianCadence(%q) = %q, want %q", schedule, got, want)
		}
	}
}
