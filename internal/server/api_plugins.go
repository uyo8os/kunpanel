package server

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"kunpanel/internal/plugins"
	"kunpanel/internal/taskx"
	"kunpanel/internal/websites"
)

func (s *Server) handlePluginList(w http.ResponseWriter, r *http.Request) {
	OK(w, plugins.List())
}

func (s *Server) handlePluginAction(w http.ResponseWriter, r *http.Request) {
	key, ok := safeID(r.PathValue("key"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法插件标识")
		return
	}
	action := r.PathValue("action")
	var req struct{}
	_ = readJSON(r, &req)

	var run func(w io.Writer) error
	switch {
	case key == "waf" && action == "install":
		run = plugins.InstallWaf
	case key == "waf" && action == "uninstall":
		run = plugins.UninstallWaf
	default:
		Fail(w, http.StatusBadRequest, "未知插件或操作")
		return
	}
	// 安装/卸载涉及容器重建与配置重写,放后台任务执行并返回任务 ID 供前端跟踪
	t, err := taskx.M.Start("plugin-"+key+"-"+action, func(log io.Writer) error {
		unlock := lockAppOp("nginx")
		defer unlock()
		if err := run(log); err != nil {
			return err
		}
		invalidateWafInfo()
		return nil
	})
	if err != nil {
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	OK(w, t)
}

var (
	wafInfoMu    sync.Mutex
	wafInfoCache map[string]any
	wafInfoAt    time.Time
)

func invalidateWafInfo() {
	wafInfoMu.Lock()
	wafInfoCache = nil
	wafInfoMu.Unlock()
}

func (s *Server) handleWafInfo(w http.ResponseWriter, r *http.Request) {
	// 3s 缓存:stats 读日志文件 + 状态检测含多次 exec,高频轮询下开销集中
	wafInfoMu.Lock()
	if wafInfoCache != nil && time.Since(wafInfoAt) < 3*time.Second {
		c := wafInfoCache
		wafInfoMu.Unlock()
		OK(w, c)
		return
	}
	wafInfoMu.Unlock()
	list := plugins.List()
	var waf *plugins.Info
	for i := range list {
		if list[i].Key == "waf" {
			waf = &list[i]
		}
	}
	if waf == nil {
		OK(w, map[string]any{"installed": false})
		return
	}
	if waf.Status == "not_installed" {
		OK(w, map[string]any{"installed": false, "runtime": waf.Runtime})
		return
	}
	settings := plugins.GetWafSettings()
	settings.CcSecret = ""
	out := map[string]any{
		"installed": true,
		"active":    waf.Active,
		"runtime":   waf.Runtime,
		"settings":  settings,
		"stats":     plugins.WafStats(),
	}
	wafInfoMu.Lock()
	wafInfoCache = out
	wafInfoAt = time.Now()
	wafInfoMu.Unlock()
	OK(w, out)
}

func (s *Server) handleWafSettings(w http.ResponseWriter, r *http.Request) {
	var st plugins.WafSettings
	if err := readJSON(r, &st); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if !wafInstalledNow() {
		Fail(w, http.StatusBadRequest, "WAF 插件未安装")
		return
	}
	// 自定义规则校验:正则可编译 + ReDoS 启发式 + 数量/长度上限
	for i, cr := range st.CustomRules {
		if err := plugins.ValidateRulePublic(cr.Pattern); err != nil {
			Fail(w, http.StatusBadRequest, fmt.Sprintf("自定义规则 #%d 无效: %v", i+1, err))
			return
		}
		if len(cr.Label) > 60 {
			Fail(w, http.StatusBadRequest, fmt.Sprintf("自定义规则 #%d 标签过长", i+1))
			return
		}
	}
	if len(st.CustomRules) > 100 {
		Fail(w, http.StatusBadRequest, "自定义规则最多 100 条")
		return
	}
	if err := plugins.SaveWafSettings(st); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	invalidateWafInfo()
	current := plugins.GetWafSettings()
	current.CcSecret = ""
	OK(w, map[string]any{"active": current.Enabled, "settings": current})
}

func (s *Server) handleWafBans(w http.ResponseWriter, r *http.Request) {
	OK(w, plugins.ListWafBans(r.Context()))
}

func (s *Server) handleWafRelease(w http.ResponseWriter, r *http.Request) {
	var row plugins.WafBan
	if err := readJSON(r, &row); err != nil {
		Fail(w, http.StatusBadRequest, "无效的封禁条目")
		return
	}
	if err := plugins.ReleaseWafBan(r.Context(), row); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	invalidateWafInfo()
	if row.Kind == "manual" {
		current := plugins.GetWafSettings()
		current.CcSecret = ""
		OK(w, map[string]any{"settings": current})
		return
	}
	OK(w, nil)
}

func (s *Server) handleWafSites(w http.ResponseWriter, r *http.Request) {
	sites, err := websites.List()
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	settings := plugins.GetWafSettings()
	legacy := make(map[string]bool, len(settings.SiteOff))
	for _, host := range settings.SiteOff {
		legacy[host] = true
	}
	type siteStatus struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Domains     []string `json:"domains"`
		Port        int      `json:"port"`
		SiteEnabled bool     `json:"site_enabled"`
		Enabled     bool     `json:"enabled"`
		Legacy      bool     `json:"legacy_exemptions,omitempty"`
	}
	rows := make([]siteStatus, 0, len(sites))
	for _, site := range sites {
		domains := strings.Fields(site.Domain)
		for _, sub := range site.Subs {
			domains = append(domains, sub.SubDomain)
		}
		row := siteStatus{
			ID: site.ID, Name: site.Alias, Domains: domains, Port: site.Port, SiteEnabled: site.Enabled,
			Enabled: site.WAFEnabled == nil || *site.WAFEnabled,
		}
		if site.WAFEnabled == nil {
			for _, host := range domains {
				row.Legacy = row.Legacy || legacy[strings.ToLower(host)]
			}
		}
		rows = append(rows, row)
	}
	OK(w, map[string]any{"global_enabled": settings.Enabled, "sites": rows})
}

func (s *Server) handleWafSiteSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "无效的网站标识")
		return
	}
	if r.Method == http.MethodPut {
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		var policy websites.SiteWAFPolicy
		if err := readJSON(r, &policy); err != nil {
			Fail(w, http.StatusBadRequest, "无效的站点 WAF 设置")
			return
		}
		if err := plugins.SetWafSitePolicy(id, policy); err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	settings := plugins.GetWafSettings()
	policy := site.WAFPolicy
	if policy == nil {
		policy = &websites.SiteWAFPolicy{}
	}
	OK(w, map[string]any{"policy": policy, "defaults": map[string]any{
		"rule_groups": settings.RuleGroups, "upload_enabled": true,
		"cc_enable": settings.CcEnable, "cc_mode": settings.CcMode, "cc_limit": settings.CcLimit,
		"cc_interval": settings.CcInterval, "cc_clear_ttl": settings.CcClearTTL,
		"ip_ban_enable": settings.IpBanEnable, "ip_ban_threshold": settings.IpBanThreshold,
		"ip_ban_duration": settings.IpBanDuration,
	}})
}

