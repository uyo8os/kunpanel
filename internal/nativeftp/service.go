package nativeftp

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"kunpanel/internal/config"
	"kunpanel/internal/util"
)

const Service = "kunpanel-pure-ftpd.service"
const unitMarker = "Description=KunPanel native Pure-FTPd"

type Settings struct {
	Port         int    `json:"port"`
	PassiveFirst int    `json:"passive_first"`
	PassiveLast  int    `json:"passive_last"`
	PassiveIP    string `json:"passive_ip"`
	MaxClients   int    `json:"max_clients"`
	MaxPerIP     int    `json:"max_per_ip"`
	IdleMinutes  int    `json:"idle_minutes"`
}

func Defaults() Settings {
	return Settings{Port: 21, PassiveFirst: 40000, PassiveLast: 40199, MaxClients: 50, MaxPerIP: 8, IdleMinutes: 15}
}

func (s Settings) Validate() error {
	if s.Port < 1 || s.Port > 65535 || s.PassiveFirst < 1024 || s.PassiveLast > 65535 ||
		s.PassiveLast <= s.PassiveFirst || s.Port >= s.PassiveFirst && s.Port <= s.PassiveLast {
		return fmt.Errorf("请输入有效的控制端口和被动端口范围，两个端口范围须分开")
	}
	// Pure-FTPd may reduce its client limit to half the passive port count.
	if s.MaxClients < 1 || s.MaxClients > 500 || s.PassiveLast-s.PassiveFirst+1 < s.MaxClients*2 ||
		s.MaxPerIP < 1 || s.MaxPerIP > s.MaxClients || s.IdleMinutes < 1 || s.IdleMinutes > 120 {
		return fmt.Errorf("请检查连接限制和空闲超时，被动端口数至少为最大连接数的两倍")
	}
	if s.PassiveIP != "" && net.ParseIP(s.PassiveIP).To4() == nil {
		return fmt.Errorf("被动模式公网地址须为 IPv4 地址")
	}
	return nil
}

func root() string          { return filepath.Join(config.DataDir(), "native", "pure-ftpd") }
func ConfigPath() string    { return filepath.Join(root(), "pure-ftpd.conf") }
func TransfersPath() string { return filepath.Join(root(), "transfers.log") }
func HomeBase() string      { return filepath.Join(root(), "homes") }
func binary() string        { return filepath.Join(root(), "current", "pure-ftpd") }
func purePW() string        { return filepath.Join(root(), "current", "pure-pw") }
func unitPath() string      { return filepath.Join("/etc/systemd/system", Service) }
func certPath() string      { return filepath.Join(root(), "tls.pem") }
func accountsPath() string  { return filepath.Join(root(), "accounts") }

func configText(where string, s Settings) string {
	passive := ""
	if s.PassiveIP != "" {
		passive = "ForcePassiveIP " + s.PassiveIP + "\n"
	}
	return fmt.Sprintf(`# KunPanel Pure-FTPd
IPV4Only yes
Bind 0.0.0.0,%d
PassivePortRange %d %d
%sMaxClientsNumber %d
MaxClientsPerIP %d
MaxIdleTime %d
PureDB %s
ChrootEveryone yes
NoAnonymous yes
DontResolve yes
MinUID 100
NoChmod yes
SyslogFacility ftp
AltLog stats:%s
PIDFile %s
TLS 3
CertFile %s
`, s.Port, s.PassiveFirst, s.PassiveLast, passive, s.MaxClients, s.MaxPerIP, s.IdleMinutes,
		filepath.Join(where, "accounts", "users.pdb"), filepath.Join(where, "transfers.log"), filepath.Join(where, "pure-ftpd.pid"), filepath.Join(where, "tls.pem"))
}

