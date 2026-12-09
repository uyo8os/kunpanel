//go:build linux

package terminalx

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/creack/pty"

	"kunpanel/internal/logsx"
)

func SiteTerminalAvailable() bool { return os.Geteuid() == 0 }

// HandleSite starts the shell using the site's PHP worker identity and a
// clean environment. The panel's environment and home are never inherited.
func HandleSite(w http.ResponseWriter, r *http.Request, site, directory, username, php string) {
	cmd, err := siteShell(directory, username, php)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1 << 20)
	fail := func(err error) {
		_ = writeMsg(conn, wsMessage{T: "o", D: base64.StdEncoding.EncodeToString([]byte("无法启动站点终端：" + err.Error() + "\r\n"))})
	}
	home, err := os.MkdirTemp("", "kunpanel-site-terminal-")
	if err != nil {
		fail(err)
		return
	}
	defer os.RemoveAll(home)
	credential := cmd.SysProcAttr.Credential
	if err := os.Chown(home, int(credential.Uid), int(credential.Gid)); err != nil {
		fail(err)
		return
	}
	cmd.Env = append(cmd.Env, "HOME="+home, "COMPOSER_HOME="+filepath.Join(home, "composer"))
	ptmx, err := pty.Start(cmd)
	if err != nil {
		fail(err)
		return
	}
	logsx.AppendOp(r.RemoteAddr, "打开", "站点终端", site, 200)
	sess := &terminalSession{conn: conn, ptmx: ptmx, cmd: cmd, resize: true}
	sess.pump()
}

func siteShell(directory, username, php string) (*exec.Cmd, error) {
	bin := filepath.Dir(php)
	if !SiteTerminalAvailable() || !filepath.IsAbs(directory) || !filepath.IsAbs(php) || strings.Contains(bin, ":") {
		return nil, fmt.Errorf("站点终端运行环境无效")
	}
	account, err := user.Lookup(username)
	if err != nil {
		return nil, err
	}
	uid, uidErr := strconv.ParseUint(account.Uid, 10, 32)
	gid, gidErr := strconv.ParseUint(account.Gid, 10, 32)
	if uidErr != nil || gidErr != nil || uid == 0 || gid == 0 {
		return nil, fmt.Errorf("站点终端需要非特权的 PHP 运行用户")
	}
	gids, err := account.GroupIds()
	if err != nil {
		return nil, err
	}
	groups := make([]uint32, 0, len(gids))
	for _, id := range gids {
		number, err := strconv.ParseUint(id, 10, 32)
		if err != nil || number == 0 {
			return nil, fmt.Errorf("站点终端的用户组无效")
		}
		groups = append(groups, uint32(number))
	}
	cmd := exec.Command("/bin/sh", "-i")
	cmd.Dir = directory
	cmd.Env = []string{"PATH=" + bin + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "TERM=xterm-256color", "LANG=C.UTF-8", "USER=" + username, "LOGNAME=" + username, "PS1=$ "}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: groups}}
	return cmd, nil
}
