package auth_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"

	"github.com/f3rn4ndo09/veta/internal/platform/auth"
)

func TestHashPassword_VerifyAndRehash(t *testing.T) {
	h, err := auth.HashPassword("Muebles-Barranquilla-76")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("hash = %s", h)
	}
	ok, rehash, err := auth.VerifyPassword("Muebles-Barranquilla-76", h)
	if err != nil || !ok || rehash {
		t.Fatalf("correct pw: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
	ok, _, err = auth.VerifyPassword("otra-contraseña-1", h)
	if err != nil || ok {
		t.Fatalf("wrong pw: ok=%v err=%v", ok, err)
	}
	h2, _ := auth.HashPassword("Muebles-Barranquilla-76")
	if h == h2 {
		t.Error("salt not random")
	}

	enc := base64.RawStdEncoding
	salt := []byte("0123456789abcdef")
	key := argon2.IDKey([]byte("viejo-hash-12345"), salt, 2, 19456, 1, 32)
	old := fmt.Sprintf("$argon2id$v=19$m=19456,t=2,p=1$%s$%s", enc.EncodeToString(salt), enc.EncodeToString(key))
	ok, rehash, err = auth.VerifyPassword("viejo-hash-12345", old)
	if err != nil || !ok || !rehash {
		t.Fatalf("old params: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
}

func TestVerifyPassword_MalformedHash(t *testing.T) {
	for _, h := range []string{"", "plain", "$bcrypt$x$y$z$w", "$argon2id$v=19$m=1,t=1,p=1$!!$!!"} {
		if ok, _, err := auth.VerifyPassword("x", h); ok || err == nil {
			t.Errorf("%q: ok=%v err=%v", h, ok, err)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	email := "ana.torres@supellex.co"
	bad := []string{"corta", "123456789012", "xx-ana.torres@supellex.co-xx", "ANA.TORRES-2026-ok"}
	for _, pw := range bad {
		if err := auth.ValidatePasswordPolicy(pw, email); err == nil {
			t.Errorf("%q accepted", pw)
		}
	}
	if err := auth.ValidatePasswordPolicy("Muebles-Barranquilla-76", email); err != nil {
		t.Errorf("good password rejected: %v", err)
	}
}
