package inventory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/inventory/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
)

var (
	// ErrSelfApproval is returned when the creator of an adjustment tries to
	// approve it.
	ErrSelfApproval = errors.New("inventory: the creator cannot approve the adjustment")
	// ErrInvalidStatus is returned when a document is not in a state that
	// allows the action.
	ErrInvalidStatus = errors.New("inventory: invalid status for this action")
	// ErrNoActor is returned when a write has no authenticated user.
	ErrNoActor = errors.New("inventory: no user in context")
)

// Line directions of an adjustment.
const (
	Entrada = "entrada"
	Salida  = "salida"
)

// Adjustment statuses.
const (
	StatusBorrador  = "borrador"
	StatusAprobado  = "aprobado"
	StatusRechazado = "rechazado"
)

const maxLines = 200

// AdjustmentLineInput is one line of a new adjustment. UnitCost is required
// on entries and ignored on exits (they leave at the average cost).
type AdjustmentLineInput struct {
	VariantID uuid.UUID
	Direction string
	Qty       decimal.Decimal
	UnitCost  *decimal.Decimal
}

// AdjustmentInput is a new adjustment of one bodega.
type AdjustmentInput struct {
	BodegaID uuid.UUID
	Reason   string
	Lines    []AdjustmentLineInput
}

// AdjustmentLine is a stored line.
type AdjustmentLine struct {
	LineNo      int       `json:"line_no"`
	VariantID   uuid.UUID `json:"variant_id"`
	SKU         string    `json:"sku"`
	ProductName string    `json:"product_name"`
	Direction   string    `json:"direction"`
	Qty         string    `json:"qty"`
	UnitCost    *string   `json:"unit_cost"`
}

// Adjustment is a stored adjustment with its lines.
type Adjustment struct {
	ID           uuid.UUID        `json:"id"`
	Number       int64            `json:"number"`
	BodegaID     uuid.UUID        `json:"bodega_id"`
	BodegaCode   string           `json:"bodega_code"`
	SedeID       uuid.UUID        `json:"sede_id"`
	Reason       string           `json:"reason"`
	Status       string           `json:"status"`
	CreatedBy    uuid.UUID        `json:"created_by"`
	CreatedAt    time.Time        `json:"created_at"`
	DecidedBy    *uuid.UUID       `json:"decided_by"`
	DecidedAt    *time.Time       `json:"decided_at"`
	DecisionNote string           `json:"decision_note"`
	Lines        []AdjustmentLine `json:"lines"`
}

func actorID(ctx context.Context) (uuid.UUID, error) {
	if id := audit.ActorFrom(ctx).UserID; id != nil {
		return *id, nil
	}
	return uuid.Nil, ErrNoActor
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// BodegaSede returns the sede of a bodega (for authorization).
func (s *Service) BodegaSede(ctx context.Context, bodegaID uuid.UUID) (uuid.UUID, error) {
	b, err := dbq.New(s.pool).GetBodega(ctx, bodegaID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("inventory: bodega: %w", err)
	}
	return b.SedeID, nil
}

// Scope is a bodega with its code and sede, used to filter what a user sees.
type Scope struct {
	BodegaID uuid.UUID
	Code     string
	SedeID   uuid.UUID
}

// Bodegas lists every bodega with its sede, active or not.
func (s *Service) Bodegas(ctx context.Context) ([]Scope, error) {
	rows, err := dbq.New(s.pool).ListBodegaScopes(ctx)
	if err != nil {
		return nil, fmt.Errorf("inventory: bodegas: %w", err)
	}
	out := make([]Scope, len(rows))
	for i, r := range rows {
		out[i] = Scope{BodegaID: r.ID, Code: r.Code, SedeID: r.SedeID}
	}
	return out, nil
}

// activeBodega checks that a bodega exists and is active.
func activeBodega(ctx context.Context, q *dbq.Queries, id uuid.UUID, field string) error {
	b, err := q.GetBodega(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !b.Active) {
		return bad(field, "La bodega no existe o está inactiva")
	}
	if err != nil {
		return fmt.Errorf("inventory: bodega: %w", err)
	}
	return nil
}

func stockableVariant(ctx context.Context, q *dbq.Queries, id uuid.UUID, field string) error {
	it, err := q.VariantItemType(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return bad(field, "La variante no existe")
	}
	if err != nil {
		return fmt.Errorf("inventory: variant: %w", err)
	}
	if it != "stock" && it != "insumo" {
		return bad(field, "El producto no lleva existencias (bajo pedido o servicio)")
	}
	return nil
}

func validQty(field string, d decimal.Decimal) error {
	if !d.IsPositive() || !d.Equal(d.Round(3)) {
		return bad(field, "La cantidad debe ser mayor que cero, con máximo 3 decimales")
	}
	return nil
}

// CreateAdjustment stores a draft adjustment; nothing moves until another
// user approves it.
func (s *Service) CreateAdjustment(ctx context.Context, in AdjustmentInput) (Adjustment, error) {
	user, err := actorID(ctx)
	if err != nil {
		return Adjustment{}, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return Adjustment{}, bad("reason", "El motivo es obligatorio (máximo 500 caracteres)")
	}
	if len(in.Lines) == 0 || len(in.Lines) > maxLines {
		return Adjustment{}, bad("lines", fmt.Sprintf("El ajuste necesita entre 1 y %d líneas", maxLines))
	}
	for i, l := range in.Lines {
		f := fmt.Sprintf("lines[%d]", i)
		if l.Direction != Entrada && l.Direction != Salida {
			return Adjustment{}, bad(f+".direction", "La dirección debe ser entrada o salida")
		}
		if err := validQty(f+".qty", l.Qty); err != nil {
			return Adjustment{}, err
		}
		if l.Direction == Entrada && l.UnitCost == nil {
			return Adjustment{}, bad(f+".unit_cost", "Las entradas necesitan costo unitario")
		}
		if l.UnitCost != nil && (l.UnitCost.IsNegative() || !l.UnitCost.Equal(l.UnitCost.Round(4))) {
			return Adjustment{}, bad(f+".unit_cost", "El costo unitario debe ser mayor o igual a cero, con máximo 4 decimales")
		}
	}
	var id uuid.UUID
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if err := activeBodega(ctx, q, in.BodegaID, "bodega_id"); err != nil {
			return err
		}
		if id, err = q.InsertAdjustment(ctx, dbq.InsertAdjustmentParams{BodegaID: in.BodegaID, Reason: reason, CreatedBy: user}); err != nil {
			return fmt.Errorf("inventory: insert adjustment: %w", err)
		}
		for i, l := range in.Lines {
			if err := stockableVariant(ctx, q, l.VariantID, fmt.Sprintf("lines[%d].variant_id", i)); err != nil {
				return err
			}
			var cost pgtype.Numeric
			if l.Direction == Entrada {
				cost = decimalx.ToNumeric(*l.UnitCost)
			}
			err := q.InsertAdjustmentLine(ctx, dbq.InsertAdjustmentLineParams{
				AdjustmentID: id, LineNo: int32(i + 1), VariantID: l.VariantID, Direction: l.Direction,
				Qty: decimalx.ToNumeric(l.Qty), UnitCost: cost,
			})
			if err != nil {
				return fmt.Errorf("inventory: insert adjustment line: %w", err)
			}
		}
		adj, err := getAdjustment(ctx, q, id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "adjustment.create", Entity: "adjustment", EntityID: id.String(), After: adj})
	})
	if err != nil {
		return Adjustment{}, err
	}
	return s.GetAdjustment(ctx, id)
}

