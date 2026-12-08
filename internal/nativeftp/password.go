package nativeftp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"kunpanel/internal/util"
)

func passwordCipher(create bool) (cipher.AEAD, error) {
	path := filepath.Join(root(), "password.key")
	key, err := os.ReadFile(path)
	if create && errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		rand.Read(key)
		err = util.AtomicWrite(path, key, 0o600)
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("FTP 密码密钥无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// AccountPassword returns an empty password for accounts created before encrypted storage.
func AccountPassword(name string) (string, error) {
	stored, err := records()
	if err != nil {
		return "", err
	}
	for _, a := range stored {
		if a.Name != name {
			continue
		}
		if len(a.EncryptedPassword) == 0 {
			return "", nil
		}
		aead, err := passwordCipher(false)
		if err != nil {
			return "", fmt.Errorf("无法读取已保存的 FTP 密码，请在「编辑」中重设密码")
		}
		plain, err := aead.Open(nil, nil, a.EncryptedPassword, []byte(a.Name))
		if err != nil {
			return "", fmt.Errorf("无法解密已保存的 FTP 密码，请在「编辑」中重设密码")
		}
		return string(plain), nil
	}
	return "", fmt.Errorf("FTP 用户不存在")
}
