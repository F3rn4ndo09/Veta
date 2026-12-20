// Package audit records every business write in an append-only table, inside
// the same transaction as the write itself.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit/dbq"
)

// Actor identifies who performed an action and from where.
type Actor struct {
	UserID    *uuid.UUID
	IP        string
	UserAgent string
	RequestID string
}

type actorKey struct{}

// WithActor returns a context carrying the actor.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor stored in ctx, or the zero Actor.
func ActorFrom(ctx context.Context) Actor {
	a, _ := ctx.Value(actorKey{}).(Actor)
	return a
}

// Entry describes one audited change. Before and After are serialized to
// jsonb; struct fields tagged `audit:"-"` (hashes, secrets) are omitted.
type Entry struct {
	Action   string
	Entity   string
	EntityID string
	Before   any
	After    any
}

// Record stores e in tx, so it commits or rolls back with the change itself.
func Record(ctx context.Context, tx pgx.Tx, e Entry) error {
	if e.Action == "" || e.Entity == "" || e.EntityID == "" {
		return fmt.Errorf("audit: action, entity and entity id are required")
	}
	before, err := encode(e.Before)
	if err != nil {
		return fmt.Errorf("audit: encode before: %w", err)
	}
	after, err := encode(e.After)
	if err != nil {
		return fmt.Errorf("audit: encode after: %w", err)
	}
	a := ActorFrom(ctx)
	err = dbq.New(tx).InsertAudit(ctx, dbq.InsertAuditParams{
		UserID:    a.UserID,
		Ip:        parseIP(a.IP),
		UserAgent: a.UserAgent,
		RequestID: a.RequestID,
		Action:    e.Action,
		Entity:    e.Entity,
		EntityID:  e.EntityID,
		Before:    before,
		After:     after,
	})
	if err != nil {
		return fmt.Errorf("audit: insert: %w", err)
	}
	return nil
}

// parseIP returns nil for empty or unparsable input so the inet column is NULL.
func parseIP(s string) *netip.Addr {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	ip = ip.Unmap()
	return &ip
}

// Event is a stored audit row. (Named Event because Record is the writer.)
type Event struct {
	ID        int64           `json:"id"`
	At        time.Time       `json:"at"`
	UserID    *uuid.UUID      `json:"user_id"`
	IP        string          `json:"ip"`
	UserAgent string          `json:"user_agent"`
	RequestID string          `json:"request_id"`
	Action    string          `json:"action"`
	Entity    string          `json:"entity"`
	EntityID  string          `json:"entity_id"`
	Before    json.RawMessage `json:"before"`
	After     json.RawMessage `json:"after"`
}

// Filter narrows List. Zero values mean "no filter"; Limit defaults to 50
// and is capped at 200.
type Filter struct {
	Entity, EntityID string
	UserID           *uuid.UUID
	From, To         time.Time
	Limit, Offset    int
}

const (
	defaultLimit = 50
	maxLimit     = 200
	// MaxOffset bounds paging offsets; the handler rejects larger ones and
	// List clamps them, so the int32 query parameter cannot overflow.
	MaxOffset = 1_000_000
)

// List returns the matching events, newest first, and the total match count.
func List(ctx context.Context, pool *pgxpool.Pool, f Filter) ([]Event, int, error) {
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	f.Limit = min(f.Limit, maxLimit)
	f.Offset = min(max(f.Offset, 0), MaxOffset)

	text := func(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
	ts := func(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()} }
	q := dbq.New(pool)

	total, err := q.CountAudit(ctx, dbq.CountAuditParams{
		Entity: text(f.Entity), EntityID: text(f.EntityID), UserID: f.UserID,
		FromAt: ts(f.From), ToAt: ts(f.To),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("audit: count: %w", err)
	}
	rows, err := q.ListAudit(ctx, dbq.ListAuditParams{
		Entity: text(f.Entity), EntityID: text(f.EntityID), UserID: f.UserID,
		FromAt: ts(f.From), ToAt: ts(f.To),
		Lim: int32(f.Limit), Off: int32(f.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("audit: list: %w", err)
	}
	out := make([]Event, 0, len(rows))
	for _, r := range rows {
		ev := Event{
			ID: r.ID, At: r.At.Time, UserID: r.UserID, UserAgent: r.UserAgent,
			RequestID: r.RequestID, Action: r.Action, Entity: r.Entity,
			EntityID: r.EntityID, Before: r.Before, After: r.After,
		}
		if r.Ip != nil {
			ev.IP = r.Ip.String()
		}
		out = append(out, ev)
	}
	return out, int(total), nil
}

// encode serializes v to JSON, dropping fields tagged `audit:"-"`. A nil v
// yields nil (SQL NULL).
func encode(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(redact(reflect.ValueOf(v)))
}

var (
	marshalerType = reflect.TypeFor[json.Marshaler]()
	textType      = reflect.TypeFor[interface{ MarshalText() ([]byte, error) }]()
)

// redact converts v into a JSON-ready tree (maps, slices, scalars) without
// the fields tagged `audit:"-"`. Types that marshal themselves are kept.
func redact(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	t := v.Type()
	if t.Implements(marshalerType) || t.Implements(textType) ||
		(v.CanAddr() && (reflect.PointerTo(t).Implements(marshalerType) || reflect.PointerTo(t).Implements(textType))) {
		if (t.Kind() == reflect.Pointer || t.Kind() == reflect.Interface) && v.IsNil() {
			return nil
		}
		return v.Interface()
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return redact(v.Elem())
	case reflect.Struct:
		out := map[string]any{}
		redactStruct(v, out)
		return out
	case reflect.Map:
		if v.IsNil() {
			return nil
		}
		out := make(map[string]any, v.Len())
		for it := v.MapRange(); it.Next(); {
			out[fmt.Sprint(it.Key().Interface())] = redact(it.Value())
		}
		return out
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return nil
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return v.Interface() // []byte: base64, as encoding/json does
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = redact(v.Index(i))
		}
		return out
	default:
		return v.Interface()
	}
}

func redactStruct(v reflect.Value, out map[string]any) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Tag.Get("audit") == "-" {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" && opts == "" {
			continue
		}
		fv := v.Field(i)
		if f.Anonymous && name == "" {
			et := f.Type
			if et.Kind() == reflect.Pointer {
				if fv.IsNil() {
					continue
				}
				fv, et = fv.Elem(), et.Elem()
			}
			if et.Kind() == reflect.Struct {
				redactStruct(fv, out)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if strings.Contains(opts, "omitempty") && fv.IsZero() {
			continue
		}
		out[name] = redact(fv)
	}
}
