package ebay

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
)

var errTokenCiphertext = errors.New("eBay token ciphertext is invalid")

// sealToken uses AES-256-GCM from the Go standard library. The version prefix permits
// controlled future key rotation; associated data binds a ciphertext to its token purpose.
func sealToken(key, plaintext []byte, purpose string) ([]byte, error) {
	if len(key) != 32 || len(plaintext) == 0 || purpose == "" {
		return nil, errTokenCiphertext
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := aead.Seal(nil, nonce, plaintext, []byte("octoflow:ebay:v1:"+purpose))
	encoded := make([]byte, 1+len(nonce)+len(sealed))
	encoded[0] = 1
	copy(encoded[1:], nonce)
	copy(encoded[1+len(nonce):], sealed)
	return encoded, nil
}

func openToken(key, ciphertext []byte, purpose string) ([]byte, error) {
	if len(key) != 32 || len(ciphertext) < 1 || ciphertext[0] != 1 || purpose == "" {
		return nil, errTokenCiphertext
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < 1+aead.NonceSize()+aead.Overhead() {
		return nil, errTokenCiphertext
	}
	nonce := ciphertext[1 : 1+aead.NonceSize()]
	plain, err := aead.Open(nil, nonce, ciphertext[1+aead.NonceSize():], []byte("octoflow:ebay:v1:"+purpose))
	if err != nil {
		return nil, errTokenCiphertext
	}
	return plain, nil
}

func validEncryptionKey(value string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(decoded) == 32
}
