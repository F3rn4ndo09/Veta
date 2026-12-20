package inventory

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	// The runtime image has no zoneinfo; embed it for America/Bogota.
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/inventory/dbq"
)

// bogota is the zone in which report dates are civil dates.
var bogota = func() *time.Location {
	l, err := time.LoadLocation("America/Bogota")
	if err != nil {
		panic(err)
	}
	return l
}()

// startOfDay is 00:00 in Bogotá of the civil date d (its Y-M-D as written).
func startOfDay(d time.Time) time.Time {
	y, m, day := d.Date()
	return time.Date(y, m, day, 0, 0, 0, 0, bogota)
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// StockFilter narrows the stock listing to bodegas the caller may see.
type StockFilter struct {
	BodegaIDs     []uuid.UUID
	Q             string
	OnlyWithStock bool
	Limit         int
	Offset        int
}

// StockRow is the balance of one variant in one bodega. AvgCost and Value
// are filled by the caller only for users who may see costs.
type StockRow struct {
	BodegaID    uuid.UUID `json:"bodega_id"`
	BodegaCode  string    `json:"bodega_code"`
	VariantID   uuid.UUID `json:"variant_id"`
	SKU         string    `json:"sku"`
	ProductName string    `json:"product_name"`
	OnHand      string    `json:"on_hand"`
	InTransit   string    `json:"in_transit"`
	AvgCost     *string   `json:"avg_cost,omitempty"`
	Value       *string   `json:"value,omitempty"`
	avg, onHand decimal.Decimal
}

// WithCosts fills the cost columns: avg_cost and value (on hand × average).
func (r *StockRow) WithCosts() {
	a := r.avg.StringFixed(4)
	v := r.onHand.Mul(r.avg).RoundBank(2).StringFixed(2)
	r.AvgCost, r.Value = &a, &v
}

// Stock lists balances ordered by product, SKU and bodega.
func (s *Service) Stock(ctx context.Context, f StockFilter) ([]StockRow, int, error) {
	lf := ListFilter{Limit: f.Limit, Offset: f.Offset}
	if err := lf.normalize(); err != nil {
		return nil, 0, err
	}
	pattern := ""
	if q := strings.TrimSpace(f.Q); q != "" {
		pattern = "%" + likeEscaper.Replace(q) + "%"
	}
	q := dbq.New(s.pool)
	rows, err := q.StockRows(ctx, dbq.StockRowsParams{BodegaIds: f.BodegaIDs, OnlyWithStock: f.OnlyWithStock, Pattern: pattern, Lim: int32(lf.Limit), Off: int32(lf.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("inventory: stock: %w", err)
	}
	total, err := q.CountStockRows(ctx, dbq.CountStockRowsParams{BodegaIds: f.BodegaIDs, OnlyWithStock: f.OnlyWithStock, Pattern: pattern})
	if err != nil {
		return nil, 0, fmt.Errorf("inventory: count stock: %w", err)
	}
	out := make([]StockRow, len(rows))
	for i, r := range rows {
		oh, err := num(r.OnHand)
		if err != nil {
			return nil, 0, err
		}
		it, err := num(r.InTransit)
		if err != nil {
			return nil, 0, err
		}
		avg, err := num(r.AvgCost)
		if err != nil {
			return nil, 0, err
		}
		out[i] = StockRow{
			BodegaID: r.BodegaID, BodegaCode: r.BodegaCode, VariantID: r.VariantID, SKU: r.Sku, ProductName: r.ProductName,
			OnHand: oh.StringFixed(3), InTransit: it.StringFixed(3), avg: avg, onHand: oh,
		}
	}
	return out, int(total), nil
}

// KardexQuery selects the movements of one variant in some bodegas between
// two civil dates in Bogotá, both inclusive.
type KardexQuery struct {
	VariantID uuid.UUID
	BodegaIDs []uuid.UUID
	From, To  time.Time
}

// KardexRow is one movement. Balance is the running balance over the
// selected bodegas. UnitCost is filled only for users who may see costs.
type KardexRow struct {
	At         time.Time  `json:"at"`
	Kind       string     `json:"kind"`
	BodegaCode string     `json:"bodega_code"`
	Qty        string     `json:"qty"`
	Balance    string     `json:"balance"`
	UnitCost   *string    `json:"unit_cost,omitempty"`
	RefType    string     `json:"ref_type"`
	RefID      *uuid.UUID `json:"ref_id"`
	unitCost   decimal.Decimal
}

// WithCost fills unit_cost.
func (r *KardexRow) WithCost() { c := r.unitCost.StringFixed(4); r.UnitCost = &c }

// Kardex is the movement history of a period with its opening and closing
// balances.
type Kardex struct {
	Opening decimal.Decimal `json:"opening"`
	Closing decimal.Decimal `json:"closing"`
	Rows    []KardexRow     `json:"rows"`
}

const maxKardexRows = 5000

// Kardex returns the movements of q in chronological order.
func (s *Service) Kardex(ctx context.Context, kq KardexQuery) (Kardex, error) {
	if kq.To.Before(kq.From) {
		return Kardex{}, bad("to", "La fecha final no puede ser anterior a la inicial")
	}
	since, until := startOfDay(kq.From), startOfDay(kq.To).AddDate(0, 0, 1)
	q := dbq.New(s.pool)
	open, err := q.KardexOpening(ctx, dbq.KardexOpeningParams{VariantID: kq.VariantID, BodegaIds: kq.BodegaIDs, Since: tstz(since)})
	if err != nil {
		return Kardex{}, fmt.Errorf("inventory: kardex opening: %w", err)
	}
	k := Kardex{Rows: []KardexRow{}}
	if k.Opening, err = num(open); err != nil {
		return Kardex{}, err
	}
	rows, err := q.KardexRows(ctx, dbq.KardexRowsParams{VariantID: kq.VariantID, BodegaIds: kq.BodegaIDs, Since: tstz(since), Until: tstz(until), Lim: maxKardexRows + 1})
	if err != nil {
		return Kardex{}, fmt.Errorf("inventory: kardex: %w", err)
	}
	if len(rows) > maxKardexRows {
		return Kardex{}, bad("from", fmt.Sprintf("El periodo tiene más de %d movimientos: acórtelo", maxKardexRows))
	}
	bal := k.Opening
	for _, r := range rows {
		qty, err := num(r.Qty)
		if err != nil {
			return Kardex{}, err
		}
		cost, err := num(r.UnitCost)
		if err != nil {
			return Kardex{}, err
		}
		bal = bal.Add(qty)
		k.Rows = append(k.Rows, KardexRow{
			At: r.At.Time, Kind: r.Kind, BodegaCode: r.BodegaCode, Qty: qty.StringFixed(3), Balance: bal.StringFixed(3),
			RefType: r.RefType, RefID: r.RefID, unitCost: cost,
		})
	}
	k.Closing = bal
	return k, nil
}

// WriteKardexCSV writes a kardex as CSV, with the opening and closing
// balances as first and last rows. Costs are written only when withCost.
func WriteKardexCSV(w io.Writer, k Kardex, withCost bool) error {
	if _, err := io.WriteString(w, "\xef\xbb\xbf"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	head := []string{"fecha", "tipo", "bodega", "cantidad", "saldo"}
	if withCost {
		head = append(head, "costo_unitario")
	}
	pad := func(row []string) []string {
		for len(row) < len(head) {
			row = append(row, "")
		}
		return row
	}
	if err := cw.Write(head); err != nil {
		return err
	}
	if err := cw.Write(pad([]string{"", "saldo_anterior", "", "", k.Opening.StringFixed(3)})); err != nil {
		return err
	}
	for _, r := range k.Rows {
		row := []string{r.At.In(bogota).Format("2006-01-02 15:04"), r.Kind, r.BodegaCode, r.Qty, r.Balance}
		if withCost {
			row = append(row, r.unitCost.StringFixed(4))
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	if err := cw.Write(pad([]string{"", "saldo_final", "", "", k.Closing.StringFixed(3)})); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

// ValuationLine is the value held by one bodega or category.
type ValuationLine struct {
	ID        *uuid.UUID `json:"id,omitempty"`
	Code      string     `json:"code"`
	Name      string     `json:"name,omitempty"`
	OnHand    string     `json:"on_hand_value"`
	InTransit string     `json:"in_transit_value"`
	Total     string     `json:"total"`
	onHand    decimal.Decimal
	inTransit decimal.Decimal
}

// Valuation is the inventory value at the end of a civil date.
type Valuation struct {
	At         string          `json:"at"`
	ByBodega   []ValuationLine `json:"by_bodega"`
	ByCategory []ValuationLine `json:"by_category"`
	OnHand     string          `json:"on_hand_value"`
	InTransit  string          `json:"in_transit_value"`
	Total      string          `json:"total"`
}

// Valuation values the stock of the given bodegas at the end of the
// Bogotá civil date at: quantity × average cost in force then, both
// reconstructed from the ledger. Stock in transit counts at its destination.
func (s *Service) Valuation(ctx context.Context, at time.Time, bodegaIDs []uuid.UUID) (Valuation, error) {
	cutoff := startOfDay(at).AddDate(0, 0, 1)
	rows, err := dbq.New(s.pool).ValuationRows(ctx, dbq.ValuationRowsParams{Cutoff: tstz(cutoff), BodegaIds: bodegaIDs})
	if err != nil {
		return Valuation{}, fmt.Errorf("inventory: valuation: %w", err)
	}
	byBodega := map[string]*ValuationLine{}
	byCat := map[string]*ValuationLine{}
	var totalOnHand, totalTransit decimal.Decimal
	for _, r := range rows {
		oh, err := num(r.OnHand)
		if err != nil {
			return Valuation{}, err
		}
		it, err := num(r.InTransit)
		if err != nil {
			return Valuation{}, err
		}
		avg, err := num(r.AvgCost)
		if err != nil {
			return Valuation{}, err
		}
		ohv, itv := oh.Mul(avg).RoundBank(2), it.Mul(avg).RoundBank(2)
		if ohv.IsZero() && itv.IsZero() {
			continue
		}
		b := byBodega[r.BodegaCode]
		if b == nil {
			id := r.BodegaID
			b = &ValuationLine{ID: &id, Code: r.BodegaCode}
			byBodega[r.BodegaCode] = b
		}
		c := byCat[r.CategoryCode]
		if c == nil {
			c = &ValuationLine{Code: r.CategoryCode, Name: r.CategoryName}
			byCat[r.CategoryCode] = c
		}
		for _, l := range []*ValuationLine{b, c} {
			l.onHand, l.inTransit = l.onHand.Add(ohv), l.inTransit.Add(itv)
		}
		totalOnHand, totalTransit = totalOnHand.Add(ohv), totalTransit.Add(itv)
	}
	v := Valuation{
		At: startOfDay(at).Format(time.DateOnly), ByBodega: lines(byBodega), ByCategory: lines(byCat),
		OnHand: totalOnHand.StringFixed(2), InTransit: totalTransit.StringFixed(2), Total: totalOnHand.Add(totalTransit).StringFixed(2),
	}
	return v, nil
}

func lines(m map[string]*ValuationLine) []ValuationLine {
	out := make([]ValuationLine, 0, len(m))
	for _, l := range m {
		l.OnHand, l.InTransit, l.Total = l.onHand.StringFixed(2), l.inTransit.StringFixed(2), l.onHand.Add(l.inTransit).StringFixed(2)
		out = append(out, *l)
	}
	slices.SortFunc(out, func(a, b ValuationLine) int { return strings.Compare(a.Code, b.Code) })
	return out
}

func tstz(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
