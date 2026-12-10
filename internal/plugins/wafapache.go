// plugins/wafapache.go —— WAF 的 Apache 支持:在 PHP(Apache)容器内启用
// ModSecurity,将面板 WAF 设置的核心子集(IP 黑白名单 / UA 黑名单 / CC / 敏感文件 /
// 危险方法 / 自定义规则)生成为 ModSecurity 规则,写入 conf-enabled/kunwaf.conf
// (实测该位置规则参与请求处理)。面板站点流量默认先经 Nginx WAF(全量规则),
// 此模块用于保护直连 Apache 的流量,属纵深防护。
package plugins

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"kunpanel/internal/dockerx"
)

const apacheWafContainer = "kun-php"

var (
	apacheStatusMu    sync.Mutex
	apacheStatusCache map[string]any
	apacheStatusAt    time.Time
)

// ApacheWafStatus Apache 防护状态(供 API/前端),5s 缓存
func ApacheWafStatus() map[string]any {
	apacheStatusMu.Lock()
	if apacheStatusCache != nil && time.Since(apacheStatusAt) < 5*time.Second {
		c := apacheStatusCache
		apacheStatusMu.Unlock()
		return c
	}
	apacheStatusMu.Unlock()

	out := apacheWafStatusReal()
	apacheStatusMu.Lock()
	apacheStatusCache = out
	apacheStatusAt = time.Now()
	apacheStatusMu.Unlock()
	return out
}

// InvalidateApacheStatus 状态变更(启停/规则写入)后调用
func InvalidateApacheStatus() {
	apacheStatusMu.Lock()
	apacheStatusAt = time.Time{}
	apacheStatusMu.Unlock()
}

func apacheWafStatusReal() map[string]any {
	out := map[string]any{
		"available": false, "installed": false, "enabled": false,
	}
	if !dockerx.ContainerRunning(apacheWafContainer) {
		return out
	}
	out["available"] = true
	if _, err := dockerx.ExecIn(apacheWafContainer, "test", "-f", "/etc/apache2/conf-enabled/kunwaf.conf"); err == nil {
		out["installed"] = true
		if out2, e2 := dockerx.ExecIn(apacheWafContainer, "sh", "-c",
			"awk '/SecRuleEngine/{print $2; exit}' /etc/apache2/conf-enabled/kunwaf.conf 2>/dev/null"); e2 == nil {
			engine := strings.TrimSpace(out2)
			out["enabled"] = engine == "On" || engine == "DetectionOnly"
		}
	}
	return out
}

// apacheWafInstalled 容器内是否已安装 mod_security
func apacheWafInstalled() bool {
	_, err := dockerx.ExecIn(apacheWafContainer, "sh", "-c",
		"test -f /usr/lib/apache2/modules/mod_security2.so")
	return err == nil
}

// secEscape ModSec 参数字符串转义:双引号必须转义;反斜杠保留原样
// (对 "\\.x" 这类输入 ModSec 宽容处理,翻倍反而会破坏用户正则)
func secEscape(s string) string {
	s = strings.ReplaceAll(s, `"`, `\"`)
	return strings.NewReplacer("\n", " ", "\r", " ").Replace(s)
}

