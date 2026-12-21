package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/catalog"
	"github.com/f3rn4ndo09/veta/internal/core/bodegas"
	"github.com/f3rn4ndo09/veta/internal/core/sedes"
	"github.com/f3rn4ndo09/veta/internal/core/terceros"
	"github.com/f3rn4ndo09/veta/internal/helpdesk"
	"github.com/f3rn4ndo09/veta/internal/inventory"
	"github.com/f3rn4ndo09/veta/internal/platform/account"
	"github.com/f3rn4ndo09/veta/internal/platform/apitokens"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/auth"
	"github.com/f3rn4ndo09/veta/internal/platform/backups"
	"github.com/f3rn4ndo09/veta/internal/platform/config"
	"github.com/f3rn4ndo09/veta/internal/platform/crypto"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/files"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
	"github.com/f3rn4ndo09/veta/internal/platform/modules"
	"github.com/f3rn4ndo09/veta/internal/platform/notify"
	"github.com/f3rn4ndo09/veta/internal/platform/rbac"
	"github.com/f3rn4ndo09/veta/internal/platform/settings"
	"github.com/f3rn4ndo09/veta/internal/platform/telemetry"
	"github.com/f3rn4ndo09/veta/internal/platform/users"
	"github.com/f3rn4ndo09/veta/internal/storefront"
	"github.com/f3rn4ndo09/veta/internal/web"
)

const shutdownGrace = 15 * time.Second

// buildMux wires every route of the application. Each task registers its
// own routes here; the SPA handler is mounted last, at "/".
func buildMux(cfg config.Config, pool *pgxpool.Pool) http.Handler {
	h, _ := buildApp(cfg, pool)
	return h
}

