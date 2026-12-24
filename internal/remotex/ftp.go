package remotex

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/url"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"kunpanel/internal/util"
)

func ftpURL(c Config, name string) string {
	dir := path.Clean(c.Dir)
	prefix := "/"
	if strings.HasPrefix(dir, "/") {
		// An encoded leading slash tells curl to start at the FTP root.
		prefix += "%2F"
		dir = strings.TrimPrefix(dir, "/")
	}
	if dir != "" && dir != "." {
		parts := strings.Split(dir, "/")
		for i, part := range parts {
			parts[i] = url.PathEscape(part)
		}
		prefix += strings.Join(parts, "/") + "/"
	} else if prefix != "/" {
		prefix += "/"
	}
	server := url.URL{Scheme: "ftp", Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port))}
	return server.String() + prefix + url.PathEscape(name)
}

// FTP and explicit FTPS share curl's passive FTP client. Credentials go through
// stdin so process listings and command errors do not contain them.
func ftpCommand(c Config, args ...string) error {
	return ftpCommandOutput(c, io.Discard, args...)
}

func ftpCommandOutput(c Config, output io.Writer, args ...string) error {
	flags := []string{
		"--disable", "--config", "-", "--silent", "--show-error",
		"--globoff", "--path-as-is", "--noproxy", "*", "--proto", "=ftp", "--ftp-skip-pasv-ip",
		"--connect-timeout", "12", "--speed-limit", "1", "--speed-time", "60",
	}
	if c.Protocol == FTPS {
		flags = append(flags, "--ssl-reqd", "--tlsv1.2")
		if c.TLSPublicKeyPin != "" {
			// A matching public key authenticates self-signed servers, too.
			flags = append(flags, "--insecure", "--pinnedpubkey", c.TLSPublicKeyPin)
		}
	}
	var stderr bytes.Buffer
	cmd := exec.Command("curl", append(flags, args...)...)
	cmd.Env = util.ChildEnv()
	cmd.Stdin = strings.NewReader(`user = "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(c.User+":"+c.Password) + "\"\n")
	cmd.Stderr = &stderr
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			if c.Password != "" {
				detail = strings.ReplaceAll(detail, c.Password, "[密码已隐藏]")
			}
			return fmt.Errorf("%s 连接或传输失败: %s", strings.ToUpper(c.Protocol), detail)
		}
		return fmt.Errorf("%s 连接或传输失败: %w", strings.ToUpper(c.Protocol), err)
	}
	return nil
}

func testFTP(c Config) error {
	return ftpCommand(c, "--max-time", "22", "--ftp-create-dirs", "--list-only", "--url", ftpURL(c, ""))
}

func pendingName() string {
	var suffix [12]byte
	rand.Read(suffix[:])
	return fmt.Sprintf("kunpanel-partial-%x", suffix)
}

func uploadFTP(c Config, localPath string) (string, error) {
	name := filepath.Base(localPath)
	if strings.ContainsAny(name, "\r\n\x00") {
		return "", fmt.Errorf("备份文件名不能包含换行或空字符")
	}
	pending := pendingName()
	if err := ftpCommand(c, "--ftp-create-dirs", "--upload-file", localPath,
		"--quote", "-RNFR "+pending, "--quote", "-RNTO "+name, "--url", ftpURL(c, pending)); err != nil {
		_, _ = ftpListAfterDelete(c, []string{pending}, "8")
		return "", err
	}
	return path.Join(c.Dir, name), nil
}

// curl 7.88 在 NLST 时会跳过 +DELE 且返回成功。用普通 QUOTE 显式进入
// 上传目录，先删除再列目录。URL 保持登录目录，避免相对路径重复进入。
func ftpListAfterDelete(c Config, remove []string, timeout string) ([]string, error) {
	args := []string{"--max-time", timeout, "--max-filesize", "16777216", "--list-only"}
	if len(remove) > 0 {
		if dir := path.Clean(c.Dir); dir != "." {
			args = append(args, "--quote", "CWD "+dir)
		}
		for _, name := range remove {
			if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\r\n\x00") {
				return nil, fmt.Errorf("非法远程备份文件名")
			}
			args = append(args, "--quote", "DELE "+name)
		}
		c.Dir = "."
	}
	args = append(args, "--url", ftpURL(c, ""))
	var listing bytes.Buffer
	if err := ftpCommandOutput(c, &listing, args...); err != nil {
		return nil, err
	}
	var names []string
	for line := range strings.SplitSeq(listing.String(), "\n") {
		name := strings.TrimPrefix(strings.TrimSuffix(line, "\r"), "./")
		if name != "" && !strings.ContainsAny(name, "/\\\r\x00") {
			names = append(names, name)
		}
	}
	return names, nil
}

func pruneFTP(c Config, expired ExpiredFiles) error {
	names, err := ftpListAfterDelete(c, nil, "60")
	if err != nil {
		return err
	}
	old, err := expired(names)
	if err != nil || len(old) == 0 {
		return err
	}
	// 分批限制命令行长度，每批都用服务器返回的实际列表确认删除结果。
	for len(old) > 0 {
		n := min(32, len(old))
		names, err = ftpListAfterDelete(c, old[:n], "90")
		if err != nil {
			return fmt.Errorf("删除旧备份或读取目录失败，请检查 FTP 权限: %w", err)
		}
		if err := verifyRemoved(names, old[:n]); err != nil {
			return err
		}
		old = old[n:]
	}
	return verifyRetention(names, expired)
}
