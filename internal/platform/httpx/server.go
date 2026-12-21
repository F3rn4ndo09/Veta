package httpx

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/f3rn4ndo09/veta/internal/platform/config"
)

// NewServer builds an http.Server whose mux is populated by routes and
// wrapped with request-ID, logging and panic recovery.
func NewServer(cfg config.Config, logger *slog.Logger, routes func(mux *http.ServeMux), opts ...Option) *http.Server {
	var o serverOpts
	for _, opt := range opts {
		opt(&o)
	}
	mux := http.NewServeMux()
	routes(mux)
	return &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           RequestID(accessLog(logger, cfg.TrustedProxies, o.observer)(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
