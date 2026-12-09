package nativeftp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"kunpanel/internal/config"
	"kunpanel/internal/util"
)

var accountName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,31}$`)

type Account struct {
	Name    string `json:"name"`
	Home    string `json:"home"`
	SiteID  string `json:"site_id,omitempty"`
	Enabled bool   `json:"enabled"`
}

type accountRecord struct {
	Account
	Record            string `json:"pure_pw_record"`
	EncryptedPassword []byte `json:"encrypted_password,omitempty"`
}

func records() ([]accountRecord, error) {
	data, err := os.ReadFile(filepath.Join(accountsPath(), "accounts.json"))
	if err != nil {
		return nil, err
	}
	var out []accountRecord
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func Accounts() ([]Account, error) {
	stored, err := records()
	out := make([]Account, 0, len(stored))
	for _, a := range stored {
		out = append(out, a.Account)
	}
	return out, err
}

func SiteAccounts(siteID string) ([]Account, error) {
	accounts, err := Accounts()
	return slices.DeleteFunc(accounts, func(a Account) bool { return a.SiteID != siteID }), err
}

// RebindSiteAccounts preserves passwords and publishes all changed home directories together.
func RebindSiteAccounts(siteID, website, websiteUser string) (int, error) {
	stored, err := records()
	if err != nil {
		return 0, err
	}
	changed := 0
	var home string
	var uid, gid int
	for i := range stored {
		a := &stored[i]
		if a.SiteID != siteID {
			continue
		}
		if home == "" {
			home, uid, gid, err = profile(a.Name, website, websiteUser)
			if err != nil {
				return 0, err
			}
		}
		if a.Home == home && recordHasOwner(a.Record, uid, gid) {
			continue
		}
		record, err := editRecord(a.Record, "", "usermod", a.Name, "-u", strconv.Itoa(uid), "-g", strconv.Itoa(gid), "-d", home)
		if err != nil {
			return 0, fmt.Errorf("更新 FTP 账号 %s 的目录失败: %w", a.Name, err)
		}
		a.Home, a.Record = home, record
		changed++
	}
	if changed > 0 {
		if err := publishAccounts(purePW(), stored); err != nil {
			return 0, err
		}
	}
	return changed, nil
}

// RemoveSiteAccounts deletes only the selected accounts still linked to the site.
func RemoveSiteAccounts(siteID string, names []string) error {
	stored, err := records()
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(stored, func(a accountRecord) bool {
		return a.SiteID == siteID && slices.Contains(names, a.Name)
	})
	if len(stored)-len(kept) != len(names) {
		return fmt.Errorf("所选 FTP 账号已改变，请在应用商店检查账号")
	}
	return publishAccounts(purePW(), kept)
}

func publishAccounts(pw string, accounts []accountRecord) error {
	stage, err := os.MkdirTemp(root(), ".accounts-")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(stage)
		}
	}()
	data, err := json.Marshal(accounts)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "accounts.json"), data, 0o600); err != nil {
		return err
	}
	var enabled strings.Builder
	for _, a := range accounts {
		if a.Enabled {
			enabled.WriteString(a.Record + "\n")
		}
	}
	source, db := filepath.Join(stage, "users.txt"), filepath.Join(stage, "users.pdb")
	if err := os.WriteFile(source, []byte(enabled.String()), 0o600); err != nil {
		return err
	}
	if err := command(io.Discard, 15*time.Second, "", pw, "mkdb", db, "-f", source); err != nil {
		return fmt.Errorf("无法生成 Pure-FTPd 账号数据库: %w", err)
	}
	if err := os.Chmod(db, 0o600); err != nil {
		return err
	}
	if err := os.Remove(source); err != nil {
		return err
	}
	old, _ := os.Readlink(accountsPath())
	if err := switchLink(accountsPath(), stage); err != nil {
		return err
	}
	committed = true
	if filepath.Dir(old) == root() && strings.HasPrefix(filepath.Base(old), ".accounts-") {
		_ = os.RemoveAll(old)
	}
	return nil
}

func passwordValid(password string) bool {
	return len(password) >= 8 && len(password) <= 128 && utf8.ValidString(password) &&
		strings.IndexFunc(password, unicode.IsControl) == -1
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func profile(name, website, websiteUser string) (home string, uid, gid int, err error) {
	uid, gid, err = ensureUser(ftpUser, io.Discard)
	if err != nil {
		return "", 0, 0, err
	}
	if website == "" {
		home = filepath.Join(HomeBase(), name)
		if err := os.Mkdir(home, 0o750); err == nil {
			if err := os.Chown(home, uid, gid); err != nil {
				_ = os.Remove(home)
				return "", 0, 0, err
			}
		} else if !os.IsExist(err) {
			return "", 0, 0, err
		}
		st, err := os.Lstat(home)
		if err != nil || !st.IsDir() {
			return "", 0, 0, fmt.Errorf("FTP 专用目录不可用")
		}
		return home, uid, gid, nil
	}
	home, err = filepath.EvalSymlinks(website)
	if err != nil || !filepath.IsAbs(home) || strings.ContainsAny(home, ":\r\n\x00") {
		return "", 0, 0, fmt.Errorf("网站根目录不可用")
	}
	data, err := filepath.EvalSymlinks(config.DataDir())
	if err != nil {
		return "", 0, 0, err
	}
	if within(home, data) || within(data, home) && !within(filepath.Join(data, "websites", "roots"), home) {
		return "", 0, 0, fmt.Errorf("FTP 根目录不能包含面板的内部数据")
	}
	for _, sys := range []string{"/etc", "/root", "/boot", "/proc", "/sys", "/dev", "/run", "/usr", "/bin", "/sbin", "/lib", "/var/lib"} {
		if within(sys, home) || within(home, sys) {
			return "", 0, 0, fmt.Errorf("FTP 根目录不能包含系统目录")
		}
	}
	st, err := os.Stat(home)
	if err != nil || !st.IsDir() {
		return "", 0, 0, fmt.Errorf("网站根目录不可用")
	}
	for parent := filepath.Dir(home); parent != "/"; parent = filepath.Dir(parent) {
		info, err := os.Stat(parent)
		if err != nil {
			return "", 0, 0, err
		}
		ownerUID, _ := owner(info)
		if ownerUID != 0 || info.Mode().Perm()&0o022 != 0 {
			return "", 0, 0, fmt.Errorf("网站上级目录须由 root 管理，避免 FTP 根目录被替换")
		}
	}
	if websiteUser != "" {
		account, err := user.Lookup(websiteUser)
		if err != nil {
			return "", 0, 0, fmt.Errorf("找不到网站运行用户 %s", websiteUser)
		}
		uid, uidErr := strconv.Atoi(account.Uid)
		gid, gidErr := strconv.Atoi(account.Gid)
		if uidErr != nil || gidErr != nil || uid < 100 || gid < 100 {
			return "", 0, 0, fmt.Errorf("网站运行用户 %s 无法用于 FTP", websiteUser)
		}
		return home, uid, gid, nil
	}
	if siteUID, siteGID := owner(st); siteUID >= 100 && siteGID >= 100 {
		uid, gid = siteUID, siteGID
	}
	return home, uid, gid, nil
}

func recordHasOwner(record string, uid, gid int) bool {
	fields := strings.SplitN(record, ":", 5)
	return len(fields) >= 4 && fields[2] == strconv.Itoa(uid) && fields[3] == strconv.Itoa(gid)
}

func editRecord(existing, password string, args ...string) (string, error) {
	f, err := os.CreateTemp(root(), ".passwd-")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if existing != "" {
		existing += "\n"
	}
	_, writeErr := f.WriteString(existing)
	closeErr := f.Close()
	if writeErr != nil {
		return "", writeErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, purePW(), append(args, "-f", f.Name())...)
	cmd.Env = util.ChildEnv()
	if password != "" {
		cmd.Stdin = strings.NewReader(password + "\n" + password + "\n")
	}
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("Pure-FTPd 无法更新虚拟账号: %w", err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	record := strings.TrimRight(string(data), "\r\n")
	fields := strings.Split(record, ":")
	if len(fields) < 6 || fields[0] != args[1] || fields[1] == "" ||
		strings.ContainsAny(record, "\r\n") {
		return "", fmt.Errorf("Pure-FTPd 虚拟账号记录无效")
	}
	return record, nil
}

// ChangeAccount applies a create, edit, enable/disable, or delete in one DB switch.
func ChangeAccount(action, name, password, siteID, website, websiteUser string, enabled bool) error {
	if !accountName.MatchString(name) || strings.EqualFold(name, "anonymous") ||
		strings.EqualFold(name, "ftp") || strings.EqualFold(name, "root") {
		return fmt.Errorf("FTP 用户名须为 1 到 32 位字母、数字、点、下划线或连字符")
	}
	if (action == "add" || password != "") && !passwordValid(password) {
		return fmt.Errorf("FTP 密码须为 8 到 128 字节且不能包含控制字符")
	}
	stored, err := records()
	if err != nil {
		return err
	}
	index := -1
	for i, entry := range stored {
		if entry.Name == name {
			index = i
			break
		}
	}
	if action == "add" && index >= 0 {
		return fmt.Errorf("FTP 用户名已存在")
	}
	if action != "add" && index < 0 {
		return fmt.Errorf("FTP 用户不存在")
	}
	switch action {
	case "add":
		home, uid, gid, err := profile(name, website, websiteUser)
		if err != nil {
			return err
		}
		record, err := editRecord("", password, "useradd", name, "-u", strconv.Itoa(uid), "-g", strconv.Itoa(gid), "-d", home)
		if err != nil {
			return err
		}
		index = len(stored)
		stored = append(stored, accountRecord{
			Account: Account{Name: name, Home: home, SiteID: siteID, Enabled: true},
			Record:  record,
		})
	case "edit":
		a := &stored[index]
		if siteID != a.SiteID || websiteUser != "" || website != "" && filepath.Clean(website) != a.Home {
			home, uid, gid, err := profile(name, website, websiteUser)
			if err != nil {
				return err
			}
			if a.Home != home || !recordHasOwner(a.Record, uid, gid) {
				record, err := editRecord(a.Record, "", "usermod", name, "-u", strconv.Itoa(uid), "-g", strconv.Itoa(gid), "-d", home)
				if err != nil {
					return err
				}
				a.Home, a.Record = home, record
			}
			a.SiteID = siteID
		}
		if password != "" {
			record, err := editRecord(a.Record, password, "passwd", name)
			if err != nil {
				return err
			}
			a.Record = record
		}
	case "toggle":
		stored[index].Enabled = enabled
	case "delete":
		stored = append(stored[:index], stored[index+1:]...)
	default:
		return fmt.Errorf("不支持的 FTP 账号操作")
	}
	if password != "" && (action == "add" || action == "edit") {
		cipher, err := passwordCipher(true)
		if err != nil {
			return fmt.Errorf("无法保存 FTP 密码: %w", err)
		}
		stored[index].EncryptedPassword = cipher.Seal(nil, nil, []byte(password), []byte(name))
	}
	return publishAccounts(purePW(), stored)
}
