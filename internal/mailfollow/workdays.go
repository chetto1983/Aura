package mailfollow

import "time"

// A deadline notice is told on a working day, Monday to Friday, from nine to seven.
const opensAt, closesAt = 9, 19

func workday(t time.Time) bool {
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}

// AddWorkdays is n working days after from, at the same wall-clock time in loc.
func AddWorkdays(from time.Time, n int, loc *time.Location) time.Time {
	t := from.In(loc)
	for n > 0 {
		t = t.AddDate(0, 0, 1)
		if workday(t) {
			n--
		}
	}
	return t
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
