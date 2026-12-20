package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/f3rn4ndo09/veta/internal/platform/decimalx"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys used by the catalog routes (kept in sync with the rbac
// catalog by a test in cmd/veta).
const (
	PermVer      = "operacion.catalogo.ver"
	PermCrear    = "operacion.catalogo.crear"
	PermEditar   = "operacion.catalogo.editar"
	PermPrecios  = "operacion.catalogo.precios"
	PermPublicar = "operacion.catalogo.publicar"
	PermCostos   = "operacion.catalogo.costos"
)

const maxBody = 256 << 10

// HandlerDeps wires the catalog handler. Can answers whether the user of
// the request holds a permission (any sede), for checks that depend on the
// body or the response: publishing needs PermPublicar, costs PermCostos.
// Costs returns the average cost of variants (the inventory package); nil
// leaves costs out.
type HandlerDeps struct {
	Service *Service
	Can     func(r *http.Request, perm string) (bool, error)
	Costs   func(ctx context.Context, variantIDs []uuid.UUID) (map[uuid.UUID]decimal.Decimal, error)
}

// Handler serves the /api/v1/catalog routes.
type Handler struct{ d HandlerDeps }

// NewHandler returns the catalog HTTP handler.
func NewHandler(d HandlerDeps) *Handler { return &Handler{d: d} }

// Register mounts the catalog routes. Nothing is deleted except images: a
// product, variant or category is deactivated with PATCH {"active": false}.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	route := func(pattern, perm string, fn http.HandlerFunc) { mux.Handle(pattern, guard(perm)(fn)) }
	route("GET /api/v1/catalog/categories", PermVer, h.listCategories)
	route("POST /api/v1/catalog/categories", PermCrear, h.createCategory)
	route("PATCH /api/v1/catalog/categories/{id}", PermEditar, h.patchCategory)
	route("GET /api/v1/catalog/products", PermVer, h.listProducts)
	route("GET /api/v1/catalog/products/export.csv", PermVer, h.export)
	route("POST /api/v1/catalog/products", PermCrear, h.createProduct)
	route("GET /api/v1/catalog/products/{id}", PermVer, h.getProduct)
	route("PATCH /api/v1/catalog/products/{id}", PermEditar, h.patchProduct)
	route("POST /api/v1/catalog/products/{id}/variants", PermEditar, h.addVariant)
	route("GET /api/v1/catalog/variants", PermVer, h.searchVariants)
	route("PATCH /api/v1/catalog/variants/{id}", PermEditar, h.patchVariant)
	route("GET /api/v1/catalog/variants/{id}/prices", PermVer, h.priceHistory)
	route("PUT /api/v1/catalog/variants/{id}/prices/{list}", PermPrecios, h.setPrice)
	route("POST /api/v1/catalog/products/{id}/images", PermEditar, h.addImage)
	route("PUT /api/v1/catalog/products/{id}/images/order", PermEditar, h.orderImages)
	route("DELETE /api/v1/catalog/images/{id}", PermEditar, h.deleteImage)
}

// ---- categories ----

func (h *Handler) listCategories(w http.ResponseWriter, r *http.Request) {
	include, ok := boolParam(w, r, "include_inactive")
	if !ok {
		return
	}
	items, err := h.d.Service.ListCategories(r.Context(), include != nil && *include)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     string     `json:"code"`
		Name     string     `json:"name"`
		ParentID *uuid.UUID `json:"parent_id"`
		Position int        `json:"position"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, err := h.d.Service.CreateCategory(r.Context(), CategoryInput{Code: in.Code, Name: in.Name, ParentID: in.ParentID, Position: in.Position})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (h *Handler) patchCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name     *string `json:"name"`
		Position *int    `json:"position"`
		Active   *bool   `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, err := h.d.Service.UpdateCategory(r.Context(), id, CategoryPatch{Name: in.Name, Position: in.Position, Active: in.Active})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// ---- products ----

func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	f := ProductFilter{Q: qs.Get("q"), ItemType: qs.Get("item_type")}
	if v := qs.Get("category_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			unprocessable(w, "category_id", "category_id inválido")
			return
		}
		f.CategoryID = &id
	}
	var ok bool
	if f.Published, ok = boolParam(w, r, "published"); !ok {
		return
	}
	if f.Active, ok = boolParam(w, r, "active"); !ok {
		return
	}
	for _, p := range []struct {
		name string
		dst  *int
	}{{"limit", &f.Limit}, {"offset", &f.Offset}} {
		if v := qs.Get(p.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				unprocessable(w, p.name, p.name+" debe ser un número entero")
				return
			}
			*p.dst = n
		}
	}
	items, total, err := h.d.Service.ListProducts(r.Context(), f)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) getProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.d.Service.GetProduct(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	h.writeView(w, r, http.StatusOK, p)
}

