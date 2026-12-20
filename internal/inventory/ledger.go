// Package inventory keeps stock per bodega: an append-only ledger of
// movements, non-negative balances, a global weighted average cost per
// variant, adjustments with approval, transfers and reports.
package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/inventory/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
)

var (
	ErrNotFound = errors.New("inventory: not found")
	// ErrInsufficientStock is returned when an exit exceeds the balance.
	ErrInsufficientStock = errors.New("inventory: insufficient stock")
	// ErrNotStockable is returned for variants of bajo_pedido or servicio
	// products, which keep no stock.
	ErrNotStockable = errors.New("inventory: item type keeps no stock")
)

// ValidationError names the offending field; Message is safe to show (Spanish).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "inventory: invalid " + e.Field + ": " + e.Message }

func bad(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// Kind is the type of a stock movement.
type Kind string

const (
	SaldoInicial    Kind = "saldo_inicial"
	AjusteEntrada   Kind = "ajuste_entrada"
	AjusteSalida    Kind = "ajuste_salida"
	TrasladoSalida  Kind = "traslado_salida"
	TrasladoEntrada Kind = "traslado_entrada"
)

func (k Kind) exit() bool { return k == AjusteSalida || k == TrasladoSalida }

func (k Kind) valid() bool {
	switch k {
	case SaldoInicial, AjusteEntrada, AjusteSalida, TrasladoSalida, TrasladoEntrada:
		return true
	}
	return false
}

// transfer movements move owned stock between bodegas: they change neither
// the owned quantity nor the average cost.
func (k Kind) transfer() bool { return k == TrasladoSalida || k == TrasladoEntrada }

// Movement is one change of stock. Qty is always positive; Kind gives the
// direction. UnitCost is used by entries: a nil cost on an entry takes the
// current average. Exits always leave at the current average. At, when set,
// backdates the movement (imports and tests); zero means now.
type Movement struct {
	BodegaID  uuid.UUID
	VariantID uuid.UUID
	Kind      Kind
	Qty       decimal.Decimal
	UnitCost  *decimal.Decimal
	RefType   string
	RefID     *uuid.UUID
	At        time.Time
}

// MovementResult reports the state after a movement.
type MovementResult struct {
	MovementID   int64
	UnitCost     decimal.Decimal
	BalanceAfter decimal.Decimal
	AvgCostAfter decimal.Decimal
}

// Ledger applies movements inside the caller's transaction.
type Ledger struct{}

func num(n pgtype.Numeric) (decimal.Decimal, error) { return decimalx.FromNumeric(n) }

// Apply records m. It locks the balance row and then the cost row, always in
// that order; callers applying several movements sort them by (variant,
// bodega) so that concurrent transactions cannot deadlock.
func (Ledger) Apply(ctx context.Context, tx pgx.Tx, m Movement) (MovementResult, error) {
	if !m.Kind.valid() {
		return MovementResult{}, bad("kind", "Tipo de movimiento inválido")
	}
	if !m.Qty.IsPositive() || !m.Qty.Equal(m.Qty.Round(3)) {
		return MovementResult{}, bad("qty", "La cantidad debe ser mayor que cero, con máximo 3 decimales")
	}
	if m.UnitCost != nil && (m.UnitCost.IsNegative() || !m.UnitCost.Equal(m.UnitCost.Round(4))) {
		return MovementResult{}, bad("unit_cost", "El costo unitario debe ser mayor o igual a cero, con máximo 4 decimales")
	}
	q := dbq.New(tx)
	it, err := q.VariantItemType(ctx, m.VariantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MovementResult{}, ErrNotFound
	}
	if err != nil {
		return MovementResult{}, fmt.Errorf("inventory: item type: %w", err)
	}
	if it != "stock" && it != "insumo" {
		return MovementResult{}, ErrNotStockable
	}

	if err := q.EnsureBalance(ctx, dbq.EnsureBalanceParams{BodegaID: m.BodegaID, VariantID: m.VariantID}); err != nil {
		return MovementResult{}, fmt.Errorf("inventory: ensure balance: %w", err)
	}
	bal, err := q.LockBalance(ctx, dbq.LockBalanceParams{BodegaID: m.BodegaID, VariantID: m.VariantID})
	if err != nil {
		return MovementResult{}, fmt.Errorf("inventory: lock balance: %w", err)
	}
	if err := q.EnsureCost(ctx, m.VariantID); err != nil {
		return MovementResult{}, fmt.Errorf("inventory: ensure cost: %w", err)
	}
	cost, err := q.LockCost(ctx, m.VariantID)
	if err != nil {
		return MovementResult{}, fmt.Errorf("inventory: lock cost: %w", err)
	}
	onHand, err := num(bal.OnHand)
	if err != nil {
		return MovementResult{}, err
	}
	inTransit, err := num(bal.InTransit)
	if err != nil {
		return MovementResult{}, err
	}
	avg, err := num(cost.AvgCost)
	if err != nil {
		return MovementResult{}, err
	}
	owned, err := num(cost.QtyTotal)
	if err != nil {
		return MovementResult{}, err
	}

	unit := avg
	signed := m.Qty
	if m.Kind.exit() {
		if onHand.LessThan(m.Qty) {
			return MovementResult{}, ErrInsufficientStock
		}
		signed = m.Qty.Neg()
		if !m.Kind.transfer() {
			owned = decimal.Max(owned.Sub(m.Qty), decimal.Zero)
		}
	} else {
		if m.UnitCost != nil {
			unit = *m.UnitCost
		}
		if !m.Kind.transfer() {
			if m.UnitCost != nil {
				total := owned.Add(m.Qty)
				avg = owned.Mul(avg).Add(m.Qty.Mul(unit)).Div(total).RoundBank(4)
			}
			owned = owned.Add(m.Qty)
		}
	}
	onHand = onHand.Add(signed)

	if err := q.SetBalance(ctx, dbq.SetBalanceParams{BodegaID: m.BodegaID, VariantID: m.VariantID, OnHand: decimalx.ToNumeric(onHand), InTransit: decimalx.ToNumeric(inTransit)}); err != nil {
		return MovementResult{}, fmt.Errorf("inventory: set balance: %w", err)
	}
	if err := q.SetCost(ctx, dbq.SetCostParams{VariantID: m.VariantID, AvgCost: decimalx.ToNumeric(avg), QtyTotal: decimalx.ToNumeric(owned)}); err != nil {
		return MovementResult{}, fmt.Errorf("inventory: set cost: %w", err)
	}
	var at pgtype.Timestamptz
	if !m.At.IsZero() {
		at = pgtype.Timestamptz{Time: m.At, Valid: true}
	}
	id, err := q.InsertMovement(ctx, dbq.InsertMovementParams{
		BodegaID: m.BodegaID, VariantID: m.VariantID, Kind: string(m.Kind), Qty: decimalx.ToNumeric(signed),
		UnitCost: decimalx.ToNumeric(unit), BalanceAfter: decimalx.ToNumeric(onHand), AvgCostAfter: decimalx.ToNumeric(avg),
		RefType: m.RefType, RefID: m.RefID, UserID: audit.ActorFrom(ctx).UserID, At: at,
	})
	if err != nil {
		return MovementResult{}, fmt.Errorf("inventory: insert movement: %w", err)
	}
	return MovementResult{MovementID: id, UnitCost: unit, BalanceAfter: onHand, AvgCostAfter: avg}, nil
}

// Checker answers the stock questions other packages ask inside their own
// transactions: it implements bodegas.StockChecker and
// catalog.MovementChecker.
type Checker struct{}

// HasStock reports whether a bodega holds or awaits any stock.
func (Checker) HasStock(ctx context.Context, tx pgx.Tx, bodegaID uuid.UUID) (bool, error) {
	return dbq.New(tx).BodegaHasStock(ctx, bodegaID)
}

// ProductHasMovements reports whether any variant of a product has
// movements.
func (Checker) ProductHasMovements(ctx context.Context, tx pgx.Tx, productID uuid.UUID) (bool, error) {
	return dbq.New(tx).ProductHasMovements(ctx, productID)
}
