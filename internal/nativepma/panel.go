package nativepma

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// PanelTransport connects only to the private HTTP socket owned by the panel.
var PanelTransport = &http.Transport{
	DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		dialer := net.Dialer{Timeout: 2 * time.Second}
		return dialer.DialContext(ctx, "unix", PanelSocket())
	},
	ResponseHeaderTimeout: 310 * time.Second,
	DisableKeepAlives:     true,
}

func waitPanelReady() error {
	client := &http.Client{
		Transport: PanelTransport,
		Timeout:   2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	deadline := time.Now().Add(12 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://phpmyadmin/index.php")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		lastErr = err
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("phpMyAdmin 本机入口或 PHP-FPM 未就绪: %w", lastErr)
}

// EnsurePanelAccess also upgrades the generated vhost on the first use of an
// existing installation.
func EnsurePanelAccess() error {
	mu.Lock()
	defer mu.Unlock()
	s, err := ReadSettings()
	if err != nil {
		return err
	}
	if err := validateEnvironment(s); err != nil {
		return err
	}
	return applyNginx(s, waitPanelReady)
}

func HasPublicPassword() bool {
	contents, err := os.ReadFile(accessFile())
	return err == nil && strings.HasPrefix(string(contents), AccessUser+":")
}

func checkPublicPort(s Settings) error {
	address, _ := listenAddress(s)
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("访问端口 %d 不可用: %w", s.Port, err)
	}
	return listener.Close()
}

func SetPublicAccess(enabled bool, port int, password string) (resultErr error) {
	mu.Lock()
	defer mu.Unlock()
	old, err := ReadSettings()
	if err != nil || !ownsFile(unitPath(), serviceMarker) {
		return fmt.Errorf("原生 phpMyAdmin 未安装")
	}
	next := old
	next.PanelOnly = !enabled
	if enabled {
		if port != 0 {
			next.Port = port
		}
		if err := next.Validate(); err != nil {
			return err
		}
		if old.PanelOnly || old.Port != next.Port {
			if err := checkPublicPort(next); err != nil {
				return err
			}
		}
		if !HasPublicPassword() {
			if err := ValidateAccessPassword(password); err != nil {
				return err
			}
			if err := writeAccessPassword(password); err != nil {
				return err
			}
			defer func() {
				if resultErr != nil {
					resultErr = errors.Join(resultErr, os.Remove(accessFile()))
				}
			}()
		} else {
			password = ""
		}
		if err := prepareCertificate(&next); err != nil {
			return err
		}
	}
	if _, err := os.Lstat(nginxPath()); os.IsNotExist(err) {
		return saveSettings(next)
	}
	running := Status() == "running"
	check := func(settings Settings, password string) func() error {
		if !running {
			return nil
		}
		return func() error { return waitReady(settings, password) }
	}
	if err := applyNginx(next, check(next, password)); err != nil {
		return err
	}
	if err := saveSettings(next); err != nil {
		return errors.Join(err, applyNginx(old, check(old, "")))
	}
	return nil
}
