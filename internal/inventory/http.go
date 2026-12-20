package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the inventory routes (kept in sync with the rbac
// catalog by a test in cmd/veta).
const (
	PermVer       = "operacion.inventario.ver"
	PermAjustar   = "operacion.inventario.ajustar"
	PermAprobar   = "operacion.inventario.aprobar"
	PermTrasladar = "operacion.inventario.trasladar"
	PermCostos    = "operacion.catalogo.costos"
)

const maxUpload = 4 << 20

// HandlerDeps wires the inventory handler. Can answers whether the user of
// the request holds perm in a sede (nil: in any sede). Routes are guarded
// with "any sede"; every handler then checks the sede of each bodega it
// touches, so data of one sede never reaches users of another.
type HandlerDeps struct {
	Service *Service
	Can     func(r *http.Request, perm string, sedeID *uuid.UUID) (bool, error)
}

// Handler serves the /api/v1/inventory routes.
type Handler struct{ d HandlerDeps }

// NewHandler returns the inventory HTTP handler.
func NewHandler(d HandlerDeps) *Handler { return &Handler{d: d} }

// Register mounts the inventory routes.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	route := func(pattern, perm string, fn http.HandlerFunc) { mux.Handle(pattern, guard(perm)(fn)) }
	route("POST /api/v1/inventory/initial-balances", PermAjustar, h.initialBalances)
	route("GET /api/v1/inventory/adjustments", PermVer, h.listAdjustments)
	route("POST /api/v1/inventory/adjustments", PermAjustar, h.createAdjustment)
	route("GET /api/v1/inventory/adjustments/{id}", PermVer, h.getAdjustment)
	route("POST /api/v1/inventory/adjustments/{id}/approve", PermAprobar, h.decideAdjustment(true))
	route("POST /api/v1/inventory/adjustments/{id}/reject", PermAprobar, h.decideAdjustment(false))
	route("GET /api/v1/inventory/transfers", PermVer, h.listTransfers)
	route("POST /api/v1/inventory/transfers", PermTrasladar, h.dispatch)
	route("GET /api/v1/inventory/transfers/{id}", PermVer, h.getTransfer)
	route("POST /api/v1/inventory/transfers/{id}/receive", PermTrasladar, h.closeTransfer(true))
	route("POST /api/v1/inventory/transfers/{id}/cancel", PermTrasladar, h.closeTransfer(false))
	route("GET /api/v1/inventory/stock", PermVer, h.stock)
	route("GET /api/v1/inventory/kardex", PermVer, h.kardex(false))
	route("GET /api/v1/inventory/kardex.csv", PermVer, h.kardex(true))
	route("GET /api/v1/inventory/valuation", PermCostos, h.valuation)
}

// canSeeCosts reports whether the user may see costs (in any sede).
func (h *Handler) canSeeCosts(r *http.Request) (bool, error) { return h.d.Can(r, PermCostos, nil) }

