// Package crypto encrypts small secrets (TOTP seeds) at rest with AES-256-GCM.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

// AEAD seals and opens secrets with AES-256-GCM.
type AEAD struct{ gcm cipher.AEAD }

// NewAEAD builds an AEAD from a 32-byte key.
func NewAEAD(key []byte) (*AEAD, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("crypto: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: gcm: %w", err)
	}
	return &AEAD{gcm: gcm}, nil
}

// Seal encrypts plain; the random nonce is prepended to the output.
func (a *AEAD) Seal(plain []byte) []byte {
	nonce := make([]byte, a.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic("crypto: system randomness unavailable: " + err.Error())
	}
	return a.gcm.Seal(nonce, nonce, plain, nil)
}

// Open decrypts the output of Seal and fails if it was altered.
func (a *AEAD) Open(sealed []byte) ([]byte, error) {
	n := a.gcm.NonceSize()
	if len(sealed) < n+a.gcm.Overhead() {
		return nil, errors.New("crypto: sealed data too short")
	}
	plain, err := a.gcm.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return nil, errors.New("crypto: authentication failed")
	}
	return plain, nil
}
