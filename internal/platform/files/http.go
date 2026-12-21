package files

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// Permission keys of the file routes (kept in sync with the rbac catalog by a
// test in cmd/veta).
const (
	PermVer    = "operacion.catalogo.ver"
	PermEditar = "operacion.catalogo.editar"
)

// Handler serves /api/v1/files.
type Handler struct{ st *Store }

// NewHandler returns the files HTTP handler.
func NewHandler(st *Store) *Handler { return &Handler{st: st} }

// Register mounts the upload and download routes.
func (h *Handler) Register(mux *http.ServeMux, guard func(perm string) func(http.Handler) http.Handler) {
	mux.Handle("POST /api/v1/files", guard(PermEditar)(http.HandlerFunc(h.upload)))
	mux.Handle("GET /api/v1/files/{sha256}", guard(PermVer)(http.HandlerFunc(h.serve)))
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) { Upload(h.st)(w, r) }

// Upload returns the handler of a multipart image upload (field "file"),
// answering 201 with the stored File. Other modules mount it behind their
// own permission checks.
func Upload(st *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { upload(st, w, r) }
}

func upload(st *Store, w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxSize+1<<20)
	part, hdr, err := r.FormFile("file")
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", "La imagen supera 10 MB")
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Envíe la imagen en el campo «file»")
		return
	}
	defer part.Close()
	var f File
	err = db.InTx(r.Context(), st.pool, func(tx pgx.Tx) error {
		var err error
		f, err = st.Put(r.Context(), tx, part, hdr.Filename)
		return err
	})
	switch {
	case errors.Is(err, ErrTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", "La imagen supera 10 MB")
	case errors.Is(err, ErrUnsupportedType):
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "unsupported_type", "Solo se aceptan imágenes JPEG, PNG o WebP")
	case err != nil:
		slog.ErrorContext(r.Context(), "file upload failed", "err", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "No se pudo guardar la imagen")
	default:
		httpx.WriteJSON(w, http.StatusCreated, f)
	}
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	ServeFile(w, r, h.st, r.PathValue("sha256"), "private, max-age=31536000, immutable")
}

// ServeFile writes a stored file with an ETag equal to its hash (answering
// If-None-Match with 304) and the given Cache-Control.
func ServeFile(w http.ResponseWriter, r *http.Request, st *Store, sha, cacheControl string) {
	rc, f, err := st.Open(r.Context(), sha)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Archivo no encontrado")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "file open failed", "err", err, "sha256", sha)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "No se pudo leer el archivo")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("ETag", `"`+f.SHA256+`"`)
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, rc)
}
