package util

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"os"
)

// OpenCredentialCipher loads a private AES-256 key. Callers serialize key creation.
func OpenCredentialCipher(path string, create bool) (cipher.AEAD, error) {
	key, err := os.ReadFile(path)
	if create && os.IsNotExist(err) {
		key = make([]byte, 32)
		rand.Read(key)
		err = AtomicWrite(path, key, 0o600)
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("凭据密钥长度无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
