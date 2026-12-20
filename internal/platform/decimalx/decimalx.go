// Package decimalx parses money, unit costs and quantities from their JSON
// string form strictly: plain digits with a dot, never a thousands separator,
// an exponent or more decimals than the column holds (nothing is rounded).
package decimalx

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

// ErrFormat wraps every parse failure; the message is safe to show (Spanish).
var ErrFormat = errors.New("formato numérico inválido")

var (
	quantityRe = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,3})?$`)
	moneyRe    = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)
	costRe     = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,4})?$`)
)

func parse(s string, re *regexp.Regexp, msg string) (decimal.Decimal, error) {
	if !re.MatchString(s) {
		return decimal.Decimal{}, fmt.Errorf("%w: %s", ErrFormat, msg)
	}
	return decimal.RequireFromString(s), nil
}

// ParseQuantity accepts a positive quantity with up to 3 decimals.
func ParseQuantity(s string) (decimal.Decimal, error) {
	d, err := parse(s, quantityRe, "use una cantidad positiva con punto decimal y máximo 3 decimales, ej.: 2.5")
	if err == nil && !d.IsPositive() {
		return decimal.Decimal{}, fmt.Errorf("%w: la cantidad debe ser mayor que cero", ErrFormat)
	}
	return d, err
}

// ParseMoney accepts a non-negative COP amount with up to 2 decimals.
func ParseMoney(s string) (decimal.Decimal, error) {
	return parse(s, moneyRe, "use un valor sin separador de miles, con punto decimal y máximo 2 decimales, ej.: 3190000.00")
}

// ParseUnitCost accepts a non-negative unit cost with up to 4 decimals.
func ParseUnitCost(s string) (decimal.Decimal, error) {
	return parse(s, costRe, "use un costo sin separador de miles, con punto decimal y máximo 4 decimales")
}

// ToNumeric converts d for a pgx numeric parameter.
func ToNumeric(d decimal.Decimal) pgtype.Numeric {
	return pgtype.Numeric{Int: new(big.Int).Set(d.Coefficient()), Exp: d.Exponent(), Valid: true}
}

// FromNumeric converts a non-null numeric column; NULL is an error.
func FromNumeric(n pgtype.Numeric) (decimal.Decimal, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite {
		return decimal.Decimal{}, errors.New("decimalx: null or non-finite numeric")
	}
	if n.Int == nil {
		return decimal.Zero, nil
	}
	return decimal.NewFromBigInt(n.Int, n.Exp), nil
}
