package ebay

import (
	"bytes"
	"testing"
)

func TestTokenCiphertextIsAuthenticatedAndPurposeBound(t *testing.T) {
	key := bytes.Repeat([]byte{0x5a}, 32)
	plain := []byte("sandbox-refresh-token")
	ciphertext, err := sealToken(key, plain, "refresh:channel-1")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, plain) {
		t.Fatal("token appears in ciphertext")
	}
	opened, err := openToken(key, ciphertext, "refresh:channel-1")
	if err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("round trip failed: %v", err)
	}
	if _, err := openToken(key, ciphertext, "access:channel-1"); err == nil {
		t.Fatal("ciphertext was accepted for a different token purpose")
	}
	ciphertext[len(ciphertext)-1] ^= 1
	if _, err := openToken(key, ciphertext, "refresh:channel-1"); err == nil {
		t.Fatal("tampered token ciphertext was accepted")
	}
}