// GenerateApacheWafConf 由 WafSettings 生成 ModSecurity 规则(核心子集)。
// 注意:输出不含 SecRuleEngine(由调用方统一写入)。
func GenerateApacheWafConf(st WafSettings) string {
	var b strings.Builder
	id := 2000
	next := func() int { id++; return id }

	// IP 白名单(优先放行)
	for _, matcher := range apacheIPMatchers(st.IpWhite) {
		fmt.Fprintf(&b, "SecRule REMOTE_ADDR \"%s\" \"id:%d,phase:1,pass,nolog,ctl:ruleEngine=Off\"\n", secEscape(matcher), next())
	}
	for _, matcher := range apacheIPMatchers(st.IpBlack) {
		fmt.Fprintf(&b, "SecRule REMOTE_ADDR \"%s\" \"id:%d,phase:1,deny,status:403,msg:'IP blacklisted'\"\n", secEscape(matcher), next())
	}
	// CC 防护(per-IP 固定窗口限流:超限拒绝该请求并清零重计,
	// 避免计数随持续请求无限累积导致永久拦截)
	if st.CcEnable {
		fmt.Fprintf(&b, "SecAction \"id:%d,phase:1,initcol:ip=%%{REMOTE_ADDR},pass,nolog\"\n", next())
		fmt.Fprintf(&b, "SecRule IP:KUN_CC \"@ge %d\" \"id:%d,phase:1,deny,status:429,msg:'CC rate limit',setvar:ip.KUN_CC=0\"\n",
			st.CcLimit, next())
		fmt.Fprintf(&b, "SecRule REQUEST_URI \"@beginsWith /\" \"id:%d,phase:1,pass,nolog,setvar:ip.KUN_CC=+1,expirevar:ip.KUN_CC=%d\"\n",
			next(), st.CcInterval)
	}
	// 空 UA
	if st.EmptyUaBlock {
		fmt.Fprintf(&b, "SecRule REQUEST_HEADERS:User-Agent \"@rx ^$\" \"id:%d,phase:1,deny,status:403,msg:'empty UA'\"\n", next())
		fmt.Fprintf(&b, "SecRule &REQUEST_HEADERS:User-Agent \"@eq 0\" \"id:%d,phase:1,deny,status:403,msg:'missing UA'\"\n", next())
	}
	// HTTP/1.0
	if st.Http10Block {
		fmt.Fprintf(&b, "SecRule REQUEST_PROTOCOL \"@streq HTTP/1.0\" \"id:%d,phase:1,deny,status:403,msg:'http 1.0'\"\n", next())
	}
	// UA 黑名单
	if len(st.UaBlack) > 0 {
		var pats []string
		for _, u := range st.UaBlack {
			if u = strings.TrimSpace(u); u != "" {
				pats = append(pats, secEscape(u))
			}
		}
		if len(pats) > 0 {
			fmt.Fprintf(&b, "SecRule REQUEST_HEADERS:User-Agent \"@rx (?i)(%s)\" \"id:%d,phase:1,deny,status:403,msg:'UA blacklisted'\"\n",
				strings.Join(pats, "|"), next())
		}
	}
	// 敏感文件
	if enabled, set := st.RuleGroups["sensitive"]; !set || enabled {
		fmt.Fprintf(&b, "SecRule REQUEST_FILENAME \"@rx (?i)(\\.git|\\.env$|\\.sql$|\\.bak$|\\.old$|/\\.svn|\\.DS_Store)\" \"id:%d,phase:1,deny,status:403,msg:'sensitive file'\"\n", next())
	}
	// 危险方法
	if st.MethodBlockEnable && len(st.MethodBlockList) > 0 {
		var ms []string
		for _, m := range st.MethodBlockList {
			if m = strings.TrimSpace(m); m != "" {
				ms = append(ms, m)
			}
		}
		if len(ms) > 0 {
			fmt.Fprintf(&b, "SecRule REQUEST_METHOD \"@rx ^(%s)$\" \"id:%d,phase:1,deny,status:405,msg:'blocked method'\"\n",
				strings.Join(ms, "|"), next())
		}
	}
	// 自定义规则(URI/参数/请求体扫描,phase 2)
	if len(st.CustomRules) > 0 {
		b.WriteString("SecRequestBodyAccess On\n")
	}
	for i, cr := range st.CustomRules {
		pat := secEscape(cr.Pattern)
		label := cr.Label
		if label == "" {
			label = "custom rule"
		}
		fmt.Fprintf(&b, "SecRule REQUEST_URI|ARGS|REQUEST_BODY \"@rx %s\" \"id:%d,phase:2,deny,status:403,msg:'%s #%d'\"\n",
			pat, next(), secEscape(strings.ReplaceAll(label, "'", "’")), i+1)
	}
	return b.String()
}

