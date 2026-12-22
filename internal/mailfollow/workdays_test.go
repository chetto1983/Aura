package mailfollow

import (
	"testing"
	"time"
)

func rome(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestAddWorkdaysSkipsTheWeekend(t *testing.T) {
	loc := rome(t)
	at := func(month time.Month, day, hour int) time.Time {
		return time.Date(2026, month, day, hour, 0, 0, 0, loc)
	}
	for _, c := range []struct{ from, want time.Time }{
		{at(12, 25, 10), at(12, 30, 10)}, // Friday to Wednesday
		{at(12, 21, 10), at(12, 24, 10)}, // Monday to Thursday
		{at(12, 26, 10), at(12, 30, 10)}, // Saturday to Wednesday
		{at(10, 23, 10), at(10, 28, 10)}, // over the end of summer time, the wall clock stays
		{at(12, 21, 10).UTC(), at(12, 24, 10)},
		{time.Date(2026, 3, 26, 2, 30, 0, 0, loc), time.Date(2026, 3, 31, 2, 30, 0, 0, loc)}, // over the hour summer time skips
	} {
		if got := AddWorkdays(c.from, 3, loc); !got.Equal(c.want) {
			t.Errorf("AddWorkdays(%s, 3) = %s, want %s", c.from, got, c.want)
		}
	}
}

func TestNoticeAtWaitsForWorkingHours(t *testing.T) {
	loc := rome(t)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, loc) }
	for _, c := range []struct{ deadline, want time.Time }{
		{at(25, 20, 30), at(28, 9, 0)}, // Friday evening to Monday
		{at(26, 12, 0), at(28, 9, 0)},  // Saturday
		{at(27, 23, 59), at(28, 9, 0)}, // Sunday night
		{at(22, 8, 10), at(22, 9, 0)},  // Tuesday before nine
		{at(22, 9, 0), at(22, 9, 0)},
		{at(22, 14, 0), at(22, 14, 0)},
		{at(22, 19, 0), at(23, 9, 0)},
		// Over the end of summer time, nine is still nine.
		{time.Date(2026, 10, 24, 12, 0, 0, 0, loc), time.Date(2026, 10, 26, 9, 0, 0, 0, loc)},
	} {
		if got := NoticeAt(c.deadline.UTC(), loc); !got.Equal(c.want) {
			t.Errorf("NoticeAt(%s) = %s, want %s", c.deadline, got, c.want)
		}
	}
}
