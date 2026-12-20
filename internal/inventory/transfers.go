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

// Transfer statuses.
const (
	StatusDespachado = "despachado"
	StatusRecibido   = "recibido"
	StatusAnulado    = "anulado"
)

// TransferLineInput is one variant to move.
type TransferLineInput struct {
	VariantID uuid.UUID
	Qty       decimal.Decimal
}

// TransferInput is a new transfer between two bodegas.
type TransferInput struct {
	FromBodegaID uuid.UUID
	ToBodegaID   uuid.UUID
	Note         string
	Lines        []TransferLineInput
}

// TransferLine is a stored line. Its cost is not exposed: it is the
// average cost the line left with.
type TransferLine struct {
	LineNo      int       `json:"line_no"`
	VariantID   uuid.UUID `json:"variant_id"`
	SKU         string    `json:"sku"`
	ProductName string    `json:"product_name"`
	Qty         string    `json:"qty"`
}

// Transfer is a stored transfer with its lines.
type Transfer struct {
	ID           uuid.UUID      `json:"id"`
	Number       int64          `json:"number"`
	FromBodegaID uuid.UUID      `json:"from_bodega_id"`
	FromCode     string         `json:"from_code"`
	FromSedeID   uuid.UUID      `json:"from_sede_id"`
	ToBodegaID   uuid.UUID      `json:"to_bodega_id"`
	ToCode       string         `json:"to_code"`
	ToSedeID     uuid.UUID      `json:"to_sede_id"`
	Status       string         `json:"status"`
	Note         string         `json:"note"`
	DispatchedBy uuid.UUID      `json:"dispatched_by"`
	DispatchedAt time.Time      `json:"dispatched_at"`
	ReceivedBy   *uuid.UUID     `json:"received_by"`
	ReceivedAt   *time.Time     `json:"received_at"`
	CancelledBy  *uuid.UUID     `json:"cancelled_by"`
	CancelledAt  *time.Time     `json:"cancelled_at"`
	Lines        []TransferLine `json:"lines"`
}

// lockBalances creates and locks the balance rows of a variant in two
// bodegas, in a fixed order (by bodega id), so that transfers in opposite
// directions cannot deadlock. Ledger.Apply then locks the cost row.
func lockBalances(ctx context.Context, q *dbq.Queries, variant uuid.UUID, bodegas ...uuid.UUID) error {
	sorted := slices.Clone(bodegas)
	slices.SortFunc(sorted, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	for _, b := range sorted {
		if err := q.EnsureBalance(ctx, dbq.EnsureBalanceParams{BodegaID: b, VariantID: variant}); err != nil {
			return fmt.Errorf("inventory: ensure balance: %w", err)
		}
		if _, err := q.LockBalance(ctx, dbq.LockBalanceParams{BodegaID: b, VariantID: variant}); err != nil {
			return fmt.Errorf("inventory: lock balance: %w", err)
		}
	}
	return nil
}

func addInTransit(ctx context.Context, q *dbq.Queries, bodega, variant uuid.UUID, delta decimal.Decimal) error {
	err := q.AddInTransit(ctx, dbq.AddInTransitParams{BodegaID: bodega, VariantID: variant, Delta: decimalx.ToNumeric(delta)})
	if err != nil {
		return fmt.Errorf("inventory: in transit: %w", err)
	}
	return nil
}

// Dispatch takes the lines out of the origin at the average cost and leaves
// them in transit at the destination.
func (s *Service) Dispatch(ctx context.Context, in TransferInput) (Transfer, error) {
	user, err := actorID(ctx)
	if err != nil {
		return Transfer{}, err
	}
	if in.FromBodegaID == in.ToBodegaID {
		return Transfer{}, bad("to_bodega_id", "El destino debe ser una bodega distinta del origen")
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > 500 {
		return Transfer{}, bad("note", "La nota admite máximo 500 caracteres")
	}
	if len(in.Lines) == 0 || len(in.Lines) > maxLines {
		return Transfer{}, bad("lines", fmt.Sprintf("El traslado necesita entre 1 y %d líneas", maxLines))
	}
	seen := map[uuid.UUID]bool{}
	for i, l := range in.Lines {
		f := fmt.Sprintf("lines[%d]", i)
		if err := validQty(f+".qty", l.Qty); err != nil {
			return Transfer{}, err
		}
		if seen[l.VariantID] {
			return Transfer{}, bad(f+".variant_id", "La variante está repetida en el traslado")
		}
		seen[l.VariantID] = true
	}
	var id uuid.UUID
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if err := activeBodega(ctx, q, in.FromBodegaID, "from_bodega_id"); err != nil {
			return err
		}
		if err := activeBodega(ctx, q, in.ToBodegaID, "to_bodega_id"); err != nil {
			return err
		}
		for i, l := range in.Lines {
			if err := stockableVariant(ctx, q, l.VariantID, fmt.Sprintf("lines[%d].variant_id", i)); err != nil {
				return err
			}
		}
		if id, err = q.InsertTransfer(ctx, dbq.InsertTransferParams{FromBodegaID: in.FromBodegaID, ToBodegaID: in.ToBodegaID, Note: note, DispatchedBy: user}); err != nil {
			return fmt.Errorf("inventory: insert transfer: %w", err)
		}
		type numbered struct {
			TransferLineInput
			no int
		}
		lines := make([]numbered, len(in.Lines))
		for i, l := range in.Lines {
			lines[i] = numbered{l, i + 1}
		}
		slices.SortFunc(lines, func(a, b numbered) int { return strings.Compare(a.VariantID.String(), b.VariantID.String()) })
		for _, l := range lines {
			if err := lockBalances(ctx, q, l.VariantID, in.FromBodegaID, in.ToBodegaID); err != nil {
				return err
			}
			res, err := (Ledger{}).Apply(ctx, tx, Movement{BodegaID: in.FromBodegaID, VariantID: l.VariantID, Kind: TrasladoSalida, Qty: l.Qty, RefType: "traslado", RefID: &id})
			if err != nil {
				return fmt.Errorf("línea %d: %w", l.no, err)
			}
			if err := addInTransit(ctx, q, in.ToBodegaID, l.VariantID, l.Qty); err != nil {
				return err
			}
			err = q.InsertTransferLine(ctx, dbq.InsertTransferLineParams{
				TransferID: id, LineNo: int32(l.no), VariantID: l.VariantID, Qty: decimalx.ToNumeric(l.Qty), UnitCost: decimalx.ToNumeric(res.UnitCost),
			})
			if err != nil {
				return fmt.Errorf("inventory: insert transfer line: %w", err)
			}
		}
		t, err := getTransfer(ctx, q, id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "transfer.dispatch", Entity: "transfer", EntityID: id.String(), After: t})
	})
	if err != nil {
		return Transfer{}, err
	}
	return s.GetTransfer(ctx, id)
}

