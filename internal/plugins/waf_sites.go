package plugins

import (
	"fmt"
	"slices"

	"kunpanel/internal/websites"
)

func SetWafSite(id string, enabled bool) error {
	wafOpMu.Lock()
	defer wafOpMu.Unlock()
	if !wafInstalled() {
		return fmt.Errorf("WAF 插件未安装")
	}
	return websites.UpdateSiteWAF(id, enabled)
}

// SetWafHost updates the host exemptions used by older API clients.
func SetWafHost(host string, enabled bool) error {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	conf := loadWafConfig()
	conf.SiteOff = slices.DeleteFunc(conf.SiteOff, func(entry string) bool { return entry == host })
	if !enabled {
		conf.SiteOff = append(conf.SiteOff, host)
		slices.Sort(conf.SiteOff)
	}
	return saveWafConfig(conf)
}
