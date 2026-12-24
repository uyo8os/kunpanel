package remotex

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"kunpanel/internal/config"
	"kunpanel/internal/util"
)

const (
	SFTP = "sftp"
	FTP  = "ftp"
	FTPS = "ftps"
)

// Config is the remote backup destination. Configs saved before Protocol default to SFTP.
type Config struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"` // Get 返回时脱敏为空
	Dir      string `json:"dir"`
	// HostKeyFingerprint is the SSH host key pin (ssh.FingerprintSHA256 format).
	HostKeyFingerprint string `json:"host_key_fingerprint,omitempty"`
	TLSPublicKeyPin    string `json:"tls_public_key_pin,omitempty"`
	PasswordSet        bool   `json:"password_set"` // Get 返回:密码是否已配置
}

// LoadPlain 读取含密码的完整配置(仅上传/测试连接等内部用途)
func LoadPlain() Config { return load() }

func cfgPath() string { return filepath.Join(config.DataDir(), "remote_backup.json") }

var mu sync.Mutex

// Get 读取配置(密码脱敏:只返回是否已配置,不回传明文)
func Get() Config {
	c := load()
	c.PasswordSet = c.Password != ""
	c.Password = ""
	return c
}

func load() Config {
	mu.Lock()
	defer mu.Unlock()
	return loadLocked()
}

func loadLocked() Config {
	b, err := os.ReadFile(cfgPath())
	var c Config
	if err == nil && json.Unmarshal(b, &c) != nil {
		c = Config{}
	}
	c.defaults()
	return c
}

func (c *Config) defaults() {
	if c.Protocol == "" {
		c.Protocol = SFTP
	}
	if c.Port == 0 {
		c.Port = 21
		if c.Protocol == SFTP {
			c.Port = 22
		}
	}
	if c.Dir == "" {
		c.Dir = "."
	}
}

func (c *Config) validate() error {
	c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
	c.Host = strings.TrimSpace(c.Host)
	c.User = strings.TrimSpace(c.User)
	c.Dir = strings.TrimSpace(c.Dir)
	c.HostKeyFingerprint = strings.TrimSpace(c.HostKeyFingerprint)
	c.TLSPublicKeyPin = strings.TrimSpace(c.TLSPublicKeyPin)
	c.defaults()
	switch c.Protocol {
	case SFTP:
		c.TLSPublicKeyPin = ""
	case FTP, FTPS:
		c.HostKeyFingerprint = ""
		if strings.ContainsAny(c.User, ":") || strings.ContainsAny(c.Password, "\r\n\x00") {
			return fmt.Errorf("FTP 用户名不能包含冒号，密码不能包含换行或空字符")
		}
		if c.Protocol == FTP {
			c.TLSPublicKeyPin = ""
		}
	default:
		return fmt.Errorf("请选择 SFTP、显式 FTPS 或 FTP")
	}
	if addr := strings.Trim(c.Host, "[]"); net.ParseIP(addr) != nil {
		c.Host = addr
	}
	if strings.ContainsAny(c.Host, ":") && net.ParseIP(c.Host) == nil ||
		strings.ContainsAny(c.Host, " \t\r\n\x00/\\?#@%[]") {
		return fmt.Errorf("主机地址须为域名或 IP，端口请单独填写")
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("端口须为 1 到 65535")
	}
	if strings.ContainsAny(c.Dir+c.User, "\r\n\x00") {
		return fmt.Errorf("用户名和远程目录不能包含换行或空字符")
	}
	if c.TLSPublicKeyPin != "" {
		hash, ok := strings.CutPrefix(c.TLSPublicKeyPin, "sha256//")
		raw, err := base64.StdEncoding.DecodeString(hash)
		if !ok || err != nil || len(raw) != 32 {
			return fmt.Errorf("FTPS 公钥指纹须为 sha256// 加 Base64 编码的 SHA-256 公钥哈希")
		}
		// Canonicalize before passing the pin to curl, which also accepts filenames.
		c.TLSPublicKeyPin = "sha256//" + base64.StdEncoding.EncodeToString(raw)
	}
	return nil
}

func (c *Config) fillSavedAuth(saved Config) {
	if c.Protocol != saved.Protocol || !strings.EqualFold(c.Host, saved.Host) || c.Port != saved.Port {
		return
	}
	if c.Protocol == SFTP && c.HostKeyFingerprint == "" {
		c.HostKeyFingerprint = saved.HostKeyFingerprint
	}
	if c.User == saved.User && c.Password == "" &&
		(c.Protocol != SFTP || saved.HostKeyFingerprint == "" || c.HostKeyFingerprint == saved.HostKeyFingerprint) &&
		(c.Protocol != FTPS || c.TLSPublicKeyPin == saved.TLSPublicKeyPin) {
		c.Password = saved.Password
	}
}