func ReadSettings() (Settings, string, error) {
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		return Settings{}, "", err
	}
	s := Settings{}
	for line := range strings.SplitSeq(string(data), "\n") {
		key, rest, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		switch key {
		case "Bind":
			_, port, _ := strings.Cut(rest, ",")
			s.Port, _ = strconv.Atoi(port)
		case "PassivePortRange":
			fmt.Sscan(rest, &s.PassiveFirst, &s.PassiveLast)
		case "ForcePassiveIP":
			s.PassiveIP = rest
		case "MaxClientsNumber":
			s.MaxClients, _ = strconv.Atoi(rest)
		case "MaxClientsPerIP":
			s.MaxPerIP, _ = strconv.Atoi(rest)
		case "MaxIdleTime":
			s.IdleMinutes, _ = strconv.Atoi(rest)
		}
	}
	return s, string(data), s.Validate()
}

func Version() string {
	target, err := os.Readlink(filepath.Join(root(), "current"))
	if err == nil && filepath.Dir(target) == filepath.Join(root(), "versions") {
		version, _, _ := strings.Cut(filepath.Base(target), "-")
		if semver.IsValid("v" + version) {
			return version
		}
	}
	return ""
}

func ownUnit() bool {
	data, err := os.ReadFile(unitPath())
	return err == nil && strings.Contains(string(data), "\n"+unitMarker+"\n")
}

func Status() string {
	if Version() == "" || !ownUnit() {
		return "missing"
	}
	if control("is-active", "--quiet", Service) == nil {
		return "running"
	}
	return "exited"
}

func control(args ...string) error {
	out, err := util.RunWithTimeout(45*time.Second, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("Pure-FTPd 服务操作失败: %s (%w)", strings.TrimSpace(out), err)
	}
	return nil
}

func waitFTP(port int) error {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
		if err == nil {
			conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			line, _ := bufio.NewReaderSize(conn, 512).ReadSlice('\n')
			conn.Close()
			if strings.HasPrefix(string(line), "220") && Status() == "running" {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("Pure-FTPd 未能在端口 %d 就绪，请查看服务日志", port)
}

func Action(action string) error {
	if !ownUnit() || Version() == "" {
		return fmt.Errorf("原生 Pure-FTPd 未安装")
	}
	switch action {
	case "stop":
		return control("stop", Service)
	case "start", "restart":
		s, _, err := ReadSettings()
		if err != nil {
			return err
		}
		if err := control(action, Service); err != nil {
			return err
		}
		return waitFTP(s.Port)
	}
	return fmt.Errorf("不支持的 Pure-FTPd 服务操作")
}

func SaveSettings(next Settings) error {
	if err := next.Validate(); err != nil {
		return err
	}
	old, content, err := ReadSettings()
	if err != nil || old == next {
		return err
	}
	running := Status() == "running"
	if old.Port != next.Port {
		if err := availablePort(next.Port); err != nil {
			return err
		}
	}
	if err := util.AtomicWriteString(ConfigPath(), configText(root(), next), 0o600); err != nil {
		return err
	}
	if running {
		if err := Action("restart"); err != nil {
			if restore := util.AtomicWriteString(ConfigPath(), content, 0o600); restore != nil {
				return errors.Join(err, restore)
			}
			return errors.Join(err, Action("restart"))
		}
	}
	return nil
}

func availablePort(port int) error {
	l, err := net.Listen("tcp4", "0.0.0.0:"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("FTP 端口 %d 不可用: %w", port, err)
	}
	return l.Close()
}

func switchLink(path, target string) error {
	next := path + ".new"
	if err := os.Remove(next); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Symlink(target, next); err != nil {
		return err
	}
	defer os.Remove(next)
	return os.Rename(next, path)
}

func createCertificate() error {
	if _, err := os.Stat(certPath()); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "KunPanel Pure-FTPd"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(5, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	data := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})...)
	return util.AtomicWrite(certPath(), data, 0o600)
}

func Fingerprint() string {
	raw := certificateDER()
	if raw == nil {
		return ""
	}
	return fmt.Sprintf("%X", sha256.Sum256(raw))
}

func PublicKeyPin() string {
	cert, err := x509.ParseCertificate(certificateDER())
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return "sha256//" + base64.StdEncoding.EncodeToString(hash[:])
}

