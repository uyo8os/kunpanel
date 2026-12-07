package nativeftp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/blake2b"
	"golang.org/x/mod/semver"

	"kunpanel/internal/util"
)

const releasesURL = "https://download.pureftpd.org/pub/pure-ftpd/releases/"
const signingKey = "RWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3"
const ftpUser = "kunpanel-ftp"
const buildUser = "kunpanel-ftpbld"

var releaseName = regexp.MustCompile(`href="pure-ftpd-([0-9]+\.[0-9]+\.[0-9]+)\.tar\.gz\.minisig"`)

func Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		return "", err
	}
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Pure-FTPd 官方发布目录返回 HTTP %d", res.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(res.Body, 512<<10))
	if err != nil {
		return "", err
	}
	latest := ""
	for _, match := range releaseName.FindAllSubmatch(content, -1) {
		version := string(match[1])
		if semver.Compare("v"+version, "v"+latest) > 0 {
			latest = version
		}
	}
	if latest == "" {
		return "", fmt.Errorf("Pure-FTPd 官方发布目录没有已签名的正式版")
	}
	return latest, nil
}

// verifyArchive accepts upstream Ed25519 prehashed Minisign releases and
// verifies the archive name in the authenticated comment.
func verifyArchive(archive, signature []byte, name string) error {
	lines := strings.Split(strings.TrimSpace(string(signature)), "\n")
	invalid := fmt.Errorf("Pure-FTPd 官方源码签名校验失败")
	if len(lines) != 4 {
		return invalid
	}
	key, _ := base64.StdEncoding.DecodeString(signingKey)
	sig, sigErr := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	global, globalErr := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[3]))
	comment, ok := strings.CutPrefix(strings.TrimRight(lines[2], "\r"), "trusted comment: ")
	if sigErr != nil || globalErr != nil || len(sig) != 74 || !ok ||
		string(sig[:2]) != "ED" || !bytes.Equal(sig[2:10], key[2:10]) {
		return invalid
	}
	public := ed25519.PublicKey(key[10:])
	digest := blake2b.Sum512(archive)
	signedComment := append(append([]byte(nil), sig[10:]...), comment...)
	if !ed25519.Verify(public, digest[:], sig[10:]) || !ed25519.Verify(public, signedComment, global) {
		return invalid
	}
	for field := range strings.SplitSeq(comment, "\t") {
		if field == "file:"+name {
			return nil
		}
	}
	return invalid
}

func command(log io.Writer, timeout time.Duration, dir, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, log, log
	cmd.Env, cmd.WaitDelay = util.ChildEnv(), 5*time.Second
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s 执行失败: %w", name, errors.Join(err, ctx.Err()))
	}
	return nil
}

func ensureUser(name string, log io.Writer) (uid, gid int, err error) {
	account, err := user.Lookup(name)
	if _, missing := err.(user.UnknownUserError); missing {
		if err := command(log, 30*time.Second, "", "useradd", "--system", "--user-group", "--no-create-home", "--shell", "/bin/false", name); err != nil {
			return 0, 0, err
		}
		account, err = user.Lookup(name)
	}
	if err != nil {
		return 0, 0, err
	}
	uid, _ = strconv.Atoi(account.Uid)
	gid, _ = strconv.Atoi(account.Gid)
	if uid < 100 || gid < 100 {
		return 0, 0, fmt.Errorf("Pure-FTPd 需要独立的非 root 系统账号")
	}
	return uid, gid, nil
}

