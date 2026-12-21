package helpdesk_test

import (
	"context"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/helpdesk"
)

func TestMarkOverdue_Once(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "critica")
	e.create(e.requester, "baja")
	ctx := context.Background()
	if n, err := e.svc.MarkOverdue(ctx); err != nil || n != 0 {
		t.Fatalf("early run = %d %v", n, err)
	}
	before := e.unread(e.attender.ID)
	e.now = e.now.Add(5 * time.Hour)
	if n, err := e.svc.MarkOverdue(ctx); err != nil || n != 1 {
		t.Fatalf("run = %d %v", n, err)
	}
	if n, _ := e.svc.MarkOverdue(ctx); n != 0 {
		t.Fatalf("second run = %d", n)
	}
	if e.unread(e.attender.ID) != before+1 {
		t.Fatal("attender not notified")
	}
	d, _ := e.svc.Get(ctx, e.attender, tk.Code)
	if last := d.Timeline[len(d.Timeline)-1]; last.Kind != "overdue" {
		t.Fatalf("last entry = %+v", last)
	}
}

func TestAutoClose_After7Days(t *testing.T) {
	e := newEnv(t)
	tk := e.create(e.requester, "media")
	if err := e.svc.SetStatus(e.ctx(e.attender), e.attender, tk.Code, helpdesk.StatusInput{Status: "resuelto", Solution: "s"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e.now = e.now.Add(6 * 24 * time.Hour)
	if n, _ := e.svc.AutoClose(ctx, helpdesk.ReopenWindow); n != 0 {
		t.Fatalf("closed early: %d", n)
	}
	e.now = e.now.Add(2 * 24 * time.Hour)
	if n, err := e.svc.AutoClose(ctx, helpdesk.ReopenWindow); err != nil || n != 1 {
		t.Fatalf("autoclose = %d %v", n, err)
	}
	d, _ := e.svc.Get(ctx, e.requester, tk.Code)
	if d.Status != "cerrado" || d.ClosedAt == nil {
		t.Fatalf("ticket = %s %v", d.Status, d.ClosedAt)
	}
}
