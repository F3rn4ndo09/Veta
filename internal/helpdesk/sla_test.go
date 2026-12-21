package helpdesk_test

import (
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/helpdesk"
	"github.com/f3rn4ndo09/veta/internal/platform/settings"
)

func TestDue(t *testing.T) {
	bog, err := time.LoadLocation("America/Bogota")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hh, mm int) time.Time { return time.Date(2026, 12, day, hh, mm, 0, 0, bog) }
	def := settings.DefaultSchedule()
	for _, c := range []struct {
		name    string
		start   time.Time
		minutes int
		always  bool
		sched   settings.Schedule
		want    time.Time
	}{
		{"friday late rolls to saturday", at(25, 17, 30), 60, false, def, at(26, 9, 30)},
		{"saturday short day", at(26, 12, 30), 60, false, def, at(28, 8, 30)},
		{"sunday closed", at(27, 10, 0), 30, false, def, at(28, 8, 30)},
		{"before opening", at(22, 7, 0), 60, false, def, at(22, 9, 0)},
		{"multi-day", at(23, 10, 0), 1440, false, def, at(25, 14, 0)},
		{"ends exactly at closing", at(21, 8, 0), 600, false, def, at(21, 18, 0)},
		{"always", at(27, 3, 10), 30, true, def, at(27, 3, 40)},
		{"empty schedule falls back to always", at(27, 3, 10), 30, false, settings.Schedule{Zone: "America/Bogota"}, at(27, 3, 40)},
	} {
		got := helpdesk.Due(c.start, c.minutes, c.always, c.sched)
		if !got.Equal(c.want) {
			t.Errorf("%s: got %s, want %s", c.name, got.In(bog), c.want)
		}
	}
}
