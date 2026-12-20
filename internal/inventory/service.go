package inventory

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/inventory/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
)

var (
	// ErrInvalidImport is returned when an import file has errors; nothing
	// is applied and the report lists them by line.
	ErrInvalidImport = errors.New("inventory: invalid import file")
	// ErrForbidden is returned when the caller may not act on a bodega.
	ErrForbidden = errors.New("inventory: forbidden for this bodega")
)

// Service reads and writes inventory.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a Service backed by pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// HasStock reports whether a bodega holds or awaits any stock.
func (s *Service) HasStock(ctx context.Context, bodegaID uuid.UUID) (bool, error) {
	return dbq.New(s.pool).BodegaHasStock(ctx, bodegaID)
}

// HasMovements reports whether a variant has any movement.
func (s *Service) HasMovements(ctx context.Context, variantID uuid.UUID) (bool, error) {
	return dbq.New(s.pool).VariantHasMovements(ctx, variantID)
}

// AvgCosts returns the current average cost of the given variants; variants
// without movements are absent.
func (s *Service) AvgCosts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]decimal.Decimal, error) {
	rows, err := dbq.New(s.pool).VariantCosts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("inventory: costs: %w", err)
	}
	out := make(map[uuid.UUID]decimal.Decimal, len(rows))
	for _, r := range rows {
		if out[r.VariantID], err = num(r.AvgCost); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ImportReport is the outcome of an initial balance import.
type ImportReport struct {
	// Lines is the number of valid lines read from the file.
	Lines   int      `json:"lines"`
	Applied int      `json:"applied"`
	Errors  []string `json:"errors"`
}

// AllowFunc decides whether the caller may act on bodegas of a sede.
type AllowFunc func(sedeID uuid.UUID) (bool, error)

const maxImportLines = 10000

var importHeader = []string{"sku", "bodega", "cantidad", "costo_unitario"}

type importLine struct {
	line     int
	variant  uuid.UUID
	bodega   uuid.UUID
	qty      decimal.Decimal
	unitCost decimal.Decimal
}

// ImportInitialBalances loads opening stock from a CSV with the columns
// sku,bodega,cantidad,costo_unitario. It is all or nothing: any bad line
// (or a bodega that allow rejects) applies no line and returns
// ErrInvalidImport (ErrForbidden) with the errors by line. A nil allow
// accepts every bodega.
func (s *Service) ImportInitialBalances(ctx context.Context, r io.Reader, allow AllowFunc) (ImportReport, error) {
	lines, rep, err := s.readImport(ctx, r, allow)
	if err != nil {
		return rep, err
	}
	return s.applyImport(ctx, lines, rep)
}

// CheckInitialBalances validates a file as ImportInitialBalances does and
// reports its valid lines, without applying any.
func (s *Service) CheckInitialBalances(ctx context.Context, r io.Reader, allow AllowFunc) (ImportReport, error) {
	_, rep, err := s.readImport(ctx, r, allow)
	return rep, err
}

// readImport parses and checks every line of an initial-balances file.
func (s *Service) readImport(ctx context.Context, r io.Reader, allow AllowFunc) ([]importLine, ImportReport, error) {
	rep := ImportReport{Errors: []string{}}
	raw, err := io.ReadAll(io.LimitReader(r, 4<<20))
	if err != nil {
		return nil, rep, fmt.Errorf("inventory: read import: %w", err)
	}
	cr := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	cr.FieldsPerRecord = len(importHeader)
	cr.TrimLeadingSpace = true
	head, err := cr.Read()
	if err != nil || !slices.Equal(lower(head), importHeader) {
		rep.Errors = append(rep.Errors, "línea 1: el encabezado debe ser "+strings.Join(importHeader, ","))
		return nil, rep, ErrInvalidImport
	}
	q := dbq.New(s.pool)
	var lines []importLine
	seen := map[[2]uuid.UUID]int{}
	forbidden := false
	allowed := map[uuid.UUID]bool{}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		lineNo, _ := cr.FieldPos(0)
		fail := func(msg string) { rep.Errors = append(rep.Errors, fmt.Sprintf("línea %d: %s", lineNo, msg)) }
		if err != nil {
			fail("formato CSV inválido")
			if len(rep.Errors) > 100 {
				break
			}
			continue
		}
		if len(lines)+len(rep.Errors) >= maxImportLines {
			fail(fmt.Sprintf("el archivo admite máximo %d líneas", maxImportLines))
			break
		}
		l := importLine{line: lineNo}
		v, err := q.VariantBySKU(ctx, strings.TrimSpace(rec[0]))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fail("SKU no existe")
			continue
		case err != nil:
			return nil, rep, fmt.Errorf("inventory: sku: %w", err)
		case v.ItemType != "stock" && v.ItemType != "insumo":
			fail("el producto no lleva existencias (" + v.ItemType + ")")
			continue
		}
		l.variant = v.ID
		b, err := q.BodegaByCode(ctx, strings.TrimSpace(rec[1]))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fail("bodega no existe")
			continue
		case err != nil:
			return nil, rep, fmt.Errorf("inventory: bodega: %w", err)
		case !b.Active:
			fail("bodega inactiva")
			continue
		}
		l.bodega = b.ID
		if allow != nil {
			ok, known := allowed[b.SedeID]
			if !known {
				if ok, err = allow(b.SedeID); err != nil {
					return nil, rep, err
				}
				allowed[b.SedeID] = ok
			}
			if !ok {
				forbidden = true
				fail("sin permiso para ajustar la bodega " + strings.TrimSpace(rec[1]))
				continue
			}
		}
		if l.qty, err = decimalx.ParseQuantity(strings.TrimSpace(rec[2])); err != nil {
			fail("cantidad inválida: use punto decimal y máximo 3 decimales, sin separador de miles")
			continue
		}
		if l.unitCost, err = decimalx.ParseUnitCost(strings.TrimSpace(rec[3])); err != nil {
			fail("costo_unitario inválido: use punto decimal y máximo 4 decimales, sin separador de miles")
			continue
		}
		key := [2]uuid.UUID{l.variant, l.bodega}
		if prev, dup := seen[key]; dup {
			fail(fmt.Sprintf("SKU y bodega repetidos (ver línea %d)", prev))
			continue
		}
		seen[key] = lineNo
		lines = append(lines, l)
	}
	if forbidden {
		return nil, rep, ErrForbidden
	}
	if len(rep.Errors) > 0 {
		return nil, rep, ErrInvalidImport
	}
	if len(lines) == 0 {
		rep.Errors = append(rep.Errors, "el archivo no tiene líneas")
		return nil, rep, ErrInvalidImport
	}
	rep.Lines = len(lines)
	return lines, rep, nil
}

// applyImport writes checked lines as opening movements in one transaction.
func (s *Service) applyImport(ctx context.Context, lines []importLine, rep ImportReport) (ImportReport, error) {
	// Fixed lock order across transactions: variant, then bodega.
	slices.SortFunc(lines, func(a, b importLine) int {
		if c := strings.Compare(a.variant.String(), b.variant.String()); c != 0 {
			return c
		}
		return strings.Compare(a.bodega.String(), b.bodega.String())
	})
	ref := uuid.New()
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		for _, l := range lines {
			cost := l.unitCost
			_, err := Ledger{}.Apply(ctx, tx, Movement{
				BodegaID: l.bodega, VariantID: l.variant, Kind: SaldoInicial, Qty: l.qty, UnitCost: &cost,
				RefType: "saldo_inicial", RefID: &ref,
			})
			if err != nil {
				return fmt.Errorf("línea %d: %w", l.line, err)
			}
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: "inventory.initial_import", Entity: "inventory", EntityID: ref.String(),
			After: map[string]any{"lines": len(lines)},
		})
	})
	if err != nil {
		return rep, err
	}
	rep.Applied = len(lines)
	return rep, nil
}

func lower(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ToLower(strings.TrimSpace(s))
	}
	return out
}
