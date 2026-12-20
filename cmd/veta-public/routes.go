package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/storefront/pubapi"
)

type route struct {
	method, path string
	handle       func(*app, http.ResponseWriter, *http.Request)
}

// publicRoutes is every route veta-public serves; TestRoutes_MatchOpenAPI
// keeps it equal to api/public/openapi.json. GET routes also answer HEAD;
// any other method gets 405 from the mux.
var publicRoutes = []route{
	{"GET", "/v1/categories", (*app).categories},
	{"GET", "/v1/products", (*app).products},
	{"GET", "/v1/products/{slug}", (*app).product},
	{"GET", "/v1/images/{sha256}", (*app).image},
	{"GET", "/healthz", (*app).health},
}

var (
	slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	shaRe  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const (
	defaultLimit = 24
	maxLimit     = 100
	maxOffset    = 1_000_000
	maxQuery     = 100
)

// handler is the full chain: headers, per-IP rate limit, CORS, routes.
func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range publicRoutes {
		mux.HandleFunc(rt.method+" "+rt.path, func(w http.ResponseWriter, r *http.Request) { rt.handle(a, w, r) })
	}
	limiter := httpx.NewRateLimiter(a.cfg.RatePerMin, a.cfg.RatePerMin, 50_000, a.cfg.TrustedProxies, a.cfg.Now)
	all := func(*http.Request) bool { return true }
	return securityHeaders(limiter.Limit(all)(a.cors(mux)))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// cors answers only the listed origins; others get no CORS headers, so
// browsers on foreign sites cannot read the responses.
func (a *app) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		w.Header().Add("Vary", "Origin")
		allowed := origin != "" && slices.Contains(a.cfg.AllowedOrigins, origin)
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Expose-Headers", "ETag")
		}
		if r.Method == http.MethodOptions {
			if allowed {
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD")
				w.Header().Set("Access-Control-Allow-Headers", "If-None-Match")
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// snapshot returns the current catalog, or answers 503 when there is none.
func (a *app) snapshot(w http.ResponseWriter) (*catalogState, bool) {
	st, _ := a.current()
	if st == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "catalog_unavailable", "El catálogo no está disponible todavía")
		return nil, false
	}
	return st, true
}

// writeCached writes v with an ETag derived from the snapshot's and the
// request's path and query, answering If-None-Match with 304.
func writeCached(w http.ResponseWriter, r *http.Request, st *catalogState, v any) {
	sum := sha256.Sum256([]byte(st.etag + "\x00" + r.URL.Path + "?" + r.URL.Query().Encode()))
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=60")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (a *app) categories(w http.ResponseWriter, r *http.Request) {
	st, ok := a.snapshot(w)
	if !ok {
		return
	}
	items := st.snap.Categories
	if items == nil {
		items = []pubapi.PubCategory{}
	}
	writeCached(w, r, st, map[string]any{"items": items})
}

var fold = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// normalize lowercases s and removes accents, for searching.
func normalize(s string) string {
	out, _, err := transform.String(fold, strings.ToLower(s))
	if err != nil {
		return strings.ToLower(s)
	}
	return out
}

func intParam(r *http.Request, name string, def, lo, hi int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return 0, false
	}
	return n, true
}

func (a *app) products(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, ok := intParam(r, "limit", defaultLimit, 1, maxLimit)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "limit", "limit debe estar entre 1 y 100")
		return
	}
	offset, ok := intParam(r, "offset", 0, 0, maxOffset)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "offset", "offset inválido")
		return
	}
	text, space, category := strings.TrimSpace(q.Get("q")), strings.TrimSpace(q.Get("space")), strings.TrimSpace(q.Get("category"))
	if utf8.RuneCountInString(text) > maxQuery || utf8.RuneCountInString(space) > maxQuery || len(category) > 10 {
		httpx.WriteError(w, http.StatusBadRequest, "q", "Consulta demasiado larga")
		return
	}
	st, ok := a.snapshot(w)
	if !ok {
		return
	}
	needle := normalize(text)
	matches := make([]pubapi.PubProduct, 0, len(st.snap.Products))
	for _, p := range st.snap.Products {
		if category != "" && p.CategoryCode != category {
			continue
		}
		if space != "" && !slices.Contains(p.Spaces, space) {
			continue
		}
		if needle != "" && !matchesText(p, needle) {
			continue
		}
		matches = append(matches, p)
	}
	slices.SortStableFunc(matches, func(x, y pubapi.PubProduct) int { return strings.Compare(x.Slug, y.Slug) })
	page := []pubapi.PubProduct{}
	if offset < len(matches) {
		page = matches[offset:min(offset+limit, len(matches))]
	}
	writeCached(w, r, st, map[string]any{"items": page, "total": len(matches), "limit": limit, "offset": offset})
}

func matchesText(p pubapi.PubProduct, needle string) bool {
	if strings.Contains(normalize(p.Name), needle) {
		return true
	}
	for _, v := range p.Variants {
		if strings.Contains(normalize(v.SKU), needle) {
			return true
		}
	}
	return false
}

func (a *app) product(w http.ResponseWriter, r *http.Request) {
	st, ok := a.snapshot(w)
	if !ok {
		return
	}
	p, found := st.bySlug[r.PathValue("slug")]
	if !found {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Producto no encontrado")
		return
	}
	writeCached(w, r, st, p)
}

// image serves only hashes of the current snapshot: anything else is 404
// without asking the ERP.
func (a *app) image(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha256")
	st, _ := a.current()
	if !shaRe.MatchString(sha) || st == nil || !st.images[sha] {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Imagen no encontrada")
		return
	}
	f, err := a.images.open(r.Context(), sha)
	switch {
	case errors.Is(err, errImageNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "Imagen no encontrada")
		return
	case err != nil:
		slog.WarnContext(r.Context(), "image fetch failed", "err", err, "sha256", sha)
		httpx.WriteError(w, http.StatusBadGateway, "upstream", "No se pudo obtener la imagen")
		return
	}
	defer f.Close()
	ct, err := imageType(f)
	if err != nil {
		slog.ErrorContext(r.Context(), "cached image rejected", "err", err, "sha256", sha)
		httpx.WriteError(w, http.StatusBadGateway, "upstream", "No se pudo obtener la imagen")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("ETag", `"`+sha+`"`)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (a *app) health(w http.ResponseWriter, _ *http.Request) {
	st, last := a.current()
	stale := st == nil || a.cfg.Now().Sub(last) > staleAfter
	body := map[string]any{"status": "ok", "has_snapshot": st != nil, "stale": stale, "last_sync_at": nil, "products": 0}
	if stale {
		body["status"] = "degraded"
	}
	if st != nil {
		body["products"] = len(st.snap.Products)
		body["last_sync_at"] = last.UTC()
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, body)
}
