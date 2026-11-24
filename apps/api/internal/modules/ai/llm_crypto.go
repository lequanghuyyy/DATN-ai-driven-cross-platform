package ai

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
)

var errLLMCiphertext = errors.New("invalid LLM API key ciphertext")

// llmKeyPurpose binds a ciphertext to what it is for, so a value copied into another table cannot be opened there.
const llmKeyPurpose = "octoflow:ai-llm:v1:api-key"

// sealLLMKey encrypts the API key with AES-256-GCM. The stored layout is version byte, nonce, ciphertext.
func sealLLMKey(key []byte, plain string) ([]byte, error) {
	if len(key) != 32 || plain == "" {
		return nil, errLLMCiphertext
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
	out := append([]byte{1}, nonce...)
	return aead.Seal(out, nonce, []byte(plain), []byte(llmKeyPurpose)), nil
}

func openLLMKey(key []byte, ciphertext []byte) (string, error) {
	if len(key) != 32 || len(ciphertext) < 1 || ciphertext[0] != 1 {
		return "", errLLMCiphertext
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
		return "", errLLMCiphertext
	}
	nonce := ciphertext[1 : 1+aead.NonceSize()]
	plain, err := aead.Open(nil, nonce, ciphertext[1+aead.NonceSize():], []byte(llmKeyPurpose))
	if err != nil {
		return "", errLLMCiphertext
	}
	return string(plain), nil
}
