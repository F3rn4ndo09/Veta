package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/f3rn4ndo09/veta/internal/platform/auth/dbq"
)

// Clock returns the current time; injected so tests control expiry.
type Clock func() time.Time

// ErrSessionInvalid is returned for an unknown, expired or revoked session.
var ErrSessionInvalid = errors.New("auth: invalid session")

// Session is a server-side login session.
type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	MFAPending bool
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// Sessions manages server-side sessions. Only the sha256 of each token is
// stored, so a database leak does not yield usable cookies.
type Sessions struct {
	pool     *pgxpool.Pool
	idle     time.Duration
	absolute time.Duration
	now      Clock
}

// NewSessions returns a Sessions with the given idle and absolute lifetimes.
// A nil clock means time.Now.
func NewSessions(pool *pgxpool.Pool, idle, absolute time.Duration, clock Clock) *Sessions {
	if clock == nil {
		clock = time.Now
	}
	return &Sessions{pool: pool, idle: idle, absolute: absolute, now: clock}
}

// Lifetime is the absolute session lifetime (used for the cookie's Max-Age).
func (s *Sessions) Lifetime() time.Duration { return s.absolute }

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Create starts a session for userID and returns its opaque token.
func (s *Sessions) Create(ctx context.Context, userID uuid.UUID, ip, ua string, mfaPending bool) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	token, err := s.create(ctx, dbq.New(tx), userID, ip, ua, mfaPending)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("auth: commit: %w", err)
	}
	return token, nil
}

func (s *Sessions) create(ctx context.Context, q *dbq.Queries, userID uuid.UUID, ip, ua string, mfaPending bool) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth: token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	var addr *netip.Addr
	if a, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil {
		a = a.Unmap()
		addr = &a
	}
	_, err := q.InsertSession(ctx, dbq.InsertSessionParams{
		TokenHash:  hashToken(token),
		UserID:     userID,
		MfaPending: mfaPending,
		CreatedAt:  pgtype.Timestamptz{Time: now, Valid: true},
		ExpiresAt:  pgtype.Timestamptz{Time: now.Add(s.absolute), Valid: true},
		Ip:         addr,
		UserAgent:  truncate(ua, 512),
	})
	if err != nil {
		return "", fmt.Errorf("auth: insert session: %w", err)
	}
	return token, nil
}

// Lookup returns the session for token, renewing last_seen. A session past
// its idle or absolute limit is deleted and reported as ErrSessionInvalid.
func (s *Sessions) Lookup(ctx context.Context, token string) (Session, error) {
	q := dbq.New(s.pool)
	row, err := q.GetSessionByHash(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrSessionInvalid
	}
	if err != nil {
		return Session{}, fmt.Errorf("auth: lookup session: %w", err)
	}
	now := s.now()
	if !now.Before(row.ExpiresAt.Time) || !now.Before(row.LastSeenAt.Time.Add(s.idle)) {
		if err := q.DeleteSessionByID(ctx, row.ID); err != nil {
			return Session{}, fmt.Errorf("auth: delete expired session: %w", err)
		}
		return Session{}, ErrSessionInvalid
	}
	if err := q.TouchSession(ctx, dbq.TouchSessionParams{ID: row.ID, LastSeenAt: pgtype.Timestamptz{Time: now, Valid: true}}); err != nil {
		return Session{}, fmt.Errorf("auth: touch session: %w", err)
	}
	return Session{
		ID: row.ID, UserID: row.UserID, MFAPending: row.MfaPending,
		CreatedAt: row.CreatedAt.Time, LastSeenAt: now, ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

// Revoke deletes the session for token; an unknown token is not an error.
func (s *Sessions) Revoke(ctx context.Context, token string) error {
	_, err := s.revoke(ctx, dbq.New(s.pool), token)
	return err
}

func (s *Sessions) revoke(ctx context.Context, q *dbq.Queries, token string) (uuid.UUID, error) {
	uid, err := q.DeleteSessionByHash(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("auth: revoke session: %w", err)
	}
	return uid, nil
}

// RevokeAllForUser deletes every session of userID.
func (s *Sessions) RevokeAllForUser(ctx context.Context, userID uuid.UUID) error {
	if err := dbq.New(s.pool).DeleteSessionsForUser(ctx, userID); err != nil {
		return fmt.Errorf("auth: revoke sessions: %w", err)
	}
	return nil
}

// ErrSessionNotFound is returned when revoking a session that is not the user's.
var ErrSessionNotFound = errors.New("auth: session not found")

// SessionInfo describes an open session for its owner.
type SessionInfo struct {
	ID         uuid.UUID `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
}

// ListForUser returns the user's signed-in sessions (not those still
// waiting for the second factor), most recently used first.
func (s *Sessions) ListForUser(ctx context.Context, userID uuid.UUID) ([]SessionInfo, error) {
	rows, err := dbq.New(s.pool).ListSessionsForUser(ctx, dbq.ListSessionsForUserParams{
		UserID: userID, ExpiresAt: pgtype.Timestamptz{Time: s.now(), Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("auth: list sessions: %w", err)
	}
	out := make([]SessionInfo, 0, len(rows))
	for _, r := range rows {
		if !s.now().Before(r.LastSeenAt.Time.Add(s.idle)) {
			continue // idle-expired; deleted on its next lookup
		}
		info := SessionInfo{ID: r.ID, CreatedAt: r.CreatedAt.Time, LastSeenAt: r.LastSeenAt.Time, ExpiresAt: r.ExpiresAt.Time, UserAgent: r.UserAgent}
		if r.Ip != nil {
			info.IP = r.Ip.String()
		}
		out = append(out, info)
	}
	return out, nil
}

// RevokeByID deletes one of the user's sessions.
func (s *Sessions) RevokeByID(ctx context.Context, userID, id uuid.UUID) error {
	n, err := dbq.New(s.pool).DeleteUserSession(ctx, dbq.DeleteUserSessionParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("auth: revoke session: %w", err)
	}
	if n == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// RevokeOthers deletes every session of the user except keep.
func (s *Sessions) RevokeOthers(ctx context.Context, userID, keep uuid.UUID) (int, error) {
	n, err := dbq.New(s.pool).DeleteOtherSessionsCount(ctx, dbq.DeleteOtherSessionsCountParams{UserID: userID, ID: keep})
	if err != nil {
		return 0, fmt.Errorf("auth: revoke other sessions: %w", err)
	}
	return int(n), nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