// GetAdjustment returns an adjustment with its lines.
func (s *Service) GetAdjustment(ctx context.Context, id uuid.UUID) (Adjustment, error) {
	return getAdjustment(ctx, dbq.New(s.pool), id)
}

func getAdjustment(ctx context.Context, q *dbq.Queries, id uuid.UUID) (Adjustment, error) {
	r, err := q.GetAdjustment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Adjustment{}, ErrNotFound
	}
	if err != nil {
		return Adjustment{}, fmt.Errorf("inventory: get adjustment: %w", err)
	}
	a := Adjustment{
		ID: r.ID, Number: r.Number, BodegaID: r.BodegaID, BodegaCode: r.BodegaCode, SedeID: r.SedeID, Reason: r.Reason,
		Status: r.Status, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.Time, DecidedBy: r.DecidedBy,
		DecidedAt: timePtr(r.DecidedAt), DecisionNote: r.DecisionNote,
	}
	lines, err := q.AdjustmentLines(ctx, id)
	if err != nil {
		return Adjustment{}, fmt.Errorf("inventory: adjustment lines: %w", err)
	}
	a.Lines = make([]AdjustmentLine, len(lines))
	for i, l := range lines {
		qty, err := num(l.Qty)
		if err != nil {
			return Adjustment{}, err
		}
		al := AdjustmentLine{LineNo: int(l.LineNo), VariantID: l.VariantID, SKU: l.Sku, ProductName: l.ProductName, Direction: l.Direction, Qty: qty.StringFixed(3)}
		if l.UnitCost.Valid {
			c, err := num(l.UnitCost)
			if err != nil {
				return Adjustment{}, err
			}
			cs := c.StringFixed(4)
			al.UnitCost = &cs
		}
		a.Lines[i] = al
	}
	return a, nil
}

// ApproveAdjustment applies every line in one transaction and marks the
// adjustment approved. If any line fails (e.g. ErrInsufficientStock),
// nothing is applied and the adjustment stays in borrador. The creator may
// not approve (ErrSelfApproval).
func (s *Service) ApproveAdjustment(ctx context.Context, id uuid.UUID, note string) (Adjustment, error) {
	return s.decide(ctx, id, StatusAprobado, note)
}

// RejectAdjustment marks a draft as rejected; nothing moves. The creator
// may reject their own draft.
func (s *Service) RejectAdjustment(ctx context.Context, id uuid.UUID, note string) (Adjustment, error) {
	return s.decide(ctx, id, StatusRechazado, note)
}

