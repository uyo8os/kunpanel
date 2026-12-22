// Package plugins 面板插件系统:插件内置在面板二进制中,按需安装/卸载。
// 当前插件:waf —— 基于 OpenResty + Lua 的 Nginx 防火墙(CC/黑白名单/注入检测)。
package plugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"kunpanel/internal/appstore"
	"kunpanel/internal/config"
	"kunpanel/internal/logsx"
	"kunpanel/internal/nativenginx"
	"kunpanel/internal/util"
	"kunpanel/internal/websites"
)

//go:embed wafassets/waf.lua wafassets/kunwaf.conf wafassets/control.conf
var assets embed.FS

// Info 插件描述(对外)
type Info struct {
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Desc         string   `json:"desc"`
	Status       string   `json:"status"` // not_installed / installed
	Active       bool     `json:"active"`
	Requires     []string `json:"requires"`      // 依赖的应用 key
	RequiresNote string   `json:"requires_note"` // 依赖说明(未满足时展示)
	Runtime      string   `json:"runtime"`
}

var wafDir = func() string { return filepath.Join(config.DataDir(), "plugins", "waf") }

func wafSettingsPath() string { return filepath.Join(wafDir(), "config.json") }
func wafLogPath() string {
	if nativenginx.Installed() {
		return filepath.Join(nativeWafLogDir(), "waf.log")
	}
	return filepath.Join(wafDir(), "logs", "waf.log")
}
func wafConfSnippet() string {
	return filepath.Join(config.DataDir(), "websites", "conf.d", "kunwaf.conf")
}
func wafInstalled() bool {
	if nativenginx.Installed() {
		return nativenginx.WAFConfigured() && nativeWafSnippetPresent() &&
			exists(nativenginx.WAFScriptPath()) && exists(wafSettingsPath())
	}
	return !nativeWafSnippetPresent() && exists(wafConfSnippet())
}

// WafActive reports whether WAF is installed and globally enabled.
func WafActive() bool {
	return wafInstalled() && GetWafSettings().Enabled
}

// Init 注入网站模块钩子
func Init() {
	websites.WafEnabled = wafInstalled
	_ = loadWafConfig()
	if err := syncWafLua(); err != nil {
		fmt.Fprintln(os.Stderr, "应用 WAF 更新失败:", err)
	}
	go refreshApacheWafRules()
}

// syncWafLua 更新已安装的引擎和 HTTP 级配置，并重载运行中的网关。
func syncWafLua() error {
	if nativenginx.Installed() {
		if !nativenginx.WAFConfigured() || !nativeWafSnippetPresent() {
			return nil
		}
		return syncWafFiles(func() error {
			if nativenginx.Status() == "running" {
				return websites.Reload()
			}
			return nil
		}, syncNativeWafScript, syncNativeWafSnippet)
	}
	if nativeWafSnippetPresent() {
		return nil
	}
	scriptPath := filepath.Join(wafDir(), "waf.lua")
	if !exists(wafConfSnippet()) && !(exists(scriptPath) && exists(wafSettingsPath())) {
		return nil
	}
	return syncWafFiles(func() error {
		if gatewayContainer() != "" {
			return websites.Reload()
		}
		return nil
	}, func() (func() error, error) {
		return syncContainerWafAsset(scriptPath)
	}, func() (func() error, error) {
		return syncContainerWafAsset(wafConfSnippet())
	})
}

func syncWafFiles(reload func() error, updates ...func() (func() error, error)) error {
	var rollback []func() error
	restore := func(err error) error {
		for i := len(rollback) - 1; i >= 0; i-- {
			err = errors.Join(err, rollback[i]())
		}
		return err
	}
	for _, update := range updates {
		undo, err := update()
		if err != nil {
			return restore(err)
		}
		if undo != nil {
			rollback = append(rollback, undo)
		}
	}
	if len(rollback) == 0 {
		return nil
	}
	if err := reload(); err != nil {
		return restore(err)
	}
	return nil
}

