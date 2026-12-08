package nativepma

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"kunpanel/internal/util"
)

const accessPasswordComment = "kunpanel-v1="

func accessPasswordKey() string { return filepath.Join(root(), "access.key") }

func accessPasswordEntry(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	aead, err := util.OpenCredentialCipher(accessPasswordKey(), true)
	if err != nil {
		return "", fmt.Errorf("无法保存 phpMyAdmin 访问密码: %w", err)
	}
	record := AccessUser + ":" + string(hash)
	data := aead.Seal(nil, nil, []byte(password), []byte(record))
	// Nginx accepts a third comment field. Store the ciphertext with the hash
	// so that publishing the htpasswd file updates both together.
	return record + ":" + accessPasswordComment + base64.RawStdEncoding.EncodeToString(data) + "\n", nil
}

// AccessPassword returns an empty password for an existing hash-only entry.
func AccessPassword() (string, error) {
	mu.Lock()
	defer mu.Unlock()
	data, err := os.ReadFile(accessFile())
	if err != nil {
		return "", fmt.Errorf("无法读取 phpMyAdmin 访问密码记录，请修改访问密码")
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		rest, found := strings.CutPrefix(strings.TrimSuffix(line, "\r"), AccessUser+":")
		if !found {
			continue
		}
		hash, comment, _ := strings.Cut(rest, ":")
		encoded, saved := strings.CutPrefix(comment, accessPasswordComment)
		if !saved {
			return "", nil
		}
		ciphertext, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			return "", fmt.Errorf("phpMyAdmin 访问密码记录无效，请修改访问密码")
		}
		aead, err := util.OpenCredentialCipher(accessPasswordKey(), false)
		if err != nil {
			return "", fmt.Errorf("无法读取 phpMyAdmin 访问密码密钥，请修改访问密码")
		}
		plain, err := aead.Open(nil, nil, ciphertext, []byte(AccessUser+":"+hash))
		if err != nil {
			return "", fmt.Errorf("无法解密 phpMyAdmin 访问密码，请修改访问密码")
		}
		return string(plain), nil
	}
	return "", fmt.Errorf("未找到 phpMyAdmin 访问账号，请修改访问密码")
}
