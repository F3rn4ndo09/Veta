package helpdesk_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/helpdesk"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/settings"
)

type env struct {
	t         *testing.T
	pool      *pgxpool.Pool
	svc       *helpdesk.Service
	now       time.Time
	requester helpdesk.Viewer
	attender  helpdesk.Viewer
	other     helpdesk.Viewer
	category  uuid.UUID
}

var bogota, _ = time.LoadLocation("America/Bogota")

// newEnv starts on Monday 2026-12-21 09:00 Bogotá (inside business hours).
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	e := &env{t: t, pool: pool, now: time.Date(2026, 12, 21, 9, 0, 0, 0, bogota)}
	e.svc = helpdesk.NewService(pool, settings.NewService(pool)).WithClock(func() time.Time { return e.now })
	testdb.Role(t, pool, "tic", "servicio.mesa.atender")
	e.requester = helpdesk.Viewer{ID: testdb.User(t, pool, "ana@x.co")}
	e.attender = helpdesk.Viewer{ID: testdb.User(t, pool, "tic@x.co", "tic"), Attender: true}
	e.other = helpdesk.Viewer{ID: testdb.User(t, pool, "otro@x.co")}
	cats, err := e.svc.Categories(context.Background(), false)
	if err != nil || len(cats) != 8 {
		t.Fatalf("categories = %d %v", len(cats), err)
	}
	e.category = cats[0].ID
	return e
}

// ctx carries the viewer as audit actor, as the auth middleware does.
func (e *env) ctx(v helpdesk.Viewer) context.Context {
	id := v.ID
	return audit.WithActor(context.Background(), audit.Actor{UserID: &id})
}

func (e *env) create(v helpdesk.Viewer, priority string) helpdesk.Ticket {
	e.t.Helper()
	tk, err := e.svc.Create(e.ctx(v), v, helpdesk.CreateInput{
		CategoryID: e.category, Priority: priority, Title: "No imprime", Description: "La impresora de caja no responde",
	})
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	return tk
}

func (e *env) unread(user uuid.UUID) int {
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, user).Scan(&n)
	return n
}

func TestCreate_CodeAndSLA(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "alta")
	if tk.Code != "TIC-2026-0001" || tk.Status != "abierto" || tk.Requester.ID != e.requester.ID {
		t.Fatalf("ticket = %+v", tk)
	}
	if want := e.now.Add(time.Hour); !tk.ResponseDueAt.Equal(want) {
		t.Errorf("response due = %s, want %s", tk.ResponseDueAt, want)
	}
	if want := time.Date(2026, 12, 21, 17, 0, 0, 0, bogota); !tk.ResolutionDueAt.Equal(want) {
		t.Errorf("resolution due = %s, want %s", tk.ResolutionDueAt, want)
	}
	if e.create(e.requester, "media").Code != "TIC-2026-0002" {
		t.Error("second code")
	}
	if e.unread(e.attender.ID) != 2 || e.unread(e.requester.ID) != 0 {
		t.Errorf("notices attender=%d requester=%d", e.unread(e.attender.ID), e.unread(e.requester.ID))
	}
	d, err := e.svc.Get(e.ctx(e.requester), e.requester, tk.Code)
	if err != nil || len(d.Timeline) != 1 || d.Timeline[0].Kind != "created" {
		t.Fatalf("timeline = %+v %v", d.Timeline, err)
	}
}

