package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

func TestRecord_StoresActorAndDiff(t *testing.T) {
	pool := testdb.New(t)
	uid := uuid.New()
	ctx := audit.WithActor(context.Background(), audit.Actor{
		UserID: &uid, IP: "10.0.0.5", UserAgent: "test-agent", RequestID: "req-1",
	})
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{
			Action: "update", Entity: "sede", EntityID: "BAQ",
			Before: map[string]string{"name": "A"}, After: map[string]string{"name": "B"},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	evs, total, err := audit.List(ctx, pool, audit.Filter{Entity: "sede", EntityID: "BAQ"})
	if err != nil || total != 1 || len(evs) != 1 {
		t.Fatalf("List = %v, %d, %v", evs, total, err)
	}
	e := evs[0]
	if e.Action != "update" || e.IP != "10.0.0.5" || e.UserAgent != "test-agent" || e.RequestID != "req-1" ||
		e.UserID == nil || *e.UserID != uid {
		t.Errorf("event = %+v", e)
	}
	if string(e.Before) != `{"name": "A"}` || string(e.After) != `{"name": "B"}` {
		t.Errorf("before/after = %s / %s", e.Before, e.After)
	}
}

func TestRecord_NullIPAndNilStates(t *testing.T) {
	pool := testdb.New(t)
	for _, ip := range []string{"", "not-an-ip"} {
		ctx := audit.WithActor(context.Background(), audit.Actor{IP: ip})
		err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
			return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "x", EntityID: "1"})
		})
		if err != nil {
			t.Fatalf("ip %q: %v", ip, err)
		}
	}
	var nulls, beforeNulls int
	err := pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE ip IS NULL), count(*) FILTER (WHERE before IS NULL AND after IS NULL) FROM audit_log`).
		Scan(&nulls, &beforeNulls)
	if err != nil || nulls != 2 || beforeNulls != 2 {
		t.Errorf("nulls = %d, %d, err %v", nulls, beforeNulls, err)
	}
}

type secretUser struct {
	Email        string `json:"email"`
	PasswordHash string `audit:"-"`
	TOTP         string `json:"totp" audit:"-"`
	Nested       struct {
		Keep   string `json:"keep"`
		Secret string `json:"secret" audit:"-"`
	} `json:"nested"`
	Items []secretUser `json:"items,omitempty"`
}

func TestRecord_OmitsTaggedFields(t *testing.T) {
	pool := testdb.New(t)
	u := &secretUser{Email: "a@b.co", PasswordHash: "argon2id$xyz", TOTP: "SECRET"}
	u.Nested.Keep, u.Nested.Secret = "yes", "no"
	u.Items = []secretUser{{Email: "c@d.co", PasswordHash: "hash2"}}
	ctx := context.Background()
	if err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "user", EntityID: "1", After: u})
	}); err != nil {
		t.Fatal(err)
	}
	evs, _, err := audit.List(ctx, pool, audit.Filter{})
	if err != nil || len(evs) != 1 {
		t.Fatalf("List = %v, %v", evs, err)
	}
	after := string(evs[0].After)
	for _, leaked := range []string{"argon2id", "hash2", "SECRET", "PasswordHash", `"no"`, "secret"} {
		if strings.Contains(after, leaked) {
			t.Errorf("after leaks %q: %s", leaked, after)
		}
	}
	var got struct {
		Email  string
		Nested struct{ Keep string }
		Items  []struct{ Email string }
	}
	if err := json.Unmarshal(evs[0].After, &got); err != nil ||
		got.Email != "a@b.co" || got.Nested.Keep != "yes" || len(got.Items) != 1 || got.Items[0].Email != "c@d.co" {
		t.Errorf("after = %s (%v)", after, err)
	}
}

func TestAuditLog_IsAppendOnly(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "x", EntityID: "1"})
	}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{`UPDATE audit_log SET action='x'`, `DELETE FROM audit_log`, `TRUNCATE audit_log`} {
		_, err := pool.Exec(ctx, stmt)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: err = %v", stmt, err)
		}
	}
	if _, total, _ := audit.List(ctx, pool, audit.Filter{}); total != 1 {
		t.Errorf("total = %d, want 1", total)
	}
}

func TestRecord_RolledBackWithTx(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	boom := errors.New("boom")
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		if err := audit.Record(ctx, tx, audit.Entry{Action: "create", Entity: "x", EntityID: "1"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, total, err := audit.List(ctx, pool, audit.Filter{}); err != nil || total != 0 {
		t.Errorf("total = %d, err %v", total, err)
	}
}

func TestRecord_RequiresFields(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Entry{Entity: "x", EntityID: "1"})
	})
	if err == nil {
		t.Error("expected error for empty action")
	}
}

func TestListAndHandler_Filters(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	u1, u2 := uuid.New(), uuid.New()
	for i, c := range []struct {
		uid    uuid.UUID
		entity string
		id     string
	}{{u1, "sede", "BAQ"}, {u1, "sede", "BOG"}, {u2, "tercero", "9"}} {
		actx := audit.WithActor(ctx, audit.Actor{UserID: &c.uid})
		if err := db.InTx(actx, pool, func(tx pgx.Tx) error {
			return audit.Record(actx, tx, audit.Entry{Action: "create", Entity: c.entity, EntityID: c.id})
		}); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}

	evs, total, err := audit.List(ctx, pool, audit.Filter{UserID: &u1, Limit: 1})
	if err != nil || total != 2 || len(evs) != 1 || evs[0].EntityID != "BOG" {
		t.Errorf("by user, limit 1: %v total %d err %v (want newest first)", evs, total, err)
	}
	if _, total, _ = audit.List(ctx, pool, audit.Filter{Entity: "tercero"}); total != 1 {
		t.Errorf("entity filter total = %d", total)
	}
	future := time.Now().Add(time.Hour)
	if _, total, _ = audit.List(ctx, pool, audit.Filter{From: future}); total != 0 {
		t.Errorf("from future total = %d", total)
	}
	if _, total, _ = audit.List(ctx, pool, audit.Filter{To: future}); total != 3 {
		t.Errorf("to future total = %d", total)
	}

	h := audit.Handler(pool)
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/audit?"+q, nil))
		return rec
	}
	rec := get("entity=sede&limit=10")
	var body struct {
		Items []struct{ Entity, EntityID string }
		Total int
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Total != 2 || len(body.Items) != 2 {
		t.Errorf("handler: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{"user_id=zzz", "from=yesterday", "limit=-1", "offset=x"} {
		if rec := get(q); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", q, rec.Code)
		}
	}
}

func TestHandler_LogsListFailure(t *testing.T) {
	pool := testdb.New(t)
	pool.Close()

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/audit", nil)
	req.Header.Set("X-Request-ID", "req-xyz")
	httpx.RequestID(audit.Handler(pool)).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"internal"`) || strings.Contains(body, "closed") {
		t.Errorf("body should be generic: %s", body)
	}
	logged := buf.String()
	if !strings.Contains(logged, "audit list failed") || !strings.Contains(logged, "request_id=req-xyz") {
		t.Errorf("log = %q", logged)
	}
}

func TestHandler_OffsetBounds(t *testing.T) {
	pool := testdb.New(t)
	h := audit.Handler(pool)
	for q, want := range map[string]int{
		"offset=1000000": 200, "offset=1000001": 400, "offset=4294967296": 400,
		"offset=99999999999999999999": 400, "limit=4294967296": 200,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/audit?"+q, nil))
		if rec.Code != want {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	// List clamps instead of overflowing int32.
	if _, _, err := audit.List(context.Background(), pool, audit.Filter{Offset: 1 << 40, Limit: 1 << 40}); err != nil {
		t.Fatal(err)
	}
}
