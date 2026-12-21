package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/db/testdb"
	"github.com/f3rn4ndo09/veta/internal/platform/settings"
)

func TestSchedule_Default(t *testing.T) {
	svc := settings.NewService(testdb.New(t))
	s, err := svc.Schedule(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Zone != "America/Bogota" || len(s.Days) != 6 {
		t.Fatalf("default schedule = %+v", s)
	}
	if s.Days[5] != (settings.DaySpan{Day: 6, Start: "09:00", End: "13:00"}) {
		t.Fatalf("saturday = %+v", s.Days[5])
	}
}

func TestPut_RejectsBadSchedule(t *testing.T) {
	svc := settings.NewService(testdb.New(t))
	for _, raw := range []string{
		`{"zona":"America/Bogota","dias":[{"dia":1,"inicio":"25:00","fin":"26:00"}]}`,
		`{"zona":"America/Bogota","dias":[{"dia":1,"inicio":"10:00","fin":"09:00"}]}`,
		`{"zona":"America/Bogota","dias":[{"dia":8,"inicio":"08:00","fin":"09:00"}]}`,
		`{"zona":"Nowhere/City","dias":[]}`,
	} {
		err := svc.Put(context.Background(), settings.KeySchedule, json.RawMessage(raw))
		var ve *settings.ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%s: err = %v, want ValidationError", raw, err)
		}
	}
	if err := svc.Put(context.Background(), "nope", json.RawMessage(`{}`)); !errors.Is(err, settings.ErrUnknownKey) {
		t.Fatalf("unknown key err = %v", err)
	}
}

func TestPut_Audited(t *testing.T) {
	pool := testdb.New(t)
	svc := settings.NewService(pool)
	ctx := context.Background()
	in := `{"razon_social":"Supellex Home S.A.S.","nit":"900123456","dv":"7","telefono":"3000000000","correo":"info@example.com"}`
	if err := svc.Put(ctx, settings.KeyCompany, json.RawMessage(in)); err != nil {
		t.Fatal(err)
	}
	c, err := svc.Company(ctx)
	if err != nil || c.RazonSocial != "Supellex Home S.A.S." || c.DV != "7" {
		t.Fatalf("company = %+v %v", c, err)
	}
	var after []byte
	if err := pool.QueryRow(ctx, `SELECT after FROM audit_log WHERE action = 'settings.updated' AND entity_id = 'empresa'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if err := svc.Put(ctx, settings.KeyCompany, json.RawMessage(`{"razon_social":"","nit":"x"}`)); err == nil {
		t.Fatal("empty razon social accepted")
	}
}
