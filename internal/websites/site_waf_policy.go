package websites

import (
	"encoding/base64"
	"encoding/json"
	"strconv"

	"kunpanel/internal/nativenginx"
)

// SiteWAFPolicy stores only the settings that override the global policy.
type SiteWAFPolicy struct {
	RuleGroups     map[string]bool `json:"rule_groups,omitempty"`
	UploadEnabled  *bool           `json:"upload_enabled,omitempty"`
	CCEnabled      *bool           `json:"cc_enable,omitempty"`
	CCMode         string          `json:"cc_mode,omitempty"`
	CCLimit        *int            `json:"cc_limit,omitempty"`
	CCInterval     *int            `json:"cc_interval,omitempty"`
	CCClearTTL     *int            `json:"cc_clear_ttl,omitempty"`
	IPBanEnabled   *bool           `json:"ip_ban_enable,omitempty"`
	IPBanThreshold *int            `json:"ip_ban_threshold,omitempty"`
	IPBanDuration  *int            `json:"ip_ban_duration,omitempty"`
}

func UpdateSiteWAFPolicy(id string, policy *SiteWAFPolicy) error {
	_, err := updateSiteSettings(id, func(site *Site) error {
		site.WAFPolicy = policy
		return nil
	})
	return err
}

func siteWAFDirective(site Site) (string, error) {
	state := "i"
	if site.WAFEnabled != nil {
		if !*site.WAFEnabled {
			return "    set " + nativenginx.SiteWAFVariable + " 0;\n", nil
		}
		state = "1"
	}
	if site.WAFPolicy != nil {
		// The token contains only panel settings and is consumed by the Lua
		// hook of this vhost. The selected server supplies its site identity.
		data, err := json.Marshal(site.WAFPolicy)
		if err != nil {
			return "", err
		}
		token := state + ":" + site.ID + ":" + base64.StdEncoding.EncodeToString(data)
		return "    set " + nativenginx.SiteWAFVariable + " " + strconv.Quote(token) + ";\n", nil
	}
	if state == "1" {
		return "    set " + nativenginx.SiteWAFVariable + " 1;\n", nil
	}
	return "", nil
}
