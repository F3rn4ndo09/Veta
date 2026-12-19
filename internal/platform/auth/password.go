// Package auth implements password hashing, password policy, sessions and 2FA.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory  = 64 * 1024 // KiB
	argonTime    = 3
	argonThreads = 2
	saltLen      = 16
	keyLen       = 32
	minPwLen     = 12
)

var b64 = base64.RawStdEncoding

// HashPassword returns the PHC-encoded Argon2id hash of pw with a fresh salt.
func HashPassword(pw string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: salt: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword checks pw against an encoded hash in constant time.
// needsRehash is true when the hash was made with weaker parameters than the
// current ones; callers should re-hash after a successful login.
func VerifyPassword(pw, encoded string) (ok bool, needsRehash bool, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, false, errors.New("auth: unsupported hash format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, false, errors.New("auth: unsupported argon2 version")
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 {
		return false, false, errors.New("auth: bad argon2 parameters")
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, false, fmt.Errorf("auth: bad salt: %w", err)
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, false, errors.New("auth: bad hash")
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	needsRehash = m != argonMemory || t != argonTime || p != argonThreads ||
		len(salt) != saltLen || len(want) != keyLen
	return true, needsRehash, nil
}

// ValidatePasswordPolicy requires at least 12 characters, not only digits,
// and not containing the user's email (nor its local part, when ≥ 4 chars).
func ValidatePasswordPolicy(pw, email string) error {
	if utf8.RuneCountInString(pw) < minPwLen {
		return fmt.Errorf("la contraseña debe tener al menos %d caracteres", minPwLen)
	}
	if strings.IndexFunc(pw, func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
		return errors.New("la contraseña no puede ser solo números")
	}
	lpw := strings.ToLower(pw)
	if e := strings.ToLower(strings.TrimSpace(email)); e != "" {
		if strings.Contains(lpw, e) {
			return errors.New("la contraseña no puede contener el correo")
		}
		if local, _, found := strings.Cut(e, "@"); found && len(local) >= 4 && strings.Contains(lpw, local) {
			return errors.New("la contraseña no puede contener el correo")
		}
	}
	return nil
}
