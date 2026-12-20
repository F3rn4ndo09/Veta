package apitokens_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/apitokens"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func ok() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t, found := apitokens.FromContext(r.Context())
		if !found || t.Name == "" {
			http.Error(w, "no token in context", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func call(h http.Handler, auth string) int {
	req := httptest.NewRequest(http.MethodGet, "/api/internal/v1/catalog", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestToken_ShownOnceStoredHashed(t *testing.T) {
	pool := testdb.New(t)
	svc := apitokens.NewService(pool)
	ctx := context.Background()

	plain, tok, err := svc.Issue(ctx, "veta-public", []string{apitokens.ScopeCatalogRead})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain, "vt_") || len(plain) != 3+43 {
		t.Fatalf("token format: %q", plain)
	}
	if tok.Prefix != plain[:8] {
		t.Fatalf("prefix %q, want %q", tok.Prefix, plain[:8])
	}
	var row string
	if err := pool.QueryRow(ctx, `SELECT row_to_json(t)::text FROM api_tokens t WHERE id = $1`, tok.ID).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row, plain) || strings.Contains(row, plain[3:]) {
		t.Fatalf("row stores the token text: %s", row)
	}
	got, err := svc.Verify(ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != tok.ID {
		t.Fatalf("verify returned %v, want %v", got.ID, tok.ID)
	}
	last := "A"
	if plain[len(plain)-1] == 'A' {
		last = "B"
	}
	if _, err := svc.Verify(ctx, plain[:len(plain)-1]+last); !errors.Is(err, apitokens.ErrInvalidToken) {
		t.Fatalf("altered token: %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != tok.ID {
		t.Fatalf("list = %v, %v", list, err)
	}
}

func TestToken_Revoked(t *testing.T) {
	pool := testdb.New(t)
	svc := apitokens.NewService(pool)
	ctx := context.Background()
	plain, tok, err := svc.Issue(ctx, "veta-public", []string{apitokens.ScopeCatalogRead})
	if err != nil {
		t.Fatal(err)
	}
	h := apitokens.Middleware(svc, apitokens.ScopeCatalogRead)(ok())
	if c := call(h, "Bearer "+plain); c != http.StatusOK {
		t.Fatalf("valid token: %d", c)
	}
	if err := svc.Revoke(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}
	if c := call(h, "Bearer "+plain); c != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d, want 401", c)
	}
	if err := svc.Revoke(ctx, tok.ID); !errors.Is(err, apitokens.ErrNotFound) {
		t.Fatalf("second revoke: %v", err)
	}
}

func TestMiddleware_MissingAndScope(t *testing.T) {
	pool := testdb.New(t)
	svc := apitokens.NewService(pool)
	plain, _, err := svc.Issue(context.Background(), "x", []string{apitokens.ScopeCatalogRead})
	if err != nil {
		t.Fatal(err)
	}
	h := apitokens.Middleware(svc, apitokens.ScopeCatalogRead)(ok())
	for _, a := range []string{"", "Bearer", "Bearer ", "Basic abc", "Bearer vt_nope", plain} {
		if c := call(h, a); c != http.StatusUnauthorized {
			t.Errorf("auth %q: %d, want 401", a, c)
		}
	}
	other := apitokens.Middleware(svc, "orders:write")(ok())
	if c := call(other, "Bearer "+plain); c != http.StatusForbidden {
		t.Fatalf("missing scope: %d, want 403", c)
	}
}

func TestMiddleware_LastUsedThrottled(t *testing.T) {
	pool := testdb.New(t)
	svc := apitokens.NewService(pool)
	ctx := context.Background()
	plain, tok, err := svc.Issue(ctx, "x", []string{apitokens.ScopeCatalogRead})
	if err != nil {
		t.Fatal(err)
	}
	h := apitokens.Middleware(svc, apitokens.ScopeCatalogRead)(ok())
	call(h, "Bearer "+plain)
	var first time.Time
	if err := pool.QueryRow(ctx, `SELECT last_used_at FROM api_tokens WHERE id = $1`, tok.ID).Scan(&first); err != nil {
		t.Fatalf("last_used_at not set: %v", err)
	}
	call(h, "Bearer "+plain)
	var second time.Time
	if err := pool.QueryRow(ctx, `SELECT last_used_at FROM api_tokens WHERE id = $1`, tok.ID).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if !second.Equal(first) {
		t.Fatalf("last_used_at rewritten within a minute: %v → %v", first, second)
	}
}

func TestIssue_Validation(t *testing.T) {
	svc := apitokens.NewService(testdb.New(t))
	ctx := context.Background()
	var ve *apitokens.ValidationError
	if _, _, err := svc.Issue(ctx, " ", []string{apitokens.ScopeCatalogRead}); !errors.As(err, &ve) || ve.Field != "name" {
		t.Fatalf("empty name: %v", err)
	}
	if _, _, err := svc.Issue(ctx, "x", []string{"admin"}); !errors.As(err, &ve) || ve.Field != "scopes" {
		t.Fatalf("unknown scope: %v", err)
	}
	if _, _, err := svc.Issue(ctx, "x", nil); !errors.As(err, &ve) || ve.Field != "scopes" {
		t.Fatalf("no scope: %v", err)
	}
}

func TestHTTP_IssueShowsTokenOnce(t *testing.T) {
	svc := apitokens.NewService(testdb.New(t))
	mux := http.NewServeMux()
	pass := func(string) func(http.Handler) http.Handler { return func(h http.Handler) http.Handler { return h } }
	apitokens.NewHandler(svc).Register(mux, pass)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/integrations/tokens", strings.NewReader(`{"name":"veta-public","scopes":["catalog:read"]}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("issue: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Token string `json:"token"`
		Item  struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !strings.HasPrefix(out.Token, "vt_") {
		t.Fatalf("issue body %s: %v", rec.Body, err)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/integrations/tokens", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), out.Token[3:]) || !strings.Contains(rec.Body.String(), out.Item.ID) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/integrations/tokens", strings.NewReader(`{"name":"x","scopes":["admin"]}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad scope: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/integrations/tokens/"+out.Item.ID+"/revoke", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
}
