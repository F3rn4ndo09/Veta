package auth

import (
	"context"

	"github.com/google/uuid"
)

// SetVerifier replaces the password verifier (tests only).
func (a *Authenticator) SetVerifier(f func(pw, encoded string) (bool, bool, error)) { a.verify = f }

// SecretForTest returns the decrypted TOTP secret (tests only).
func SecretForTest(ctx context.Context, m *MFA, id uuid.UUID) (string, error) {
	u, err := m.users.Get(ctx, id)
	if err != nil {
		return "", err
	}
	b, err := m.aead.Open(u.TOTPSecret)
	return string(b), err
}

// SetAfterLookupHook runs f right after Verify has looked up the session and
// before its transaction starts (tests only).
func SetAfterLookupHook(m *MFA, f func()) { m.afterLookup = f }