// GetTransfer returns a transfer with its lines.
func (s *Service) GetTransfer(ctx context.Context, id uuid.UUID) (Transfer, error) {
	return getTransfer(ctx, dbq.New(s.pool), id)
}

func getTransfer(ctx context.Context, q *dbq.Queries, id uuid.UUID) (Transfer, error) {
	r, err := q.GetTransfer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, ErrNotFound
	}
	if err != nil {
		return Transfer{}, fmt.Errorf("inventory: get transfer: %w", err)
	}
	t := Transfer{
		ID: r.ID, Number: r.Number, FromBodegaID: r.FromBodegaID, FromCode: r.FromCode, FromSedeID: r.FromSedeID,
		ToBodegaID: r.ToBodegaID, ToCode: r.ToCode, ToSedeID: r.ToSedeID, Status: r.Status, Note: r.Note,
		DispatchedBy: r.DispatchedBy, DispatchedAt: r.DispatchedAt.Time, ReceivedBy: r.ReceivedBy,
		ReceivedAt: timePtr(r.ReceivedAt), CancelledBy: r.CancelledBy, CancelledAt: timePtr(r.CancelledAt),
	}
	lines, err := q.TransferLines(ctx, id)
	if err != nil {
		return Transfer{}, fmt.Errorf("inventory: transfer lines: %w", err)
	}
	t.Lines = make([]TransferLine, len(lines))
	for i, l := range lines {
		qty, err := num(l.Qty)
		if err != nil {
			return Transfer{}, err
		}
		t.Lines[i] = TransferLine{LineNo: int(l.LineNo), VariantID: l.VariantID, SKU: l.Sku, ProductName: l.ProductName, Qty: qty.StringFixed(3)}
	}
	return t, nil
}

// Receive enters a dispatched transfer into the destination at the cost it
// left with; the global average cost does not change.
func (s *Service) Receive(ctx context.Context, id uuid.UUID) (Transfer, error) {
	return s.close(ctx, id, true)
}

// Cancel returns a dispatched transfer to its origin.
func (s *Service) Cancel(ctx context.Context, id uuid.UUID) (Transfer, error) {
	return s.close(ctx, id, false)
}

