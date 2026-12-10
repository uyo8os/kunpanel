package plugins

import (
	"fmt"
	"reflect"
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

func SetWafSitePolicy(id string, policy websites.SiteWAFPolicy) error {
	if err := validateWafSitePolicy(policy); err != nil {
		return err
	}
	wafOpMu.Lock()
	defer wafOpMu.Unlock()
	if !wafInstalled() {
		return fmt.Errorf("WAF 插件未安装")
	}
	if _, err := websites.GetSite(id); err != nil {
		return err
	}
	if policy.CCMode != "" && policy.CCMode != "rate" {
		if err := prepareSiteWafChallenge(); err != nil {
			return err
		}
	}
	if len(policy.RuleGroups) == 0 {
		policy.RuleGroups = nil
	}
	if reflect.DeepEqual(policy, websites.SiteWAFPolicy{}) {
		return websites.UpdateSiteWAFPolicy(id, nil)
	}
	return websites.UpdateSiteWAFPolicy(id, &policy)
}

func validateWafSitePolicy(policy websites.SiteWAFPolicy) error {
	rules := defaultRules()
	for rule := range policy.RuleGroups {
		if _, ok := rules[rule]; !ok {
			return fmt.Errorf("未知的 WAF 检测规则组 %q", rule)
		}
	}
	if !validWafCCMode(policy.CCMode) {
		return fmt.Errorf("未知 CC 防御模式")
	}
	for _, setting := range []struct {
		name     string
		value    *int
		min, max int
	}{
		{"CC 请求阈值", policy.CCLimit, 5, 100000},
		{"CC 统计窗口", policy.CCInterval, 1, 3600},
		{"验证有效期", policy.CCClearTTL, 1, 86400},
		{"临时封禁触发次数", policy.IPBanThreshold, 1, 100000},
		{"临时封禁时长", policy.IPBanDuration, 1, 2147483647},
	} {
		if setting.value != nil && (*setting.value < setting.min || *setting.value > setting.max) {
			return fmt.Errorf("%s应在 %d 到 %d 之间", setting.name, setting.min, setting.max)
		}
	}
	return nil
}

func prepareSiteWafChallenge() error {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	conf := loadWafConfig()
	if len(conf.CcSecret) >= 32 {
		return nil
	}
	if err := ensureWafCCSecret(&conf.WafSettings); err != nil {
		return err
	}
	return saveWafConfig(conf)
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
