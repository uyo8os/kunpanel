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
	// All vhosts for a managed website share the same trusted site ID, even
	// if the rules themselves come from the global policy.
	token := state + ":" + site.ID + ":"
	if site.WAFPolicy != nil {
		data, err := json.Marshal(site.WAFPolicy)
		if err != nil {
			return "", err
		}
		token += base64.StdEncoding.EncodeToString(data)
	}
	return "    set " + nativenginx.SiteWAFVariable + " " + strconv.Quote(token) + ";\n", nil
}