type variantBody struct {
	SKU        string            `json:"sku"`
	Attributes map[string]string `json:"attributes"`
	Active     *bool             `json:"active"`
}

var taxRe = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,2})?$`)

func parseTax(w http.ResponseWriter, s *string) (*decimal.Decimal, bool) {
	if s == nil {
		return nil, true
	}
	if !taxRe.MatchString(*s) {
		unprocessable(w, "tax_rate", "La tarifa de IVA debe escribirse como 19 o 19.00")
		return nil, false
	}
	d := decimal.RequireFromString(*s)
	return &d, true
}

// allowPublish answers 403 when the request would publish without
// PermPublicar.
func (h *Handler) allowPublish(w http.ResponseWriter, r *http.Request, published *bool) bool {
	if published == nil {
		return true
	}
	ok, err := h.d.Can(r, PermPublicar)
	if err != nil {
		h.fail(w, r, err)
		return false
	}
	if !ok {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "No tiene permiso para publicar productos")
		return false
	}
	return true
}

func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CategoryID   uuid.UUID     `json:"category_id"`
		Name         string        `json:"name"`
		Slug         string        `json:"slug"`
		Description  string        `json:"description"`
		ItemType     string        `json:"item_type"`
		Unit         string        `json:"unit"`
		LeadTimeDays *int          `json:"lead_time_days"`
		TaxRate      *string       `json:"tax_rate"`
		Materials    string        `json:"materials"`
		Dimensions   string        `json:"dimensions"`
		Spaces       []string      `json:"spaces"`
		Collections  []string      `json:"collections"`
		Published    *bool         `json:"published"`
		Variants     []variantBody `json:"variants"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Published != nil && !*in.Published {
		in.Published = nil
	}
	if !h.allowPublish(w, r, in.Published) {
		return
	}
	tax, ok := parseTax(w, in.TaxRate)
	if !ok {
		return
	}
	pi := ProductInput{
		CategoryID: in.CategoryID, Name: in.Name, Slug: in.Slug, Description: in.Description, ItemType: in.ItemType,
		Unit: in.Unit, LeadTimeDays: in.LeadTimeDays, TaxRate: tax, Materials: in.Materials, Dimensions: in.Dimensions,
		Spaces: in.Spaces, Collections: in.Collections, Published: in.Published != nil,
	}
	for _, v := range in.Variants {
		pi.Variants = append(pi.Variants, VariantInput{SKU: v.SKU, Attributes: v.Attributes, Active: v.Active})
	}
	p, err := h.d.Service.CreateProduct(r.Context(), pi)
	if h.fail(w, r, err) {
		return
	}
	h.writeView(w, r, http.StatusCreated, p)
}