func (s *Service) close(ctx context.Context, id uuid.UUID, receive bool) (Transfer, error) {
	user, err := actorID(ctx)
	if err != nil {
		return Transfer{}, err
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockTransfer(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("inventory: lock transfer: %w", err)
		}
		if cur.Status != StatusDespachado {
			return ErrInvalidStatus
		}
		lines, err := q.TransferLines(ctx, id)
		if err != nil {
			return fmt.Errorf("inventory: transfer lines: %w", err)
		}
		slices.SortFunc(lines, func(a, b dbq.TransferLinesRow) int {
			return strings.Compare(a.VariantID.String(), b.VariantID.String())
		})
		target := cur.ToBodegaID
		if !receive {
			target = cur.FromBodegaID
		}
		for _, l := range lines {
			qty, err := num(l.Qty)
			if err != nil {
				return err
			}
			cost, err := num(l.UnitCost)
			if err != nil {
				return err
			}
			if err := lockBalances(ctx, q, l.VariantID, cur.FromBodegaID, cur.ToBodegaID); err != nil {
				return err
			}
			if err := addInTransit(ctx, q, cur.ToBodegaID, l.VariantID, qty.Neg()); err != nil {
				return err
			}
			_, err = (Ledger{}).Apply(ctx, tx, Movement{BodegaID: target, VariantID: l.VariantID, Kind: TrasladoEntrada, Qty: qty, UnitCost: &cost, RefType: "traslado", RefID: &id})
			if err != nil {
				return fmt.Errorf("línea %d: %w", l.LineNo, err)
			}
		}
		action, status := "transfer.receive", StatusRecibido
		if receive {
			err = q.ReceiveTransfer(ctx, dbq.ReceiveTransferParams{ID: id, ReceivedBy: &user})
		} else {
			action, status = "transfer.cancel", StatusAnulado
			err = q.CancelTransfer(ctx, dbq.CancelTransferParams{ID: id, CancelledBy: &user})
		}
		if err != nil {
			return fmt.Errorf("inventory: close transfer: %w", err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: action, Entity: "transfer", EntityID: id.String(),
			Before: map[string]string{"status": cur.Status}, After: map[string]string{"status": status},
		})
	})
	if err != nil {
		return Transfer{}, err
	}
	return s.GetTransfer(ctx, id)
}

// TransferSummary is one row of the transfer list.
type TransferSummary struct {
	ID           uuid.UUID  `json:"id"`
	Number       int64      `json:"number"`
	FromBodegaID uuid.UUID  `json:"from_bodega_id"`
	FromCode     string     `json:"from_code"`
	ToBodegaID   uuid.UUID  `json:"to_bodega_id"`
	ToCode       string     `json:"to_code"`
	Status       string     `json:"status"`
	Note         string     `json:"note"`
	DispatchedBy uuid.UUID  `json:"dispatched_by"`
	DispatchedAt time.Time  `json:"dispatched_at"`
	ReceivedAt   *time.Time `json:"received_at"`
	LineCount    int        `json:"line_count"`
}

// ListTransfers returns transfers whose origin or destination is one of the
// given bodegas, newest first.
func (s *Service) ListTransfers(ctx context.Context, f ListFilter) ([]TransferSummary, int, error) {
	if err := f.normalize(); err != nil {
		return nil, 0, err
	}
	if f.Status != "" && f.Status != StatusDespachado && f.Status != StatusRecibido && f.Status != StatusAnulado {
		return nil, 0, bad("status", "Estado inválido")
	}
	var st pgtype.Text
	if f.Status != "" {
		st = pgtype.Text{String: f.Status, Valid: true}
	}
	q := dbq.New(s.pool)
	rows, err := q.ListTransfers(ctx, dbq.ListTransfersParams{BodegaIds: f.BodegaIDs, Status: st, Lim: int32(f.Limit), Off: int32(f.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("inventory: list transfers: %w", err)
	}
	total, err := q.CountTransfers(ctx, dbq.CountTransfersParams{BodegaIds: f.BodegaIDs, Status: st})
	if err != nil {
		return nil, 0, fmt.Errorf("inventory: count transfers: %w", err)
	}
	out := make([]TransferSummary, len(rows))
	for i, r := range rows {
		out[i] = TransferSummary{
			ID: r.ID, Number: r.Number, FromBodegaID: r.FromBodegaID, FromCode: r.FromCode, ToBodegaID: r.ToBodegaID,
			ToCode: r.ToCode, Status: r.Status, Note: r.Note, DispatchedBy: r.DispatchedBy, DispatchedAt: r.DispatchedAt.Time,
			ReceivedAt: timePtr(r.ReceivedAt), LineCount: int(r.LineCount),
		}
	}
	return out, int(total), nil
}
