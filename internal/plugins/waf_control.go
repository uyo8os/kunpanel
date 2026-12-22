package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func wafControlPath() string { return filepath.Join(wafDir(), "control", "bans.sock") }

// Nginx creates the listener as master. Workers inherit its fd, but website
// processes cannot traverse the private directory to connect to the listener.
func withWafControl(base []byte, native bool) ([]byte, error) {
	dir := filepath.Dir(wafControlPath())
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("WAF 管理目录无效")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	ctrl, err := assets.ReadFile("wafassets/control.conf")
	if err != nil {
		return nil, err
	}
	if native {
		ctrl = bytes.ReplaceAll(ctrl, []byte(`"unix:/usr/local/kunwaf/control/bans.sock"`), []byte(strconv.Quote("unix:"+wafControlPath())))
	}
	const start, end = "# KunPanel WAF local ban management", "# End KunPanel WAF local ban management"
	block := append(ctrl, []byte("\n"+end+"\n")...)
	if i := bytes.Index(base, []byte(start)); i >= 0 {
		j := bytes.Index(base[i:], []byte(end+"\n"))
		if j < 0 {
			return nil, fmt.Errorf("WAF 管理配置不完整")
		}
		return bytes.Join([][]byte{base[:i], block, base[i+j+len(end)+1:]}, nil), nil
	}
	return bytes.Join([][]byte{base, block}, []byte("\n")), nil
}

// The panel never forwards a caller-provided path or address to Nginx.
func wafRuntimeBans(ctx context.Context, release *WafBan) ([]WafBan, error) {
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", wafControlPath())
	}}
	client := http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	method := http.MethodGet
	var body io.Reader
	if release != nil {
		method = http.MethodPost
		data, err := json.Marshal(map[string]string{"scope": release.Scope, "ip": release.IP, "id": release.ID})
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost/bans", body)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法读取临时封禁，请检查 Nginx 运行状态及 WAF 配置")
	}
	defer resp.Body.Close()
	if release != nil {
		if resp.StatusCode == 204 {
			return nil, nil
		}
		if resp.StatusCode == 409 {
			return nil, errBanChanged
		}
		return nil, fmt.Errorf("临时解封失败（%d）", resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("读取临时封禁失败（%d）", resp.StatusCode)
	}
	dec := json.NewDecoder(resp.Body)
	var rows []WafBan
	for {
		var row WafBan
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, fmt.Errorf("临时封禁数据不完整，请刷新")
		}
		row.Kind = "temporary"
		rows = append(rows, row)
	}
}
