// Package backups reports the pgBackRest runs that deploy/scripts/backup.sh
// records, for the Gestión TIC «Respaldos» page.
package backups

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// PermVer lets a user see the backup status.
const PermVer = "sistema.respaldos.ver"

// Summary states.
const (
	StateUpToDate = "al_dia"    // an ok run finished within MaxAge
	StateLate     = "atrasado"  // runs exist, but no ok run within MaxAge
	StateNoData   = "sin_datos" // nothing recorded yet
)

// MaxAge is how old the last ok run may be for the backups to be up to date
// (the timer runs daily; two hours of slack).
const MaxAge = 26 * time.Hour

// Run is one recorded backup run.
type Run struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	Source     string    `json:"source"`
	Label      string    `json:"label"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	Message    string    `json:"message"`
}

// Summary is the status shown to the user.
type Summary struct {
	State  string `json:"state"`
	LastOK *Run   `json:"last_ok"`
	Runs   []Run  `json:"runs"`
}

// Service reads backup runs.
type Service struct{ pool *pgxpool.Pool }

// NewService returns the backups service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

const runCols = `id, kind, status, source, label, started_at, finished_at, message`

func scanRun(row pgx.CollectableRow) (Run, error) {
	var r Run
	return r, row.Scan(&r.ID, &r.Kind, &r.Status, &r.Source, &r.Label, &r.StartedAt, &r.FinishedAt, &r.Message)
}

// Summary returns the state at now with the last 30 runs.
func (s *Service) Summary(ctx context.Context, now time.Time) (Summary, error) {
	sum := Summary{State: StateNoData, Runs: []Run{}}
	rows, err := s.pool.Query(ctx, `SELECT `+runCols+` FROM backup_runs ORDER BY finished_at DESC LIMIT 30`)
	if err != nil {
		return sum, fmt.Errorf("backups: runs: %w", err)
	}
	runs, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return sum, fmt.Errorf("backups: runs scan: %w", err)
	}
	if len(runs) > 0 {
		sum.Runs = runs
	}
	rows, err = s.pool.Query(ctx, `SELECT `+runCols+` FROM backup_runs WHERE status = 'ok' ORDER BY finished_at DESC LIMIT 1`)
	if err != nil {
		return sum, fmt.Errorf("backups: last ok: %w", err)
	}
	ok, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return sum, fmt.Errorf("backups: last ok scan: %w", err)
	}
	if len(ok) == 1 {
		sum.LastOK = &ok[0]
	}
	switch {
	case sum.LastOK != nil && now.Sub(sum.LastOK.FinishedAt) <= MaxAge:
		sum.State = StateUpToDate
	case len(runs) > 0:
		sum.State = StateLate
	}
	return sum, nil
}

// Handler serves GET /api/v1/backups.
type Handler struct{ svc *Service }

// NewHandler returns the backups handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the route.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/backups", guard(PermVer)(http.HandlerFunc(h.summary)))
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	sum, err := h.svc.Summary(r.Context(), time.Now())
	if err != nil {
		slog.ErrorContext(r.Context(), "backups request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sum)
}
