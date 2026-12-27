package crm

import (
	"fmt"
	"time"
)

// zone is where the caller's days begin and end: their own time zone or, when its name means
// nothing here, the installation's.
func (s *Store) zone(c Caller) (*time.Location, error) {
	if zone, err := time.LoadLocation(c.Timezone); err == nil {
		return zone, nil
	}
	zone, err := time.LoadLocation(s.options.Timezone)
	if err != nil {
		return nil, fmt.Errorf("the installation's time zone: %w", err)
	}
	return zone, nil
}

// dayIn answers when a day begins and when the next one does, in UTC as the tables hold moments.
func dayIn(zone *time.Location, day time.Time) (begins, ends time.Time) {
	return midnight(zone, day), midnight(zone, day.AddDate(0, 0, 1))
}

func midnight(zone *time.Location, day time.Time) time.Time {
	begins := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	// Where the clock skips midnight, time.Date may answer the hour before it: the day begins when
	// the clock has moved.
	if begins.Day() != day.Day() {
		_, begins = begins.ZoneBounds()
	}
	return begins.UTC()
}
