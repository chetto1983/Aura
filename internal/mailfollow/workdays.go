package mailfollow

import "time"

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