func (h *Handler) patchProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		CategoryID   *uuid.UUID      `json:"category_id"`
		Name         *string         `json:"name"`
		Slug         *string         `json:"slug"`
		Description  *string         `json:"description"`
		ItemType     *string         `json:"item_type"`
		Unit         *string         `json:"unit"`
		LeadTimeDays json.RawMessage `json:"lead_time_days"`
		TaxRate      *string         `json:"tax_rate"`
		Materials    *string         `json:"materials"`
		Dimensions   *string         `json:"dimensions"`
		Spaces       *[]string       `json:"spaces"`
		Collections  *[]string       `json:"collections"`
		Published    *bool           `json:"published"`
		Active       *bool           `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !h.allowPublish(w, r, in.Published) {
		return
	}
	tax, ok := parseTax(w, in.TaxRate)
	if !ok {
		return
	}
	patch := ProductPatch{
		CategoryID: in.CategoryID, Name: in.Name, Slug: in.Slug, Description: in.Description, ItemType: in.ItemType,
		Unit: in.Unit, TaxRate: tax, Materials: in.Materials, Dimensions: in.Dimensions, Spaces: in.Spaces,
		Collections: in.Collections, Published: in.Published, Active: in.Active,
	}
	switch {
	case in.LeadTimeDays == nil:
	case bytes.Equal(in.LeadTimeDays, []byte("null")):
		patch.ClearLeadTime = true
	default:
		var n int
		if err := json.Unmarshal(in.LeadTimeDays, &n); err != nil {
			unprocessable(w, "lead_time_days", "El tiempo de entrega debe ser un número entero de días")
			return
		}
		patch.LeadTimeDays = &n
	}
	p, err := h.d.Service.UpdateProduct(r.Context(), id, patch)
	if h.fail(w, r, err) {
		return
	}
	h.writeView(w, r, http.StatusOK, p)
}

func (h *Handler) writeView(w http.ResponseWriter, r *http.Request, status int, p Product) {
	v, err := h.d.Service.View(r.Context(), p, time.Now())
	if h.fail(w, r, err) {
		return
	}
	if h.fail(w, r, h.addCosts(r, &v)) {
		return
	}
	httpx.WriteJSON(w, status, v)
}

// addCosts fills avg_cost when the user may see costs.
func (h *Handler) addCosts(r *http.Request, v *ProductView) error {
	if h.d.Costs == nil || len(v.Variants) == 0 {
		return nil
	}
	ok, err := h.d.Can(r, PermCostos)
	if err != nil || !ok {
		return err
	}
	ids := make([]uuid.UUID, len(v.Variants))
	for i, vr := range v.Variants {
		ids[i] = vr.ID
	}
	costs, err := h.d.Costs(r.Context(), ids)
	if err != nil {
		return err
	}
	for i := range v.Variants {
		c := costs[v.Variants[i].ID].StringFixed(4)
		v.Variants[i].AvgCost = &c
	}
	return nil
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
		hd.Set("Content-Disposition", `attachment; filename="catalogo.csv"`)
		hd.Set("Cache-Control", "no-store")
	}
	return l.w.Write(p)
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	lw := &lazyWriter{w: w}
	err := h.d.Service.ExportCSV(r.Context(), lw, time.Now())
	if err == nil {
		return
	}
	if lw.started {
		slog.ErrorContext(r.Context(), "catalog export failed mid-stream", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		return
	}
	h.fail(w, r, err)
}

// ---- variants and prices ----

func (h *Handler) addVariant(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in variantBody
	if !decode(w, r, &in) {
		return
	}
	v, err := h.d.Service.AddVariant(r.Context(), id, VariantInput{SKU: in.SKU, Attributes: in.Attributes, Active: in.Active})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (h *Handler) patchVariant(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		SKU        *string            `json:"sku"`
		Attributes *map[string]string `json:"attributes"`
		Position   *int               `json:"position"`
		Active     *bool              `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	v, err := h.d.Service.UpdateVariant(r.Context(), id, VariantPatch{SKU: in.SKU, Attributes: in.Attributes, Position: in.Position, Active: in.Active})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (h *Handler) priceHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	items, err := h.d.Service.PriceHistory(r.Context(), id)
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) searchVariants(w http.ResponseWriter, r *http.Request) {
	items, err := h.d.Service.SearchVariants(r.Context(), r.URL.Query().Get("q"))
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) setPrice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Price     json.RawMessage `json:"price"`
		ValidFrom string          `json:"valid_from"`
	}
	if !decode(w, r, &in) {
		return
	}
	var raw string
	if err := json.Unmarshal(in.Price, &raw); err != nil {
		unprocessable(w, "price", "El precio debe enviarse como texto, por ejemplo \"3190000.00\"")
		return
	}
	price, err := decimalx.ParseMoney(raw)
	if err != nil {
		unprocessable(w, "price", "El precio debe escribirse sin separador de miles y con punto decimal, por ejemplo 3190000.00")
		return
	}
	from := BogotaDate(time.Now())
	if in.ValidFrom != "" {
		if from, err = time.Parse(time.DateOnly, in.ValidFrom); err != nil {
			unprocessable(w, "valid_from", "La fecha debe tener el formato AAAA-MM-DD")
			return
		}
	}
	if h.fail(w, r, h.d.Service.SetPrice(r.Context(), id, r.PathValue("list"), price, from)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- images ----

func (h *Handler) addImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		FileSHA256 string     `json:"file_sha256"`
		VariantID  *uuid.UUID `json:"variant_id"`
		Alt        string     `json:"alt"`
	}
	if !decode(w, r, &in) {
		return
	}
	img, err := h.d.Service.AddImage(r.Context(), id, ImageInput{FileSHA256: in.FileSHA256, VariantID: in.VariantID, Alt: in.Alt})
	if h.fail(w, r, err) {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, img)
}