func (h *Handler) stock(w http.ResponseWriter, r *http.Request) {
	scopes, ok := h.visibleBodegas(w, r, PermVer)
	if !ok {
		return
	}
	f := StockFilter{BodegaIDs: ids(scopes), Q: r.URL.Query().Get("q")}
	switch r.URL.Query().Get("only_with_stock") {
	case "", "false":
	case "true":
		f.OnlyWithStock = true
	default:
		httpx.WriteError(w, http.StatusUnprocessableEntity, "only_with_stock", "only_with_stock debe ser true o false")
		return
	}
	lf := ListFilter{}
	if !pageParams(w, r, &lf) {
		return
	}
	f.Limit, f.Offset = lf.Limit, lf.Offset
	items, total, err := h.d.Service.Stock(r.Context(), f)
	if h.fail(w, r, err) {
		return
	}
	costs, err := h.canSeeCosts(r)
	if h.fail(w, r, err) {
		return
	}
	if costs {
		for i := range items {
			items[i].WithCosts()
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func dateParam(w http.ResponseWriter, r *http.Request, name string, def time.Time) (time.Time, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	t, err := time.Parse(time.DateOnly, v)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, name, "La fecha debe tener el formato AAAA-MM-DD")
		return time.Time{}, false
	}
	return t, true
}

// today is the current civil date in Bogotá.
func today() time.Time {
	y, m, d := time.Now().In(bogota).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (h *Handler) kardex(asCSV bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		qs := r.URL.Query()
		variant, err := uuid.Parse(qs.Get("variant_id"))
		if err != nil {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "variant_id", "variant_id es obligatorio")
			return
		}
		kq := KardexQuery{VariantID: variant}
		if v := qs.Get("bodega_id"); v != "" {
			b, err := uuid.Parse(v)
			if err != nil {
				httpx.WriteError(w, http.StatusUnprocessableEntity, "bodega_id", "bodega_id inválido")
				return
			}
			if !h.allowBodega(w, r, PermVer, b) {
				return
			}
			kq.BodegaIDs = []uuid.UUID{b}
		} else {
			scopes, ok := h.visibleBodegas(w, r, PermVer)
			if !ok {
				return
			}
			kq.BodegaIDs = ids(scopes)
		}
		var ok bool
		if kq.To, ok = dateParam(w, r, "to", today()); !ok {
			return
		}
		if kq.From, ok = dateParam(w, r, "from", kq.To.AddDate(0, -1, 0)); !ok {
			return
		}
		k, err := h.d.Service.Kardex(r.Context(), kq)
		if h.fail(w, r, err) {
			return
		}
		costs, err := h.canSeeCosts(r)
		if h.fail(w, r, err) {
			return
		}
		if asCSV {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="kardex.csv"`)
			w.Header().Set("Cache-Control", "no-store")
			if err := WriteKardexCSV(w, k, costs); err != nil {
				slog.ErrorContext(r.Context(), "kardex export failed mid-stream", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
			}
			return
		}
		if costs {
			for i := range k.Rows {
				k.Rows[i].WithCost()
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"opening": k.Opening.StringFixed(3), "closing": k.Closing.StringFixed(3), "rows": k.Rows,
		})
	}
}

func (h *Handler) valuation(w http.ResponseWriter, r *http.Request) {
	at, ok := dateParam(w, r, "at", today())
	if !ok {
		return
	}
	scopes, ok := h.visibleBodegas(w, r, PermVer)
	if !ok {
		return
	}
	v, err := h.d.Service.Valuation(r.Context(), at, ids(scopes))
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// allow answers 403 unless the user holds perm in sede.
func (h *Handler) allow(w http.ResponseWriter, r *http.Request, perm string, sede uuid.UUID) bool {
	ok, err := h.d.Can(r, perm, &sede)
	if err != nil {
		h.fail(w, r, err)
		return false
	}
	if !ok {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso en la sede de esta bodega")
		return false
	}
	return true
}

// allowBodega answers 403 unless the user holds perm in the bodega's sede.
func (h *Handler) allowBodega(w http.ResponseWriter, r *http.Request, perm string, bodega uuid.UUID) bool {
	sede, err := h.d.Service.BodegaSede(r.Context(), bodega)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bodega_id", "La bodega no existe")
		return false
	}
	if h.fail(w, r, err) {
		return false
	}
	return h.allow(w, r, perm, sede)
}

// visibleBodegas returns the bodegas whose sede grants perm to the user,
// narrowed to the "bodega" query parameter (a code) when present; asking
// for a bodega outside the user's sedes answers 403.
func (h *Handler) visibleBodegas(w http.ResponseWriter, r *http.Request, perm string) ([]Scope, bool) {
	all, err := h.d.Service.Bodegas(r.Context())
	if h.fail(w, r, err) {
		return nil, false
	}
	want := r.URL.Query().Get("bodega")
	bySede := map[uuid.UUID]bool{}
	var out []Scope
	found := false
	for _, b := range all {
		if want != "" && b.Code != want {
			continue
		}
		found = true
		ok, seen := bySede[b.SedeID]
		if !seen {
			if ok, err = h.d.Can(r, perm, &b.SedeID); err != nil {
				h.fail(w, r, err)
				return nil, false
			}
			bySede[b.SedeID] = ok
		}
		if ok {
			out = append(out, b)
		}
	}
	switch {
	case want != "" && !found:
		httpx.WriteError(w, http.StatusUnprocessableEntity, "bodega", "La bodega no existe")
		return nil, false
	case want != "" && len(out) == 0:
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso en la sede de esta bodega")
		return nil, false
	}
	return out, true
}

func ids(scopes []Scope) []uuid.UUID {
	out := make([]uuid.UUID, len(scopes))
	for i, s := range scopes {
		out[i] = s.BodegaID
	}
	return out
}

func pageParams(w http.ResponseWriter, r *http.Request, f *ListFilter) bool {
	for _, p := range []struct {
		name string
		dst  *int
	}{{"limit", &f.Limit}, {"offset", &f.Offset}} {
		if v := r.URL.Query().Get(p.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				httpx.WriteError(w, http.StatusUnprocessableEntity, p.name, p.name+" debe ser un número entero")
				return false
			}
			*p.dst = n
		}
	}
	return true
}

func (h *Handler) listAdjustments(w http.ResponseWriter, r *http.Request) {
	scopes, ok := h.visibleBodegas(w, r, PermVer)
	if !ok {
		return
	}
	f := ListFilter{BodegaIDs: ids(scopes), Status: r.URL.Query().Get("status")}
	if !pageParams(w, r, &f) {
		return
	}
	items, total, err := h.d.Service.ListAdjustments(r.Context(), f)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) getAdjustment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	a, err := h.d.Service.GetAdjustment(r.Context(), id)
	if h.fail(w, r, err) || !h.allow(w, r, PermVer, a.SedeID) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (h *Handler) listTransfers(w http.ResponseWriter, r *http.Request) {
	scopes, ok := h.visibleBodegas(w, r, PermVer)
	if !ok {
		return
	}
	f := ListFilter{BodegaIDs: ids(scopes), Status: r.URL.Query().Get("status")}
	if !pageParams(w, r, &f) {
		return
	}
	items, total, err := h.d.Service.ListTransfers(r.Context(), f)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// getTransfer is visible to users of either sede involved.
func (h *Handler) getTransfer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t, err := h.d.Service.GetTransfer(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	from, err := h.d.Can(r, PermVer, &t.FromSedeID)
	if h.fail(w, r, err) {
		return
	}
	if !from && !h.allow(w, r, PermVer, t.ToSedeID) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FromBodegaID uuid.UUID `json:"from_bodega_id"`
		ToBodegaID   uuid.UUID `json:"to_bodega_id"`
		Note         string    `json:"note"`
		Lines        []struct {
			VariantID uuid.UUID       `json:"variant_id"`
			Qty       json.RawMessage `json:"qty"`
		} `json:"lines"`
	}
	if !decode(w, r, &in) || !h.allowBodega(w, r, PermTrasladar, in.FromBodegaID) {
		return
	}
	ti := TransferInput{FromBodegaID: in.FromBodegaID, ToBodegaID: in.ToBodegaID, Note: in.Note}
	for i, l := range in.Lines {
		qty, ok := decimalField(w, fmt.Sprintf("lines[%d].qty", i), l.Qty, decimalx.ParseQuantity, qtyMsg)
		if !ok {
			return
		}
		ti.Lines = append(ti.Lines, TransferLineInput{VariantID: l.VariantID, Qty: qty})
	}
	t, err := h.d.Service.Dispatch(r.Context(), ti)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}

// closeTransfer receives (permission in the destination sede) or cancels
// (permission in the origin sede) a dispatched transfer.
func (h *Handler) closeTransfer(receive bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		t, err := h.d.Service.GetTransfer(r.Context(), id)
		if h.fail(w, r, err) {
			return
		}
		sede := t.FromSedeID
		if receive {
			sede = t.ToSedeID
		}
		if !h.allow(w, r, PermTrasladar, sede) {
			return
		}
		if receive {
			t, err = h.d.Service.Receive(r.Context(), id)
		} else {
			t, err = h.d.Service.Cancel(r.Context(), id)
		}
		if h.fail(w, r, err) {
			return
		}
		httpx.WriteJSON(w, http.StatusOK, t)
	}
}

// decimalField parses a JSON string holding a decimal with parse.
func decimalField(w http.ResponseWriter, field string, raw json.RawMessage, parse func(string) (decimal.Decimal, error), msg string) (decimal.Decimal, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if d, err := parse(s); err == nil {
			return d, true
		}
	}
	httpx.WriteError(w, http.StatusUnprocessableEntity, field, msg)
	return decimal.Decimal{}, false
}

const (
	qtyMsg  = "La cantidad debe ser texto con punto decimal y máximo 3 decimales, sin separador de miles, por ejemplo \"2.5\""
	costMsg = "El costo unitario debe ser texto con punto decimal y máximo 4 decimales, sin separador de miles"
)

func (h *Handler) createAdjustment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BodegaID uuid.UUID `json:"bodega_id"`
		Reason   string    `json:"reason"`
		Lines    []struct {
			VariantID uuid.UUID       `json:"variant_id"`
			Direction string          `json:"direction"`
			Qty       json.RawMessage `json:"qty"`
			UnitCost  json.RawMessage `json:"unit_cost"`
		} `json:"lines"`
	}
	if !decode(w, r, &in) || !h.allowBodega(w, r, PermAjustar, in.BodegaID) {
		return
	}
	ai := AdjustmentInput{BodegaID: in.BodegaID, Reason: in.Reason}
	for i, l := range in.Lines {
		f := fmt.Sprintf("lines[%d]", i)
		qty, ok := decimalField(w, f+".qty", l.Qty, decimalx.ParseQuantity, qtyMsg)
		if !ok {
			return
		}
		li := AdjustmentLineInput{VariantID: l.VariantID, Direction: l.Direction, Qty: qty}
		if len(l.UnitCost) > 0 && string(l.UnitCost) != "null" {
			c, ok := decimalField(w, f+".unit_cost", l.UnitCost, decimalx.ParseUnitCost, costMsg)
			if !ok {
				return
			}
			li.UnitCost = &c
		}
		ai.Lines = append(ai.Lines, li)
	}
	a, err := h.d.Service.CreateAdjustment(r.Context(), ai)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, a)
}

func (h *Handler) decideAdjustment(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var in struct {
			Note string `json:"note"`
		}
		if !decode(w, r, &in) {
			return
		}
		a, err := h.d.Service.GetAdjustment(r.Context(), id)
		if h.fail(w, r, err) || !h.allow(w, r, PermAprobar, a.SedeID) {
			return
		}
		if approve {
			a, err = h.d.Service.ApproveAdjustment(r.Context(), id, in.Note)
		} else {
			a, err = h.d.Service.RejectAdjustment(r.Context(), id, in.Note)
		}
		if h.fail(w, r, err) {
			return
		}
		httpx.WriteJSON(w, http.StatusOK, a)
	}
}

type reportBody struct {
	Error   *errDetail `json:"error,omitempty"`
	Lines   int        `json:"lines"`
	Applied int        `json:"applied"`
	Errors  []string   `json:"errors"`
}

type errDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *Handler) initialBalances(w http.ResponseWriter, r *http.Request) {
	// dry_run=true checks the file and reports its lines without applying
	// any, so the screen can show the per-line report before confirming.
	run := h.d.Service.ImportInitialBalances
	switch r.URL.Query().Get("dry_run") {
	case "", "false":
	case "true":
		run = h.d.Service.CheckInitialBalances
	default:
		httpx.WriteError(w, http.StatusUnprocessableEntity, "dry_run", "dry_run debe ser true o false")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+64<<10)
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Adjunte el archivo CSV en el campo file")
		return
	}
	defer f.Close()
	rep, err := run(r.Context(), f, func(sede uuid.UUID) (bool, error) {
		return h.d.Can(r, PermAjustar, &sede)
	})
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, reportBody{Lines: rep.Lines, Applied: rep.Applied, Errors: rep.Errors})
	case errors.Is(err, ErrForbidden):
		httpx.WriteJSON(w, http.StatusForbidden, reportBody{Error: &errDetail{"forbidden", "El archivo incluye bodegas de sedes en las que no puede ajustar inventario"}, Errors: rep.Errors})
	case errors.Is(err, ErrInvalidImport):
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, reportBody{Error: &errDetail{"invalid_file", "El archivo tiene errores; no se aplicó ninguna línea"}, Errors: rep.Errors})
	default:
		h.fail(w, r, err)
	}
}

// fail writes the response for err (true) or reports success (false).
// Validation errors answer 422 with the offending field as the error code.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusUnprocessableEntity, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "No encontrado")
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso para esta bodega")
	case errors.Is(err, ErrInsufficientStock):
		httpx.WriteError(w, http.StatusConflict, "insufficient_stock", "Existencias insuficientes")
	case errors.Is(err, ErrSelfApproval):
		httpx.WriteError(w, http.StatusForbidden, "self_approval", "Quien crea el ajuste no puede aprobarlo")
	case errors.Is(err, ErrInvalidStatus):
		httpx.WriteError(w, http.StatusConflict, "invalid_status", "El documento ya no admite esta acción")
	case errors.Is(err, ErrNoActor):
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", "No autenticado")
	case errors.Is(err, ErrNotStockable):
		httpx.WriteError(w, http.StatusConflict, "not_stockable", "El producto no lleva existencias (bajo pedido o servicio)")
	default:
		slog.ErrorContext(r.Context(), "inventory request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	}
	return true
}

// decode reads a JSON body into dst; an empty body leaves dst as is.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	if errors.Is(err, io.EOF) {
		return true
	}
	if err != nil || dec.More() {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "No encontrado")
		return uuid.Nil, false
	}
	return id, true
}
