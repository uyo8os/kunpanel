package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

type WafBan struct {
	Kind    string `json:"kind"`
	IP      string `json:"ip"`
	Scope   string `json:"scope,omitempty"`
	Host    string `json:"host,omitempty"`
	Port    int    `json:"port,omitempty"`
	Reason  string `json:"reason,omitempty"`
	ID      string `json:"id,omitempty"`
	Start   int64  `json:"start"`
	Expires int64  `json:"expires"`
}

type WafBanList struct {
	Now          int64     `json:"now"`
	Items        []WafBan  `json:"items"`
	RuntimeError string    `json:"runtime_error,omitempty"`
	LastRun      time.Time `json:"last_run,omitzero"`
	Enabled      bool      `json:"enabled"`
	Mode         string    `json:"mode"`
}

func (c *wafConfigFile) trackManualBans(next []string, now int64) {
	starts := make(map[string]int64, len(next))
	for _, ip := range next {
		if !slices.Contains(c.IpBlack, ip) {
			starts[ip] = now
		} else if start := c.ManualBanStart[ip]; start != 0 {
			starts[ip] = start
		}
	}
	c.ManualBanStart = starts
}

func (c *wafConfigFile) expireBans(now int64) bool {
	old := len(c.AutoReset)
	maps.DeleteFunc(c.AutoReset, func(_ string, t int64) bool { return t < now-86400 })
	n := len(c.AutoBlackList)
	c.AutoBlackList = slices.DeleteFunc(c.AutoBlackList, func(ip string) bool {
		until := c.AutoBanExpires[ip]
		if until == 0 || until > now {
			return false
		}
		delete(c.AutoBanStart, ip)
		delete(c.AutoBanExpires, ip)
		c.resetHits(ip, until)
		return true
	})
	return n != len(c.AutoBlackList) || old != len(c.AutoReset)
}

func ListWafBans(ctx context.Context) WafBanList {
	wafSettingsMu.Lock()
	c := loadWafConfig()
	wafSettingsMu.Unlock()
	now := time.Now().Unix()
	out := WafBanList{Now: now, Items: []WafBan{}, LastRun: c.AutoBanLastRun, Enabled: c.Enabled, Mode: c.Mode}
	seen := map[string]bool{}
	for _, ip := range c.IpBlack {
		if !seen[ip] {
			out.Items = append(out.Items, WafBan{Kind: "manual", IP: ip, Start: c.ManualBanStart[ip]})
			seen[ip] = true
		}
	}
	for _, ip := range c.AutoBlackList {
		expiry := c.AutoBanExpires[ip]
		if expiry == 0 || expiry > now {
			out.Items = append(out.Items, WafBan{Kind: "auto", IP: ip, Start: c.AutoBanStart[ip], Expires: expiry})
		}
	}
	rows, err := wafRuntimeBans(ctx, nil)
	if err != nil {
		out.RuntimeError = err.Error()
	} else {
		out.Items = append(out.Items, rows...)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Start != b.Start {
			return a.Start > b.Start
		}
		if a.IP != b.IP {
			return a.IP < b.IP
		}
		return a.Scope < b.Scope
	})
	return out
}

var errBanChanged = errors.New("封禁已解除、到期或发生变化，请刷新清单")
var banScope = regexp.MustCompile(`^(site|vhost):[A-Za-z0-9_.-]{1,128}:$`)

func ReleaseWafBan(ctx context.Context, row WafBan) error {
	if row.IP == "" || len(row.IP) > 200 {
		return fmt.Errorf("无效的封禁条目")
	}
	if row.Kind == "temporary" {
		if !banScope.MatchString(row.Scope) || row.ID == "" || len(row.ID) > 64 ||
			netipAddrInvalid(row.IP) {
			return fmt.Errorf("无效的临时封禁")
		}
		_, err := wafRuntimeBans(ctx, &row)
		return err
	}
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	c := loadWafConfig()
	switch row.Kind {
	case "manual":
		if !slices.Contains(c.IpBlack, row.IP) || c.ManualBanStart[row.IP] != row.Start {
			return errBanChanged
		}
		previous := *c
		c.IpBlack = slices.DeleteFunc(slices.Clone(c.IpBlack), func(ip string) bool { return ip == row.IP })
		c.ManualBanStart = maps.Clone(c.ManualBanStart)
		delete(c.ManualBanStart, row.IP)
		if err := saveWafConfig(c); err != nil {
			return err
		}
		if err := applyApacheWafRules(c.WafSettings); err != nil {
			return errors.Join(err, saveWafConfig(&previous))
		}
		return nil
	case "auto":
		if !slices.Contains(c.AutoBlackList, row.IP) || c.AutoBanStart[row.IP] != row.Start {
			return errBanChanged
		}
		c.AutoBlackList = slices.DeleteFunc(c.AutoBlackList, func(ip string) bool { return ip == row.IP })
		delete(c.AutoBanStart, row.IP)
		delete(c.AutoBanExpires, row.IP)
		c.resetHits(row.IP, time.Now().Unix())
		return saveWafConfig(c)
	default:
		return fmt.Errorf("未知的封禁来源")
	}
}

func netipAddrInvalid(ip string) bool {
	_, err := netip.ParseAddr(ip)
	return err != nil || strings.Contains(ip, "%")
}