// Save keeps the stored password only for the same destination, protocol and user.
func Save(c Config) error {
	if err := c.validate(); err != nil {
		return err
	}
	if c.Host == "" && (c.User != "" || c.Password != "") || c.Host != "" && c.User == "" {
		return fmt.Errorf("远程备份需要主机地址与用户名")
	}
	mu.Lock()
	defer mu.Unlock()
	c.fillSavedAuth(loadLocked())
	c.PasswordSet = c.Password != ""
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return util.AtomicWrite(cfgPath(), b, 0o600)
}

type sftpConn struct {
	*sftp.Client
	ssh *ssh.Client
}

func (c *sftpConn) Close() {
	_ = c.Client.Close()
	_ = c.ssh.Close()
}

func connect(c Config) (*sftpConn, error) {
	addr := net.JoinHostPort(c.Host, fmt.Sprintf("%d", c.Port))
	// 主机密钥必须校验:空白名单放行 = 接受中间人攻击,备份凭据与数据可被窃取。
	fp := strings.TrimSpace(c.HostKeyFingerprint)
	if fp == "" {
		// 首次登记(TOFU):握手抓取服务器实际指纹回显,用户确认后填入保存
		var actual string
		capCb := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			actual = ssh.FingerprintSHA256(key)
			return fmt.Errorf("capture-only")
		}
		capCfg := &ssh.ClientConfig{
			User:            c.User,
			Auth:            []ssh.AuthMethod{ssh.Password(c.Password)},
			HostKeyCallback: capCb,
			Timeout:         12 * time.Second,
		}
		cl, _, err := dialSSH(addr, capCfg)
		if cl != nil {
			cl.Close()
		}
		if actual != "" {
			return nil, fmt.Errorf("尚未配置主机指纹,已拒绝连接(防中间人攻击)。服务器实际指纹: %s —— 确认无误后把它填入「主机指纹」并保存即可", actual)
		}
		return nil, fmt.Errorf("尚未配置主机指纹,已拒绝连接;且无法获取服务器指纹(%v)。可手动获取: ssh-keyscan -t ed25519 <主机> 后用 ssh-keygen -lf 查看", err)
	}
	hostKeyCb := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		actual := ssh.FingerprintSHA256(key)
		if actual != fp {
			return fmt.Errorf("主机指纹不匹配: 期望 %s,实际 %s", fp, actual)
		}
		return nil
	}
	sshCfg := &ssh.ClientConfig{
		User:            c.User,
		Auth:            []ssh.AuthMethod{ssh.Password(c.Password)},
		HostKeyCallback: hostKeyCb,
		Timeout:         12 * time.Second,
	}
	client, socket, err := dialSSH(addr, sshCfg)
	if err != nil {
		return nil, fmt.Errorf("SSH 连接失败: %v", err)
	}
	sc, err := sftp.NewClient(client)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("SFTP 会话失败: %v", err)
	}
	_ = socket.SetDeadline(time.Time{})
	return &sftpConn{Client: sc, ssh: client}, nil
}

func dialSSH(addr string, config *ssh.ClientConfig) (*ssh.Client, net.Conn, error) {
	conn, err := net.DialTimeout("tcp", addr, config.Timeout)
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(config.Timeout))
	client, channels, requests, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return ssh.NewClient(client, channels, requests), conn, nil
}

func (c Config) requireTarget() error {
	if c.Host == "" || c.User == "" {
		return fmt.Errorf("远程备份未配置，需要主机地址与用户名")
	}
	return nil
}

// Test 测试连接:登录 + 确保目录存在
func Test(c Config) error {
	if err := c.validate(); err != nil {
		return err
	}
	if err := c.requireTarget(); err != nil {
		return err
	}
	c.fillSavedAuth(load())
	if c.Protocol != SFTP {
		return testFTP(c)
	}
	sc, err := connect(c)
	if err != nil {
		return err
	}
	defer sc.Close()
	dir := c.Dir
	if fi, e := sc.Stat(dir); e != nil {
		if e = sc.MkdirAll(dir); e != nil {
			return fmt.Errorf("无法创建远程目录 %s: %v", dir, e)
		}
	} else if !fi.IsDir() {
		return fmt.Errorf("远程路径 %s 不是目录", dir)
	}
	return nil
}

