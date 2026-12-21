// Package modules lets Gestión TIC switch business modules off. A disabled
// module disappears from the menu and its API answers 403 module_disabled;
// its data is kept. Platform areas (Gestión TIC, Cuenta, sedes, the public
// store API) are not in the registry and cannot be disabled.
package modules

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/modules/dbq"
)

// ErrLocked is returned for a key that is not a switchable module.
var ErrLocked = errors.New("modules: not a switchable module")

type def struct {
	key, label, description string
	prefixes                []string
}

// registry lists the switchable modules in menu order; future modules are
// added here (and seeded by a migration) when they are built.
var registry = []def{
	{"terceros", "Terceros", "Clientes, proveedores y empleados.", []string{"/api/v1/terceros"}},
	{"catalogo", "Catálogo e inventario", "Productos, precios, bodegas, existencias y traslados.", []string{"/api/v1/catalog", "/api/v1/inventory", "/api/v1/bodegas"}},
	{"mesa", "Mesa de ayuda", "Tickets de soporte TIC con tiempos de respuesta.", []string{"/api/v1/helpdesk"}},
}

func find(key string) (def, bool) {
	for _, d := range registry {
		if d.key == key {
			return d, true
		}
	}
	return def{}, false
}

// Module is one switchable module.
type Module struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

const cacheTTL = 10 * time.Second

// Service reads and switches modules, caching the state for cacheTTL.
type Service struct {
	pool *pgxpool.Pool
	mu   sync.Mutex
	at   time.Time
	on   map[string]bool
}

// NewService returns the modules service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func (s *Service) state(ctx context.Context) (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.on != nil && time.Since(s.at) < cacheTTL {
		return s.on, nil
	}
	rows, err := dbq.New(s.pool).ListModules(ctx)
	if err != nil {
		return nil, fmt.Errorf("modules: list: %w", err)
	}
	on := make(map[string]bool, len(rows))
	for _, r := range rows {
		on[r.Key] = r.Enabled
	}
	s.on, s.at = on, time.Now()
	return on, nil
}

// List returns the switchable modules in menu order. A module missing from
// the table counts as enabled.
func (s *Service) List(ctx context.Context) ([]Module, error) {
	on, err := s.state(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Module, 0, len(registry))
	for _, d := range registry {
		enabled, ok := on[d.key]
		out = append(out, Module{Key: d.key, Label: d.label, Description: d.description, Enabled: enabled || !ok})
	}
	return out, nil
}

// Enabled reports whether key is enabled; keys outside the registry always are.
func (s *Service) Enabled(ctx context.Context, key string) (bool, error) {
	if _, ok := find(key); !ok {
		return true, nil
	}
	on, err := s.state(ctx)
	if err != nil {
		return true, err
	}
	v, ok := on[key]
	return v || !ok, nil
}

// Set switches a module on or off, auditing the change.
func (s *Service) Set(ctx context.Context, key string, enabled bool) error {
	if _, ok := find(key); !ok {
		return ErrLocked
	}
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		before, err := q.GetModuleForUpdate(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, err := tx.Exec(ctx, `INSERT INTO modules (key) VALUES ($1)`, key); err != nil {
				return fmt.Errorf("modules: seed %s: %w", key, err)
			}
			before = true
		} else if err != nil {
			return fmt.Errorf("modules: get %s: %w", key, err)
		}
		if before == enabled {
			return nil
		}
		if err := q.SetModule(ctx, dbq.SetModuleParams{Key: key, Enabled: enabled, UpdatedBy: audit.ActorFrom(ctx).UserID}); err != nil {
			return fmt.Errorf("modules: set %s: %w", key, err)
		}
		return audit.Record(ctx, tx, audit.Entry{
			Action: "modules.updated", Entity: "module", EntityID: key,
			Before: map[string]bool{"enabled": before}, After: map[string]bool{"enabled": enabled},
		})
	})
	s.mu.Lock()
	s.on = nil
	s.mu.Unlock()
	return err
}

// Gate answers 403 module_disabled for requests to a disabled module's API.
// If the state cannot be read the request passes (fail open): the module's
// own permission checks still apply.
func Gate(svc *Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, d := range registry {
				if !matches(r.URL.Path, d.prefixes) {
					continue
				}
				on, err := svc.Enabled(r.Context(), d.key)
				if err != nil {
					slog.ErrorContext(r.Context(), "module gate", "err", err, "module", d.key)
				}
				if !on {
					httpx.WriteError(w, http.StatusForbidden, "module_disabled", "Este módulo está desactivado. Consulte con TIC.")
					return
				}
				break
			}
			next.ServeHTTP(w, r)
		})
	}
}

func matches(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}
