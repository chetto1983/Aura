package mailfollow

import (
	"fmt"
	"time"
)

// A deadline notice is told on a working day, Monday to Friday, from nine to seven.
const opensAt, closesAt = 9, 19

func workday(t time.Time) bool {
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}

// AddWorkdays is n working days after from, at the same wall-clock time in loc.
func AddWorkdays(from time.Time, n int, loc *time.Location) time.Time {
	t := from.In(loc)
	days := 0
	for n > 0 {
		days++
		// A day at noon exists in every zone: stepping t itself would keep the hour a clock change moved.
		if workday(time.Date(t.Year(), t.Month(), t.Day()+days, 12, 0, 0, 0, loc)) {
			n--
		}
	}
	return t.AddDate(0, 0, days)
}

// NoticeAt is the first instant at or after deadline that falls in working hours in loc.
func NoticeAt(deadline time.Time, loc *time.Location) time.Time {
	t := deadline.In(loc)
	if workday(t) && t.Hour() >= opensAt && t.Hour() < closesAt {
		return t
	}
	next := time.Date(t.Year(), t.Month(), t.Day(), opensAt, 0, 0, 0, loc)
	for !next.After(t) || !workday(next) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

var (
	weekdays = [...]string{"dom", "lun", "mar", "mer", "gio", "ven", "sab"}
	months   = [...]string{"gen", "feb", "mar", "apr", "mag", "giu", "lug", "ago", "set", "ott", "nov", "dic"}
)

// ShortDay is t's weekday and day of the month as the person reads them, "ven 26".
func ShortDay(t time.Time) string {
	return fmt.Sprintf("%s %d", weekdays[t.Weekday()], t.Day())
}

func shortDate(t time.Time) string {
	return ShortDay(t) + " " + months[t.Month()-1]
}