// buildApp returns the API handler and the telemetry recorder it reports
// browser errors to; runServe also installs the recorder as the server's
// observer and runs its writer.
func buildApp(cfg config.Config, pool *pgxpool.Pool) (http.Handler, *telemetry.Recorder) {
	mux := http.NewServeMux()
	recorder := telemetry.NewRecorder(pool, telemetryBuffer)
	us := users.NewService(pool)
	sessions := auth.NewSessions(pool, cfg.SessionIdleTimeout, cfg.SessionAbsoluteTimeout, nil)
	authn := auth.NewAuthenticator(pool, us, sessions, nil)
	authz := rbac.NewAuthorizer(pool)
	ah := auth.NewHandler(authn, sessions, us, auth.HandlerConfig{BaseURL: cfg.BaseURL, TrustedProxies: cfg.TrustedProxies, Access: authz, RequiresMFA: authz.RequiresMFA})
	ah.Register(mux)
	// Chain of every protected non-auth route: authentication, then the MFA
	// enrolment gate (any role of the user requiring 2FA), then the permission.
	// Future modules protect their routes through the same guard.
	guard := authz.Guard(ah.Middleware(), auth.MFAEnrollmentGate(authz.RequiresMFA))

	var mfa users.MFADisabler
	var mfaSvc *auth.MFA
	// config.Load guarantees a 32-byte key; without one (bare test configs) the
	// MFA routes are simply not mounted.
	if aead, err := crypto.NewAEAD(cfg.EncryptionKey); err == nil {
		m := auth.NewMFA(pool, us, sessions, aead, nil)
		auth.NewMFAHandler(m, ah.Middleware()).Register(mux)
		mfa, mfaSvc = m, m
	}
	users.NewHandler(users.HandlerDeps{
		Service: us, Sessions: sessions, MFA: mfa,
		Caller: func(r *http.Request) (uuid.UUID, bool) {
			u, ok := auth.CurrentUser(r.Context())
			return u.ID, ok
		},
		Can: func(r *http.Request, perm string) (bool, error) {
			u, ok := auth.CurrentUser(r.Context())
			if !ok {
				return false, nil
			}
			return authz.Can(r.Context(), u.ID, rbac.Permission(perm), nil)
		},
	}).Register(mux, guard)
	rbac.NewHandler(rbac.NewService(pool)).Register(mux, guard)
	sedes.NewHandler(sedes.NewService(pool)).Register(mux, guard)
	terceros.NewHandler(terceros.NewService(pool)).Register(mux, guard)
	// inventory.Checker blocks deactivating a bodega with stock and changing
	// the item type of a product with movements.
	bodegaSvc := bodegas.NewService(pool).WithStockChecker(inventory.Checker{})
	bodegas.NewHandler(bodegaSvc).Register(mux, guard)
	fileStore := files.NewStore(pool, cfg.FilesDir)
	files.NewHandler(fileStore).Register(mux, guard)
	// canIn answers permission checks made inside handlers: in one sede, or
	// in any sede when sede is nil (e.g. publishing a product).
	canIn := func(r *http.Request, perm string, sede *uuid.UUID) (bool, error) {
		u, ok := auth.CurrentUser(r.Context())
		if !ok {
			return false, nil
		}
		return authz.Can(r.Context(), u.ID, rbac.Permission(perm), sede)
	}
	can := func(r *http.Request, perm string) (bool, error) { return canIn(r, perm, nil) }
	inventorySvc := inventory.NewService(pool)
	catalogSvc := catalog.NewService(pool).WithMovementChecker(inventory.Checker{})
	catalog.NewHandler(catalog.HandlerDeps{Service: catalogSvc, Can: can, Costs: inventorySvc.AvgCosts}).Register(mux, guard)
	inventory.NewHandler(inventory.HandlerDeps{Service: inventorySvc, Can: canIn}).Register(mux, guard)
	// Service tokens: administered by people with sistema.integraciones.*,
	// used by veta-public on the internal, session-less, read-only routes.
	tokenSvc := apitokens.NewService(pool)
	apitokens.NewHandler(tokenSvc).Register(mux, guard)
	storefront.NewHandler(storefront.NewService(pool), fileStore).Register(mux, apitokens.Middleware(tokenSvc, apitokens.ScopeCatalogRead))
	mux.Handle("GET /api/v1/audit", guard(string(rbac.AuditoriaVer))(audit.Handler(pool)))
	caller := func(r *http.Request) (uuid.UUID, bool) {
		u, ok := auth.CurrentUser(r.Context())
		return u.ID, ok
	}
	telemetry.NewHandler(recorder, caller).Register(mux, guard)
	backups.NewHandler(backups.NewService(pool)).Register(mux, guard)

	// v0.4.0: settings, switchable modules, notifications, help desk, account.
	settingsSvc := settings.NewService(pool)
	settings.NewHandler(settingsSvc).Register(mux, guard)
	modulesSvc := modules.NewService(pool)
	modules.NewHandler(modulesSvc).Register(mux, guard)
	notify.NewHandler(notify.NewService(pool), caller).Register(mux, guard)
	helpdesk.NewHandler(helpdesk.HandlerDeps{
		Service: helpdesk.NewService(pool, settingsSvc), Files: fileStore, Caller: caller, Can: can,
	}).Register(mux, guard)
	account.NewHandler(account.Deps{
		Pool: pool, Users: us, Sessions: sessions, MFA: mfaSvc, RequiresMFA: authz.RequiresMFA,
		Caller: func(r *http.Request) (uuid.UUID, uuid.UUID, bool) {
			u, ok := auth.CurrentUser(r.Context())
			sess, okS := auth.CurrentSession(r.Context())
			return u.ID, sess.ID, ok && okS
		},
	}).Register(mux, guard)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	// The SPA catches every path no route above claims; unknown /api/ paths
	// get a JSON 404 from it, never index.html.
	mux.Handle("/", web.Handler())
	// Per-IP limiter on the credential-guessing routes, the origin check for
	// every state-changing route, and no-sniff/no-store on every API response.
	limiter := httpx.NewRateLimiter(orDefault(cfg.LoginRatePerMin, 10), orDefault(cfg.LoginRateBurst, 10), maxLimitedIPs, cfg.TrustedProxies, nil)
	limiter.OnReject = auditRateLimited(pool)
	return httpx.APIHeaders(auth.CSRFGuard(cfg.BaseURL)(limiter.Limit(auth.RateLimited)(modules.Gate(modulesSvc)(httpx.RecordPattern(mux))))), recorder
}