// Upload sends a local backup and returns its path on the destination.
func Upload(c Config, localPath string) (string, error) {
	return upload(c, localPath, nil)
}

// ExpiredFiles selects old backup basenames from a single directory listing.
type ExpiredFiles func([]string) ([]string, error)

// UploadWithRetention returns the published path even if subsequent cleanup fails.
func UploadWithRetention(c Config, localPath string, expired ExpiredFiles) (string, error) {
	remote, err := upload(c, localPath, expired)
	if err == nil {
		return remote, nil
	}
	if remote != "" {
		return remote, fmt.Errorf("远程备份清理失败: %w", err)
	}
	return "", fmt.Errorf("远程上传失败: %w", err)
}

func upload(c Config, localPath string, expired ExpiredFiles) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	if err := c.requireTarget(); err != nil {
		return "", err
	}
	fi, err := os.Stat(localPath)
	if err != nil {
		return "", fmt.Errorf("本地文件不存在: %v", err)
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("备份路径须为普通文件")
	}
	if c.Protocol != SFTP {
		remote, err := uploadFTP(c, localPath)
		if err != nil || expired == nil {
			return remote, err
		}
		return remote, pruneFTP(c, expired)
	}
	sc, err := connect(c)
	if err != nil {
		return "", err
	}
	defer sc.Close()
	dir := c.Dir
	if _, e := sc.Stat(dir); e != nil {
		if e = sc.MkdirAll(dir); e != nil {
			return "", fmt.Errorf("无法创建远程目录: %v", e)
		}
	}
	remote := dir + "/" + filepath.Base(localPath)
	src, err := os.Open(localPath)
	if err != nil {
		return "", err
	}
	defer src.Close()
	// 轮转时不能把上传中断的文件当作完整备份。
	target := remote
	if expired != nil {
		target = dir + "/" + pendingName()
	}
	dst, err := sc.Create(target)
	if err != nil {
		return "", fmt.Errorf("远程写入失败: %v", err)
	}
	if expired != nil {
		defer func() {
			if target != remote {
				_ = sc.Remove(target)
			}
		}()
	}
	n, err := dst.ReadFrom(src)
	closeErr := dst.Close()
	if err != nil {
		return "", fmt.Errorf("上传中断: %v", err)
	}
	if n != fi.Size() {
		return "", fmt.Errorf("上传不完整: %d/%d 字节", n, fi.Size())
	}
	if closeErr != nil {
		return "", fmt.Errorf("远程文件关闭失败: %v", closeErr)
	}
	if expired != nil {
		if err := sc.Rename(target, remote); err != nil {
			return "", fmt.Errorf("远程备份重命名失败: %w", err)
		}
		target = remote
		return remote, pruneSFTP(sc, dir, expired)
	}
	return remote, nil
}

func listSFTP(sc *sftpConn, dir string) ([]string, error) {
	entries, err := sc.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Mode().IsRegular() && path.Base(entry.Name()) == entry.Name() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func pruneSFTP(sc *sftpConn, dir string, expired ExpiredFiles) error {
	names, err := listSFTP(sc, dir)
	if err != nil {
		return err
	}
	old, err := expired(names)
	if err != nil || len(old) == 0 {
		return err
	}
	for _, name := range old {
		if err := sc.Remove(dir + "/" + name); err != nil {
			return fmt.Errorf("删除 %s 失败: %w", name, err)
		}
	}
	names, err = listSFTP(sc, dir)
	if err != nil {
		return fmt.Errorf("无法核对 SFTP 清理结果: %w", err)
	}
	if err := verifyRemoved(names, old); err != nil {
		return err
	}
	return verifyRetention(names, expired)
}

func verifyRemoved(names, removed []string) error {
	check := make(map[string]bool, len(removed))
	for _, name := range removed {
		check[name] = true
	}
	for _, name := range names {
		if check[name] {
			return fmt.Errorf("远程目录中仍存在应删除的备份 %s，请检查删除权限", name)
		}
	}
	return nil
}

func verifyRetention(names []string, expired ExpiredFiles) error {
	remaining, err := expired(names)
	if err != nil {
		return fmt.Errorf("核对远程清理结果失败: %w", err)
	}
	if len(remaining) > 0 {
		return fmt.Errorf("远程目录中仍有 %d 份超出保留数量的备份", len(remaining))
	}
	return nil
}
