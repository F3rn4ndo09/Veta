// Package settings stores the general configuration as typed keys in a
// jsonb table. Every key has a default, so an empty table is a valid
// configuration; writes are validated and audited.
package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/settings/dbq"
)

// Keys of the configuration.
const (
	KeyCompany  = "empresa"
	KeySchedule = "horario_laboral"
)

// ErrUnknownKey is returned for a key outside the catalog.
var ErrUnknownKey = errors.New("settings: unknown key")

// ValidationError reports an invalid field of a setting.
type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return "settings: invalid " + e.Field + ": " + e.Message }

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// Company identifies the company on documents and screens.
type Company struct {
	RazonSocial string `json:"razon_social"`
	NIT         string `json:"nit"`
	DV          string `json:"dv"`
	Telefono    string `json:"telefono"`
	Correo      string `json:"correo"`
}

// DaySpan is the working span of one weekday (1 = Monday … 7 = Sunday).
type DaySpan struct {
	Day   int    `json:"dia"`
	Start string `json:"inicio"`
	End   string `json:"fin"`
}

// Schedule is the weekly working schedule in a time zone.
type Schedule struct {
	Zone string    `json:"zona"`
	Days []DaySpan `json:"dias"`
}

// Location loads the schedule's time zone (UTC if it cannot be loaded).
func (s Schedule) Location() *time.Location {
	if loc, err := time.LoadLocation(s.Zone); err == nil {
		return loc
	}
	return time.UTC
}

// DefaultSchedule is Monday–Friday 08:00–18:00 and Saturday 09:00–13:00 in Bogotá.
func DefaultSchedule() Schedule {
	s := Schedule{Zone: "America/Bogota"}
	for d := 1; d <= 5; d++ {
		s.Days = append(s.Days, DaySpan{Day: d, Start: "08:00", End: "18:00"})
	}
	s.Days = append(s.Days, DaySpan{Day: 6, Start: "09:00", End: "13:00"})
	return s
}

type def struct {
	fallback func() any
	validate func(raw json.RawMessage) (any, error)
}

var catalog = map[string]def{
	KeyCompany: {
		fallback: func() any { return Company{RazonSocial: "Supellex Home"} },
		validate: func(raw json.RawMessage) (any, error) {
			var c Company
			if err := strictDecode(raw, &c); err != nil {
				return nil, err
			}
			return c, validCompany(&c)
		},
	},
	KeySchedule: {
		fallback: func() any { return DefaultSchedule() },
		validate: func(raw json.RawMessage) (any, error) {
			var s Schedule
			if err := strictDecode(raw, &s); err != nil {
				return nil, err
			}
			return s, validSchedule(s)
		},
	},
}

func strictDecode(raw json.RawMessage, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return bad("value", "formato inválido")
	}
	return nil
}

var digits = regexp.MustCompile(`^[0-9]*$`)

func validCompany(c *Company) error {
	c.RazonSocial = strings.TrimSpace(c.RazonSocial)
	c.NIT, c.DV = strings.TrimSpace(c.NIT), strings.TrimSpace(c.DV)
	c.Telefono, c.Correo = strings.TrimSpace(c.Telefono), strings.TrimSpace(c.Correo)
	switch {
	case c.RazonSocial == "" || len(c.RazonSocial) > 200:
		return bad("razon_social", "La razón social es obligatoria (máximo 200 caracteres)")
	case len(c.NIT) > 15 || !digits.MatchString(c.NIT):
		return bad("nit", "El NIT solo lleva dígitos, sin DV")
	case len(c.DV) > 1 || !digits.MatchString(c.DV):
		return bad("dv", "El DV es un dígito")
	case len(c.Telefono) > 30:
		return bad("telefono", "Teléfono demasiado largo")
	}
	if c.Correo != "" {
		if a, err := mail.ParseAddress(c.Correo); err != nil || a.Address != c.Correo {
			return bad("correo", "Correo inválido")
		}
	}
	return nil
}

// minutesOf parses "HH:MM" into minutes since midnight.
func minutesOf(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// SpanMinutes returns the start and end of a valid span in minutes since midnight.
func (d DaySpan) SpanMinutes() (start, end int) {
	start, _ = minutesOf(d.Start)
	end, _ = minutesOf(d.End)
	return start, end
}

func validSchedule(s Schedule) error {
	if _, err := time.LoadLocation(s.Zone); err != nil || s.Zone == "" {
		return bad("zona", "Zona horaria desconocida")
	}
	seen := map[int]bool{}
	for _, d := range s.Days {
		if d.Day < 1 || d.Day > 7 || seen[d.Day] {
			return bad("dias", "Cada día va de 1 (lunes) a 7 (domingo), sin repetir")
		}
		seen[d.Day] = true
		a, ok1 := minutesOf(d.Start)
		b, ok2 := minutesOf(d.End)
		if !ok1 || !ok2 || a >= b {
			return bad("dias", "Las horas van en formato HH:MM y el inicio es anterior al fin")
		}
	}
	return nil
}

// Service reads and writes settings.
type Service struct{ pool *pgxpool.Pool }

// NewService returns the settings service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Get returns the stored value of key, or its default.
func (s *Service) Get(ctx context.Context, key string) (json.RawMessage, error) {
	d, ok := catalog[key]
	if !ok {
		return nil, ErrUnknownKey
	}
	raw, err := dbq.New(s.pool).GetSetting(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return json.Marshal(d.fallback())
	}
	if err != nil {
		return nil, fmt.Errorf("settings: get %s: %w", key, err)
	}
	return raw, nil
}

// All returns every key with its value (stored or default).
func (s *Service) All(ctx context.Context) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(catalog))
	for k := range catalog {
		v, err := s.Get(ctx, k)
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}

func (s *Service) typed(ctx context.Context, key string, dst any) error {
	raw, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("settings: decode %s: %w", key, err)
	}
	return nil
}

// Company returns the company data.
func (s *Service) Company(ctx context.Context) (Company, error) {
	var c Company
	return c, s.typed(ctx, KeyCompany, &c)
}

// Schedule returns the working schedule.
func (s *Service) Schedule(ctx context.Context) (Schedule, error) {
	var v Schedule
	return v, s.typed(ctx, KeySchedule, &v)
}

// Put validates and stores key, auditing the change.
func (s *Service) Put(ctx context.Context, key string, raw json.RawMessage) error {
	d, ok := catalog[key]
	if !ok {
		return ErrUnknownKey
	}
	v, err := d.validate(raw)
	if err != nil {
		return err
	}
	normalized, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("settings: encode: %w", err)
	}
	before, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		err := dbq.New(tx).UpsertSetting(ctx, dbq.UpsertSettingParams{Key: key, Value: normalized, UpdatedBy: audit.ActorFrom(ctx).UserID})
		if err != nil {
			return fmt.Errorf("settings: put %s: %w", key, err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: "settings.updated", Entity: "setting", EntityID: key,
			Before: json.RawMessage(before), After: json.RawMessage(normalized),
		})
	})
}
