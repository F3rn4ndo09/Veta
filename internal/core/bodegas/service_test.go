package bodegas_test

import (
	"context"
	"errors"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/core/bodegas"
	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
)

func TestSeed(t *testing.T) {
	svc := bodegas.NewService(testdb.New(t))
	got, err := svc.List(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Code != "BAQ-PPAL" || got[0].SedeCode != "BAQ" || got[1].Code != "BOG-PPAL" || got[1].SedeCode != "BOG" {
		t.Fatalf("seed: %+v", got)
	}
	if got[0].Name != "Principal Barranquilla" || got[1].Name != "Principal Bogotá" || !got[0].Active {
		t.Fatalf("names: %+v", got)
	}
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var ve *bodegas.ValidationError
	if !errors.As(err, &ve) || ve.Field != field {
		t.Fatalf("err = %v, want validation on %s", err, field)
	}
}

func TestCreate_InvalidCode(t *testing.T) {
	pool := testdb.New(t)
	svc := bodegas.NewService(pool)
	_, err := svc.Create(context.Background(), bodegas.CreateInput{Code: "baq1", Name: "X", SedeID: testdb.SedeID(t, pool, "BAQ")})
	wantField(t, err, "code")
}

func TestCreate_InactiveSede(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	bog := testdb.SedeID(t, pool, "BOG")
	if _, err := pool.Exec(ctx, `UPDATE sedes SET active = false WHERE id = $1`, bog); err != nil {
		t.Fatal(err)
	}
	_, err := bodegas.NewService(pool).Create(ctx, bodegas.CreateInput{Code: "BOG-SUR", Name: "Bodega sur", SedeID: bog})
	wantField(t, err, "sede_id")
}

func TestCreateUpdate(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	svc := bodegas.NewService(pool)
	b, err := svc.Create(ctx, bodegas.CreateInput{Code: "BAQ-TALLER", Name: "Taller", SedeID: testdb.SedeID(t, pool, "BAQ")})
	if err != nil {
		t.Fatal(err)
	}
	if b.SedeCode != "BAQ" || !b.Active {
		t.Fatalf("created: %+v", b)
	}
	if _, err := svc.Create(ctx, bodegas.CreateInput{Code: "BAQ-TALLER", Name: "Otra", SedeID: b.SedeID}); !errors.Is(err, bodegas.ErrCodeTaken) {
		t.Fatalf("dup: %v", err)
	}
	name, off := "Taller norte", false
	u, err := svc.Update(ctx, b.ID, bodegas.UpdateInput{Name: &name, Active: &off})
	if err != nil {
		t.Fatal(err)
	}
	if u.Name != name || u.Active || u.Code != "BAQ-TALLER" {
		t.Fatalf("updated: %+v", u)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'bodega' AND entity_id = $1`, b.ID.String()).Scan(&n); err != nil || n != 2 {
		t.Fatalf("audit rows = %d, %v", n, err)
	}
}
