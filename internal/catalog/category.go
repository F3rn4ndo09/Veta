package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/f3rn4ndo09/veta/internal/catalog/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
)

var categoryCodeRe = regexp.MustCompile(`^[A-Z]{3}$`)

// ErrCategoryCodeTaken is returned when a category code already exists.
var ErrCategoryCodeTaken = errors.New("catalog: category code already registered")

// Category groups products; its code is part of every automatic SKU and
// therefore never changes.
type Category struct {
	ID       uuid.UUID  `json:"id"`
	Code     string     `json:"code"`
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parent_id"`
	Position int        `json:"position"`
	Active   bool       `json:"active"`
}

// CategoryInput holds the fields of a new category.
type CategoryInput struct {
	Code     string
	Name     string
	ParentID *uuid.UUID
	Position int
}

// CategoryPatch holds the fields to change; nil fields stay as they are.
type CategoryPatch struct {
	Name     *string
	Position *int
	Active   *bool
}

func toCategory(c dbq.Category) Category {
	return Category{ID: c.ID, Code: c.Code, Name: c.Name, ParentID: c.ParentID, Position: int(c.Position), Active: c.Active}
}

// ListCategories returns the categories in display order.
func (s *Service) ListCategories(ctx context.Context, includeInactive bool) ([]Category, error) {
	rows, err := dbq.New(db.ConnFrom(ctx, s.pool)).ListCategories(ctx, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("catalog: list categories: %w", err)
	}
	out := make([]Category, len(rows))
	for i, r := range rows {
		out[i] = toCategory(r)
	}
	return out, nil
}

func validCategoryName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > 80 {
		return "", bad("name", "El nombre es obligatorio (máximo 80 caracteres)")
	}
	return v, nil
}

// CreateCategory validates and stores a category.
func (s *Service) CreateCategory(ctx context.Context, in CategoryInput) (Category, error) {
	if !categoryCodeRe.MatchString(in.Code) {
		return Category{}, bad("code", "El código debe tener exactamente 3 letras mayúsculas")
	}
	name, err := validCategoryName(in.Name)
	if err != nil {
		return Category{}, err
	}
	if in.Position < 0 {
		return Category{}, bad("position", "La posición no puede ser negativa")
	}
	var out Category
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if in.ParentID != nil {
			if _, err := q.GetCategory(ctx, *in.ParentID); errors.Is(err, pgx.ErrNoRows) {
				return bad("parent_id", "La categoría padre no existe")
			} else if err != nil {
				return fmt.Errorf("catalog: parent: %w", err)
			}
		}
		row, err := q.InsertCategory(ctx, dbq.InsertCategoryParams{Code: in.Code, Name: name, ParentID: in.ParentID, Position: int32(in.Position)})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrCategoryCodeTaken
			}
			return fmt.Errorf("catalog: insert category: %w", err)
		}
		out = toCategory(row)
		return audit.Record(ctx, tx, audit.Entry{Action: "category.create", Entity: "category", EntityID: out.ID.String(), After: out})
	})
	if err != nil {
		return Category{}, err
	}
	return out, nil
}

// UpdateCategory applies the non-nil fields of in.
func (s *Service) UpdateCategory(ctx context.Context, id uuid.UUID, in CategoryPatch) (Category, error) {
	var out Category
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		row, err := q.LockCategory(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("catalog: lock category: %w", err)
		}
		cur := toCategory(row)
		next := cur
		if in.Name != nil {
			if next.Name, err = validCategoryName(*in.Name); err != nil {
				return err
			}
		}
		if in.Position != nil {
			if *in.Position < 0 {
				return bad("position", "La posición no puede ser negativa")
			}
			next.Position = *in.Position
		}
		if in.Active != nil {
			next.Active = *in.Active
		}
		if next.Name == cur.Name && next.Position == cur.Position && next.Active == cur.Active {
			out = cur
			return nil
		}
		row, err = q.UpdateCategory(ctx, dbq.UpdateCategoryParams{ID: id, Name: next.Name, Position: int32(next.Position), Active: next.Active})
		if err != nil {
			return fmt.Errorf("catalog: update category: %w", err)
		}
		out = toCategory(row)
		return audit.Record(ctx, tx, audit.Entry{Action: "category.update", Entity: "category", EntityID: id.String(), Before: cur, After: out})
	})
	if err != nil {
		return Category{}, err
	}
	return out, nil
}
