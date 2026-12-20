package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"
	// The runtime image has no zoneinfo; embed it for America/Bogota.
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/catalog/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
)

// PublicList is the code of the public price list (IVA included).
const PublicList = "PUBLICO"

// ErrPriceExists is returned when a price for that variant, list and date
// already exists: prices are never edited, a later date replaces them.
var ErrPriceExists = errors.New("catalog: price already set for that date")

// Bogota is the zone in which price dates are civil dates.
var Bogota = mustZone("America/Bogota")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// civilDate keeps the year, month and day of t as written, ignoring the time.
func civilDate(t time.Time) pgtype.Date {
	y, m, d := t.Date()
	return pgtype.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), Valid: true}
}

// BogotaDate is the civil date in Bogotá at instant t.
func BogotaDate(t time.Time) time.Time {
	y, m, d := t.In(Bogota).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

type priceAudit struct {
	List      string `json:"list"`
	Price     string `json:"price"`
	ValidFrom string `json:"valid_from"`
}

// SetPrice adds a price for a variant in a list from the civil date
// validFrom (its time is ignored). Earlier rows stay as history.
func (s *Service) SetPrice(ctx context.Context, variantID uuid.UUID, listCode string, price decimal.Decimal, validFrom time.Time) error {
	if price.IsNegative() || !price.Equal(price.Round(2)) {
		return bad("price", "El precio debe ser mayor o igual a cero, con máximo 2 decimales")
	}
	from := civilDate(validFrom)
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		list, err := q.GetPriceList(ctx, listCode)
		if errors.Is(err, pgx.ErrNoRows) {
			return bad("list", "La lista de precios no existe")
		}
		if err != nil {
			return fmt.Errorf("catalog: price list: %w", err)
		}
		if _, err := q.LockVariant(ctx, variantID); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("catalog: lock variant: %w", err)
		}
		var before *priceAudit
		if cur, err := q.PriceOn(ctx, dbq.PriceOnParams{VariantID: variantID, PriceListID: list.ID, On: from}); err == nil {
			d, err := decimalx.FromNumeric(cur.Price)
			if err != nil {
				return fmt.Errorf("catalog: current price: %w", err)
			}
			before = &priceAudit{List: listCode, Price: d.StringFixed(2), ValidFrom: cur.ValidFrom.Time.Format(time.DateOnly)}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("catalog: current price: %w", err)
		}
		err = q.InsertPrice(ctx, dbq.InsertPriceParams{
			VariantID: variantID, PriceListID: list.ID, Price: decimalx.ToNumeric(price), ValidFrom: from,
			CreatedBy: audit.ActorFrom(ctx).UserID,
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrPriceExists
		}
		if err != nil {
			return fmt.Errorf("catalog: insert price: %w", err)
		}
		after := priceAudit{List: listCode, Price: price.StringFixed(2), ValidFrom: from.Time.Format(time.DateOnly)}
		e := audit.Entry{Action: "price.set", Entity: "variant", EntityID: variantID.String(), After: after}
		if before != nil {
			e.Before = before
		}
		return audit.Record(ctx, tx, e)
	})
}

// CurrentPrice returns the price of a variant in a list on the Bogotá civil
// date of instant on; ok is false when no price was in force yet.
func (s *Service) CurrentPrice(ctx context.Context, variantID uuid.UUID, listCode string, on time.Time) (decimal.Decimal, bool, error) {
	q := dbq.New(db.ConnFrom(ctx, s.pool))
	list, err := q.GetPriceList(ctx, listCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Decimal{}, false, bad("list", "La lista de precios no existe")
	}
	if err != nil {
		return decimal.Decimal{}, false, fmt.Errorf("catalog: price list: %w", err)
	}
	row, err := q.PriceOn(ctx, dbq.PriceOnParams{VariantID: variantID, PriceListID: list.ID, On: pgtype.Date{Time: BogotaDate(on), Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Decimal{}, false, nil
	}
	if err != nil {
		return decimal.Decimal{}, false, fmt.Errorf("catalog: price on: %w", err)
	}
	d, err := decimalx.FromNumeric(row.Price)
	if err != nil {
		return decimal.Decimal{}, false, fmt.Errorf("catalog: price: %w", err)
	}
	return d, true, nil
}
