package nativepma

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	phpMyAdminReleaseKey = "3D06A59ECE730EB71B511C17CE752F178259BD92"
	phpMyAdminLegacyKey  = "63CB1DF1EF12CF2AC0EE5A329C27B31342B7511D"
)

func ensureReleaseGPG(log io.Writer) error {
	if _, err := exec.LookPath("gpg"); err == nil {
		return nil
	}
	fmt.Fprintln(log, "安装 phpMyAdmin 官方签名校验工具 GnuPG")
	for _, manager := range []string{"apt-get", "dnf", "yum"} {
		if _, err := exec.LookPath(manager); err != nil {
			continue
		}
		if manager == "apt-get" {
			if err := run(5*time.Minute, manager, "update"); err != nil {
				return err
			}
			return run(8*time.Minute, "env", "DEBIAN_FRONTEND=noninteractive",
				manager, "install", "-y", "--no-install-recommends", "gpg")
		}
		return run(8*time.Minute, manager, "install", "-y", "gnupg2")
	}
	return fmt.Errorf("缺少 phpMyAdmin 签名校验工具 gpg，请安装系统 GnuPG")
}

func verifySignature(archive string, signature, keyring []byte) error {
	home, err := os.MkdirTemp(filepath.Dir(archive), ".pma-signature-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)

	sigPath := filepath.Join(home, "release.asc")
	if err := os.WriteFile(sigPath, signature, 0o600); err != nil {
		return err
	}
	const keyringName = "release.gpg"
	keyPath := filepath.Join(home, keyringName)
	batch := []string{"--no-options", "--batch", "--no-tty", "--no-autostart", "--homedir", home}
	if bytes.HasPrefix(bytes.TrimSpace(keyring), []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----")) {
		armoredPath := filepath.Join(home, "release-keys.asc")
		if err := os.WriteFile(armoredPath, keyring, 0o600); err != nil {
			return err
		}
		if err := run(20*time.Second, "gpg", append(batch, "--dearmor", "--output", keyPath, armoredPath)...); err != nil {
			return fmt.Errorf("读取 phpMyAdmin 发布公钥失败: %w", err)
		}
	} else if err := os.WriteFile(keyPath, keyring, 0o600); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := append(batch, "--no-default-keyring", "--keyring", keyringName, "--no-auto-key-retrieve",
		"--status-fd", "1", "--verify", sigPath, archive)
	cmd := exec.CommandContext(ctx, "gpg", args...)
	status, err := cmd.Output()
	if err != nil {
		if failure, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("phpMyAdmin 官方签名校验失败: %s (%w)", strings.TrimSpace(string(failure.Stderr)), err)
		}
		return fmt.Errorf("无法执行 phpMyAdmin 官方签名校验: %w", err)
	}
	return checkReleaseSigner(string(status))
}

func checkReleaseSigner(status string) error {
	valid := false
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "[GNUPG:]" {
			continue
		}
		switch fields[1] {
		case "BADSIG", "ERRSIG", "EXPSIG", "EXPKEYSIG", "REVKEYSIG", "NO_PUBKEY":
			return fmt.Errorf("phpMyAdmin 官方签名无效: %s", fields[1])
		case "VALIDSIG":
			// The last OpenPGP field is the primary key fingerprint, even
			// when the first fingerprint belongs to a signing subkey.
			if len(fields) < 12 {
				return fmt.Errorf("phpMyAdmin 签名未报告主密钥指纹")
			}
			switch fields[11] {
			case phpMyAdminReleaseKey, phpMyAdminLegacyKey:
				valid = true
			default:
				return fmt.Errorf("phpMyAdmin 官方包的签名人不在受信列表中")
			}
		}
	}
	if !valid {
		return fmt.Errorf("未找到 phpMyAdmin 官方包的有效签名")
	}
	return nil
}
