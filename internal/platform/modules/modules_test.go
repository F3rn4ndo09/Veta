package modules_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/modules"
)

func TestList_Seeded(t *testing.T) {
	svc := modules.NewService(testdb.New(t))
	got, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Key != "terceros" || !got[0].Enabled || got[0].Label == "" {
		t.Fatalf("modules = %+v", got)
	}
}

func TestGate_Disabled(t *testing.T) {
	svc := modules.NewService(testdb.New(t))
	if err := svc.Set(context.Background(), "mesa", false); err != nil {
		t.Fatal(err)
	}
	h := modules.Gate(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for path, want := range map[string]int{
		"/api/v1/helpdesk/tickets": http.StatusForbidden,
		"/api/v1/helpdesk":         http.StatusForbidden,
		"/api/v1/helpdeskx":        http.StatusTeapot,
		"/api/v1/sedes":            http.StatusTeapot,
		"/api/v1/terceros/1":       http.StatusTeapot,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s = %d, want %d", path, rec.Code, want)
		}
		if want == http.StatusForbidden && !strings.Contains(rec.Body.String(), "module_disabled") {
			t.Errorf("%s body = %s", path, rec.Body)
		}
	}
	// Re-enabling takes effect immediately (cache invalidated by Set).
	if err := svc.Set(context.Background(), "mesa", true); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/helpdesk/tickets", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("after enable = %d", rec.Code)
	}
}

func TestSet_Unknown(t *testing.T) {
	svc := modules.NewService(testdb.New(t))
	if err := svc.Set(context.Background(), "sistema", false); !errors.Is(err, modules.ErrLocked) {
		t.Fatalf("err = %v", err)
	}
}

func TestSet_Audited(t *testing.T) {
	pool := testdb.New(t)
	svc := modules.NewService(pool)
	ctx := context.Background()
	if err := svc.Set(ctx, "terceros", false); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'modules.updated' AND entity_id = 'terceros'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
}
