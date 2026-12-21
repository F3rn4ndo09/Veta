package backups

import (
	"context"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func TestSummary_States(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	add := func(t *testing.T, svc *Service, status string, ago time.Duration) {
		t.Helper()
		_, err := svc.pool.Exec(context.Background(),
			`INSERT INTO backup_runs (kind, status, label, started_at, finished_at) VALUES ('diff', $1, 'L', $2, $2)`,
			status, now.Add(-ago))
		if err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name  string
		setup func(*testing.T, *Service)
		state string
		hasOK bool
	}{
		{"none", func(*testing.T, *Service) {}, StateNoData, false},
		{"ok 2h ago", func(t *testing.T, s *Service) { add(t, s, "ok", 2*time.Hour) }, StateUpToDate, true},
		{"only failed", func(t *testing.T, s *Service) { add(t, s, "failed", time.Hour) }, StateLate, false},
		{"ok 30h ago", func(t *testing.T, s *Service) { add(t, s, "ok", 30*time.Hour); add(t, s, "failed", time.Hour) }, StateLate, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := NewService(testdb.New(t))
			c.setup(t, svc)
			sum, err := svc.Summary(context.Background(), now)
			if err != nil {
				t.Fatal(err)
			}
			if sum.State != c.state || (sum.LastOK != nil) != c.hasOK {
				t.Fatalf("state = %q lastOK = %v, want %q %v", sum.State, sum.LastOK, c.state, c.hasOK)
			}
		})
	}
}