func (h *Handler) orderImages(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var ids []uuid.UUID
	if !decode(w, r, &ids) {
		return
	}
	if h.fail(w, r, h.d.Service.ReorderImages(r.Context(), id, ids)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if h.fail(w, r, h.d.Service.DeleteImage(r.Context(), id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- helpers ----

func unprocessable(w http.ResponseWriter, field, msg string) {
	httpx.WriteError(w, http.StatusUnprocessableEntity, field, msg)
}

// fail writes the response for err (true) or reports success (false).
// Validation errors answer 422 with the offending field as the error code.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) bool {
	var ve *ValidationError
	switch {
	case err == nil:
		return false
	case errors.As(err, &ve):
		unprocessable(w, ve.Field, ve.Message)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "No encontrado")
	case errors.Is(err, ErrSKUTaken):
		httpx.WriteError(w, http.StatusConflict, "sku_taken", "Ya existe una variante con ese SKU")
	case errors.Is(err, ErrSlugTaken):
		httpx.WriteError(w, http.StatusConflict, "slug_taken", "Ya existe un producto con ese slug")
	case errors.Is(err, ErrShopifyIDTaken):
		httpx.WriteError(w, http.StatusConflict, "conflict", "Ese identificador de Shopify ya está vinculado")
	case errors.Is(err, ErrCategoryCodeTaken):
		httpx.WriteError(w, http.StatusConflict, "conflict", "Ya existe una categoría con ese código")
	case errors.Is(err, ErrPriceExists):
		httpx.WriteError(w, http.StatusConflict, "price_exists", "Ya hay un precio con esa fecha: use otra fecha de vigencia")
	case errors.Is(err, ErrItemTypeLocked):
		httpx.WriteError(w, http.StatusConflict, "item_type_locked", "El producto tiene movimientos de inventario: no puede cambiar entre tipos con y sin existencias")
	default:
		slog.ErrorContext(r.Context(), "catalog request failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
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
		httpx.WriteError(w, http.StatusNotFound, "not_found", "No encontrado")
		return uuid.Nil, false
	}
	return id, true
}

// boolParam reads an optional true/false query parameter.
func boolParam(w http.ResponseWriter, r *http.Request, name string) (*bool, bool) {
	switch r.URL.Query().Get(name) {
	case "":
		return nil, true
	case "true":
		t := true
		return &t, true
	case "false":
		f := false
		return &f, true
	}
	unprocessable(w, name, name+" debe ser true o false")
	return nil, false
}
