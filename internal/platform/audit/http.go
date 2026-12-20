package audit

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Handler serves GET /api/v1/audit. Query parameters: entity, entity_id,
// user_id, from and to (RFC 3339), limit, offset. Authorization is the
// caller's job: mount it behind the "sistema.auditoria.ver" permission.
func Handler(pool *pgxpool.Pool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f := Filter{Entity: q.Get("entity"), EntityID: q.Get("entity_id")}
		bad := func(msg string) { httpx.WriteError(w, http.StatusBadRequest, "invalid_request", msg) }

		if s := q.Get("user_id"); s != "" {
			id, err := uuid.Parse(s)
			if err != nil {
				bad("user_id inválido")
				return
			}
			f.UserID = &id
		}
		for name, dst := range map[string]*time.Time{"from": &f.From, "to": &f.To} {
			if s := q.Get(name); s != "" {
				t, err := time.Parse(time.RFC3339, s)
				if err != nil {
					bad(name + " debe estar en formato RFC 3339")
					return
				}
				*dst = t
			}
		}
		for name, dst := range map[string]*int{"limit": &f.Limit, "offset": &f.Offset} {
			if s := q.Get(name); s != "" {
				n, err := strconv.Atoi(s)
				if err != nil || n < 0 || (name == "offset" && n > MaxOffset) {
					bad(name + " inválido")
					return
				}
				*dst = n
			}
		}

		items, total, err := List(r.Context(), pool, f)
		if err != nil {
			slog.ErrorContext(r.Context(), "audit list failed", "request_id", httpx.RequestIDFrom(r.Context()), "err", err)
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "error interno")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "total": total})
	})
}
