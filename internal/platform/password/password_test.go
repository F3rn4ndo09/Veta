package password_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/f3rn4ndo09/veta/internal/platform/password"
)

func TestHashPassword_VerifyAndRehash(t *testing.T) {
	h, err := password.HashPassword("Muebles-Barranquilla-76")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("hash = %s", h)
	}
	ok, rehash, err := password.VerifyPassword("Muebles-Barranquilla-76", h)
	if err != nil || !ok || rehash {
		t.Fatalf("correct pw: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
	ok, _, err = password.VerifyPassword("otra-contraseña-1", h)
	if err != nil || ok {
		t.Fatalf("wrong pw: ok=%v err=%v", ok, err)
	}
	h2, _ := password.HashPassword("Muebles-Barranquilla-76")
	if h == h2 {
		t.Error("salt not random")
	}

	enc := base64.RawStdEncoding
	salt := []byte("0123456789abcdef")
	key := argon2.IDKey([]byte("viejo-hash-12345"), salt, 2, 19456, 1, 32)
	old := fmt.Sprintf("$argon2id$v=19$m=19456,t=2,p=1$%s$%s", enc.EncodeToString(salt), enc.EncodeToString(key))
	ok, rehash, err = password.VerifyPassword("viejo-hash-12345", old)
	if err != nil || !ok || !rehash {
		t.Fatalf("old params: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
}

func TestVerifyPassword_MalformedHash(t *testing.T) {
	salt := "MDEyMzQ1Njc4OWFiY2RlZg" // 16 bytes
	key := base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	mk := func(v, params, s, k string) string { return "$argon2id$" + v + "$" + params + "$" + s + "$" + k }
	cases := map[string]string{
		"empty":            "",
		"plain":            "plain",
		"other algo":       "$bcrypt$x$y$z$w",
		"bad b64":          "$argon2id$v=19$m=1,t=1,p=1$!!$!!",
		"huge m":           mk("v=19", "m=4294967295,t=3,p=2", salt, key),
		"huge t":           mk("v=19", "m=65536,t=4000000,p=2", salt, key),
		"huge p":           mk("v=19", "m=65536,t=3,p=255", salt, key),
		"zero p":           mk("v=19", "m=65536,t=3,p=0", salt, key),
		"m below 8p":       mk("v=19", "m=8,t=3,p=2", salt, key),
		"trailing params":  mk("v=19", "m=65536,t=3,p=2xyz", salt, key),
		"trailing version": mk("v=19abc", "m=65536,t=3,p=2", salt, key),
		"old version":      mk("v=16", "m=65536,t=3,p=2", salt, key),
		"empty salt":       mk("v=19", "m=65536,t=3,p=2", "", key),
		"oversized key":    mk("v=19", "m=65536,t=3,p=2", salt, base64.RawStdEncoding.EncodeToString(make([]byte, 65))),
		"tiny key":         mk("v=19", "m=65536,t=3,p=2", salt, base64.RawStdEncoding.EncodeToString(make([]byte, 8))),
	}
	for name, h := range cases {
		start := time.Now()
		ok, _, err := password.VerifyPassword("x", h)
		if ok || err == nil {
			t.Errorf("%s: ok=%v err=%v", name, ok, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s: took %v", name, d)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	email := "ana.torres@supellex.co"
	bad := []string{"corta", "123456789012", "xx-ana.torres@supellex.co-xx", "ANA.TORRES-2026-ok"}
	for _, pw := range bad {
		if err := password.ValidatePasswordPolicy(pw, email); err == nil {
			t.Errorf("%q accepted", pw)
		}
	}
	if err := password.ValidatePasswordPolicy("Muebles-Barranquilla-76", email); err != nil {
		t.Errorf("good password rejected: %v", err)
	}
}
