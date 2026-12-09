package tiki

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
)

// The AAD binds ciphertext to tenant, seller, channel and application fingerprint.
func seal(key []byte, aad, plain string) ([]byte, error) {
	if len(key) != 32 || aad == "" || plain == "" {
		return nil, ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(append([]byte{1}, nonce...), nonce, []byte(plain), []byte("octoflow:tiki:v1:"+aad)), nil
}
func open(key []byte, aad string, data []byte) (string, error) {
	if len(key) != 32 || aad == "" {
		return "", ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", ErrInvalid
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(data) < 1+gcm.NonceSize()+gcm.Overhead() || data[0] != 1 {
		return "", ErrInvalid
	}
	plain, err := gcm.Open(nil, data[1:1+gcm.NonceSize()], data[1+gcm.NonceSize():], []byte("octoflow:tiki:v1:"+aad))
	if err != nil {
		return "", ErrInvalid
	}
	return string(plain), nil
}