// telemetryBuffer is the number of queued errors before new ones are dropped.
const telemetryBuffer = 256

// telemetryRetention is how long route performance is kept.
const telemetryRetention = 30 * 24 * time.Hour

// backgroundJobs are the periodic tasks of the worker.
func backgroundJobs(pool *pgxpool.Pool, recorder *telemetry.Recorder) []job {
	desk := helpdesk.NewService(pool, settings.NewService(pool))
	notices := notify.NewService(pool)
	return []job{
		{name: "helpdesk.overdue", every: time.Minute, run: func(ctx context.Context) error {
			_, err := desk.MarkOverdue(ctx)
			return err
		}},
		{name: "helpdesk.autoclose", every: time.Hour, run: func(ctx context.Context) error {
			_, err := desk.AutoClose(ctx, helpdesk.ReopenWindow)
			return err
		}},
		{name: "notifications.purge", every: 24 * time.Hour, run: func(ctx context.Context) error {
			_, err := notices.Purge(ctx, time.Now().Add(-90*24*time.Hour))
			return err
		}},
		{name: "telemetry.purge", every: 24 * time.Hour, run: func(ctx context.Context) error {
			return recorder.Purge(ctx, time.Now().Add(-telemetryRetention))
		}},
	}
}

// maxLimitedIPs bounds the limiter's memory (a few hundred bytes per IP).
const maxLimitedIPs = 10_000

func orDefault(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// auditRateLimited records the first rejection of each throttling episode of
// an IP (the limiter reports no more), so a flood cannot fill the audit log.
func auditRateLimited(pool *pgxpool.Pool) func(r *http.Request, ip string) {
	return func(r *http.Request, ip string) {
		ctx := audit.WithActor(context.WithoutCancel(r.Context()), audit.Actor{
			IP: ip, UserAgent: truncateUA(r.UserAgent()), RequestID: httpx.RequestIDFrom(r.Context()),
		})
		err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
			return audit.Record(ctx, tx, audit.Entry{
				Action: "auth.rate_limited", Entity: "ip", EntityID: ip, After: map[string]any{"path": r.URL.Path},
			})
		})
		if err != nil {
			slog.Error("audit rate limit failed", "err", err, "ip", ip)
		}
	}
}

func truncateUA(s string) string {
	if len(s) <= 512 {
		return s
	}
	return strings.ToValidUTF8(s[:512], "")
}

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database error:", err)
		return 1
	}
	defer pool.Close()

	api, recorder := buildApp(cfg, pool)
	srv := httpx.NewServer(cfg, logger, func(mux *http.ServeMux) {
		mux.Handle("/", api)
	}, httpx.WithObserver(recorder))

	go recorder.Run(ctx)
	// Performance lives in this process's memory, so every process flushes
	// its own (not a worker job, which only the lock holder runs).
	go flushTelemetry(ctx, recorder, time.Minute)
	go runWorker(ctx, pool, backgroundJobs(pool, recorder), time.Minute, recorder.Report)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.ListenAddr, "env", cfg.Env, "version", version)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			return 1
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			logger.Error("shutdown failed", "err", err)
			return 1
		}
	}
	return 0
}

// flushTelemetry writes the recorder's aggregates every interval and once
// more on shutdown.
func flushTelemetry(ctx context.Context, recorder *telemetry.Recorder, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			if err := recorder.Flush(fctx); err != nil {
				slog.Error("telemetry: final flush failed", "err", err)
			}
			cancel()
			return
		case <-t.C:
			if err := recorder.Flush(ctx); err != nil && ctx.Err() == nil {
				slog.Error("telemetry: flush failed", "err", err)
			}
		}
	}
}
