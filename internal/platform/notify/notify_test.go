package notify_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/notify"
)

func TestSend_ExcludesActorAndDedupes(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	actor, a, b := testdb.User(t, pool, "actor@x.co"), testdb.User(t, pool, "a@x.co"), testdb.User(t, pool, "b@x.co")
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return notify.Send(ctx, tx, actor, []uuid.UUID{a, b, b, actor}, notify.Notice{Kind: "test", Title: "Hola", Link: "/x"})
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := notify.NewService(pool)
	for user, want := range map[uuid.UUID]int{a: 1, b: 1, actor: 0} {
		items, unread, err := svc.List(ctx, user, false, 10)
		if err != nil || len(items) != want || unread != want {
			t.Errorf("user list = %d unread %d err %v, want %d", len(items), unread, err, want)
		}
	}
}

func TestSend_RejectsExternalLink(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	a := testdb.User(t, pool, "a@x.co")
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return notify.Send(ctx, tx, uuid.Nil, []uuid.UUID{a}, notify.Notice{Kind: "k", Title: "t", Link: "//evil.example"})
	})
	if err == nil {
		t.Fatal("external link accepted")
	}
}

func TestMarkRead_OnlyOwn(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	a, b := testdb.User(t, pool, "a@x.co"), testdb.User(t, pool, "b@x.co")
	_ = db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return notify.Send(ctx, tx, uuid.Nil, []uuid.UUID{a}, notify.Notice{Kind: "k", Title: "t", Link: "/"})
	})
	svc := notify.NewService(pool)
	items, _, _ := svc.List(ctx, a, false, 10)
	if err := svc.MarkRead(ctx, b, items[0].ID); !errors.Is(err, notify.ErrNotFound) {
		t.Fatalf("other user mark read err = %v", err)
	}
	if err := svc.MarkRead(ctx, a, items[0].ID); err != nil {
		t.Fatal(err)
	}
	_, unread, _ := svc.List(ctx, a, false, 10)
	if unread != 0 {
		t.Fatalf("unread = %d", unread)
	}
	unreadItems, _, _ := svc.List(ctx, a, true, 10)
	if len(unreadItems) != 0 {
		t.Fatalf("unread-only list = %d", len(unreadItems))
	}
}

func TestPurge_ReadOlderThan(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	a := testdb.User(t, pool, "a@x.co")
	_ = db.InTx(ctx, pool, func(tx pgx.Tx) error {
		for range 3 {
			if err := notify.Send(ctx, tx, uuid.Nil, []uuid.UUID{a}, notify.Notice{Kind: "k", Title: "t", Link: "/"}); err != nil {
				return err
			}
		}
		return nil
	})
	svc := notify.NewService(pool)
	if err := svc.MarkAllRead(ctx, a); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE notifications SET read_at = now() - interval '100 days' WHERE id = (SELECT min(id) FROM notifications)`)
	n, err := svc.Purge(ctx, time.Now().Add(-90*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("purged %d err %v", n, err)
	}
}