func apacheIPMatchers(list []string) []string {
	var networks, matchers []string
	for _, e := range list {
		e = strings.TrimSpace(e)
		addr, addrErr := netip.ParseAddr(e)
		prefix, prefixErr := netip.ParsePrefix(e)
		if addrErr == nil && addr.Zone() == "" {
			networks = append(networks, addr.String())
		} else if prefixErr == nil {
			networks = append(networks, prefix.Masked().String())
		} else if e != "" && !strings.Contains(e, "/") {
			matchers = append(matchers, "@rx (?i)"+e)
		}
	}
	if len(networks) > 0 {
		matchers = append(matchers, "@ipMatch "+strings.Join(networks, ","))
	}
	return matchers
}

// ApacheWafToggle 启用/禁用 Apache 防护(安装 mod_security + 生成规则 + 生效)
func ApacheWafToggle(enabled bool) error {
	if !dockerx.ContainerRunning(apacheWafContainer) {
		return fmt.Errorf("PHP 运行时未运行")
	}
	if enabled && !apacheWafInstalled() {
		if _, err := dockerx.ExecIn(apacheWafContainer, "sh", "-c",
			"apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends libapache2-mod-security2"); err != nil {
			return fmt.Errorf("ModSecurity 安装失败: %v", err)
		}
	}
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	err := apacheWafWriteRules(loadWafConfig().WafSettings, enabled)
	defer InvalidateApacheStatus()
	return err
}

func apacheWafEngine(mode string, enabled bool) string {
	if !enabled {
		return "Off"
	}
	if mode == "alert" || mode == "monitor" {
		return "DetectionOnly"
	}
	return "On"
}

const apacheWafApplyScript = `set -eu
file="$1/kunwaf.conf"
work=$(mktemp -d "$1/.kunwaf.XXXXXXXX")
saved="$work/previous"
stage="$work/next"
applied=0
cleanup() {
    if [ "$applied" = 1 ]; then
        if [ -e "$saved" ] || [ -L "$saved" ]; then
            mv -f "$saved" "$file" || return 1
        else
            rm -f "$file" || return 1
        fi
    fi
    rm -f "$saved" "$stage"
    rmdir "$work"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
cat > "$stage"
chmod 0644 "$stage"
if [ -e "$file" ] || [ -L "$file" ]; then
    cp -pP "$file" "$saved"
fi
applied=1
mv -f "$stage" "$file"
timeout 10s apache2ctl -t
timeout 15s apache2ctl -k graceful
applied=0
`

func apacheWafWriteRules(st WafSettings, enabled bool) error {
	content := "# 由坤面板生成 —— Apache ModSecurity 防护\nSecRuleEngine " + apacheWafEngine(st.Mode, enabled) + "\n" + GenerateApacheWafConf(st)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	if err := dockerx.ExecInStdinContext(ctx, apacheWafContainer, []byte(content), "sh", "-c", apacheWafApplyScript, "sh", "/etc/apache2/conf-enabled"); err != nil {
		return fmt.Errorf("应用 Apache WAF 规则失败: %w", err)
	}
	return nil
}

func refreshApacheWafRules() {
	if enabled, _ := ApacheWafStatus()["enabled"].(bool); !enabled {
		return
	}
	wafSettingsMu.Lock()
	defer wafSettingsMu.Unlock()
	if err := applyApacheWafRules(loadWafConfig().WafSettings); err != nil {
		fmt.Fprintln(os.Stderr, "应用 Apache WAF 更新失败:", err)
	}
}

// applyApacheWafRules synchronizes settings only when Apache protection is enabled.
func applyApacheWafRules(st WafSettings) error {
	if enabled, _ := ApacheWafStatus()["enabled"].(bool); !enabled {
		return nil
	}
	return apacheWafWriteRules(st, true)
}
