// Package web serves the compiled React SPA embedded in the binary.
package web

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// dist is filled by `make web` (Vite writes there). In a fresh clone it only
// holds .gitkeep, so the package compiles without Node; the handler then
// answers with a notice page.
//
//go:embed all:dist
var dist embed.FS

const (
	csp            = "default-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'"
	immutableCache = "public, max-age=31536000, immutable"
	notBuiltPage   = "<!doctype html><html lang=\"es\"><meta charset=\"utf-8\"><title>Veta</title>" +
		"<h1>Interfaz no compilada</h1><p>Ejecute <code>make web</code> y vuelva a compilar el binario.</p></html>\n"
)

// Handler serves the embedded SPA: files from dist, index.html for any other
// non-API GET (client-side routes), and a JSON 404 for unknown /api/ paths.
func Handler() http.Handler {
	sub, err := fs.Sub(dist, "dist")
	if err != nil { // only if the embed directive changes
		panic(err)
	}
	return newHandler(sub)
}

func newHandler(fsys fs.FS) http.Handler {
	index, _ := fs.ReadFile(fsys, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")

		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "Recurso no encontrado")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			httpx.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Método no permitido")
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if f, err := fsys.Open(name); err == nil {
				st, err := f.Stat()
				_ = f.Close()
				if err == nil && !st.IsDir() {
					if strings.HasPrefix(name, "assets/") {
						h.Set("Cache-Control", immutableCache)
					} else {
						h.Set("Cache-Control", "no-cache")
					}
					http.ServeFileFS(w, r, fsys, name)
					return
				}
			}
			// Hashed assets never fall back: a stale reference must fail loudly.
			if strings.HasPrefix(name, "assets/") {
				http.NotFound(w, r)
				return
			}
		}
		if index == nil {
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(notBuiltPage))
			return
		}
		h.Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	})
}
