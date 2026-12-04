package approvaltext

import (
	"regexp"
	"strconv"
	"sync"

	crondesc "github.com/lnquy/cron"
)

// The task tool writes a schedule as `once`, `every <n>m` or `cron "<expr>"` (approvalSchedule in
// internal/agent/tools/task_consent_card.go). Telegram reads it in Italian; a cron keeps its
// expression beside the words, so they can be checked against what will run. The cockpit does the
// same with cronstrue (web/src/approvals/cadence.ts): both libraries port the same descriptor.

var (
	cronSchedule  = regexp.MustCompile(`^cron "(.+)"$`)
	everySchedule = regexp.MustCompile(`^every (\d+)m$`)
)

var italianCron = sync.OnceValues(func() (*crondesc.ExpressionDescriptor, error) {
	return crondesc.NewDescriptor(crondesc.Use24HourTimeFormat(true), crondesc.Verbose(true),
		crondesc.SetLocales(crondesc.Locale_it))
})

// italianCadence is a schedule in Italian words, or the schedule as written when it has none.
func italianCadence(schedule string) string {
	if schedule == "once" {
		return "una volta"
	}
	if m := everySchedule.FindStringSubmatch(schedule); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n == 1 {
			return "ogni minuto"
		}
		return "ogni " + m[1] + " minuti"
	}
	m := cronSchedule.FindStringSubmatch(schedule)
	if m == nil {
		return schedule
	}
	descriptor, err := italianCron()
	if err != nil {
		return schedule
	}
	words, err := descriptor.ToDescription(m[1], crondesc.Locale_it)
	if err != nil || words == "" {
		return schedule
	}
	return words + " (" + m[1] + ")"
}