func wafInstalledNow() bool {
	for _, p := range plugins.List() {
		if p.Key == "waf" && p.Status == "installed" {
			return true
		}
	}
	return false
}

func (s *Server) handleWafLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	values := r.URL.Query()
	if values.Has("page") {
		query := plugins.WafLogQuery{
			Page: atoiDefault(values.Get("page"), 1), PageSize: atoiDefault(values.Get("page_size"), 100),
			IP: values.Get("ip"), Rule: values.Get("rule"), SiteID: values.Get("site_id"),
		}
		query.Before, _ = strconv.ParseInt(values.Get("before"), 10, 64)
		if query.SiteID != "" {
			if _, ok := safeID(query.SiteID); !ok {
				Fail(w, http.StatusBadRequest, "无效的网站标识")
				return
			}
			if _, err := websites.GetSite(query.SiteID); err != nil {
				Fail(w, http.StatusNotFound, err.Error())
				return
			}
		}
		page, err := plugins.QueryWafLogs(r.Context(), query)
		if err != nil {
			Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		OK(w, page)
		return
	}
	n := atoiDefault(values.Get("n"), 200)
	list, err := plugins.WafLogs(n)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []plugins.WafLogEntry{}
	}
	OK(w, list)
}

func (s *Server) handleWafLogsClear(w http.ResponseWriter, r *http.Request) {
	if err := plugins.ClearWafLogs(); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, nil)
}

func (s *Server) handleWafStats(w http.ResponseWriter, r *http.Request) {
	OK(w, plugins.WafStats())
}

// ---------- WAF Apache 防护(PHP 容器 ModSecurity) ----------

func (s *Server) handleWafApacheGet(w http.ResponseWriter, r *http.Request) {
	OK(w, plugins.ApacheWafStatus())
}

func (s *Server) handleWafApacheSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if !wafInstalledNow() {
		Fail(w, http.StatusBadRequest, "WAF 插件未安装")
		return
	}
	if err := plugins.ApacheWafToggle(req.Enabled); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, plugins.ApacheWafStatus())
}
