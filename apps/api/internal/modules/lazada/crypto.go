package lazada

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
)

var errCiphertext = errors.New("invalid Lazada token ciphertext")

func seal(key []byte, purpose string, plain string) ([]byte, error) {
	if len(key) != 32 || purpose == "" || plain == "" {
		return nil, errCiphertext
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
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	result := append([]byte{1}, nonce...)
	return aead.Seal(result, nonce, []byte(plain), []byte("octoflow:lazada:v1:"+purpose)), nil
}
func open(key []byte, purpose string, ciphertext []byte) (string, error) {
	if len(key) != 32 || purpose == "" || len(ciphertext) < 1 || ciphertext[0] != 1 {
		return "", errCiphertext
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(ciphertext) < 1+aead.NonceSize()+aead.Overhead() {
		return "", errCiphertext
	}
	nonce := ciphertext[1 : 1+aead.NonceSize()]
	plain, err := aead.Open(nil, nonce, ciphertext[1+aead.NonceSize():], []byte("octoflow:lazada:v1:"+purpose))
	if err != nil {
		return "", errCiphertext
	}
	return string(plain), nil
}
