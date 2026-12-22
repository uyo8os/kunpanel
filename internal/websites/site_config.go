package websites

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/util"
)

func siteConfigPath(site Site) string {
	path := filepath.Join(confDir(), site.ID+".conf")
	if !site.Enabled {
		// Only *.conf files are included by Nginx.
		path += ".disabled"
	}
	return path
}

func syncSiteWAF(site Site, mode ReloadMode) (func() error, error) {
	if _, err := os.Lstat(siteConfigPath(site)); os.IsNotExist(err) {
		if !site.Enabled {
			return nil, nil
		}
		if err := writeConf(&site); err != nil {
			return nil, err
		}
		return func() error { return os.Remove(siteConfigPath(site)) }, nil
	} else if err != nil {
		return nil, err
	}
	hook := "    access_by_lua_file /usr/local/kunwaf/waf.lua;\n"
	if mode.Target == ManagedNginxBinary() {
		hook = "    access_by_lua_file " + strconv.Quote(nativenginx.WAFScriptPath()) + ";\n"
	}
	afterHook := wafAccessDirective(mode)
	beforeHook := hook
	if afterHook != "" {
		beforeHook = ""
	}
	before, err := renderSiteConfWithWAF(site, mode, beforeHook)
	if err != nil {
		return nil, err
	}
	after, err := renderSiteConfWithWAF(site, mode, afterHook)
	if err != nil {
		return nil, err
	}
	return patchSiteConfig(site, before, after, false)
}

// patchSiteConfig must be called with mu held. It preserves the live file
// and applies only the differences between the old and new panel settings.
func patchSiteConfig(site Site, before, after string, reload bool) (func() error, error) {
	return editSiteConfig(site, reload, func(active string) (string, error) {
		return nativenginx.ApplySiteSettings(active, before, after)
	})
}

func editSiteConfig(site Site, reload bool, edit func(string) (string, error)) (func() error, error) {
	path := siteConfigPath(site)
	stat, err := os.Lstat(path)
	if os.IsNotExist(err) && !site.Enabled {
		// Older versions discarded disabled vhosts. Generate one on enable.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("站点配置不是普通文件: %s", site.Domain)
	}
	active, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content, err := edit(string(active))
	if err != nil {
		return nil, err
	}
	if DetectNginx().Target == ManagedNginxBinary() && site.Type != "proxy" {
		content, err = nativenginx.ProtectSiteFiles(content)
		if err != nil {
			return nil, err
		}
	}
	if content == string(active) {
		return nil, nil
	}
	if err := util.AtomicWriteString(path, content, stat.Mode().Perm()); err != nil {
		return nil, err
	}
	restore := func() error {
		if err := util.AtomicWrite(path, active, stat.Mode().Perm()); err != nil {
			return err
		}
		if reload && site.Enabled {
			return Reload()
		}
		return nil
	}
	if reload && site.Enabled {
		if err := Reload(); err != nil {
			return nil, errors.Join(err, restore())
		}
	}
	return restore, nil
}

const extraMarker = "    # 站点自定义配置(迁移保真,面板原样注入)\n"
const rewriteMarker = "    # 伪静态/重写规则(由坤面板生成)\n"

func siteFragmentText(marker, content string) string {
	if strings.TrimSpace(content) == "" {
		return ""
	}
	if marker == rewriteMarker {
		return marker + "    " + strings.TrimRight(content, "\n") + "\n"
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return marker + content
}

// Changing an included fragment also changes the rendered vhost. Keep both
// files consistent, including when Nginx rejects the resulting configuration.
func setSiteFragment(id, path, content string, reload bool) error {
	mu.Lock()
	defer mu.Unlock()
	site, err := getSiteLocked(id)
	if err != nil {
		return err
	}
	previous, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if string(previous) == content {
		return nil
	}
	mode := DetectNginx()
	before, err := renderSiteConf(site, mode)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := util.AtomicWriteString(path, content, 0o644); err != nil {
		return err
	}
	after, err := renderSiteConf(site, mode)
	if err == nil {
		marker := rewriteMarker
		insertBefore := ""
		if path == ExtraPath(id) {
			marker = extraMarker
			insertBefore = rewriteMarker
		}
		oldFragment := siteFragmentText(marker, string(previous))
		newFragment := siteFragmentText(marker, content)
		_, err = editSiteConfig(site, reload, func(active string) (string, error) {
			return nativenginx.ApplySiteFragment(active, before, after, oldFragment, newFragment, insertBefore)
		})
	}
	if err != nil {
		if previous == nil {
			return errors.Join(err, os.Remove(path))
		}
		return errors.Join(err, util.AtomicWrite(path, previous, 0o644))
	}
	return nil
}
