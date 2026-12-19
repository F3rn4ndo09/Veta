// Package password implements Argon2id hashing and the password policy.
// It is separate from auth so that users can use it without an import cycle.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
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
	if parts[2] != "v=19" {
		return false, false, errors.New("auth: unsupported argon2 version")
	}
	m, t, p, perr := parseParams(parts[3])
	if perr != nil {
		return false, false, perr
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, false, fmt.Errorf("auth: bad salt: %w", err)
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil {
		return false, false, errors.New("auth: bad hash")
	}
	if len(salt) < 8 || len(salt) > 64 || len(want) < 16 || len(want) > 64 {
		return false, false, errors.New("auth: unsupported parameters")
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

// parseParams strictly parses "m=<n>,t=<n>,p=<n>" and enforces sane bounds so
// a hostile stored hash cannot force huge CPU or memory use.
func parseParams(s string) (m, t uint32, p uint8, err error) {
	bad := errors.New("auth: unsupported parameters")
	fields := strings.Split(s, ",")
	if len(fields) != 3 {
		return 0, 0, 0, bad
	}
	var vals [3]uint64
	for i, key := range []string{"m=", "t=", "p="} {
		v, ok := strings.CutPrefix(fields[i], key)
		if !ok {
			return 0, 0, 0, bad
		}
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil {
			return 0, 0, 0, bad
		}
		vals[i] = n
	}
	if vals[2] < 1 || vals[2] > 16 || vals[1] < 1 || vals[1] > 10 ||
		vals[0] < 8*vals[2] || vals[0] > 1<<20 {
		return 0, 0, 0, bad
	}
	return uint32(vals[0]), uint32(vals[1]), uint8(vals[2]), nil
}