func dependencies(log io.Writer) error {
	_, compiler := exec.LookPath("gcc")
	_, makeTool := exec.LookPath("make")
	if compiler == nil && makeTool == nil && command(io.Discard, 5*time.Second, "", "pkg-config", "--exists", "openssl", "libsodium") == nil {
		return nil
	}
	if _, err := exec.LookPath("apt-get"); err == nil {
		if err := command(log, 6*time.Minute, "", "apt-get", "update"); err != nil {
			return err
		}
		return command(log, 12*time.Minute, "", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "install", "-y", "--no-install-recommends",
			"build-essential", "pkg-config", "libssl-dev", "libsodium-dev", "tar", "gzip")
	}
	for _, manager := range []string{"dnf", "yum"} {
		if _, err := exec.LookPath(manager); err == nil {
			return command(log, 12*time.Minute, "", manager, "install", "-y",
				"gcc", "make", "pkgconfig", "openssl-devel", "libsodium-devel", "tar", "gzip")
		}
	}
	return fmt.Errorf("未找到安装 Pure-FTPd 编译依赖的包管理器")
}

func build(version string, log io.Writer) (string, error) {
	if err := dependencies(log); err != nil {
		return "", err
	}
	uid, gid, err := ensureUser(buildUser, log)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(root(), ".build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	archive, err := downloadRelease(version, work, log)
	if err != nil {
		return "", err
	}
	tmp := filepath.Join(work, "tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return "", err
	}
	if err := command(log, time.Minute, "", "chown", "-hR", fmt.Sprintf("%d:%d", uid, gid), "--", work); err != nil {
		return "", err
	}
	step := func(dir string, timeout time.Duration, args ...string) error {
		base := []string{"-u", buildUser, "--", "env", "TMPDIR=" + tmp, "LC_ALL=C"}
		return command(log, timeout, dir, "runuser", append(base, args...)...)
	}
	if err := step(work, time.Minute, "tar", "-xzf", archive); err != nil {
		return "", err
	}
	src := filepath.Join(work, "pure-ftpd-"+version)
	if err := step(src, 5*time.Minute, "./configure", "--with-puredb", "--with-tls", "--with-altlog", "--without-pam"); err != nil {
		return "", err
	}
	if err := step(src, 20*time.Minute, "make", "-s", "-j"+strconv.Itoa(min(runtime.NumCPU(), 2))); err != nil {
		return "", err
	}
	versions := filepath.Join(root(), "versions")
	if err := os.MkdirAll(versions, 0o755); err != nil {
		return "", err
	}
	target, err := os.MkdirTemp(versions, version+"-")
	if err != nil {
		return "", err
	}
	for _, name := range []string{"pure-ftpd", "pure-pw"} {
		file := filepath.Join(src, "src", name)
		stat, err := os.Lstat(file)
		if err != nil || !stat.Mode().IsRegular() || stat.Mode().Perm()&0o111 == 0 {
			_ = os.RemoveAll(target)
			return "", fmt.Errorf("Pure-FTPd 编译结果缺少 %s", name)
		}
		if err := command(log, time.Minute, "", "install", "-m", "0755", "--", file, filepath.Join(target, name)); err != nil {
			_ = os.RemoveAll(target)
			return "", err
		}
	}
	return target, nil
}

func downloadRelease(version, work string, log io.Writer) (string, error) {
	name := "pure-ftpd-" + version + ".tar.gz"
	archive := filepath.Join(work, name)
	fmt.Fprintln(log, "下载 Pure-FTPd 官方源码", name)
	if err := util.SecureDownload(releasesURL+name, archive, log, 2*time.Minute, 12<<20); err != nil {
		return "", fmt.Errorf("下载 Pure-FTPd 源码包 %s 失败: %w", name, err)
	}
	signatureName := name + ".minisig"
	signaturePath := filepath.Join(work, signatureName)
	if err := util.SecureDownloadWithSizeRange(releasesURL+signatureName, signaturePath, nil, 30*time.Second, 1, 16<<10); err != nil {
		return "", fmt.Errorf("下载 Pure-FTPd 签名 %s 失败: %w", signatureName, err)
	}
	payload, err := os.ReadFile(archive)
	if err != nil {
		return "", err
	}
	signature, err := os.ReadFile(signaturePath)
	if err != nil {
		return "", err
	}
	if err := verifyArchive(payload, signature, name); err != nil {
		return "", err
	}
	fmt.Fprintln(log, "Pure-FTPd 官方源码签名校验通过")
	return archive, nil
}
