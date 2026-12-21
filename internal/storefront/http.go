package storefront

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/files"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Handler serves the internal routes veta-public pulls from. They carry no
// session: the caller authenticates with a service token (see apitokens).
type Handler struct {
	svc   *Service
	files *files.Store
	now   func() time.Time
}

// NewHandler returns the internal storefront handler.
func NewHandler(svc *Service, st *files.Store) *Handler {
	return &Handler{svc: svc, files: st, now: time.Now}
}

// Register mounts the internal routes behind auth (the catalog:read token
// middleware in production). Both are GET, so the CSRF origin check does
// not apply to them.
func (h *Handler) Register(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	mux.Handle("GET /api/internal/v1/catalog", auth(http.HandlerFunc(h.catalog)))
	mux.Handle("GET /api/internal/v1/files/{sha256}", auth(http.HandlerFunc(h.file)))
}

func (h *Handler) catalog(w http.ResponseWriter, r *http.Request) {
	snap, etag, err := h.svc.PublishedSnapshot(r.Context(), h.now())
	if err != nil {
		slog.ErrorContext(r.Context(), "catalog snapshot failed", "err", err, "request_id", httpx.RequestIDFrom(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, snap)
}

// file serves only images of products the snapshot offers; any other hash,
// stored or not, is 404 so that unpublished images cannot be fetched.
func (h *Handler) file(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha256")
	if !files.ValidSHA(sha) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Archivo no encontrado")
		return
	}
	ok, err := h.svc.IsPublishedImage(r.Context(), sha, h.now())
	if err != nil {
		slog.ErrorContext(r.Context(), "published image check failed", "err", err, "sha256", sha)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno. Intente de nuevo.")
		return
	}
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Archivo no encontrado")
		return
	}
	files.ServeFile(w, r, h.files, sha, "no-cache")
}