func (s *Service) decide(ctx context.Context, id uuid.UUID, status, note string) (Adjustment, error) {
	user, err := actorID(ctx)
	if err != nil {
		return Adjustment{}, err
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 500 {
		return Adjustment{}, bad("note", "La nota admite máximo 500 caracteres")
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockAdjustment(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("inventory: lock adjustment: %w", err)
		}
		if cur.Status != StatusBorrador {
			return ErrInvalidStatus
		}
		if status == StatusAprobado {
			if cur.CreatedBy == user {
				return ErrSelfApproval
			}
			if err := applyAdjustment(ctx, tx, q, id, cur.BodegaID); err != nil {
				return err
			}
		}
		if err := q.DecideAdjustment(ctx, dbq.DecideAdjustmentParams{ID: id, Status: status, DecidedBy: &user, DecisionNote: note}); err != nil {
			return fmt.Errorf("inventory: decide adjustment: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: "adjustment." + map[string]string{StatusAprobado: "approve", StatusRechazado: "reject"}[status],
			Entity: "adjustment", EntityID: id.String(),
			Before: map[string]string{"status": cur.Status}, After: map[string]string{"status": status, "note": note},
		})
	})
	if err != nil {
		return Adjustment{}, err
	}
	return s.GetAdjustment(ctx, id)
}

func applyAdjustment(ctx context.Context, tx pgx.Tx, q *dbq.Queries, id, bodega uuid.UUID) error {
	lines, err := q.AdjustmentLines(ctx, id)
	if err != nil {
		return fmt.Errorf("inventory: adjustment lines: %w", err)
	}
	// One bodega: lock order by variant. Entries go first so that an
	// adjustment that brings stock in and out of the same variant works.
	slices.SortStableFunc(lines, func(a, b dbq.AdjustmentLinesRow) int {
		if c := strings.Compare(a.VariantID.String(), b.VariantID.String()); c != 0 {
			return c
		}
		return strings.Compare(a.Direction, b.Direction)
	})
	for _, l := range lines {
		qty, err := num(l.Qty)
		if err != nil {
			return err
		}
		m := Movement{BodegaID: bodega, VariantID: l.VariantID, Kind: AjusteSalida, Qty: qty, RefType: "ajuste", RefID: &id}
		if l.Direction == Entrada {
			c, err := num(l.UnitCost)
			if err != nil {
				return err
			}
			m.Kind, m.UnitCost = AjusteEntrada, &c
		}
		if _, err := (Ledger{}).Apply(ctx, tx, m); err != nil {
			return fmt.Errorf("línea %d (%s): %w", l.LineNo, l.Sku, err)
		}
	}
	return nil
}

// AdjustmentSummary is one row of the adjustment list.
type AdjustmentSummary struct {
	ID         uuid.UUID  `json:"id"`
	Number     int64      `json:"number"`
	BodegaID   uuid.UUID  `json:"bodega_id"`
	BodegaCode string     `json:"bodega_code"`
	Reason     string     `json:"reason"`
	Status     string     `json:"status"`
	CreatedBy  uuid.UUID  `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	DecidedBy  *uuid.UUID `json:"decided_by"`
	DecidedAt  *time.Time `json:"decided_at"`
	LineCount  int        `json:"line_count"`
}

// ListFilter narrows document lists to bodegas the caller may see.
type ListFilter struct {
	BodegaIDs []uuid.UUID
	Status    string
	Limit     int
	Offset    int
}

func (f *ListFilter) normalize() error {
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > 100 {
		return bad("limit", "limit debe estar entre 1 y 100")
	}
	if f.Offset < 0 || f.Offset > 10000 {
		return bad("offset", "offset debe estar entre 0 y 10000")
	}
	return nil
}

// ListAdjustments returns adjustments of the given bodegas, newest first.
func (s *Service) ListAdjustments(ctx context.Context, f ListFilter) ([]AdjustmentSummary, int, error) {
	if err := f.normalize(); err != nil {
		return nil, 0, err
	}
	if f.Status != "" && f.Status != StatusBorrador && f.Status != StatusAprobado && f.Status != StatusRechazado {
		return nil, 0, bad("status", "Estado inválido")
	}
	var st pgtype.Text
	if f.Status != "" {
		st = pgtype.Text{String: f.Status, Valid: true}
	}
	q := dbq.New(s.pool)
	rows, err := q.ListAdjustments(ctx, dbq.ListAdjustmentsParams{BodegaIds: f.BodegaIDs, Status: st, Lim: int32(f.Limit), Off: int32(f.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("inventory: list adjustments: %w", err)
	}
	total, err := q.CountAdjustments(ctx, dbq.CountAdjustmentsParams{BodegaIds: f.BodegaIDs, Status: st})
	if err != nil {
		return nil, 0, fmt.Errorf("inventory: count adjustments: %w", err)
	}
	out := make([]AdjustmentSummary, len(rows))
	for i, r := range rows {
		out[i] = AdjustmentSummary{
			ID: r.ID, Number: r.Number, BodegaID: r.BodegaID, BodegaCode: r.BodegaCode, Reason: r.Reason, Status: r.Status,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.Time, DecidedBy: r.DecidedBy, DecidedAt: timePtr(r.DecidedAt),
			LineCount: int(r.LineCount),
		}
	}
	return out, int(total), nil
}
