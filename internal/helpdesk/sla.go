// Package helpdesk is the TIC help desk: tickets with priorities, SLA due
// dates in business hours, public comments and internal notes, and an
// event history.
package helpdesk

import (
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/settings"
)

// maxWalkDays bounds the business-hours walk (a schedule with one minute a
// week still ends; anything past this falls back to calendar time).
const maxWalkDays = 400

// Due returns start plus minutes: calendar minutes when always is true or
// the schedule has no working spans, otherwise only minutes inside the
// schedule's working spans, in its time zone.
func Due(start time.Time, minutes int, always bool, s settings.Schedule) time.Time {
	if minutes <= 0 {
		return start
	}
	if always || len(s.Days) == 0 {
		return start.Add(time.Duration(minutes) * time.Minute)
	}
	loc := s.Location()
	spans := map[time.Weekday][2]int{}
	for _, d := range s.Days {
		a, b := d.SpanMinutes()
		spans[time.Weekday(d.Day%7)] = [2]int{a, b} // 7 (Sunday) → time.Sunday (0)
	}
	cur := start.In(loc)
	left := time.Duration(minutes) * time.Minute
	for range maxWalkDays {
		midnight := time.Date(cur.Year(), cur.Month(), cur.Day(), 0, 0, 0, 0, loc)
		if span, ok := spans[cur.Weekday()]; ok {
			open := midnight.Add(time.Duration(span[0]) * time.Minute)
			closeAt := midnight.Add(time.Duration(span[1]) * time.Minute)
			if cur.Before(open) {
				cur = open
			}
			if cur.Before(closeAt) {
				if avail := closeAt.Sub(cur); left <= avail {
					return cur.Add(left)
				} else {
					left -= avail
				}
			}
		}
		cur = midnight.AddDate(0, 0, 1)
	}
	return cur.Add(left)
}