func TestCreate_Validation(t *testing.T) {
	e := newEnv(t)
	for name, in := range map[string]helpdesk.CreateInput{
		"no title":     {CategoryID: e.category, Priority: "media", Description: "x"},
		"bad priority": {CategoryID: e.category, Priority: "urgente", Title: "t", Description: "x"},
		"no category":  {Priority: "media", Title: "t", Description: "x"},
		"long title":   {CategoryID: e.category, Priority: "media", Title: strings.Repeat("a", 151), Description: "x"},
		"6 attachments": {CategoryID: e.category, Priority: "media", Title: "t", Description: "x",
			Attachments: []string{"1", "2", "3", "4", "5", "6"}},
		"missing file": {CategoryID: e.category, Priority: "media", Title: "t", Description: "x",
			Attachments: []string{strings.Repeat("b", 64)}},
	} {
		_, err := e.svc.Create(e.ctx(e.requester), e.requester, in)
		var ve *helpdesk.ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestCodeConcurrent(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	codes := make(chan string, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tk, err := e.svc.Create(e.ctx(e.requester), e.requester, helpdesk.CreateInput{CategoryID: e.category, Priority: "media", Title: "t", Description: "d"})
			if err != nil {
				t.Error(err)
				return
			}
			codes <- tk.Code
		}()
	}
	wg.Wait()
	close(codes)
	seen := map[string]bool{}
	for c := range codes {
		seen[c] = true
	}
	for i := 1; i <= 10; i++ {
		if !seen[fmt.Sprintf("TIC-2026-%04d", i)] {
			t.Fatalf("codes = %v", seen)
		}
	}
}

func TestVisibility_ListAndGet(t *testing.T) {
	e := newEnv(t)
	mine := e.create(e.requester, "media")
	theirs := e.create(e.other, "media")
	rows, total, err := e.svc.List(context.Background(), e.requester, helpdesk.Filter{Scope: "all"})
	if err != nil || total != 1 || rows[0].Code != mine.Code {
		t.Fatalf("requester list = %+v %d %v", rows, total, err)
	}
	if _, err := e.svc.Get(context.Background(), e.requester, theirs.Code); !errors.Is(err, helpdesk.ErrNotFound) {
		t.Fatalf("get other's err = %v", err)
	}
	_, total, _ = e.svc.List(context.Background(), e.attender, helpdesk.Filter{Scope: "all"})
	if total != 2 {
		t.Fatalf("attender total = %d", total)
	}
	_, total, _ = e.svc.List(context.Background(), e.attender, helpdesk.Filter{Scope: "all", Q: "0002"})
	if total != 1 {
		t.Fatalf("search total = %d", total)
	}
}

func TestVisibility_InternalHidden(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	if err := e.svc.Comment(e.ctx(e.attender), e.attender, tk.Code, "nota secreta", true, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Comment(e.ctx(e.attender), e.attender, tk.Code, "hola", false, nil); err != nil {
		t.Fatal(err)
	}
	d, _ := e.svc.Get(context.Background(), e.requester, tk.Code)
	for _, en := range d.Timeline {
		if en.Internal || strings.Contains(en.Body, "secreta") {
			t.Fatalf("requester sees internal entry %+v", en)
		}
	}
	d, _ = e.svc.Get(context.Background(), e.attender, tk.Code)
	found := false
	for _, en := range d.Timeline {
		found = found || en.Internal
	}
	if !found {
		t.Fatal("attender does not see internal note")
	}
}

func TestPause_ShiftsDue(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	if err := e.svc.SetStatus(e.ctx(e.attender), e.attender, tk.Code, helpdesk.StatusInput{Status: "en_espera"}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(2 * time.Hour)
	if err := e.svc.SetStatus(e.ctx(e.attender), e.attender, tk.Code, helpdesk.StatusInput{Status: "en_proceso"}); err != nil {
		t.Fatal(err)
	}
	d, _ := e.svc.Get(context.Background(), e.attender, tk.Code)
	if want := tk.ResolutionDueAt.Add(2 * time.Hour); !d.ResolutionDueAt.Equal(want) {
		t.Fatalf("due = %s, want %s", d.ResolutionDueAt, want)
	}
}

func TestFirstResponse(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	_ = e.svc.Comment(e.ctx(e.requester), e.requester, tk.Code, "¿alguien?", false, nil)
	d, _ := e.svc.Get(context.Background(), e.attender, tk.Code)
	if d.FirstResponseAt != nil {
		t.Fatal("requester comment set first response")
	}
	e.now = e.now.Add(10 * time.Minute)
	_ = e.svc.Comment(e.ctx(e.attender), e.attender, tk.Code, "voy", false, nil)
	d, _ = e.svc.Get(context.Background(), e.attender, tk.Code)
	if d.FirstResponseAt == nil || !d.FirstResponseAt.Equal(e.now) {
		t.Fatalf("first response = %v", d.FirstResponseAt)
	}
	if e.unread(e.requester.ID) != 1 {
		t.Fatalf("requester notices = %d", e.unread(e.requester.ID))
	}
}

func TestAssign_RequiresAttender(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	other := e.other.ID
	var ve *helpdesk.ValidationError
	if err := e.svc.Assign(e.ctx(e.attender), e.attender, tk.Code, &other); !errors.As(err, &ve) {
		t.Fatalf("assign non-attender err = %v", err)
	}
	if err := e.svc.Assign(e.ctx(e.requester), e.requester, tk.Code, &e.attender.ID); !errors.Is(err, helpdesk.ErrForbidden) {
		t.Fatalf("requester assign err = %v", err)
	}
	admin := testdb.User(t, e.pool, "admin@x.co", "admin_sistema")
	if err := e.svc.Assign(e.ctx(e.attender), e.attender, tk.Code, &admin); err != nil {
		t.Fatal(err)
	}
	if e.unread(admin) != 1 { // assigned (admin joined after creation)
		t.Fatalf("admin notices = %d", e.unread(admin))
	}
}

func TestAudit_InternalBodyNotLogged(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	_ = e.svc.Comment(e.ctx(e.attender), e.attender, tk.Code, "clave del router: 1234", true, nil)
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'helpdesk.ticket.comment'`).Scan(&n)
	if n != 1 {
		t.Fatalf("comment audit rows = %d", n)
	}
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE after::text LIKE '%router%'`).Scan(&n)
	if n != 0 {
		t.Fatal("internal note body in audit log")
	}
}

func TestUpdate_PriorityRecomputesDue(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "baja")
	p := "critica"
	if err := e.svc.Update(e.ctx(e.attender), e.attender, tk.Code, &p, nil); err != nil {
		t.Fatal(err)
	}
	d, _ := e.svc.Get(context.Background(), e.attender, tk.Code)
	if d.Priority != "critica" || !d.ResolutionDueAt.Equal(e.now.Add(4*time.Hour)) {
		t.Fatalf("after priority change = %s %s", d.Priority, d.ResolutionDueAt)
	}
	if err := e.svc.Update(e.ctx(e.requester), e.requester, tk.Code, &p, nil); !errors.Is(err, helpdesk.ErrForbidden) {
		t.Fatalf("requester update err = %v", err)
	}
}

func TestSummaryAndOverdueFilter(t *testing.T) {
	e := newEnv(t)
	e.create(e.requester, "critica")
	e.create(e.requester, "baja")
	e.now = e.now.Add(5 * time.Hour)
	s, err := e.svc.Summary(context.Background(), e.attender)
	if err != nil || s.Open != 2 || s.Unassigned != 2 || s.Overdue != 1 || s.Mine != 0 {
		t.Fatalf("summary = %+v %v", s, err)
	}
	rows, _, _ := e.svc.List(context.Background(), e.attender, helpdesk.Filter{Scope: "all", Overdue: true})
	if len(rows) != 1 || rows[0].Priority != "critica" || !rows[0].Overdue {
		t.Fatalf("overdue rows = %+v", rows)
	}
}
