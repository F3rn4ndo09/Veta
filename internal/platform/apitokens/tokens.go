// Package apitokens issues and verifies service credentials: bearer tokens
// for machines (veta-public, future integrations), never for people. A
// token's text is shown once when issued; only its SHA-256 is stored.
package apitokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/apitokens/dbq"
	"github.com/f3rn4ndo09/veta/internal/platform/audit"
	"github.com/f3rn4ndo09/veta/internal/platform/db"
	"github.com/f3rn4ndo09/veta/internal/platform/httpx"
)

// ScopeCatalogRead lets a token read the published catalog snapshot and its
// images. It is the only scope of this phase.
const ScopeCatalogRead = "catalog:read"

var knownScopes = []string{ScopeCatalogRead}

const (
	tokenPrefix = "vt_"
	tokenBytes  = 32
	// tokenLen is "vt_" plus 32 bytes in unpadded base64url.
	tokenLen = len(tokenPrefix) + 43
	maxName  = 100
)

var (
	// ErrInvalidToken is returned for a token that is malformed, unknown or
	// revoked; callers cannot tell which.
	ErrInvalidToken = errors.New("apitokens: invalid token")
	// ErrNotFound is returned when revoking a token that does not exist or is
	// already revoked.
	ErrNotFound = errors.New("apitokens: not found")
)

// ValidationError reports an invalid field of a new token.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return "apitokens: invalid " + e.Field + ": " + e.Message }

// Token is a stored token, without its text.
type Token struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     []string   `json:"scopes"`
	CreatedBy  *uuid.UUID `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// HasScope reports whether the token grants scope.
func (t Token) HasScope(scope string) bool { return slices.Contains(t.Scopes, scope) }

func ts(v pgtype.Timestamptz) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

func toToken(r dbq.ListTokensRow) Token {
	return Token{
		ID: r.ID, Name: r.Name, Prefix: r.Prefix, Scopes: r.Scopes, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt.Time, LastUsedAt: ts(r.LastUsedAt), RevokedAt: ts(r.RevokedAt),
	}
}

// Service stores and checks tokens.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a token service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func hash(plain string) []byte {
	h := sha256.Sum256([]byte(plain))
	return h[:]
}

func normalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, &ValidationError{Field: "scopes", Message: "Elige al menos un permiso"}
	}
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if !slices.Contains(knownScopes, s) {
			return nil, &ValidationError{Field: "scopes", Message: "Permiso desconocido: " + s}
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out, nil
}

// Issue creates a token and returns its text, which is never stored nor
// shown again.
func (s *Service) Issue(ctx context.Context, name string, scopes []string) (string, Token, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxName {
		return "", Token{}, &ValidationError{Field: "name", Message: "El nombre es obligatorio (máximo 100 caracteres)"}
	}
	scopes, err := normalizeScopes(scopes)
	if err != nil {
		return "", Token{}, err
	}
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", Token{}, fmt.Errorf("apitokens: random: %w", err)
	}
	plain := tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)

	var tok Token
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).InsertToken(ctx, dbq.InsertTokenParams{
			Name: name, Prefix: plain[:8], TokenHash: hash(plain), Scopes: scopes,
			CreatedBy: audit.ActorFrom(ctx).UserID,
		})
		if err != nil {
			return fmt.Errorf("apitokens: insert: %w", err)
		}
		tok = toToken(dbq.ListTokensRow(row))
		return audit.Record(ctx, tx, audit.Entry{
			Action: "api_token.issue", Entity: "api_token", EntityID: tok.ID.String(), After: tok,
		})
	})
	if err != nil {
		return "", Token{}, err
	}
	return plain, tok, nil
}

// Revoke disables a token for good.
func (s *Service) Revoke(ctx context.Context, id uuid.UUID) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).RevokeToken(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("apitokens: revoke: %w", err)
		}
		tok := toToken(dbq.ListTokensRow(row))
		return audit.Record(ctx, tx, audit.Entry{
			Action: "api_token.revoke", Entity: "api_token", EntityID: tok.ID.String(), After: tok,
		})
	})
}

// List returns every token, newest first, revoked ones included.
func (s *Service) List(ctx context.Context) ([]Token, error) {
	rows, err := dbq.New(s.pool).ListTokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("apitokens: list: %w", err)
	}
	out := make([]Token, len(rows))
	for i, r := range rows {
		out[i] = toToken(r)
	}
	return out, nil
}

// Verify returns the active token whose text is plain.
func (s *Service) Verify(ctx context.Context, plain string) (Token, error) {
	if len(plain) != tokenLen || !strings.HasPrefix(plain, tokenPrefix) {
		return Token{}, ErrInvalidToken
	}
	if _, err := base64.RawURLEncoding.DecodeString(plain[len(tokenPrefix):]); err != nil {
		return Token{}, ErrInvalidToken
	}
	want := hash(plain)
	row, err := dbq.New(s.pool).TokenByHash(ctx, want)
	if errors.Is(err, pgx.ErrNoRows) {
		return Token{}, ErrInvalidToken
	}
	if err != nil {
		return Token{}, fmt.Errorf("apitokens: lookup: %w", err)
	}
	if subtle.ConstantTimeCompare(row.TokenHash, want) != 1 || row.RevokedAt.Valid {
		return Token{}, ErrInvalidToken
	}
	return Token{
		ID: row.ID, Name: row.Name, Prefix: row.Prefix, Scopes: row.Scopes, CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt.Time, LastUsedAt: ts(row.LastUsedAt),
	}, nil
}

// touch records the token's use, at most once a minute (the query skips
// the write otherwise).
func (s *Service) touch(ctx context.Context, id uuid.UUID) error {
	return dbq.New(s.pool).TouchToken(ctx, id)
}

type ctxKey struct{}

// FromContext returns the token that authenticated the request.
func FromContext(ctx context.Context) (Token, bool) {
	t, ok := ctx.Value(ctxKey{}).(Token)
	return t, ok
}

// Middleware lets a request through only with "Authorization: Bearer
// vt_…" naming an active token that grants scope: 401 without a valid
// token, 403 without the scope.
func Middleware(svc *Service, scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			plain, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || plain == "" {
				unauthorized(w)
				return
			}
			tok, err := svc.Verify(r.Context(), strings.TrimSpace(plain))
			if errors.Is(err, ErrInvalidToken) {
				unauthorized(w)
				return
			}
			if err != nil {
				slog.ErrorContext(r.Context(), "api token verify failed", "err", err)
				httpx.WriteError(w, http.StatusInternalServerError, "internal", "Error interno")
				return
			}
			if !tok.HasScope(scope) {
				httpx.WriteError(w, http.StatusForbidden, "forbidden", "El token no tiene permiso para esta operación")
				return
			}
			if err := svc.touch(r.Context(), tok.ID); err != nil {
				slog.WarnContext(r.Context(), "api token touch failed", "err", err, "token", tok.Prefix)
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, tok)))
		})
	}
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="veta"`)
	httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "Token inválido o revocado")
}
