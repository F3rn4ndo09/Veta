package account_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/account"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
)

type env struct {
	t        *testing.T
	pool     *pgxpool.Pool
	sess     *auth.Sessions
	user     uuid.UUID
	current  uuid.UUID
	required bool
	h        http.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	e := &env{t: t, pool: pool, sess: auth.NewSessions(pool, time.Hour, 12*time.Hour, nil)}
	e.user = testdb.User(t, pool, "ana@x.co", "asesor_comercial")
	ctx := context.Background()
	tok, err := e.sess.Create(ctx, e.user, "10.0.0.1", "Firefox", false)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.sess.Lookup(ctx, tok)
	e.current = s.ID
	mux := http.NewServeMux()
	guard := func(string) func(http.Handler) http.Handler { return func(h http.Handler) http.Handler { return h } }
	account.NewHandler(account.Deps{
		Pool: pool, Users: users.NewService(pool), Sessions: e.sess,
		RequiresMFA: func(context.Context, uuid.UUID) (bool, error) { return e.required, nil },
		Caller: func(r *http.Request) (uuid.UUID, uuid.UUID, bool) {
			return e.user, e.current, true
		},
	}).Register(mux, guard)
	e.h = mux
	return e
}

func (e *env) do(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	id := e.user
	r = r.WithContext(audit.WithActor(r.Context(), audit.Actor{UserID: &id}))
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return rec
}

func TestProfile_GetAndPatch(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/v1/account", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"asesor_comercial"`) || strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	rec = e.do("PATCH", "/api/v1/account", `{"full_name":"Ana Pérez","phone":"3001234567","job_title":"Asesora"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"job_title":"Asesora"`) {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PATCH", "/api/v1/account", `{"email":"otro@x.co"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("email change = %d", rec.Code)
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'user.update' AND entity_id = $1`, e.user.String()).Scan(&n)
	if n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
}

func TestSessions_CannotRevokeCurrentOrOthers(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("DELETE", "/api/v1/account/sessions/"+e.current.String(), ""); rec.Code != http.StatusConflict {
		t.Fatalf("revoke current = %d", rec.Code)
	}
	other := testdb.User(t, e.pool, "otro@x.co")
	tok, _ := e.sess.Create(context.Background(), other, "10.0.0.9", "x", false)
	s, _ := e.sess.Lookup(context.Background(), tok)
	if rec := e.do("DELETE", "/api/v1/account/sessions/"+s.ID.String(), ""); rec.Code != http.StatusNotFound {
		t.Fatalf("revoke other user's = %d", rec.Code)
	}
}

func TestRevokeOthers_KeepsCurrent(t *testing.T) {
	e := newEnv(t)
	for range 2 {
		if _, err := e.sess.Create(context.Background(), e.user, "10.0.0.2", "Chrome", false); err != nil {
			t.Fatal(err)
		}
	}
	rec := e.do("POST", "/api/v1/account/sessions/revoke-others", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revoked":2`) {
		t.Fatalf("revoke others = %d %s", rec.Code, rec.Body)
	}
	rec = e.do("GET", "/api/v1/account/sessions", "")
	var out struct {
		Items   []auth.SessionInfo
		Current uuid.UUID
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Current != e.current {
		t.Fatalf("sessions = %s", rec.Body)
	}
}

func TestMFADisable_RequiredByRole409(t *testing.T) {
	e := newEnv(t)
	e.required = true
	if rec := e.do("POST", "/api/v1/account/mfa/disable", `{"password":"x","code":"123456"}`); rec.Code != http.StatusConflict {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

func TestExport_NoSecrets(t *testing.T) {
	e := newEnv(t)
	_, _ = e.pool.Exec(context.Background(), `UPDATE users SET totp_secret = 'secretbytes' WHERE id = $1`, e.user)
	rec := e.do("GET", "/api/v1/account/export", "")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("export = %d %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	for _, banned := range []string{"password_hash", "totp_secret", "token", "secretbytes", `"x"`} {
		if strings.Contains(body, banned) {
			t.Errorf("export contains %q", banned)
		}
	}
	for _, want := range []string{`"profile"`, `"roles"`, `"sessions"`, `"tickets"`, `"notifications"`, `"activity"`} {
		if !strings.Contains(body, want) {
			t.Errorf("export lacks %s", want)
		}
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'account.export'`).Scan(&n)
	if n != 1 {
		t.Fatalf("export audit rows = %d", n)
	}
}
