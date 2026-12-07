package nativenginx

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type LoadStats struct {
	Active   uint64 `json:"active"`
	Accepted uint64 `json:"accepted"`
	Handled  uint64 `json:"handled"`
	Requests uint64 `json:"requests"`
	Reading  uint64 `json:"reading"`
	Writing  uint64 `json:"writing"`
	Waiting  uint64 `json:"waiting"`
}

func ReadLoad(ctx context.Context) (LoadStats, error) {
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", statusSocket())
		},
	}
	client := http.Client{Transport: transport, Timeout: 2 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/nginx_status", nil)
	if err != nil {
		return LoadStats{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return LoadStats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return LoadStats{}, fmt.Errorf("统计端点返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return LoadStats{}, err
	}
	return parseLoad(string(body))
}

func parseLoad(body string) (LoadStats, error) {
	var stats LoadStats
	_, err := fmt.Sscanf(strings.TrimSpace(body),
		"Active connections: %d\n server accepts handled requests\n %d %d %d\n Reading: %d Writing: %d Waiting: %d",
		&stats.Active, &stats.Accepted, &stats.Handled, &stats.Requests, &stats.Reading, &stats.Writing, &stats.Waiting)
	if err != nil {
		return LoadStats{}, fmt.Errorf("Nginx 统计数据格式无效")
	}
	return stats, nil
}

func HasStatusServer(conf string) bool {
	listener, err := statusListener()
	return err == nil && strings.Contains(conf, "listen "+listener+";")
}

func PrepareStatusSocket() error {
	dir := filepath.Dir(statusSocket())
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return fmt.Errorf("Nginx 统计目录须为权限 0700 的普通目录")
	}
	return nil
}
