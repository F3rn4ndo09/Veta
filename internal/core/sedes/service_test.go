package sedes_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/core/sedes"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func newSvc(t *testing.T) (*sedes.Service, func(code string) sedes.Sede) {
	t.Helper()
	svc := sedes.NewService(testdb.New(t))
	byCode := func(code string) sedes.Sede {
		t.Helper()
		all, err := svc.List(context.Background(), true)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.Code == code {
				return s
			}
		}
		t.Fatalf("sede %s not found", code)
		return sedes.Sede{}
	}
	return svc, byCode
}

func TestSeed(t *testing.T) {
	svc, _ := newSvc(t)
	got, err := svc.List(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Code != "BAQ" || got[1].Code != "BOG" {
		t.Fatalf("seed: %+v", got)
	}
	if got[0].MunicipioDane != "08001" || got[1].MunicipioDane != "11001" {
		t.Fatalf("municipios: %+v", got)
	}
	if got[0].Name != "Barranquilla" || got[0].Address != "Calle 76 # 74-34" || *got[0].Phone != "+573006553144" {
		t.Fatalf("BAQ: %+v", got[0])
	}
	if got[1].Name != "Bogotá" || got[1].Address != "Calle 81 # 8-29" || *got[1].Phone != "+573245180861" {
		t.Fatalf("BOG: %+v", got[1])
	}
}

func valid() sedes.CreateInput {
	return sedes.CreateInput{Code: "MDE", Name: "Medellín", MunicipioDane: "05001", Address: "Carrera 43A # 1-50", Phone: "+576041234567"}
}

func TestCreate_InvalidCode(t *testing.T) {
	svc, _ := newSvc(t)
	in := valid()
	in.Code = "barr"
	_, err := svc.Create(context.Background(), in)
	var ve *sedes.ValidationError
	if !errors.As(err, &ve) || ve.Field != "code" {
		t.Fatalf("err = %v, want validation error on code", err)
	}
}

func TestCreate_Validation(t *testing.T) {
	svc, _ := newSvc(t)
	cases := map[string]func(*sedes.CreateInput){
		"code":           func(in *sedes.CreateInput) { in.Code = "mde" },
		"name":           func(in *sedes.CreateInput) { in.Name = "   " },
		"municipio_dane": func(in *sedes.CreateInput) { in.MunicipioDane = "5001" },
		"address":        func(in *sedes.CreateInput) { in.Address = "" },
		"phone":          func(in *sedes.CreateInput) { in.Phone = "3001234567" },
	}
	long := strings.Repeat("a", 121)
	for field, mut := range cases {
		in := valid()
		mut(&in)
		_, err := svc.Create(context.Background(), in)
		var ve *sedes.ValidationError
		if !errors.As(err, &ve) || ve.Field != field {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	in := valid()
	in.Name = long
	if _, err := svc.Create(context.Background(), in); err == nil {
		t.Error("name over 120 chars accepted")
	}
	in = valid()
	in.Phone = ""
	s, err := svc.Create(context.Background(), in)
	if err != nil || s.Phone != nil || !s.Active {
		t.Fatalf("optional phone: %+v %v", s, err)
	}
}

func TestCreate_DuplicateCode(t *testing.T) {
	svc, _ := newSvc(t)
	in := valid()
	in.Code = "BAQ"
	if _, err := svc.Create(context.Background(), in); !errors.Is(err, sedes.ErrCodeTaken) {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdate_Audited(t *testing.T) {
	pool := testdb.New(t)
	svc := sedes.NewService(pool)
	ctx := context.Background()
	baq := testdb.SedeID(t, pool, "BAQ")
	newAddr := "Calle 76 # 75-10"
	got, err := svc.Update(ctx, baq, sedes.UpdateInput{Address: &newAddr})
	if err != nil || got.Address != newAddr {
		t.Fatalf("update: %+v %v", got, err)
	}
	var before, after []byte
	if err := pool.QueryRow(ctx, `SELECT before, after FROM audit_log WHERE action = 'sede.update' AND entity_id = $1`, baq.String()).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	var bm, am map[string]any
	_ = json.Unmarshal(before, &bm)
	_ = json.Unmarshal(after, &am)
	if bm["address"] != "Calle 76 # 74-34" || am["address"] != newAddr {
		t.Fatalf("before/after: %s / %s", before, after)
	}
	// A no-op update writes nothing.
	if _, err := svc.Update(ctx, baq, sedes.UpdateInput{Address: &newAddr}); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'sede.update'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
}

func TestCreate_Audited(t *testing.T) {
	pool := testdb.New(t)
	svc := sedes.NewService(pool)
	s, err := svc.Create(context.Background(), valid())
	if err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'sede.create' AND entity_id = $1 AND before IS NULL AND after->>'code' = 'MDE'`, s.ID.String()).Scan(&n)
	if n != 1 {
		t.Fatalf("create audit rows = %d", n)
	}
}

func TestDeactivate_And_ListInactive(t *testing.T) {
	svc, byCode := newSvc(t)
	ctx := context.Background()
	off := false
	if _, err := svc.Update(ctx, byCode("BOG").ID, sedes.UpdateInput{Active: &off}); err != nil {
		t.Fatal(err)
	}
	active, _ := svc.List(ctx, false)
	all, _ := svc.List(ctx, true)
	if len(active) != 1 || len(all) != 2 {
		t.Fatalf("active=%d all=%d", len(active), len(all))
	}
	if _, err := svc.Get(ctx, uuid.New()); !errors.Is(err, sedes.ErrNotFound) {
		t.Fatalf("get unknown: %v", err)
	}
	phone := ""
	s, err := svc.Update(ctx, byCode("BAQ").ID, sedes.UpdateInput{Phone: &phone})
	if err != nil || s.Phone != nil {
		t.Fatalf("clear phone: %+v %v", s, err)
	}
}

// passthrough stands in for the auth chain: authorization is covered where
// the real guard is wired (cmd/veta).
func passthrough(string) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler { return h }
}

func TestHTTP(t *testing.T) {
	svc := sedes.NewService(testdb.New(t))
	mux := http.NewServeMux()
	sedes.NewHandler(svc).Register(mux, passthrough)
	do := func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	errCode := func(m map[string]any) any { e, _ := m["error"].(map[string]any); return e["code"] }

	code, m := do("POST", "/api/v1/sedes", `{"code":"MDE","name":"Medellín","municipio_dane":"05001","address":"Carrera 43A # 1-50"}`)
	if code != 201 || m["code"] != "MDE" {
		t.Fatalf("create: %d %v", code, m)
	}
	id := m["id"].(string)
	if code, m = do("POST", "/api/v1/sedes", `{"code":"MDE","name":"x","municipio_dane":"05001","address":"y"}`); code != 409 || errCode(m) != "conflict" {
		t.Fatalf("duplicate: %d %v", code, m)
	}
	if code, m = do("POST", "/api/v1/sedes", `{"code":"mde","name":"x","municipio_dane":"05001","address":"y"}`); code != 400 || errCode(m) != "code" {
		t.Fatalf("lowercase code: %d %v", code, m)
	}
	if code, _ = do("POST", "/api/v1/sedes", `{"code":"ABC","bogus":1}`); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
	if code, _ = do("POST", "/api/v1/sedes", `{"code":"ABC"} {}`); code != 400 {
		t.Fatalf("trailing json: %d", code)
	}
	if code, _ = do("PATCH", "/api/v1/sedes/"+id, `{"code":"XYZ"}`); code != 400 {
		t.Fatalf("code is immutable: %d", code)
	}
	if code, _ = do("PATCH", "/api/v1/sedes/"+id, `{}`); code != 400 {
		t.Fatalf("empty patch: %d", code)
	}
	if code, m = do("PATCH", "/api/v1/sedes/"+id, `{"phone":"12"}`); code != 400 || errCode(m) != "phone" {
		t.Fatalf("bad phone: %d %v", code, m)
	}
	if code, m = do("PATCH", "/api/v1/sedes/"+id, `{"active":false}`); code != 200 || m["active"] != false {
		t.Fatalf("deactivate: %d %v", code, m)
	}
	if _, m = do("GET", "/api/v1/sedes", ""); len(m["items"].([]any)) != 2 {
		t.Fatalf("list hides inactive: %v", m)
	}
	if _, m = do("GET", "/api/v1/sedes?include_inactive=true", ""); len(m["items"].([]any)) != 3 {
		t.Fatalf("include_inactive: %v", m)
	}
	if code, _ = do("GET", "/api/v1/sedes?include_inactive=maybe", ""); code != 400 {
		t.Fatalf("bad flag: %d", code)
	}
	if code, _ = do("GET", "/api/v1/sedes/"+id, ""); code != 200 {
		t.Fatalf("get: %d", code)
	}
	if code, _ = do("GET", "/api/v1/sedes/"+uuid.NewString(), ""); code != 404 {
		t.Fatalf("get unknown: %d", code)
	}
	if code, _ = do("DELETE", "/api/v1/sedes/"+id, ""); code != 405 {
		t.Fatalf("delete must not exist: %d", code)
	}
}