func syncContainerWafAsset(path string) (func() error, error) {
	data, err := assets.ReadFile("wafassets/" + filepath.Base(path))
	if err != nil {
		return nil, err
	}
	if path == wafConfSnippet() {
		data, err = withWafControl(data, false)
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return replaceWafFile(path, data)
}

func replaceWafFile(path string, next []byte) (func() error, error) {
	old, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err := util.AtomicWrite(path, next, 0o644); err != nil {
			return nil, err
		}
		return func() error {
			err := os.Remove(path)
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}, nil
	}
	if err != nil || bytes.Equal(old, next) {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	mode := info.Mode().Perm()
	if err := util.AtomicWrite(path, next, mode); err != nil {
		return nil, err
	}
	return func() error { return util.AtomicWrite(path, old, mode) }, nil
}

// List 插件列表
func List() []Info {
	gwOK := false
	runtime := "container"
	if nativenginx.Installed() {
		runtime = "native"
		gwOK = nativenginx.Status() == "running"
	} else {
		gwOK = gatewayContainer() != ""
	}
	status := "not_installed"
	active := false
	if wafInstalled() {
		status = "installed"
		active = WafActive() && gwOK
	}
	return []Info{{
		Key:          "waf",
		Name:         "Nginx 防火墙 (WAF)",
		Version:      "1.1.0",
		Desc:         "基于 nginx + Lua 的网站防火墙:支持官方 Nginx 一键开启(自动装配 Lua 引擎版 nginx)或 OpenResty;CC 攻击防护、IP/UA 黑白名单、SQL 注入 / XSS / 文件包含 / 命令执行 / 扫描器拦截,带拦截日志与统计看板",
		Status:       status,
		Active:       active,
		Runtime:      runtime,
		Requires:     []string{"nginx"},
		RequiresNote: "需运行中的原生 Nginx 或已有的 Nginx/OpenResty 容器。原生模式首次安装会编译当前 Nginx 版本的 Lua 模块。",
	}}
}

// ---------- WAF 设置 ----------

// WafSettings 面板侧可配置项
type WafSettings struct {
	SettingsVersion string          `json:"settings_version,omitempty"` // API 编辑版本，不写入配置文件
	Enabled         bool            `json:"enabled"`
	Mode            string          `json:"mode"` // block / alert / monitor
	CcEnable        bool            `json:"cc_enable"`
	CcLimit         int             `json:"cc_limit"`
	CcInterval      int             `json:"cc_interval"`
	CcMode          string          `json:"cc_mode"`      // rate(默认限流403) / jump(5秒跳转) / js(JS无感) / cf(CF风格Verifying) / click(点击) / captcha(验证码)
	CcSecret        string          `json:"cc_secret"`    // 挑战令牌签名密钥(自动生成)
	CcClearTTL      int             `json:"cc_clear_ttl"` // 验证通过后的放行时长(秒)
	IpBanEnable     bool            `json:"ip_ban_enable"`
	IpBanThreshold  int             `json:"ip_ban_threshold"`
	IpBanDuration   int             `json:"ip_ban_duration"`
	IpWhite         []string        `json:"ip_white"`
	IpBlack         []string        `json:"ip_black"`
	UrlWhite        []string        `json:"url_white"`
	UaBlack         []string        `json:"ua_black"`
	RuleGroups      map[string]bool `json:"rule_groups"`
	TrustedProxies  []string        `json:"trusted_proxies"`
	RealIPHeader    string          `json:"real_ip_header"`
	BodyLimitMB     int             `json:"body_limit_mb"`
	BlockOverLimit  bool            `json:"block_over_limit"`
	// 蜘蛛白名单:启用的搜索引擎爬虫完全跳过检测(CC 验证也不会拦)
	SpiderWhiteEnable bool     `json:"spider_white_enable"`
	SpiderWhite       []string `json:"spider_white"`
	// SpiderVerifyDNS 严格模式:UA 命中蜘蛛白名单后,再做反向 DNS + 正向确认,
	// 防止攻击者伪造 Googlebot UA 整体绕过 WAF(第三轮审计遗留建议)。默认关闭。
	SpiderVerifyDNS bool `json:"spider_verify_dns"`
	// 危险 HTTP 方法拦截
	MethodBlockEnable bool     `json:"method_block_enable"`
	MethodBlockList   []string `json:"method_block_list"`
	// 自定义检测规则(用户在面板增删,保存即热更新;命中走 拦截/告警/监控 全局模式)
	CustomRules []CustomRule `json:"custom_rules"`
	// 增强防护:空 UA 拦截(常见脚本工具特征)/ HTTP/1.0 请求拦截(扫描器常用)
	EmptyUaBlock bool `json:"empty_ua_block"`
	Http10Block  bool `json:"http10_block"`
	// 站点级 WAF 开关:这些 host 不启用 WAF(纯 API/内网站点)
	SiteOff []string `json:"site_off"`
	// 自动封禁:24 小时内违规次数达阈值的 IP 自动加入持久黑名单(区别于手工维护的 ip_black)
	AutoBanEnable    bool     `json:"auto_ban_enable"`
	AutoBanThreshold int      `json:"auto_ban_threshold"` // 24h 违规次数阈值
	AutoBanHours     int      `json:"auto_ban_hours"`
	AutoBlackList    []string `json:"auto_black_list"` // 自动封禁的 IP(由面板维护,UI 只读)
	// 蜜罐诱捕:访问 honeypot_paths 中路径(如假后台)的 IP 立即长期封禁
	HoneypotEnable bool     `json:"honeypot_enable"`
	HoneypotPaths  []string `json:"honeypot_paths"`
	// 敏感路径限速:对指定 URL 前缀做独立 IP 频率限制(防暴力破解登录/API)
	URLRateRules []URLRateRule `json:"url_rate_rules"`
	// 目录扫描防御:窗口内不同 URI 数量超过阈值自动封禁
	DirscanEnable    bool `json:"dirscan_enable"`
	DirscanThreshold int  `json:"dirscan_threshold"` // 窗口内不同 URI 数量阈值
	DirscanWindow    int  `json:"dirscan_window"`    // 窗口秒数
	// HTTP 方法白名单:仅允许列表内方法(比黑名单更安全)
	MethodWlEnable bool     `json:"method_whitelist_enable"`
	MethodWlList   []string `json:"method_whitelist"`
}

// DefaultRuleGroups 默认规则组(全部启用)
func DefaultRuleGroups() map[string]bool {
	return map[string]bool{"sql": true, "xss": true, "lfi": true, "cmd": true, "scan": true, "webshell": true}
}

// URLRateRule 敏感路径限速规则
type URLRateRule struct {
	Path   string `json:"path"`   // URL 前缀,如 /login
	Limit  int    `json:"limit"`  // 窗口内最大请求次数
	Window int    `json:"window"` // 窗口秒数
}

// CustomRule 用户自定义检测规则
type CustomRule struct {
	Pattern string `json:"pattern"` // PCRE 正则(对 URI/参数/UA/Referer/POST 体扫描)
	Label   string `json:"label"`   // 命中后日志显示的标签(可选)
}

type wafConfigFile struct {
	WafSettings
	Rules          map[string][]string `json:"rules"`
	AutoBanLastRun time.Time           `json:"auto_ban_last_run,omitzero"`
	AutoBanStart   map[string]int64    `json:"auto_ban_start,omitempty"`
	AutoBanExpires map[string]int64    `json:"auto_ban_expires,omitempty"`
	ManualBanStart map[string]int64    `json:"manual_ban_start,omitempty"`
	AutoReset      map[string]int64    `json:"auto_reset,omitempty"`
	CountersReady  bool                `json:"counters_ready,omitempty"`
}

const (
	wafBenchmarkCall = `\bbenchmark\s*\(\s*[^,()]{1,128},\s*[^)\s]`
	wafUnionSelect   = `\bunion\s+(?:(?:all|distinct)\s+)?select\b(?:\s+[\w.*(\x22\x27\x60\[!~+@?:$-]|\s*/\*)`
	wafSQLColumn     = `(?:\*|[\w.\x22\x60\[\]]+(?:\s+as\s+\w+)?)`
	wafSelectFrom    = `\bselect\s+(?:(?:all|distinct)\s+)?` + wafSQLColumn + `(?:\s*,\s*` + wafSQLColumn + `)*\s+from\s+[\w\x22\x60\[(]`
	wafSQLComparison = `\b(?:or|and)\s+\d+\s*=\s*\d+\b`
	wafSleepCall     = `\bsleep\s*\(\s*[^)\s]`
	wafSQLFileOutput = `\binto\s+(?:out|dump)file\b\s+[\x22\x27]`
	wafScriptTag     = `</?\s*script(?:[\s/>]|$)`
	wafEmbeddedTag   = `<\s*(?:(?:iframe|embed|object)(?:[\s/>]|$)|svg\s+on\w+)`
)

// Replace only known built-in signatures in installed configurations.
var wafRuleUpdates = map[string]map[string]string{
	"sql": {
		`union\s+(all\s+)?select`:   wafUnionSelect,
		`select\s+[\w*,\s]+\s+from`: wafSelectFrom,
		`(or|and)\s+\d+\s*=\s*\d+`:  wafSQLComparison,
		`sleep\s*\(`:                wafSleepCall,
		`benchmark\s*\(`:            wafBenchmarkCall,
		`into\s+(out|dump)file`:     wafSQLFileOutput,
	},
	"xss": {
		`<\s*script`:                            wafScriptTag,
		`</\s*script`:                           wafScriptTag,
		`<\s*(iframe|embed|object|svg\s+on\w+)`: wafEmbeddedTag,
		`alert\s*\(`:                            "",
	},
}

// defaultRules 内置检测规则(PCRE,大小写不敏感)
func defaultRules() map[string][]string {
	return map[string][]string{
		"sql": {
			wafUnionSelect,
			wafSelectFrom,
			`insert\s+into`,
			`drop\s+(table|database)`,
			`update\s+\w+\s+set\s`,
			`delete\s+from`,
			`('|%27)\s*(or|and)\s*['\d=]`,
			wafSQLComparison,
			`information_schema`,
			`/\*!`,        // MySQL 内联注释(/*!50000union*/ 类绕过)
			`\(\s*select`, // 子查询注入
			`(or|and)\s+(substring|ascii|ord|mid|left|right|hex|if|elt)\s*\(`, // 盲注提取函数
			wafSleepCall,
			`waitfor\s+delay`,
			wafBenchmarkCall,
			`load_file\s*\(`,
			`(char|chr|hex|unhex|conv)\s*\(`,
			wafSQLFileOutput,
		},
		"webshell": {
			`eval\s*\(\s*\$(_POST|_GET|_REQUEST|GLOBALS)`,
			`assert\s*\(\s*\$(_POST|_GET|_REQUEST)`,
			`(include|require)(\s|\()?\s*\$(_POST|_GET|_REQUEST)`,
			`base64_decode\s*\(\s*(gzinflate|str_rot13|eval|\$)`,
			`preg_replace\s*\(\s*["'].*\/e`,
			`(system|shell_exec|passthru|proc_open|popen)\s*\(`,
			`\$\{(?=.*JQR)`,
			`\b(gzuncompress|str_rot13|array_map|call_user_func|array_filter)\s*\(\s*(base64_decode|\$_(GET|POST|REQUEST|COOKIE))`,
			`<\?php[\s\S]{0,200}(eval|assert|system)\s*\(`,
			`request\.getParameter.*?(Runtime|exec|getRuntime)`,
			`ProcessBuilder|java\.lang\.Runtime`,
			`(Invoke-Expression|IEX\s+\(|DownloadString)`,
		},
		"xss": {
			wafScriptTag,
			`javascript\s*:`,
			`on(error|load|click|mouse\w*|focus|blur)\s*=`,
			wafEmbeddedTag,
			`document\s*\.\s*cookie`,
			`eval\s*\(`,
			`expression\s*\(`,
			`String\.fromCharCode`,
		},
		"lfi": {
			`(\.\./){2,}`,
			`/etc/(passwd|shadow|hosts)`,
			`/proc/self`,
			`boot\.ini`,
			`win\.ini`,
			`php://(input|filter|data)`,
			`data://text`,
			`%2e%2e%2f(%2e%2e%2f)+`,
		},
		"cmd": {
			`;\s*(cat|ls|id|whoami|uname|wget|curl|nc|bash|sh)\s`,
			`\|\s*(nc|bash|sh|cat|id|whoami)\s`,
			`&&\s*(cat|id|whoami|ls)\s`,
			`\$\((cat|id|whoami|uname)\)`,
			`\bwget\s+https?://`,
			`/bin/(ba)?sh\s`,
		},
		"scan": {
			`(sqlmap|nikto|nmap|nessus|acunetix|awvs|havij|dirbuster|dirb|wpscan|whatweb|masscan|zgrab|nuclei)`,
			`(sqlmap|nikto)/[\d.]+`,
		},
		"sensitive": {
			`(^|/|\.)(git|svn|hg)(/|\?|$)`,
			`(^|/)\.env($|\?|\.)`,
			`\.(bak|sql|swp|save|orig|old|dist)($|\?)`,
			`(phpinfo|adminer\.php)`,
			`(^|/)wp-config(\.php)?$`,
			`(^|/)(composer\.(json|lock)|package-lock\.json)($|\?)`,
			`(^|/)\.DS_Store($|\?)`,
		},
	}
}

func defaultWafConfig() *wafConfigFile {
	return &wafConfigFile{
		WafSettings: WafSettings{
			Enabled:          true,
			Mode:             "block",
			CcEnable:         true,
			CcLimit:          120,
			CcInterval:       10,
			IpBanThreshold:   10,
			IpBanDuration:    600,
			DirscanThreshold: 30,
			DirscanWindow:    60,
			BodyLimitMB:      1,
			AutoBanHours:     24,
			AutoBanThreshold: 50,
			// 蜘蛛白名单默认关闭:伪造 Googlebot UA 可豁免 CC;确需开启请在
			// 设置里同时打开「反向 DNS 验证」(规则扫描与封禁不受白名单豁免)
			SpiderWhiteEnable: false,
			SpiderWhite:       []string{"(Googlebot|Baiduspider|bingbot|360Spider|Sogou|YandexBot|Bytespider|DuckDuckBot)"},
			MethodBlockEnable: true,
			MethodBlockList:   []string{"TRACE", "TRACK", "CONNECT"},
			RuleGroups:        DefaultRuleGroups(),
		},
		Rules: defaultRules(),
	}
}

func loadWafConfig() *wafConfigFile {
	b, err := os.ReadFile(wafSettingsPath())
	if err == nil {
		var c wafConfigFile
		if json.Unmarshal(b, &c) == nil {
			if c.Rules == nil {
				c.Rules = defaultRules()
			}
			// 旧版规则迁移:移除内联 (?i) 标志(外部统一已带大小写不敏感,
			// 内联重复会导致 PCRE 编译冲突、整组规则静默失效 —— 第二轮渗透修复)
			migrated := false
			cleaned := make(map[string][]string, len(c.Rules))
			for g, pats := range c.Rules {
				var np []string
				for _, p := range pats {
					if strings.Contains(p, "(?i)") {
						p = strings.ReplaceAll(p, "(?i)", "")
						migrated = true
					}
					if replacement, ok := wafRuleUpdates[g][p]; ok {
						migrated = true
						if replacement == "" || slices.Contains(pats, replacement) || slices.Contains(np, replacement) {
							continue
						}
						p = replacement
					}
					np = append(np, p)
				}
				cleaned[g] = np
			}
			c.Rules = cleaned
			// 新功能迁移:旧配置缺失的规则组/白名单/方法列表补默认值
			// (nil 表示配置里没有该键;显式空数组 [] 保留用户意图不覆盖)
			def := defaultWafConfig()
			if _, ok := c.Rules["sensitive"]; !ok {
				c.Rules["sensitive"] = def.Rules["sensitive"]
				migrated = true
			}
			// 规则迁移(第五轮):webshell 木马检测组,存量配置补默认
			if _, ok := c.Rules["webshell"]; !ok {
				c.Rules["webshell"] = def.Rules["webshell"]
				migrated = true
			}
			// 规则迁移(第三轮渗透修复):sql 组补内联注释/子查询/盲注函数检测,存量配置追加缺失项
			{
				want := []string{`/\*!`, `\(\s*select`, `(or|and)\s+(substring|ascii|ord|mid|left|right|hex|if|elt)\s*\(`}
				have := map[string]bool{}
				for _, p := range c.Rules["sql"] {
					have[p] = true
				}
				for _, p := range want {
					if !have[p] {
						c.Rules["sql"] = append(c.Rules["sql"], p)
						migrated = true
					}
				}
			}
			if c.CcMode == "" {
				// Lua 里空串为真值,'' or "rate" 会返回 '',CC 模式判断全部错位
				c.CcMode = "rate"
				migrated = true
			}
			// 数值缺省迁移:旧配置缺失数值字段时补默认值。
			// 否则 GET 返回 0,POST 回写被校验拒绝,设置页保存永久失败(第四轮修复)
			if c.CcLimit <= 0 {
				c.CcLimit = 120
				migrated = true
			}
			if c.CcInterval <= 0 {
				c.CcInterval = 60
				migrated = true
			}
			if c.IpBanThreshold <= 0 || c.IpBanThreshold > 100000 {
				c.IpBanThreshold = 10
				migrated = true
			}
			if c.IpBanDuration <= 0 || c.IpBanDuration > 2147483647 {
				c.IpBanDuration = 600
				migrated = true
			}
			if c.SpiderWhite == nil {
				c.SpiderWhite = def.SpiderWhite
				migrated = true
			}
			if c.MethodBlockList == nil {
				c.MethodBlockList = def.MethodBlockList
				c.MethodBlockEnable = true
				migrated = true
			}
			// 数值缺省迁移(第六轮):目录扫描/自动封禁阈值。
			// lua 端 tonumber(0) 为 0 而非 nil,`or 默认值` 不会触发:
			// threshold=0 会让目录扫描判定恒真(首个 URI 即封)、封禁阈值恒真
			if c.DirscanThreshold <= 0 {
				c.DirscanThreshold = 30
				migrated = true
			}
			if c.DirscanWindow <= 0 {
				c.DirscanWindow = 60
				migrated = true
			}
			if c.AutoBanHours <= 0 || c.AutoBanHours > 8760 {
				c.AutoBanHours = 24
				migrated = true
			}
			if c.AutoBanThreshold <= 0 || c.AutoBanThreshold > 100000 {
				c.AutoBanThreshold = 50
				migrated = true
			}
			if c.CcClearTTL <= 0 {
				c.CcClearTTL = 3600
				migrated = true
			}
			if migrated {
				_ = saveWafConfig(&c)
			}
			return &c
		}
	}
	return defaultWafConfig()
}

func saveWafConfig(c *wafConfigFile) error {
	// nil 切片归一为空切片:JSON null 会让 Lua 端拿到 truthy userdata
	if c.IpWhite == nil {
		c.IpWhite = []string{}
	}
	if c.TrustedProxies == nil {
		c.TrustedProxies = []string{}
	}
	if c.IpBlack == nil {
		c.IpBlack = []string{}
	}
	if c.UrlWhite == nil {
		c.UrlWhite = []string{}
	}
	if c.UaBlack == nil {
		c.UaBlack = []string{}
	}
	if c.SpiderWhite == nil {
		c.SpiderWhite = []string{}
	}
	if c.MethodBlockList == nil {
		c.MethodBlockList = []string{}
	}
	if c.CustomRules == nil {
		c.CustomRules = []CustomRule{}
	}
	if c.URLRateRules == nil {
		c.URLRateRules = []URLRateRule{}
	}
	if c.MethodWlList == nil {
		c.MethodWlList = []string{}
	}
	if c.SiteOff == nil {
		c.SiteOff = []string{}
	}
	if c.AutoBlackList == nil {
		c.AutoBlackList = []string{}
	}
	if c.RuleGroups == nil {
		c.RuleGroups = DefaultRuleGroups()
	}
	_ = os.MkdirAll(wafDir(), 0o755)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return util.AtomicWrite(wafSettingsPath(), b, 0o644)
}

// GetWafSettings 读取设置(不含规则)
func GetWafSettings() WafSettings {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	c := loadWafConfig()
	now := time.Now().Unix()
	c.AutoBlackList = slices.DeleteFunc(c.AutoBlackList, func(ip string) bool {
		until := c.AutoBanExpires[ip]
		return until != 0 && until <= now
	})
	c.SettingsVersion = c.WafSettings.editVersion()
	return c.WafSettings
}

// Only user-editable settings participate. A scheduled scan must not invalidate
// an open form, but a manual release must not be undone by a stale form.
func (s WafSettings) editVersion() string {
	s.SettingsVersion, s.CcSecret, s.AutoBlackList = "", "", nil
	data, _ := json.Marshal(s)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

var listEntryRe = regexp.MustCompile(`[\r\n\t\x00-\x1f]`)

// methodNameRe 合法 HTTP 方法名(用于黑/白名单条目校验)
var methodNameRe = regexp.MustCompile(`^[A-Z]{3,10}$`)

// nestedQuantRe 拦截嵌套量词(如 (a+)+ ):RE2 可编译但 PCRE 回溯存在风险
var nestedQuantRe = regexp.MustCompile(`[+*]\)[+{*]`)

// validateRuleRegex 单条规则校验:长度/控制字符/正则语法/嵌套量词启发式
func validateRuleRegex(e string) error {
	if len(e) > 200 {
		return fmt.Errorf("单条规则过长(>200 字符)")
	}
	if nestedQuantRe.MatchString(e) {
		return fmt.Errorf("规则含嵌套量词(如 (a+)+),存在回溯风险: %q", e)
	}
	if _, err := regexp.Compile(e); err != nil {
		return fmt.Errorf("规则 %q 不是合法正则: %v", e, err)
	}
	return nil
}

// wafSettingsMu serializes WAF read-modify-write operations.
var wafSettingsMu sync.Mutex

func validWafCCMode(mode string) bool {
	switch mode {
	case "", "rate", "jump", "js", "cf", "slider", "click", "captcha":
		return true
	default:
		return false
	}
}

func ensureWafCCSecret(settings *WafSettings) error {
	if len(settings.CcSecret) >= 32 {
		return nil
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("生成 CC 签名密钥失败：%w", err)
	}
	settings.CcSecret = hex.EncodeToString(b)
	return nil
}

func SaveWafSettings(s WafSettings) error {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	c := loadWafConfig()
	if s.SettingsVersion != "" && s.SettingsVersion != c.WafSettings.editVersion() {
		return fmt.Errorf("WAF 设置或黑名单已变更，请刷新后再保存")
	}
	s.SettingsVersion = ""
	if !s.IpBanEnable {
		if s.IpBanThreshold == 0 {
			s.IpBanThreshold = c.IpBanThreshold
		}
		if s.IpBanDuration == 0 {
			s.IpBanDuration = c.IpBanDuration
		}
	}
	if s.IpBanThreshold < 1 || s.IpBanThreshold > 100000 {
		return fmt.Errorf("临时封禁触发次数应在 1 到 100000 之间")
	}
	if s.IpBanDuration < 1 || s.IpBanDuration > 2147483647 {
		return fmt.Errorf("临时封禁时长应在 1 到 2147483647 秒之间")
	}
	if s.CcLimit < 5 || s.CcLimit > 100000 {
		return fmt.Errorf("CC 阈值应在 5-100000 之间")
	}
	if s.CcInterval < 1 || s.CcInterval > 3600 {
		return fmt.Errorf("CC 统计窗口应在 1-3600 秒之间")
	}
	if !validWafCCMode(s.CcMode) {
		return fmt.Errorf("未知 CC 防御模式")
	}
	if s.CcMode == "" {
		s.CcMode = "rate"
	}
	if s.CcClearTTL <= 0 || s.CcClearTTL > 86400 {
		s.CcClearTTL = 3600
	}
	s.CcSecret = c.CcSecret
	if err := ensureWafCCSecret(&s); err != nil {
		return err
	}
	if s.BodyLimitMB == 0 {
		s.BodyLimitMB = 1
	}
	if s.BodyLimitMB < 1 || s.BodyLimitMB > 16 {
		return fmt.Errorf("请求体检测上限应在 1 到 16 MiB 之间")
	}
	if err := normalizeWafTrustedProxies(&s); err != nil {
		return err
	}
	clean := func(list []string, max int) ([]string, error) {
		if len(list) > max {
			return nil, fmt.Errorf("列表最多 %d 条", max)
		}
		out := make([]string, 0, len(list))
		for _, e := range list {
			e = strings.TrimSpace(listEntryRe.ReplaceAllString(e, ""))
			if e == "" {
				continue
			}
			if err := validateRuleRegex(e); err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	}
	var err error
	if s.IpWhite, err = clean(s.IpWhite, 500); err != nil {
		return fmt.Errorf("IP 白名单: %w", err)
	}
	if s.IpBlack, err = clean(s.IpBlack, 2000); err != nil {
		return fmt.Errorf("IP 黑名单: %w", err)
	}
	if s.UrlWhite, err = clean(s.UrlWhite, 500); err != nil {
		return fmt.Errorf("URL 白名单: %w", err)
	}
	if s.UaBlack, err = clean(s.UaBlack, 500); err != nil {
		return fmt.Errorf("UA 黑名单: %w", err)
	}
	if s.SpiderWhite, err = clean(s.SpiderWhite, 100); err != nil {
		return fmt.Errorf("蜘蛛白名单: %w", err)
	}
	// 危险方法:仅允许大写字母方法名
	methods := make([]string, 0, len(s.MethodBlockList))
	for _, m := range s.MethodBlockList {
		m = strings.ToUpper(strings.TrimSpace(listEntryRe.ReplaceAllString(m, "")))
		if m == "" {
			continue
		}
		if !methodNameRe.MatchString(m) {
			return fmt.Errorf("HTTP 方法不合法: %q", m)
		}
		methods = append(methods, m)
	}
	if len(methods) > 20 {
		return fmt.Errorf("方法列表最多 20 条")
	}
	s.MethodBlockList = methods

	// 方法白名单:同样仅允许大写字母方法名;列表为空时自动关闭开关
	// (lua 端空列表直接放行,开着开关只会造成"已启用却没生效"的误解)
	wl := make([]string, 0, len(s.MethodWlList))
	for _, m := range s.MethodWlList {
		m = strings.ToUpper(strings.TrimSpace(listEntryRe.ReplaceAllString(m, "")))
		if m == "" {
			continue
		}
		if !methodNameRe.MatchString(m) {
			return fmt.Errorf("白名单方法不合法: %q", m)
		}
		wl = append(wl, m)
	}
	if len(wl) > 20 {
		return fmt.Errorf("方法白名单最多 20 条")
	}
	s.MethodWlList = wl
	if len(wl) == 0 {
		s.MethodWlEnable = false
	}

	if !s.AutoBanEnable && s.AutoBanThreshold == 0 {
		s.AutoBanThreshold = c.AutoBanThreshold
	}
	if s.AutoBanThreshold < 1 || s.AutoBanThreshold > 100000 {
		return fmt.Errorf("自动封禁阈值应在 1 到 100000 之间")
	}
	if s.AutoBanHours == 0 {
		s.AutoBanHours = c.AutoBanHours
	}
	if s.AutoBanHours < 1 || s.AutoBanHours > 8760 {
		return fmt.Errorf("自动封禁时长应在 1 到 8760 小时之间")
	}
	// 目录扫描防御参数归一(阈值过小会拦截正常浏览,窗口非法会破坏计数桶)
	if s.DirscanThreshold < 2 || s.DirscanThreshold > 100000 {
		s.DirscanThreshold = 30
	}
	if s.DirscanWindow < 10 || s.DirscanWindow > 86400 {
		s.DirscanWindow = 60
	}
	// 敏感路径限速:条数上限 + 参数归一(path 进 lua 前缀匹配,清理控制字符)
	if len(s.URLRateRules) > 50 {
		return fmt.Errorf("敏感路径限速最多 50 条")
	}
	rules := make([]URLRateRule, 0, len(s.URLRateRules))
	for _, r := range s.URLRateRules {
		r.Path = strings.TrimSpace(listEntryRe.ReplaceAllString(r.Path, ""))
		if r.Path == "" {
			continue
		}
		if len(r.Path) > 200 {
			return fmt.Errorf("限速路径过长: %q", r.Path)
		}
		if r.Limit < 1 || r.Limit > 100000 {
			r.Limit = 10
		}
		if r.Window < 1 || r.Window > 86400 {
			r.Window = 60
		}
		rules = append(rules, r)
	}
	s.URLRateRules = rules

	// 蜜罐路径:前缀匹配用,须以 / 开头;空列表自动关闭
	if len(s.HoneypotPaths) > 50 {
		return fmt.Errorf("蜜罐路径最多 50 条")
	}
	paths := make([]string, 0, len(s.HoneypotPaths))
	for _, p := range s.HoneypotPaths {
		p = strings.TrimSpace(listEntryRe.ReplaceAllString(p, ""))
		if p == "" {
			continue
		}
		if !strings.HasPrefix(p, "/") {
			return fmt.Errorf("蜜罐路径须以 / 开头: %q", p)
		}
		if len(p) > 200 {
			return fmt.Errorf("蜜罐路径过长: %q", p)
		}
		paths = append(paths, p)
	}
	s.HoneypotPaths = paths
	if len(paths) == 0 {
		s.HoneypotEnable = false
	}

	if s.Mode != "block" && s.Mode != "alert" && s.Mode != "monitor" {
		s.Mode = "block"
	}
	s.AutoBlackList = c.AutoBlackList
	previous := *c
	c.trackManualBans(s.IpBlack, time.Now().Unix())
	c.WafSettings = s
	if c.RuleGroups == nil {
		c.RuleGroups = DefaultRuleGroups()
	}
	if err := saveWafConfig(c); err != nil {
		return err
	}
	if err := applyApacheWafRules(s); err != nil {
		return errors.Join(err, saveWafConfig(&previous))
	}
	return nil
}

func normalizeWafTrustedProxies(s *WafSettings) error {
	switch s.RealIPHeader {
	case "", "X-Forwarded-For", "CF-Connecting-IP", "X-Real-IP":
	default:
		return fmt.Errorf("不支持的访客 IP 请求头")
	}
	if len(s.TrustedProxies) > 500 {
		return fmt.Errorf("可信代理最多 500 条")
	}
	proxies := make([]string, 0, len(s.TrustedProxies))
	for _, entry := range s.TrustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" && !addr.IsUnspecified() {
			proxies = append(proxies, addr.Unmap().String())
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil && prefix.Bits() > 0 && !prefix.Addr().Is4In6() {
			proxies = append(proxies, prefix.Masked().String())
			continue
		}
		return fmt.Errorf("无效的可信代理地址或网段 %q", entry)
	}
	if s.RealIPHeader != "" && len(proxies) == 0 {
		return fmt.Errorf("启用访客 IP 请求头前，请至少填写一个可信代理地址或网段")
	}
	s.TrustedProxies = proxies
	return nil
}

// ---------- 安装 / 卸载 ----------

// wafOpMu 串行化 WAF 安装/卸载,防止并发交错破坏站点配置
var wafOpMu sync.Mutex

// InstallWaf 安装 WAF 插件:解包 Lua 引擎 → 写 http 级指令 → 重写站点配置 → 重载 OpenResty
func InstallWaf(w io.Writer) error {
	wafOpMu.Lock()
	defer wafOpMu.Unlock()
	if nativenginx.Installed() {
		return installNativeWaf(w)
	}
	gw := gatewayContainer()
	if gw == "" {
		return fmt.Errorf("未检测到运行中的 Nginx / OpenResty,请先在应用商店安装(WAF 依赖 Lua 规则引擎)")
	}
	// 官方 nginx 镜像不含 Lua 引擎:原位升级为面板自编译的 nginx+Lua 镜像,
	// 容器名/端口/站点配置全部保留(不再把 nginx 替换成 OpenResty)
	if gw == "kun-nginx" {
		if err := UpgradeNginxForWaf(w); err != nil {
			return err
		}
	}
	fmt.Fprintln(w, "[1/4] 释放 WAF 引擎文件 ...")
	_ = os.MkdirAll(filepath.Join(wafDir(), "logs"), 0o755)
	// OpenResty worker 以 nobody 运行,日志目录需对其可写
	_ = os.Chmod(filepath.Join(wafDir(), "logs"), 0o777)
	for _, name := range []string{"waf.lua", "kunwaf.conf"} {
		b, err := assets.ReadFile("wafassets/" + name)
		if err != nil {
			return fmt.Errorf("内置资源缺失: %w", err)
		}
		dst := filepath.Join(wafDir(), name)
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	// http 级指令(shared dict)注入 conf.d
	if _, err := syncContainerWafAsset(wafConfSnippet()); err != nil {
		return err
	}
	// 默认配置(已存在则保留用户设置)
	if _, err := os.Stat(wafSettingsPath()); os.IsNotExist(err) {
		if err := saveWafConfig(defaultWafConfig()); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "[2/4] 确保网关容器挂载 WAF 目录 ...")
	mountKey := "openresty"
	if gw == "kun-nginx" {
		mountKey = "nginx"
	}
	if err := appstore.EnsureNginxMounts(mountKey, w); err != nil {
		return err
	}

	fmt.Fprintln(w, "[3/4] 为全部站点注入防护规则 ...")
	if err := websites.RewriteAllConfs(); err != nil {
		return err
	}

	fmt.Fprintln(w, "[4/4] 重载网关 ...")
	if out, err := ReloadGateway(); err != nil {
		return fmt.Errorf("重载失败: %v: %s", err, tail(out))
	} else if strings.TrimSpace(out) != "" {
		fmt.Fprintln(w, out)
	}
	fmt.Fprintln(w, "✅ WAF 防火墙已安装并生效,可在本页面调整防护策略")
	return nil
}

// UninstallWaf 卸载:移除注入 → 重写站点配置 → 重载 → 删除插件数据(含拦截日志)
func UninstallWaf(w io.Writer) error {
	wafOpMu.Lock()
	defer wafOpMu.Unlock()
	if nativenginx.Installed() {
		return uninstallNativeWaf(w)
	}
	fmt.Fprintln(w, "[1/3] 移除 WAF 注入配置 ...")
	_ = os.Remove(wafConfSnippet())
	if err := websites.RewriteAllConfs(); err != nil {
		return err
	}
	fmt.Fprintln(w, "[2/3] 重载网关 ...")
	if gw := gatewayContainer(); gw != "" {
		out, err := ReloadGateway()
		if w != nil && out != "" {
			fmt.Fprintln(w, out)
		}
		if err != nil {
			return fmt.Errorf("重载失败: %v", err)
		}
	}
	fmt.Fprintln(w, "[3/3] 删除插件数据(含拦截日志)...")
	_ = os.RemoveAll(wafDir())
	fmt.Fprintln(w, "✅ WAF 防火墙已卸载")
	return nil
}

// ---------- 拦截日志 / 统计 ----------

// WafLogEntry 一条拦截记录(与 waf.lua 输出的 JSON 字段对应)
type WafLogEntry struct {
	Time      string `json:"time"`
	IP        string `json:"ip"`
	Host      string `json:"host"`
	SiteID    string `json:"site_id,omitempty"`
	Method    string `json:"method"`
	URI       string `json:"uri"`
	UA        string `json:"ua"`
	Rule      string `json:"rule"`
	Label     string `json:"label"`
	Detail    string `json:"detail"`
	Action    string `json:"action,omitempty"`
	Status    int    `json:"status,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

// Aggregation only needs event metadata. Leave large URI, UA and detail fields
// in the input buffer when reading hourly logs for stats and auto-ban.
type wafLogEvent struct {
	Time      string `json:"time"`
	IP        string `json:"ip"`
	Host      string `json:"host"`
	SiteID    string `json:"site_id"`
	Rule      string `json:"rule"`
	Label     string `json:"label"`
	Action    string `json:"action"`
	RequestID string `json:"request_id"`
}

// WafLogs 读取最近 n 条拦截日志(倒序)
func WafLogs(n int) ([]WafLogEntry, error) {
	if n <= 0 || n > 5000 {
		n = 200
	}
	paths, err := wafLogPaths()
	if err != nil {
		return nil, err
	}
	out := make([]WafLogEntry, 0, n)
	for _, path := range paths {
		if len(out) == n {
			break
		}
		lines := tailLines(path, (n-len(out))*2)
		for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
			var e WafLogEntry
			if json.Unmarshal([]byte(lines[i]), &e) == nil && e.Rule != "" {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// ClearWafLogs 清空拦截日志
func ClearWafLogs() error {
	paths, err := wafLogPaths()
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func wafLogPaths() ([]string, error) {
	legacy := wafLogPath()
	dir := filepath.Dir(legacy)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if _, ok := logsx.WAFLogHour(entry.Name()); ok && entry.Type().IsRegular() {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Slice(paths, func(i, j int) bool {
		// For each hour: .log first, then -<millis>-<request ID>.log
		// newest first, then any pre-upgrade .log.old file.
		return strings.TrimSuffix(paths[i], ".log.old") > strings.TrimSuffix(paths[j], ".log.old")
	})
	return append(paths, legacy, legacy+".old"), nil
}

// PruneWafLogs retains the hourly files that may contribute to the last 24 hours.
func PruneWafLogs(now time.Time) error {
	if err := pruneHits(now); err != nil {
		return err
	}
	paths, err := wafLogPaths()
	if err != nil {
		return err
	}
	cutoff := now.UTC().Add(-24 * time.Hour).Truncate(time.Hour)
	for _, path := range paths {
		if hour, ok := logsx.WAFLogHour(filepath.Base(path)); ok && hour.Before(cutoff) {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

// WafStats 拦截统计:总量 / 今日 / 规则 Top / IP Top / 近 24 小时分布
func WafStats() map[string]any {
	type kv struct {
		K string `json:"k"`
		V int    `json:"v"`
	}
	byRule, byIP := map[string]int{}, map[string]int{}
	hours := make([]int, 24) // hours[23] = 最近一小时
	total, today := 0, 0
	now := time.Now()
	todayStr := now.Format("2006-01-02")
	hourAgo24 := now.Add(-24 * time.Hour)
	_ = walkWafLogs(func(e wafLogEvent) {
		if !e.blocked() {
			return
		}
		total++
		t := wafLogTime(e.Time)
		if t.In(time.Local).Format("2006-01-02") == todayStr {
			today++
		}
		byRule[e.Label]++
		byIP[e.IP]++
		if t.After(hourAgo24) && !t.After(now) {
			idx := 23 - int(now.Sub(t)/time.Hour)
			if idx >= 0 && idx < 24 {
				hours[idx]++
			}
		}
	})
	topN := func(m map[string]int, n int) []kv {
		var l []kv
		for k, v := range m {
			l = append(l, kv{k, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].V > l[j].V })
		if len(l) > n {
			l = l[:n]
		}
		return l
	}
	return map[string]any{
		"total":   total,
		"today":   today,
		"by_rule": topN(byRule, 6),
		"by_ip":   topN(byIP, 6),
		"hours":   hours,
	}
}

func (e wafLogEvent) blocked() bool {
	return e.Rule != "rule_error" && (e.Action == "" || e.Action == "block")
}

func wafLogTime(value string) time.Time {
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t
	}
	t, _ := time.ParseInLocation("2006-01-02 15:04:05", value, time.Local)
	return t
}

// Scan snapshots of retained log files without loading them into memory.
func walkWafLogs(visit func(wafLogEvent)) error {
	buf := make([]byte, 64<<10)
	return walkWafLogFiles(func(file *os.File, size int64) error {
		return reverseWafLogLines(context.Background(), file, size, buf, func(line []byte) {
			var e wafLogEvent
			if len(line) > 0 && json.Unmarshal(line, &e) == nil && e.Rule != "" {
				visit(e)
			}
		})
	})
}

func walkWafLogFiles(visit func(*os.File, int64) error) error {
	// Pin the live file before listing archives. A rotation between ReadDir
	// and Open would otherwise hide an entire segment from this scan.
	livePath := filepath.Join(filepath.Dir(wafLogPath()), "waf-"+time.Now().UTC().Format("2006010215")+".log")
	live, err := openWafLog(livePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var liveInfo os.FileInfo
	if live != nil {
		defer live.Close()
		liveInfo, err = live.Stat()
		if err != nil {
			return err
		}
	}
	paths, err := wafLogPaths()
	if err != nil {
		return err
	}
	if live != nil {
		if err := visit(live, liveInfo.Size()); err != nil {
			return err
		}
	}
	var previousPath string
	var previousInfo os.FileInfo
	for _, path := range paths {
		if live != nil && path == livePath {
			continue
		}
		file, err := openWafLog(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return err
		}
		if (liveInfo != nil && os.SameFile(liveInfo, info)) ||
			(previousInfo != nil && path == previousPath+".old" && os.SameFile(previousInfo, info)) {
			file.Close()
			continue
		}
		previousPath, previousInfo = path, info
		err = visit(file, info.Size())
		file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// tailLines starts with a small read and grows it when records contain long request details.
func tailLines(path string, maxLines int) []string {
	f, err := openWafLog(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	readLimit := min(st.Size(), int64(8<<20))
	readSize := min(readLimit, int64(maxLines)*600)
	if readSize == 0 {
		return nil
	}
	var b []byte
	for {
		b = make([]byte, readSize)
		if _, err = f.ReadAt(b, st.Size()-readSize); err != nil {
			return nil
		}
		if readSize == readLimit || bytes.Count(b, []byte{'\n'}) > maxLines {
			break
		}
		readSize = min(readSize*2, readLimit)
	}
	parts := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if readSize < st.Size() && len(parts) > 0 {
		parts = parts[1:] // 首行大概率被截断,丢弃
	}
	if len(parts) > maxLines {
		parts = parts[len(parts)-maxLines:]
	}
	return parts
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		return s[len(s)-300:]
	}
	return s
}

// ValidateRulePublic 供测试与外部调用的单条规则校验入口
func ValidateRulePublic(pat string) error {
	return validateRuleRegex(pat)
}

// RunWafAutoBan 手动巡检最近 24 小时的违规计数。
func RunWafAutoBan(threshold int) (added, list []string, err error) {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	conf := loadWafConfig()
	if !conf.Enabled || conf.Mode == "monitor" {
		return nil, nil, fmt.Errorf("全局防护已关闭或处于监控模式，自动封禁巡检已暂停")
	}
	if threshold < 0 || threshold > 100000 {
		return nil, nil, fmt.Errorf("自动封禁阈值应在 1 到 100000 之间")
	}
	if threshold > 0 {
		conf.AutoBanEnable = true
		conf.AutoBanThreshold = threshold
	}
	if !conf.AutoBanEnable {
		return nil, nil, fmt.Errorf("自动封禁未启用")
	}
	return scanAndSaveWafAutoBan(conf, time.Now())
}

// RunScheduledWafAutoBan runs a due scan and persists its time across restarts.
func RunScheduledWafAutoBan(now time.Time) error {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	if !wafInstalled() {
		return nil
	}
	conf := loadWafConfig()
	if !conf.Enabled || !conf.AutoBanEnable || conf.Mode == "monitor" {
		hitBuckets = nil
		if conf.expireBans(now.Unix()) {
			return saveWafConfig(conf)
		}
		return nil
	}
	if now.Truncate(time.Minute).Equal(conf.AutoBanLastRun.Truncate(time.Minute)) {
		return nil
	}
	_, _, err := scanAndSaveWafAutoBan(conf, now)
	return err
}

func scanAndSaveWafAutoBan(conf *wafConfigFile, now time.Time) (added, list []string, err error) {
	conf.expireBans(now.Unix())
	counts, err := readHitCounts(now, conf.AutoReset)
	if err != nil {
		return nil, nil, err
	}
	// One compatibility scan for installations upgraded from log-based counting.
	if !conf.CountersReady {
		if len(counts) == 0 {
			counts, err = legacyBanCounts(now, conf.AutoReset)
			if err != nil {
				return nil, nil, err
			}
		}
		conf.CountersReady = true
	}
	added, conf.AutoBlackList = selectAutoBans(conf.AutoBanThreshold, conf.AutoBlackList, counts)
	if conf.AutoBanStart == nil {
		conf.AutoBanStart = map[string]int64{}
	}
	if conf.AutoBanExpires == nil {
		conf.AutoBanExpires = map[string]int64{}
	}
	for _, ip := range added {
		conf.AutoBanStart[ip] = now.Unix()
		conf.AutoBanExpires[ip] = now.Add(time.Duration(conf.AutoBanHours) * time.Hour).Unix()
	}
	conf.AutoBanLastRun = now.UTC()
	if err := saveWafConfig(conf); err != nil {
		return nil, nil, err
	}
	return added, conf.AutoBlackList, nil
}

func ClearWafAutoBan() error {
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	conf := loadWafConfig()
	now := time.Now().Unix()
	for _, ip := range conf.AutoBlackList {
		conf.resetHits(ip, now)
	}
	conf.AutoBanStart, conf.AutoBanExpires = nil, nil
	conf.AutoBlackList = nil
	return saveWafConfig(conf)
}

func scanWafAutoBan(threshold int, list []string) ([]string, []string, error) {
	counts, err := legacyBanCounts(time.Now(), nil)
	if err != nil {
		return nil, nil, err
	}
	added, list := selectAutoBans(threshold, list, counts)
	return added, list, nil
}

func legacyBanCounts(now time.Time, reset map[string]int64) (map[string]int, error) {
	cut := now.Add(-24 * time.Hour)
	ipCnt := map[string]int{}
	seen := map[string]bool{}
	err := walkWafLogs(func(e wafLogEvent) {
		if (!e.blocked() && e.Action != "alert") || e.Rule == "ip_ban" || e.Rule == "ip_auto_ban" || e.Rule == "ip_black" || e.Rule == "body_limit" || e.Rule == "rule_error" {
			return
		}
		t := wafLogTime(e.Time)
		if t.Before(cut) || t.After(now) {
			return
		}
		// 排除内网/环回地址:docker 网关、健康检查等内部流量不可自动拉黑(防误伤)
		ip, ok := publicBanIP(e.IP)
		if !ok {
			return
		}
		if e.RequestID != "" {
			if seen[e.RequestID] {
				return
			}
			seen[e.RequestID] = true
		}
		if t.Unix() > reset[ip.String()] {
			ipCnt[ip.String()]++
		}
	})
	if err != nil {
		return nil, fmt.Errorf("读取 WAF 巡检日志失败: %w", err)
	}
	return ipCnt, nil
}

func selectAutoBans(threshold int, list []string, ipCnt map[string]int) ([]string, []string) {
	if threshold <= 0 {
		threshold = 50
	}
	if list == nil {
		list = []string{}
	}
	if len(list) >= 500 {
		return nil, list
	}
	banned := make(map[string]bool, len(list))
	for _, ip := range list {
		banned[ip] = true
	}
	type pair struct {
		ip string
		n  int
	}
	var cands []pair
	for ip, n := range ipCnt {
		if n >= threshold && !banned[ip] {
			cands = append(cands, pair{ip, n})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].n == cands[j].n {
			return cands[i].ip < cands[j].ip
		}
		return cands[i].n > cands[j].n
	})
	var added []string
	for _, c := range cands {
		if len(list) >= 500 {
			break
		}
		list = append(list, c.ip)
		added = append(added, c.ip)
	}
	return added, list
}

// WafDigest 24 小时威胁摘要(供消息中心每日推送)
type WafDigest struct {
	Total    int            `json:"total"`
	ByRule   map[string]int `json:"by_rule"`
	TopIP    string         `json:"top_ip"`
	TopIPCnt int            `json:"top_ip_cnt"`
	Sites    map[string]int `json:"sites"`
}

// WafDailyDigest 汇总最近 24 小时的拦截记录
func WafDailyDigest() WafDigest {
	d := WafDigest{ByRule: map[string]int{}, Sites: map[string]int{}}
	now := time.Now()
	cut := now.Add(-24 * time.Hour)
	ipCnt := map[string]int{}
	_ = walkWafLogs(func(e wafLogEvent) {
		t := wafLogTime(e.Time)
		if !e.blocked() || t.Before(cut) || t.After(now) {
			return
		}
		d.Total++
		d.ByRule[e.Rule]++
		if e.Host != "" {
			d.Sites[e.Host]++
		}
		ipCnt[e.IP]++
	})
	for ip, n := range ipCnt {
		if n > d.TopIPCnt {
			d.TopIP, d.TopIPCnt = ip, n
		}
	}
	return d
}
