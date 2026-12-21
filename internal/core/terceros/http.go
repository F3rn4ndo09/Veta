package terceros

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"

	"github.com/google/uuid"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the tercero routes (kept in sync with the rbac
// catalog by a test in cmd/veta, which can import both).
const (
	PermVer      = "core.terceros.ver"
	PermCrear    = "core.terceros.crear"
	PermEditar   = "core.terceros.editar"
	PermExportar = "core.terceros.exportar"
)

const maxBody = 32 << 10

// Handler serves the /api/v1/terceros routes.
type Handler struct{ svc *Service }

// NewHandler returns the terceros HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register mounts the tercero routes. Terceros are a global master, so the
// guard is applied without a sede scope. There is no DELETE: a tercero is
// deactivated with PATCH {"active": false}.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/terceros", guard(PermVer)(http.HandlerFunc(h.search)))
	mux.Handle("POST /api/v1/terceros", guard(PermCrear)(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/v1/terceros/export.csv", guard(PermExportar)(http.HandlerFunc(h.export)))
	mux.Handle("GET /api/v1/terceros/{id}", guard(PermVer)(http.HandlerFunc(h.get)))
	mux.Handle("PATCH /api/v1/terceros/{id}", guard(PermEditar)(http.HandlerFunc(h.patch)))
}

func queryBool(v string) (*bool, bool) {
	switch v {
	case "":
		return nil, true
	case "true":
		t := true
		return &t, true
	case "false":
		f := false
		return &f, true
	}
	return nil, false
}

// parseFilter reads the filter query parameters shared by search and export.
func parseFilter(w http.ResponseWriter, r *http.Request) (Filter, bool) {
	var f Filter
	qv := r.URL.Query()
	for _, p := range []struct {
		name string
		dst  **bool
	}{{"is_customer", &f.Customer}, {"is_supplier", &f.Supplier}, {"is_employee", &f.Employee}} {
		v, ok := queryBool(qv.Get(p.name))
		if !ok {
			httpx.WriteError(w, http.StatusBadRequest, p.name, p.name+" inválido")
			return Filter{}, false
		}
		*p.dst = v
	}
	inc, ok := queryBool(qv.Get("include_inactive"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "include_inactive", "include_inactive inválido")
		return Filter{}, false
	}
	f.IncludeInactive = inc != nil && *inc
	return f, true
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	f, ok := parseFilter(w, r)
	if !ok {
		return
	}
	qv := r.URL.Query()
	limit, offset := 0, 0
	if v := qv.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "limit", "limit inválido")
			return
		}
		limit = n
	}
	if v := qv.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > MaxOffset {
			httpx.WriteError(w, http.StatusBadRequest, "offset", "offset inválido")
			return
		}
		offset = n
	}
	items, total, err := h.svc.Search(r.Context(), qv.Get("q"), f, limit, offset)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// lazyWriter sets the CSV headers right before the first byte, so an early
// failure can still answer with a JSON error.
type lazyWriter struct {
	w       http.ResponseWriter
	started bool
}

func (l *lazyWriter) Write(p []byte) (int, error) {
	if !l.started {
		l.started = true
		hd := l.w.Header()
		hd.Set("Content-Type", "text/csv; charset=utf-8")
		hd.Set("Content-Disposition", `attachment; filename="terceros.csv"`)
		hd.Set("Cache-Control", "no-store")
	}
	return l.w.Write(p)
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	f, ok := parseFilter(w, r)
	if !ok {
		return
	}
	lw := &lazyWriter{w: w}
	err := h.svc.ExportCSV(r.Context(), lw, r.URL.Query().Get("q"), f)
	if err == nil {
		return
	}
	if lw.started { // headers are out: the stream can only be cut short
		slog.ErrorContext(r.Context(), "terceros export failed mid-stream", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		return
	}
	h.fail(w, r, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t, err := h.svc.Get(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DocType             DocType  `json:"doc_type"`
		DocNumber           string   `json:"doc_number"`
		DV                  *int     `json:"dv"`
		PersonType          string   `json:"person_type"`
		FirstName           string   `json:"first_name"`
		MiddleName          string   `json:"middle_name"`
		LastName            string   `json:"last_name"`
		SecondLastName      string   `json:"second_last_name"`
		BusinessName        string   `json:"business_name"`
		TradeName           string   `json:"trade_name"`
		TaxResponsibilities []string `json:"tax_responsibilities"`
		TaxRegime           string   `json:"tax_regime"`
		MunicipioDane       string   `json:"municipio_dane"`
		Address             string   `json:"address"`
		Email               string   `json:"email"`
		InvoiceEmail        string   `json:"invoice_email"`
		Phone               string   `json:"phone"`
		Mobile              string   `json:"mobile"`
		IsCustomer          bool     `json:"is_customer"`
		IsSupplier          bool     `json:"is_supplier"`
		IsEmployee          bool     `json:"is_employee"`
	}
	if !decode(w, r, &in) {
		return
	}
	t, err := h.svc.Create(r.Context(), Input(in))
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		DocType             *DocType `json:"doc_type"`
		DocNumber           *string  `json:"doc_number"`
		DV                  *int     `json:"dv"`
		PersonType          *string  `json:"person_type"`
		FirstName           *string  `json:"first_name"`
		MiddleName          *string  `json:"middle_name"`
		LastName            *string  `json:"last_name"`
		SecondLastName      *string  `json:"second_last_name"`
		BusinessName        *string  `json:"business_name"`
		TradeName           *string  `json:"trade_name"`
		TaxResponsibilities []string `json:"tax_responsibilities"`
		TaxRegime           *string  `json:"tax_regime"`
		MunicipioDane       *string  `json:"municipio_dane"`
		Address             *string  `json:"address"`
		Email               *string  `json:"email"`
		InvoiceEmail        *string  `json:"invoice_email"`
		Phone               *string  `json:"phone"`
		Mobile              *string  `json:"mobile"`
		IsCustomer          *bool    `json:"is_customer"`
		IsSupplier          *bool    `json:"is_supplier"`
		IsEmployee          *bool    `json:"is_employee"`
		Active              *bool    `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := UpdateInput(in)
	if reflect.ValueOf(u).IsZero() { // no field sent
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return
	}
	t, err := h.svc.Update(r.Context(), id, u)
	if h.fail(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// fail writes the response for err (true) or reports success (false).
// Validation errors use the offending field name as the error code.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		httpx.WriteError(w, http.StatusBadRequest, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Tercero no encontrado")
	case errors.Is(err, ErrDuplicate):
		httpx.WriteError(w, http.StatusConflict, "conflict", "Ya existe un tercero con ese tipo y número de documento")
	case errors.Is(err, ErrDVMismatch):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "dv_mismatch", "El dígito de verificación no coincide con el calculado para el NIT")
	default:
		slog.ErrorContext(r.Context(), "terceros request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.More() {
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", "Solicitud inválida")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Tercero no encontrado")
		return uuid.Nil, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