func certificateDER() []byte {
	data, err := os.ReadFile(certPath())
	if err != nil {
		return nil
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil
	}
	return block.Bytes
}

func Install(version string, port int, upgrading bool, log io.Writer) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return fmt.Errorf("原生 Pure-FTPd 需要使用 systemd 的 Linux 和 root 权限")
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return fmt.Errorf("未检测到 systemd")
	}
	if !filepath.IsAbs(root()) || strings.ContainsAny(root(), " \r\n\t%#;\\\"'") {
		return fmt.Errorf("面板数据目录不适合 Pure-FTPd")
	}
	if _, err := os.Lstat(unitPath()); err == nil && !ownUnit() {
		return fmt.Errorf("已有其他 Pure-FTPd 服务使用面板的服务名")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if !semver.IsValid("v"+version) || upgrading && semver.Compare("v"+version, "v"+Version()) <= 0 {
		return fmt.Errorf("请选择更新的 Pure-FTPd 官方版本")
	}
	s := Defaults()
	s.Port = port
	if old, _, err := ReadSettings(); err == nil {
		s = old
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := s.Validate(); err != nil {
		return err
	}
	running := Status() == "running"
	if !running {
		if err := availablePort(s.Port); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(HomeBase(), 0o755); err != nil {
		return err
	}
	if _, _, err := ensureUser(ftpUser, log); err != nil {
		return err
	}
	target, err := build(version, log)
	if err != nil {
		return err
	}
	defer func() {
		if active, _ := os.Readlink(filepath.Join(root(), "current")); active != target {
			_ = os.RemoveAll(target)
		}
	}()
	if _, err := os.Lstat(accountsPath()); os.IsNotExist(err) {
		if err := publishAccounts(filepath.Join(target, "pure-pw"), nil); err != nil {
			return err
		}
	}
	if err := createCertificate(); err != nil {
		return err
	}
	if err := util.AtomicWriteString(ConfigPath(), configText(root(), s), 0o600); err != nil {
		return err
	}
	if _, err := os.Lstat(TransfersPath()); os.IsNotExist(err) {
		if err := util.AtomicWrite(TransfersPath(), nil, 0o600); err != nil {
			return err
		}
	}
	unit := fmt.Sprintf("[Unit]\n%s\nAfter=network.target\n[Service]\nType=simple\nExecStart=%s %s\nRestart=on-failure\nRestartSec=2\nNoNewPrivileges=yes\n[Install]\nWantedBy=multi-user.target\n", unitMarker, binary(), ConfigPath())
	if err := util.AtomicWriteString(unitPath(), unit, 0o644); err != nil {
		return err
	}
	if err := control("daemon-reload"); err != nil {
		return err
	}
	link := filepath.Join(root(), "current")
	old, _ := os.Readlink(link)
	if err := switchLink(link, target); err != nil {
		return err
	}
	if upgrading {
		if !running {
			return nil
		}
		err = Action("restart")
	} else {
		err = control("enable", "--now", Service)
		if err == nil {
			err = waitFTP(s.Port)
		}
	}
	if err == nil {
		fmt.Fprintf(log, "Pure-FTPd %s 已就绪，控制端口 %d\n", version, s.Port)
		return nil
	}
	if old != "" {
		if restore := switchLink(link, old); restore != nil {
			return errors.Join(err, restore)
		}
		if running {
			return errors.Join(err, Action("restart"))
		}
		return errors.Join(err, control("disable", "--now", Service))
	}
	return errors.Join(err, control("disable", "--now", Service), os.Remove(link))
}

func Uninstall() error {
	if !ownUnit() {
		if _, err := os.Lstat(unitPath()); os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("拒绝移除其他服务的配置")
	}
	if err := control("disable", "--now", Service); err != nil {
		return err
	}
	if err := os.Remove(unitPath()); err != nil {
		return err
	}
	return control("daemon-reload")
}
