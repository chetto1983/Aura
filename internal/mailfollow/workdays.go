package mailfollow

import (
	"strconv"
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
	weekdays = [...]string{"domenica", "lunedì", "martedì", "mercoledì", "giovedì", "venerdì", "sabato"}
	months   = [...]string{
		"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno",
		"luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre",
	}
)

// LongDay is t's day as the person reads it, "lunedì 4 gennaio".
func LongDay(t time.Time) string { return weekdays[t.Weekday()] + " " + dayMonth(t) }

func dayMonth(t time.Time) string {
	day := strconv.Itoa(t.Day())
	if t.Day() == 1 {
		day = "1°"
	}
	return day + " " + months[t.Month()-1]
}
