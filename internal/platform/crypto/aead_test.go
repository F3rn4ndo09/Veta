package crypto_test

import (
	"bytes"
	"testing"

	"github.com/f3rn4ndo09/veta/internal/platform/crypto"
)

func TestAEAD_RoundTripAndTamper(t *testing.T) {
	a, err := crypto.NewAEAD(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("JBSWY3DPEHPK3PXP")
	sealed := a.Seal(plain)
	if bytes.Contains(sealed, plain) {
		t.Fatal("sealed data contains plaintext")
	}
	if again := a.Seal(plain); bytes.Equal(sealed, again) {
		t.Error("nonce reused: two seals are identical")
	}
	got, err := a.Open(sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	for i := range sealed {
		bad := bytes.Clone(sealed)
		bad[i] ^= 1
		if _, err := a.Open(bad); err == nil {
			t.Fatalf("tampered byte %d accepted", i)
		}
	}
	if _, err := a.Open([]byte("short")); err == nil {
		t.Error("short input accepted")
	}
}

func TestNewAEAD_RejectsBadKeyLength(t *testing.T) {
	if _, err := crypto.NewAEAD(make([]byte, 16)); err == nil {
		t.Error("16-byte key accepted")
	}
}

func TestAEAD_OpenBoundary(t *testing.T) {
	a, _ := crypto.NewAEAD(bytes.Repeat([]byte{7}, 32))
	empty := a.Seal(nil)
	if got, err := a.Open(empty); err != nil || len(got) != 0 {
		t.Fatalf("empty plaintext round trip = %q, %v", got, err)
	}
	for _, n := range []int{0, 12, len(empty) - 1} {
		if _, err := a.Open(make([]byte, n)); err == nil {
			t.Errorf("length %d accepted", n)
		}
	}
}
