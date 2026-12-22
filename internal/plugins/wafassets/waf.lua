-- 坤面板 WAF 引擎 v2 (access_by_lua_file)
-- 模式: block(拦截) / alert(告警放行) / monitor(仅监控)
-- 功能: CC 防护(限流/5秒跳转/JS无感/点击/验证码) / IP黑白名单 / URL白名单 / UA黑名单 / 规则组独立开关 / IP临时封禁
local json = require "cjson.safe"
local ffi = require "ffi"
if not package.loaded["kunpanel.waf.ip_ffi"] then
    ffi.cdef "int inet_pton(int af, const char *src, void *dst);"
    ffi.cdef "const char *inet_ntop(int af, const void *src, char *dst, unsigned int size);"
    package.loaded["kunpanel.waf.ip_ffi"] = true
end
local inet_pton, inet_ntop = ffi.C.inet_pton, ffi.C.inet_ntop

local CONF_PATH = "/usr/local/kunwaf/config.json"
local LOG_DIR   = "/usr/local/kunwaf/logs"
local LOG_MAX   = 8 * 1024 * 1024
local ip = ngx.var.remote_addr
local uri = ngx.var.request_uri
local request_path = ngx.var.uri

-- 危险上传扩展名集合(必须在请求处理前初始化:此前在 POST/PUT 检测之后才赋值,
-- 每 worker 首个上传请求对 nil 取值,错误被 pcall 吞掉,检测整体跳过)
local DangerousUploadExt = {}
for _, ext in ipairs({"php","php3","php4","php5","php7","phtml","pht","jsp","jspx","asp","aspx","ascx","exe","dll","so","sh","bat","cmd","cgi","pl","py","rb"}) do
    DangerousUploadExt[ext] = true
end

local site_scope, cc_cookie_name = "", "kun_cc"
local site_id
local violation_counted = false
local auto_counted = false
local active_mode = "block"

local RULE_LABELS = {
    sql = "SQL 注入", xss = "XSS 跨站脚本", lfi = "文件包含/穿越",
    cmd = "命令执行", scan = "扫描器", cc = "CC 攻击",
    ip_black = "IP 黑名单", ua_black = "UA 黑名单", ip_ban = "IP 临时封禁", ip_auto_ban = "IP 自动封禁",
    sensitive = "敏感文件", method = "危险方法", method_wl = "方法白名单", custom = "自定义规则",
    empty_ua = "空 UA 拦截", http10 = "HTTP/1.0 拦截", slider = "滑块验证",
    smuggle = "请求走私", honeypot = "蜜罐诱捕", webshell = "Webshell 木马",
    encoding = "编码攻击", upload_block = "危险上传",
    url_rate = "路径限速", dirscan = "目录扫描", body_limit = "请求体检测上限",
}

local MODE_LABELS = { block = "拦截", alert = "告警", monitor = "监控" }

-- Persist the last valid configuration in this worker across requests.
local config_cache = package.loaded["kunpanel.waf.config_cache"] or {}
package.loaded["kunpanel.waf.config_cache"] = config_cache
local cached = config_cache[CONF_PATH] or {}
config_cache[CONF_PATH] = cached

local function load_conf()
    local now = ngx.now()
    if cached.checked and (now - cached.checked) < 5 then return cached.config end
    cached.checked = now
    local file, err = io.open(CONF_PATH, "rb")
    if file then
        local data, read_err = file:read("*a")
        file:close()
        local conf, decode_err
        if data then conf, decode_err = json.decode(data) end
        if type(conf) == "table" and type(conf.enabled) == "boolean" and
                (not conf.enabled or type(conf.rules) == "table") then
            if not conf.cc_mode or conf.cc_mode == "" then conf.cc_mode = "rate" end
            cached.config, cached.bad_rules, cached.ip_entries, cached.auto_ips = conf, {}, {}, {}
            if type(conf.auto_black_list) == "table" then
                for _, addr in ipairs(conf.auto_black_list) do cached.auto_ips[addr] = true end
            end
            return conf
        end
        err = read_err or decode_err or "invalid configuration fields"
    end
    ngx.log(ngx.ERR, "KunPanel WAF configuration unavailable: ", err)
    return cached.config
end

local function rotate_if_needed(path)
    local f = io.open(path, "r")
    if not f then return end
    local size = f:seek("end"); f:close()
    if size and size >= LOG_MAX then
        local dict = ngx.shared.kunwaf_cc
        local lock = "log-rotation:" .. path
        if dict and dict:safe_add(lock, true, 1) then
            f = io.open(path, "r")
            if f then
                size = f:seek("end"); f:close()
                if size and size >= LOG_MAX then
                    -- 归档按时间倒序读取。即使时钟回拨或 Nginx 重启，也用请求 ID 区分同一毫秒的轮转。
                    local archive = path:sub(1, -5) .. string.format("-%013.0f-%s.log", ngx.now() * 1000, ngx.var.request_id)
                    local ok, err = os.rename(path, archive)
                    if not ok then ngx.log(ngx.ERR, "WAF log rotation failed: ", err) end
                end
            end
        end
    end
end

-- Independent of the user-visible logs. Count each eligible request once,
-- even when several rules fire in alert mode.
local function record_auto_hit(now, rule, action)
    if auto_counted or active_mode == "monitor" or not cached.config or not cached.config.auto_ban_enable or
        (action ~= "block" and action ~= "alert") or rule == "ip_ban" or
        rule == "ip_black" or rule == "ip_auto_ban" or rule == "body_limit" or rule == "rule_error" then return end
    auto_counted = true
    local f = io.open(LOG_DIR .. "/hits-" .. os.date("!%Y%m%d%H", now) .. ".cnt", "a")
    if f then
        local written = f:write(now, " ", ip, "\n")
        if not f:close() or not written then ngx.log(ngx.ERR, "WAF auto-ban counter write failed") end
    else
        ngx.log(ngx.ERR, "WAF auto-ban counter unavailable")
    end
end

local function write_log(rule, detail, action, status)
    pcall(function()
        local now = ngx.time()
        record_auto_hit(now, rule, action or "block")
        local path = LOG_DIR .. "/waf-" .. os.date("!%Y%m%d%H", now) .. ".log"
        rotate_if_needed(path)
        local entry = json.encode({
            time = os.date("!%Y-%m-%dT%H:%M:%SZ", now),
            ip = ip, host = ngx.var.host, site_id = site_id,
            method = ngx.req.get_method(), uri = uri,
            ua = ngx.var.http_user_agent or "", request_id = ngx.var.request_id,
            rule = rule, label = RULE_LABELS[rule] or rule,
            detail = detail or "", action = action or "block", status = status,
            mode = MODE_LABELS[active_mode],
        })
        if entry then
            local w = io.open(path, "a")
            if w then w:write(entry, "\n"); w:close() end
        end
    end)
end

local function rule_match(value, pat)
    if not value or value == "" or pat == "" then return false end
    local ok, from, to, err = pcall(ngx.re.find, value, pat, "ijo")
    if not ok or err then
        local bad_rules = cached.bad_rules
        if not bad_rules[pat] then bad_rules[pat] = true; write_log("rule_error", pat, "notice") end
        return false
    end
    return from
end

local function in_list(value, list)
    if type(list) ~= "table" or value == nil or value == "" then return false end
    for _, pat in ipairs(list) do
        if pat ~= "" and rule_match(value, pat) then return true end
    end
    return false
end

local function parse_ip(ip)
    if ip:find("\0", 1, true) then return end
    local bytes = ffi.new("uint8_t[16]")
    if ip:find(":", 1, true) then
        if inet_pton(10, ip, bytes) == 1 then return ffi.string(bytes, 16) end
    elseif inet_pton(2, ip, bytes) == 1 then
        return ffi.string(bytes, 4)
    end
end

local function parse_ip_entry(value)
    local address, prefix = value:match("^([^/]+)/(%d+)$")
    local bytes = parse_ip(address or value)
    if bytes then
        local bits = tonumber(prefix) or (#bytes * 8)
        if bits <= #bytes * 8 then return { bytes = bytes, bits = bits } end
    elseif not value:find("/", 1, true) then
        return { regex = value }
    end
    return {}
end

local function prefix_matches(client, network, bits)
    if not client or #client ~= #network then return false end
    local full, remaining = math.floor(bits / 8), bits % 8
    if client:sub(1, full) ~= network:sub(1, full) then return false end
    return remaining == 0 or bit.rshift(client:byte(full + 1), 8 - remaining) ==
        bit.rshift(network:byte(full + 1), 8 - remaining)
end

local proxy_headers = {
    ["X-Forwarded-For"] = "http_x_forwarded_for",
    ["CF-Connecting-IP"] = "http_cf_connecting_ip",
    ["X-Real-IP"] = "http_x_real_ip",
}

local function client_ip(conf)
    local header = proxy_headers[conf.real_ip_header]
    local proxies = conf.trusted_proxies
    if not header or type(proxies) ~= "table" or #proxies == 0 then return ip end
    -- Honor an existing Nginx real-ip configuration.
    local peer = ngx.var.realip_remote_addr
    if peer and peer ~= ip then return ip end
    local function trusted(address)
        for _, value in ipairs(proxies) do
            local entry = cached.ip_entries[value]
            if not entry then
                entry = parse_ip_entry(value)
                cached.ip_entries[value] = entry
            end
            if entry.bytes and entry.bits > 0 and prefix_matches(address, entry.bytes, entry.bits) then
                return true
            end
        end
        return false
    end
    if not trusted(parse_ip(ip)) then return ip end
    local raw = ngx.var[header]
    if not raw or raw == "" or #raw > 4096 then return ip end
    local chain = {}
    for value in (raw .. ","):gmatch("([^,]*),") do
        local address = parse_ip((value:match("^%s*(.-)%s*$")))
        if not address or #chain >= 32 then return ip end
        chain[#chain + 1] = address
    end
    if header ~= "http_x_forwarded_for" and #chain ~= 1 then return ip end
    for i = #chain, 1, -1 do
        local address = chain[i]
        if not trusted(address) or header ~= "http_x_forwarded_for" then
            local out = ffi.new("char[46]")
            if inet_ntop(#address == 4 and 2 or 10, address, out, 46) ~= nil then
                return ffi.string(out)
            end
            return ip
        end
    end
    return ip
end

local function ip_in_list(ip, list)
    if type(list) ~= "table" or #list == 0 or not ip or ip == "" then return false end
    local client = parse_ip(ip)
    for _, value in ipairs(list) do
        if type(value) == "string" and value ~= "" then
            local entry = cached.ip_entries[value]
            if not entry then
                entry = parse_ip_entry(value)
                cached.ip_entries[value] = entry
            end
            if entry.bytes and prefix_matches(client, entry.bytes, entry.bits) then return true end
            if entry.regex and rule_match(ip, entry.regex) then return true end
        end
    end
    return false
end

local function block_page(rule_label, ip)
    ngx.status = 403
    ngx.header.content_type = "text/html; charset=utf-8"
    ngx.say('<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>请求被拦截</title>' ..
        '<style>body{font-family:-apple-system,"PingFang SC",sans-serif;background:#f2f4f7;display:flex;align-items:center;justify-content:center;height:96vh;margin:0}' ..
        '.card{background:#fff;border-radius:16px;padding:52px 64px;text-align:center;box-shadow:0 12px 40px rgba(0,60,160,.10);max-width:92vw}' ..
        '.ic{width:72px;height:72px;margin:0 auto 18px;border-radius:50%;background:#fef2f2;display:flex;align-items:center;justify-content:center;font-size:34px;color:#ef4444}' ..
        'h1{font-size:20px;color:#1a202c;margin:0 0 10px}p{color:#909399;font-size:13.5px;margin:4px 0}</style></head>' ..
        '<body><div class="card"><div class="ic">!</div><h1>请求已被防火墙拦截</h1>' ..
        '<p>您的请求触发了网站安全防护规则</p>' ..
        '<p>规则: ' .. (rule_label or "") .. ' &nbsp;|&nbsp; IP: ' .. (ip or "") .. ' &nbsp;|&nbsp; ' .. os.date("%Y-%m-%d %H:%M:%S") .. '</p>' ..
        '<p style="margin-top:14px;color:#c0c4cc;font-size:12px">WAF</p></div></body></html>')
    return ngx.exit(403)
end

local function scan_bucket(window)
    return site_scope .. "ds:" .. ip .. ":" .. window .. ":" .. math.floor(ngx.now() / window)
end

local function ban_ip(conf, reason, duration)
    local dict = ngx.shared.kunwaf_ban
    if not dict then return end
    local now = ngx.time()
    local entry = json.encode({start = now, expires = now + duration, reason = reason,
        host = ngx.var.host, port = tonumber(ngx.var.server_port),
        cc = conf.cc_interval or 10, ds = conf.dirscan_window or 60,
        id = ngx.var.request_id})
    if not entry then return end
    -- Concurrent triggers must not replace a live ban or extend its deadline.
    local added, err = dict:add(site_scope .. "b:" .. ip, entry, duration)
    if not added then
        if err ~= "exists" then ngx.log(ngx.ERR, "WAF temporary ban failed: ", err) end
        return
    end
    -- Reset at creation so natural expiry also starts with a clean window.
    ngx.shared.kunwaf_viol:delete(site_scope .. "v:" .. ip)
    local cc = ngx.shared.kunwaf_cc
    local window = conf.cc_interval or 10
    cc:delete(site_scope .. ip .. "|" .. window .. "|" .. math.floor(ngx.now() / window))
    if conf.dirscan_enable then
        local ds = conf.dirscan_window or 60
        cc:set(scan_bucket(ds) .. ":reset", ngx.var.request_id, ds)
    end
end

-- 告警模式下同一请求可能先超出 CC 限额，再命中多条规则。每个请求只计一次。
local function count_violation(conf, rule)
    if active_mode == "monitor" or not conf.ip_ban_enable or violation_counted then return end
    violation_counted = true
    local violations, bans = ngx.shared.kunwaf_viol, ngx.shared.kunwaf_ban
    if not violations or not bans then return end
    local key = site_scope .. "v:" .. ip
    local count = violations:incr(key, 1, 0, 3600)
    if count and count >= (conf.ip_ban_threshold or 10) then
        ban_ip(conf, rule, conf.ip_ban_duration or 600)
    end
end

local function block_or_alert(conf, rule, detail)
    write_log(rule, detail, active_mode, active_mode == "block" and 403 or nil)
    count_violation(conf, rule)
    if active_mode ~= "block" then return end
    ngx.status = 403
    ngx.header.content_type = "text/html; charset=utf-8"
    ngx.say('<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><title>请求被拦截</title>' ..
        '<style>body{font-family:-apple-system,"PingFang SC",sans-serif;background:#f2f4f7;display:flex;align-items:center;justify-content:center;height:96vh;margin:0}' ..
        '.card{background:#fff;border-radius:16px;padding:52px 64px;text-align:center;box-shadow:0 12px 40px rgba(0,60,160,.10);max-width:92vw}' ..
        '.ic{width:72px;height:72px;margin:0 auto 18px;border-radius:50%;background:#fef2f2;display:flex;align-items:center;justify-content:center;font-size:34px;color:#ef4444}' ..
        'h1{font-size:20px;color:#1a202c;margin:0 0 10px}p{color:#909399;font-size:13.5px;margin:4px 0}</style></head>' ..
        '<body><div class="card"><div class="ic">!</div><h1>请求已被防火墙拦截</h1>' ..
        '<p>规则: ' .. (RULE_LABELS[rule] or rule) .. ' | IP: ' .. ip .. ' | ' .. os.date("%Y-%m-%d %H:%M:%S") .. '</p>' ..
        '<p style="margin-top:14px;color:#c0c4cc;font-size:12px">WAF</p></div></body></html>')
    return ngx.exit(403)
end

local function policy_response(rule, detail, status, message)
    write_log(rule, detail, active_mode, active_mode == "block" and status or nil)
    if active_mode ~= "block" then return end
    ngx.status = status
    ngx.header.content_type = "text/plain"
    ngx.say(message)
    return ngx.exit(status)
end

-- ============ CC 人机验证模式 ============
-- cc_mode: rate(默认限流403) / jump(5秒跳转) / js(JS无感) / click(点击) / captcha(算术验证码)
-- 超限后: rate 直接 403;其余模式发挑战页,验证通过颁发 HMAC 防伪 Cookie 放行一段时间
local function to_hex(s)
    return (string.gsub(s, ".", function(ch)
        return string.format("%02x", string.byte(ch))
    end))
end

local function cc_hmac(conf, data)
    return to_hex(ngx.hmac_sha1(conf.cc_secret or "", site_scope .. conf.cc_mode .. "|" .. data))
end

-- 校验放行 Cookie:kun_cc=<hmac(ip|issue)>.<issue>
local function cc_cookie_valid(conf)
    local val = ngx.var["cookie_" .. cc_cookie_name]
    if not val then return false end
    local sig, issue = string.match(val, "^([%x]+)%.?(%d*)$")
    if not sig or sig == "" then return false end
    local issue_n = tonumber(issue) or 0
    local now = ngx.now()
    local ttl = tonumber(conf.cc_clear_ttl) or 3600
    if (now - issue_n) > ttl or (issue_n - now) > 30 then return false end
    -- jump 模式强制真的等待了 5 秒(留 1 秒时钟容差);cf 模式强制停留 1 秒
    local ccm = conf.cc_mode or "rate"
    if ccm == "jump" and (now - issue_n) < 4 then return false end
    if ccm == "cf" and (now - issue_n) < 1 then return false end
    if ccm == "slider" and (now - issue_n) < 1 then return false end
    if cc_hmac(conf, ip .. "|" .. issue) ~= sig then return false end
    return true
end

local function challenge_html(title, inner, auto_reload)
    return '<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>' .. title .. '</title>' ..
    '<style>body{font-family:-apple-system,"PingFang SC","Microsoft YaHei",sans-serif;background:#f2f4f7;display:flex;align-items:center;justify-content:center;height:96vh;margin:0}' ..
    '.card{background:#fff;border-radius:16px;padding:44px 56px;text-align:center;box-shadow:0 12px 40px rgba(0,60,160,.10);max-width:92vw}' ..
    '.ring{width:56px;height:56px;margin:0 auto 18px;border:4px solid #e8eef5;border-top-color:#3b82f6;border-radius:50%;animation:sp 1s linear infinite}@keyframes sp{to{transform:rotate(360deg)}}' ..
    'h1{font-size:18px;color:#1a202c;margin:0 0 10px}p{color:#7a8499;font-size:13.5px;margin:6px 0}' ..
    '.q{font-size:26px;font-weight:700;color:#1a202c;margin:14px 0;letter-spacing:.05em}' ..
    '.inp{font-size:17px;width:110px;text-align:center;padding:9px 10px;border:1.5px solid #d8dee8;border-radius:9px;outline:none}' ..
    '.inp:focus{border-color:#3b82f6}' ..
    '.btn{display:inline-block;margin-top:14px;padding:10px 30px;background:#3b82f6;color:#fff;border:none;border-radius:9px;font-size:14px;cursor:pointer}' ..
    '.btn:hover{background:#2563eb}.brand{margin-top:16px;color:#c0c4cc;font-size:12px}' ..
    '</style></head><body><div class="card">' .. inner .. '<p class="brand">WAF</p></div>' ..
    (auto_reload or "") .. '</body></html>'
end

local function captcha_key(id)
    return site_scope .. "captcha:" .. id
end

local function captcha_target(value)
    if value:sub(1, 1) ~= "/" or value:sub(1, 2) == "//" or value:find("[\\%c#]") then
        return "/"
    end
    return value
end

local function serve_challenge(conf, kind, return_to)
    local issue = tostring(math.floor(ngx.now()))
    local inner, script = "", ""

    if kind == "captcha" then
        -- 算术验证码:答案 HMAC 绑定 IP,不可伪造
        local seed = math.floor((ngx.now() * 1000) % 1000000) + ngx.worker.pid()
        local a = seed % 8 + 2
        local b = math.floor(seed / 7) % 8 + 2
        local id = ngx.var.request_id
        local saved, err = ngx.shared.kunwaf_cc:safe_set(captcha_key(id), captcha_target(return_to or uri), 300)
        if not saved then
            ngx.log(ngx.ERR, "KunPanel WAF could not store CAPTCHA state: ", err)
            return ngx.exit(503)
        end
        local payload = issue .. "|" .. a .. "|" .. b .. "|" .. id
        local tok = ngx.encode_base64(payload) .. "." .. cc_hmac(conf, payload .. "|" .. ip)
        inner = '<h1>访问验证</h1><p>检测到异常请求频率,请输入算式结果继续访问</p><div class="q">' .. a .. ' + ' .. b .. ' = ?</div>' ..
            '<form method="GET"><input type="hidden" name="__kcc_tok" value="' .. tok .. '">' ..
            '<input class="inp" name="__kcc_ans" autocomplete="off" inputmode="numeric" required> ' ..
            '<button class="btn" type="submit">验 证</button></form>'
    elseif kind == "jump" then
        local sig = cc_hmac(conf, ip .. "|" .. issue)
        inner = '<h1>安全验证中</h1><p>检测到异常请求频率</p><p>请等待 <b id="kcc-s" style="color:#3b82f6;font-size:16px">5</b> 秒,页面将自动跳转…</p>' ..
            '<div class="ring"></div>'
        script = '<script>(function(){var s=5,tok="' .. sig .. '",is=' .. issue .. ';var e=document.getElementById("kcc-s");' ..
            'var t=setInterval(function(){s--;if(e)e.textContent=s;if(s<=0){clearInterval(t);' ..
            'document.cookie="' .. cc_cookie_name .. '="+tok+"."+is+";Path=/;Max-Age=" + (Number(' .. (tonumber(conf.cc_clear_ttl) or 3600) .. ')||3600) + ";SameSite=Lax";' ..
            'location.reload();}},1000);})();</script>'
    elseif kind == "click" then
        local sig = cc_hmac(conf, ip .. "|" .. issue)
        inner = '<h1>继续访问前请确认</h1><p>检测到异常请求频率,点击按钮完成人机验证</p>' ..
            '<button class="btn" onclick="document.cookie=\'' .. cc_cookie_name .. '=' .. sig .. '.' .. issue .. ';Path=/;Max-Age=' .. (tonumber(conf.cc_clear_ttl) or 3600) .. ';SameSite=Lax\';location.reload()">我已了解,继续访问</button>'
    elseif kind == "cf" then
        -- Cloudflare 风格无感验证:全屏 Verifying 动画页,停留约 1.2 秒后自动颁发 Cookie 回跳
        local sig = cc_hmac(conf, ip .. "|" .. issue)
        local ttl = tonumber(conf.cc_clear_ttl) or 3600
        inner = '<style>body{background:#fff!important;display:flex!important;align-items:center;justify-content:center;height:100vh!important;margin:0!important}' ..
            '.card{box-shadow:none!important;background:#fff!important;padding:0!important;max-width:none!important}' ..
            '.cf-spin{width:52px;height:52px;position:relative;margin:0 auto 26px}' ..
            '.cf-spin i{position:absolute;inset:0;animation:cfblink 1.04s linear infinite}' ..
            '.cf-spin i::after{content:"";position:absolute;top:0;left:50%;width:10px;height:10px;margin-left:-5px;border-radius:50%;background:#2fae4a}' ..
            '.cf-spin i:nth-child(2){transform:rotate(45deg)}.cf-spin i:nth-child(3){transform:rotate(90deg)}.cf-spin i:nth-child(4){transform:rotate(135deg)}' ..
            '.cf-spin i:nth-child(5){transform:rotate(180deg)}.cf-spin i:nth-child(6){transform:rotate(225deg)}.cf-spin i:nth-child(7){transform:rotate(270deg)}.cf-spin i:nth-child(8){transform:rotate(315deg)}' ..
            '.cf-spin i:nth-child(1){animation-delay:-1.04s}.cf-spin i:nth-child(2){animation-delay:-.91s}.cf-spin i:nth-child(3){animation-delay:-.78s}.cf-spin i:nth-child(4){animation-delay:-.65s}' ..
            '.cf-spin i:nth-child(5){animation-delay:-.52s}.cf-spin i:nth-child(6){animation-delay:-.39s}.cf-spin i:nth-child(7){animation-delay:-.26s}.cf-spin i:nth-child(8){animation-delay:-.13s}' ..
            '@keyframes cfblink{0%{opacity:1}100%{opacity:.12}}' ..
            '.cf-t{font-size:27px;color:#313131;font-weight:600;letter-spacing:.01em}' ..
            '.cf-f{margin-top:30px;text-align:right}' ..
            '.cf-f b{font-size:15px;color:#f6821f;letter-spacing:.06em}' ..
            '.cf-f span{display:block;color:#c0c4cc;font-size:11px;margin-top:2px}</style>' ..
            '<div class="cf-spin"><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i></div>' ..
            '<div class="cf-t">Verifying…</div>' ..
            '<div class="cf-f"><b>CLOUDFLARE 风格</b><span>WAF</span></div>'
        script = '<script>setTimeout(function(){document.cookie="' .. cc_cookie_name .. '=' .. sig .. '.' .. issue .. ';Path=/;Max-Age=' .. ttl .. ';SameSite=Lax";location.reload()},1200);</script>' ..
            '<noscript><meta http-equiv="refresh" content="3"></noscript>'
    elseif kind == "slider" then
        -- 滑块验证:拖动滑块到最右侧完成人机验证(真人拖动 ≥0.3s,服务端强制停留 ≥1s)
        local sig = cc_hmac(conf, ip .. "|" .. issue)
        local ttl = tonumber(conf.cc_clear_ttl) or 3600
        inner = '<h1>滑动验证</h1><p>检测到异常请求频率,请按住滑块拖到最右侧</p>' ..
            '<div id="sl-track"><div id="sl-fill"></div><div id="sl-handle"><span>»</span></div><div id="sl-tip">按住滑块,拖到最右侧</div></div>' ..
            '<style>#sl-track{position:relative;width:260px;height:38px;margin:14px auto 4px;background:#eef1f6;border-radius:19px;overflow:hidden;text-align:left}' ..
            '#sl-fill{position:absolute;left:0;top:0;height:100%;width:0;background:linear-gradient(90deg,#60a5fa,#3b82f6)}' ..
            '#sl-handle{position:absolute;left:0;top:0;width:52px;height:38px;background:#3b82f6;border-radius:19px;cursor:grab;display:flex;align-items:center;justify-content:center;color:#fff;font-size:16px;user-select:none;touch-action:none}' ..
            '#sl-tip{position:absolute;right:12px;top:50%;transform:translateY(-50%);color:#8a93a6;font-size:12px}' ..
            '</style>' ..
            '<script>(function(){' ..
            'var t=document.getElementById("sl-track"),h=document.getElementById("sl-handle"),f=document.getElementById("sl-fill"),p=document.getElementById("sl-tip");' ..
            'var max=0,sx=0,cur=0,drag=false;' ..
            'function mx(){max=t.offsetWidth-h.offsetWidth;return max}' ..
            'function dn(e){mx();drag=true;sx=(e.touches?e.touches[0].clientX:e.clientX)-cur;h.style.cursor="grabbing";if(p)p.style.opacity=0;e.preventDefault();}' ..
            'function mv(e){if(!drag)return;var x=(e.touches?e.touches[0].clientX:e.clientX)-sx;if(x<0)x=0;if(x>max)x=max;cur=x;h.style.left=x+"px";f.style.width=(x+h.offsetWidth)+"px";if(x>=max)done();}' ..
            'function up(){if(!drag)return;drag=false;if(cur<max){cur=0;h.style.left="0px";f.style.width="0px";}}' ..
            'function done(){drag=false;document.cookie="' .. cc_cookie_name .. '=' .. sig .. '.' .. issue .. ';Path=/;Max-Age=' .. ttl .. ';SameSite=Lax";location.reload();}' ..
            'h.addEventListener("mousedown",dn);h.addEventListener("touchstart",dn);' ..
            'document.addEventListener("mousemove",mv);document.addEventListener("touchmove",mv);' ..
            'document.addEventListener("mouseup",up);document.addEventListener("touchend",up);' ..
            'mx();})();</script>'
    else -- js 无感验证
        local sig = cc_hmac(conf, ip .. "|" .. issue)
        inner = '<h1>安全验证中</h1><p>正在验证浏览器环境,请稍候…</p><div class="ring"></div>'
        script = '<script>document.cookie="' .. cc_cookie_name .. '=' .. sig .. '.' .. issue .. ';Path=/;Max-Age=' .. (tonumber(conf.cc_clear_ttl) or 3600) .. ';SameSite=Lax";location.reload();</script>' ..
            '<noscript><meta http-equiv="refresh" content="3"></noscript>'
    end

    write_log("cc", kind, "challenge", 200)
    ngx.header.content_type = "text/html; charset=utf-8"
    ngx.header["Cache-Control"] = "no-store"
    ngx.status = 200
    ngx.say(challenge_html("安全验证", inner, script))
    return ngx.exit(200)
end

-- 验证码答案校验(验证码模式的表单回跳)
local function cc_captcha_verify(conf)
    -- arg_ 变量在此环境下不保证 URL 解码(%3D 实测未解码),显式解码一次
    local ans = ngx.unescape_uri(ngx.var.arg___kcc_ans or "")
    local tok = ngx.unescape_uri(ngx.var.arg___kcc_tok or "")
    if ans == "" or tok == "" then return end
    local b64, sig = string.match(tok, "^([^%.]+)%.([^%.]+)$")
    if not b64 or not sig then return end
    local payload = ngx.decode_base64(b64)
    if not payload then return end
    if cc_hmac(conf, payload .. "|" .. ip) ~= sig then return end
    local issue, a, b, id = string.match(payload, "^(%d+)|(%d+)|(%d+)|(%x+)$")
    if not issue then return end
    local now = ngx.now()
    if now - tonumber(issue) > 300 or tonumber(issue) - now > 30 then return end
    local dict = ngx.shared.kunwaf_cc
    local target = dict:get(captcha_key(id))
    if not target then return end
    dict:delete(captcha_key(id))
    if tonumber(ans) ~= tonumber(a) + tonumber(b) then return target end
    -- 通过:颁发 HttpOnly 放行 Cookie 并跳回
    local val = cc_hmac(conf, ip .. "|" .. issue)
    ngx.header["Set-Cookie"] = cc_cookie_name .. "=" .. val .. "." .. issue .. "; Path=/; Max-Age=" .. (tonumber(conf.cc_clear_ttl) or 3600) .. "; HttpOnly; SameSite=Lax"
    return ngx.redirect(captcha_target(target))
end

-- CC 防护
-- ===== 敏感路径限速:对指定 URL 前缀做独立 IP 频率限制 =====
local function url_rate_check(conf)
    local rules = conf.url_rate_rules
    if type(rules) ~= "table" or #rules == 0 then return end
    local dict = ngx.shared.kunwaf_cc
    if not dict then return end
    local seen, violation = {}, nil
    for _, rule in ipairs(rules) do
        if rule.path and rule.limit and rule.limit > 0 then
            local prefix = rule.path
            local path = prefix:find("?", 1, true) and uri or request_path
            if not seen[prefix] and string.sub(path, 1, #prefix) == prefix then
                seen[prefix] = true
                local window = tonumber(rule.window) or 60
                local bucket = math.floor(ngx.now() / window)
                local key = site_scope .. "ur:" .. ip .. ":" .. window .. ":" .. bucket .. ":" .. prefix
                local newval = dict:incr(key, 1, 0, window * 3)
                if not violation and newval and newval > rule.limit then
                    violation = prefix .. " " .. newval .. "/" .. window .. "s"
                end
            end
        end
    end
    if violation then return policy_response("url_rate", violation, 429, "429 Too Many Requests") end
end

-- ===== 目录扫描防御:统计窗口内不同 URI 数量,超高即判定为暴力枚举 =====
local function dirscan_check(conf)
    if not conf.dirscan_enable then return end
    local dict = ngx.shared.kunwaf_cc
    if not dict then return end
    local window = tonumber(conf.dirscan_window) or 60
    local threshold = tonumber(conf.dirscan_threshold) or 30
    local base = scan_bucket(window)
    local reset = dict:get(base .. ":reset")
    if reset then base = base .. ":" .. reset end
    local uri_key = base .. ":" .. ngx.md5(request_path)
    local cnt_key = base .. ":count"
    local newval
    if dict:add(uri_key, 1, window * 3) then
        newval = dict:incr(cnt_key, 1, 0, window * 3)
    else
        newval = dict:get(cnt_key)
    end
    if newval and newval > threshold then
        if active_mode == "block" and conf.ip_ban_enable then
            ban_ip(conf, "dirscan", conf.ip_ban_duration or 600)
        end
        return policy_response("dirscan", newval .. " uris/" .. window .. "s", 403, "403 Forbidden (scanning detected)")
    end
end

-- ===== HTTP 方法白名单 =====
local function method_whitelist_check(conf)
    if not conf.method_whitelist_enable then return end
    local wl = conf.method_whitelist
    if type(wl) ~= "table" or #wl == 0 then return end
    local method = ngx.req.get_method()
    for _, m in ipairs(wl) do
        if method == m then return end
    end
    return policy_response("method_wl", method, 405, "405 Method Not Allowed")
end

local function cc_check(conf)
    if not conf.cc_enable then return end
    local method = ngx.req.get_method()
    local browser_method = method == "GET" or method == "HEAD"
    local acme_prefix = "/.well-known/acme-challenge/"
    if browser_method and request_path:sub(1, #acme_prefix) == acme_prefix then return end
    local dict = ngx.shared.kunwaf_cc
    if not dict then return end
    local window = tonumber(conf.cc_interval) or 10
    local limit = tonumber(conf.cc_limit) or 120
    local bucket = math.floor(ngx.now() / window)
    local key = site_scope .. ip .. "|" .. window .. "|" .. bucket
    local newval = dict:incr(key, 1, 0, window * 3)
    local exceeded = newval and newval > limit
    if exceeded then
        count_violation(conf, "cc")
        return policy_response("cc", newval .. "/" .. window .. "s", 403, "403 Too Many Requests")
    end
    if active_mode == "block" and conf.cc_mode ~= "rate" and browser_method and not cc_cookie_valid(conf) then
        return conf.cc_mode
    end
end

-- (曾经的第二个 url_rate_check 死副本已删除:它覆盖了上方真正的敏感路径
--  限速实现,体内还内嵌旧版超限挑战逻辑,且自身从未被主流程调用——
--  导致目录扫描/方法白名单/敏感路径限速三个检查全部从未执行)

-- ============ 主流程 ============
local site_waf = ngx.var.kunpanel_site_waf or ""
if site_waf == "0" then return end
local conf = load_conf()
if not conf then return ngx.exit(503) end
if not conf.enabled then return end
if MODE_LABELS[conf.mode] then active_mode = conf.mode end

local ua = ngx.var.http_user_agent or ""
local host = ngx.var.host

-- Explicit choices are scoped to the selected Nginx virtual server.
local state, encoded_policy
state, site_id, encoded_policy = string.match(site_waf, "^([1i]):([%w_.-]+):([%w+/=]*)$")
if (state or site_waf) ~= "1" and type(conf.site_off) == "table" then
    for _, off in ipairs(conf.site_off) do
        if off == host then return end
    end
end
if site_id then
    site_scope = "site:" .. site_id .. ":"
    cc_cookie_name = "kun_cc_" .. ngx.md5(site_id)
else
    -- Older vhosts may not have a site ID. Use the selected server and its
    -- listening port so unrelated sites do not share their limits or bans.
    local vhost = ngx.md5((ngx.var.server_name or "") .. ":" .. (ngx.var.server_port or ""))
    site_scope = "vhost:" .. vhost .. ":"
    cc_cookie_name = "kun_cc_" .. vhost
end
if encoded_policy and encoded_policy ~= "" then
    local encoded = ngx.decode_base64(encoded_policy)
    local policy = encoded and json.decode(encoded)
    if type(policy) == "table" then
        if type(policy.rule_groups) == "table" and type(conf.rule_groups) == "table" then
            setmetatable(policy.rule_groups, { __index = conf.rule_groups })
        end
        conf = setmetatable(policy, { __index = conf })
    end
end
if conf.cc_mode ~= "rate" and (type(conf.cc_secret) ~= "string" or #conf.cc_secret < 32) then
    conf = setmetatable({ cc_mode = "rate" }, { __index = conf })
end
ip = client_ip(conf)
-- Match netip.Addr.Unmap used by the automatic ban ledger.
ip = ip:match("^::ffff:(%d+%.%d+%.%d+%.%d+)$") or ip

-- HTTP 请求走私检测:CL/TE 头冲突、重复 Content-Length、未知 Transfer-Encoding
-- (RE2 兼容写法;命中直接 400,此类请求无法被可靠路由,不提供放行模式)
do
    local h_cl = ngx.var.http_content_length
    local h_te = ngx.var.http_transfer_encoding
    if h_cl then
        local n = select(2, string.gsub(h_cl, ",", ""))
        if string.match(h_cl, "^%s*%d+%s*$") == nil or n and n > 0 then
            write_log("smuggle", "invalid Content-Length", "block", 400)
            return ngx.exit(400)
        end
    end
    if h_te and h_cl then
        write_log("smuggle", "both TE and CL present", "block", 400)
        return ngx.exit(400)
    end
    if h_te and not string.match(string.lower(h_te), "chunked") and not string.match(string.lower(h_te), "identity") then
        write_log("smuggle", "unknown transfer-encoding", "block", 400)
        return ngx.exit(400)
    end
end

if ip_in_list(ip, conf.ip_white) then return end
if in_list(uri, conf.url_white) then return end

-- Check active bans before honeypots, spider DNS lookups and rate counters.
if cached.auto_ips[ip] then
    local expiry = conf.auto_ban_expires and conf.auto_ban_expires[ip]
    if not expiry or expiry > ngx.time() then
        policy_response("ip_auto_ban", "auto blacklist", 403, "403 Forbidden")
    end
end
local banDict = ngx.shared.kunwaf_ban
if banDict and banDict:get(site_scope .. "b:" .. ip) then
    if active_mode == "monitor" then
        write_log("ip_ban", "banned ip request", "monitor")
    else
        write_log("ip_ban", "banned ip request", "block", 403)
        return ngx.exit(403)
    end
end

if conf.honeypot_enable and type(conf.honeypot_paths) == "table" then
    for _, hp in ipairs(conf.honeypot_paths) do
        if hp ~= "" and string.sub(uri, 1, #hp) == hp then
            if active_mode == "block" then
                ban_ip(conf, "honeypot", 86400)
            end
            policy_response("honeypot", "访问蜜罐路径", 404, "404 Not Found")
            break
        end
    end
end

local spider_domains = {
    googlebot = { ".googlebot.com" },
    bingbot = { ".search.msn.com" },
    baiduspider = { ".baidu.com", ".baidu.jp" },
    yandexbot = { ".yandex.ru", ".yandex.net", ".yandex.com" },
}

local function dns_nameservers()
    local now = ngx.now()
    local entry = package.loaded["kunpanel.waf.dns_nameservers"]
    if entry and entry.expires > now then return entry.servers end
    local servers = {}
    local file = io.open("/etc/resolv.conf", "r")
    if file then
        for line in file:lines() do
            local server = line:match("^%s*nameserver%s+([^%s#;]+)")
            if server and parse_ip(server) then
                servers[#servers + 1] = server
                if #servers == 3 then break end
            end
        end
        file:close()
    end
    if #servers == 0 then servers = { "8.8.8.8" } end
    package.loaded["kunpanel.waf.dns_nameservers"] = { servers = servers, expires = now + 300 }
    return servers
end

local function verified_spider_ttl(ip, packed, domains)
    local ok, dns = pcall(require, "resty.dns.resolver")
    if not ok then return end
    local resolver = dns:new({ nameservers = dns_nameservers(), timeout = 1500, retrans = 2 })
    if not resolver then return end
    local reverse = resolver:reverse_query(ip)
    if not reverse or reverse.errcode then return end
    local record_type = #packed == 16 and dns.TYPE_AAAA or dns.TYPE_A
    for _, ptr in ipairs(reverse) do
        if type(ptr.ptr) == "string" then
            local host = ptr.ptr:lower():gsub("%.$", "")
            for _, suffix in ipairs(domains) do
                if host:sub(-#suffix) == suffix then
                    local forward = resolver:query(host, { qtype = record_type })
                    if forward and not forward.errcode then
                        for _, answer in ipairs(forward) do
                            if type(answer.address) == "string" and parse_ip(answer.address) == packed then
                                return math.min(3600, tonumber(ptr.ttl) or 3600, tonumber(answer.ttl) or 3600)
                            end
                        end
                    end
                    break
                end
            end
        end
    end
end

local function spider_dns_verified(ip, ua)
    local spider = ngx.re.match(ua:lower(), [[\b(googlebot|bingbot|baiduspider|yandexbot)\b]], "jo")
    if not spider then return false end
    local packed = parse_ip(ip)
    if not packed then return false end
    if #packed == 16 and packed:sub(1, 12) == string.rep("\0", 10) .. "\xff\xff" then
        packed = packed:sub(13)
        ip = string.format("%d.%d.%d.%d", packed:byte(1, 4))
    end
    local name = spider[1]
    local cache = ngx.shared.kunwaf_cc
    local key = "spider:" .. name .. ":" .. packed
    local verdict = cache and cache:get(key)
    if verdict ~= nil then return verdict end
    local ttl = verified_spider_ttl(ip, packed, spider_domains[name])
    if cache then
        if not ttl then
            cache:safe_set(key, false, 60)
        elseif ttl > 0 then
            cache:safe_set(key, true, ttl)
        end
    end
    return ttl ~= nil
end

-- 搜索引擎蜘蛛白名单:命中后仅豁免 CC 人机验证,封禁/黑名单/规则扫描照常。
-- 安全前提:白名单默认关闭;开启时建议同时开 spider_verify_dns(反向 DNS+正向确认),
-- 否则伪造 Googlebot UA 也能豁免 CC(但规则与封禁仍然生效,不会完全绕过)
local spider_skip_cc = false
if conf.spider_white_enable and in_list(ua, conf.spider_white) then
    if not conf.spider_verify_dns or spider_dns_verified(ip, ua) then
        spider_skip_cc = true
    end
end

-- IP 黑名单
if ip_in_list(ip, conf.ip_black) then
    policy_response("ip_black", ip, 403, "403 Forbidden")
end

-- UA 黑名单
if in_list(ua, conf.ua_black) then
    policy_response("ua_black", ua, 403, "403 Forbidden")
end

-- 空 UA 拦截(常见脚本工具特征;正规浏览器必有 UA)
if conf.empty_ua_block and (ua == "" or ua == nil) then
    policy_response("empty_ua", "-", 403, "403 Forbidden (empty UA)")
end

-- HTTP/1.0 拦截(大量扫描器/攻击工具使用 HTTP/1.0 规避日志与特征)
if conf.http10_block and ngx.var.server_protocol == "HTTP/1.0" then
    policy_response("http10", ngx.var.server_protocol, 403, "403 Forbidden (HTTP/1.0)")
end

-- 危险 HTTP 方法拦截(TRACE/TRACK/CONNECT 等)
if conf.method_block_enable and type(conf.method_block_list) == "table" then
    local method = ngx.req.get_method()
    for _, bm in ipairs(conf.method_block_list) do
        if method == bm then
            policy_response("method", method, 405, "405 Method Not Allowed")
            break
        end
    end
end

-- CC 防护(蜘蛛白名单命中时豁免人机验证;封禁与规则扫描不豁免)
local challenge
if not spider_skip_cc then challenge = cc_check(conf) end

-- 敏感路径限速 / 目录扫描防御 / HTTP 方法白名单。
-- 此前三个检查从未被主流程调用(唯一的调用链在被同名定义覆盖的死副本里,
-- 而该副本自身也无人调用)——界面配置齐全但引擎从未执行,现接回主流程
url_rate_check(conf)
dirscan_check(conf)
method_whitelist_check(conf)

-- 规则扫描
local targets = {}
local seen_targets = {}
local function add_unique(value, source, raw)
    if value ~= "" and not seen_targets[value] then
        targets[#targets + 1] = { value = value, source = source, raw = raw or value }
        seen_targets[value] = true
    end
end

local function add_target(raw, source, form_encoded)
    if not raw or raw == "" then return end
    add_unique(raw, source)
    local current = raw
    if form_encoded then
        -- In form data, raw plus signs stand for spaces, including when
        -- there are no percent escapes. A decoded %2B is still a plus.
        current = raw:gsub("%+", " ")
        add_unique(current, source, raw)
    end
    for _ = 1, 2 do
        local decoded = ngx.unescape_uri(current)
        if decoded == current then break end
        add_unique(decoded, source, raw)
        current = decoded
    end
end
add_target(ua, "User-Agent")
add_target(ngx.var.args or "", "查询参数", true)
add_target(uri, "请求 URI")
add_target(ngx.var.http_referer or "", "Referer")

-- Reject NUL bytes in URI forms. Percent encoding alone is valid input.
local raw_uri = ngx.var.request_uri or ""
local uri_decoded = ngx.unescape_uri(raw_uri)
if raw_uri:find("\x00", 1, true) or uri_decoded:find("\x00", 1, true) then
    block_or_alert(conf, "encoding", "null byte in URI")
end

local function read_request_body(limit)
    ngx.req.read_body()
    local data = ngx.req.get_body_data()
    if data then return data:sub(1, limit + 1) end
    local path = ngx.req.get_body_file()
    if not path then return end
    local file, err = io.open(path, "rb")
    if not file then return nil, err end
    local body, read_err = file:read(limit + 1)
    file:close()
    return body, read_err
end

local function header_parameters(value)
    return ngx.re.gmatch(value, [[;[ \t]*([\w*-]+)[ \t]*=[ \t]*(?:"((?:[^"\\]|\\.)*)"|([^; \t]+))]], "jo")
end

local function inspect_uploads(conf, body, content_type)
    local boundary
    local params = header_parameters(content_type)
    if not params then return end
    for parameter in params do
        if parameter[1]:lower() == "boundary" then
            boundary = parameter[2] or parameter[3]
            break
        end
    end
    if not boundary or #boundary == 0 or #boundary > 70 or boundary:find("[\r\n]") then return end
    local marker = "--" .. boundary
    local delimiter = "\r\n" .. marker
    local function boundary_at(position)
        local start = position + #marker
        local ending = body:find("\r\n", start, true)
        local length = (ending or (#body + 1)) - start
        if length > 76 then return end
        local tail = body:sub(start, start + length - 1):gsub("[ \t]+$", "")
        if tail == "--" then return false end
        if tail == "" and ending then return ending + 2 end
    end
    local function next_boundary(from)
        local position = body:find(delimiter, from, true)
        while position do
            local headers_start = boundary_at(position + 2)
            if headers_start ~= nil then return position, headers_start end
            position = body:find(delimiter, position + #delimiter, true)
        end
    end
    local headers_start
    if body:sub(1, #marker) == marker then headers_start = boundary_at(1) end
    if headers_start == nil then
        local _, first = next_boundary(1)
        headers_start = first
    end
    while headers_start do
        local next_part, next_headers = next_boundary(headers_start)
        local scan_end = math.min((next_part or (#body + 1)) - 1, headers_start + 64 * 1024 + 3)
        local headers = body:sub(headers_start - 2, scan_end)
        local headers_end = headers:find("\r\n\r\n", 3, true)
        if headers_end then
            headers = headers:sub(1, headers_end - 1)
            local disposition = ngx.re.match(headers, [[\r\nContent-Disposition[ \t]*:[ \t]*([^\r\n]*(?:\r\n[ \t]+[^\r\n]*)*)]], "ijo")
            if disposition and disposition[1]:lower():match("^form%-data[ \t]*;") then
                local attributes = header_parameters((disposition[1]:gsub("\r\n[ \t]+", " ")))
                if attributes then
                    for attribute in attributes do
                        local name = attribute[1]:lower()
                        local filename = attribute[2] or attribute[3]
                        if name == "filename*" then
                            local encoded = filename:match("^[^']*'[^']*'(.*)$")
                            filename = encoded and ngx.unescape_uri(encoded) or filename
                        end
                        if name == "filename" or name == "filename*" then
                            local ext = filename:lower():match("%.([%a%d]+)$")
                            if ext and DangerousUploadExt[ext] then
                                block_or_alert(conf, "upload_block", "文件名: " .. filename:sub(1, 512))
                                break
                            end
                        end
                    end
                end
            end
        end
        headers_start = next_headers
    end
end

local function add_json_body(body)
    if not body:find("\\", 1, true) then return end
    -- Keep JSON delimiters and scan one additional body variant regardless of
    -- how many string fields it contains.
    local decoded = ngx.re.gsub(body, [["(?:[^"\\]++|\\.)*+"]], function(token)
        local quoted = token[0]
        if quoted:find("\\", 2, true) then
            local value = json.decode(quoted)
            if type(value) == "string" then return '"' .. value .. '"' end
        end
        return quoted
    end, "jo")
    if decoded then add_unique(decoded, "请求体", body) end
end

local limit_mb = math.max(1, math.min(16, tonumber(conf.body_limit_mb) or 1))
local limit = limit_mb * 1024 * 1024
local reject_large = conf.block_over_limit == true and active_mode == "block"
local limit_detail = "请求体超过 " .. limit_mb .. " MiB 检测上限"
if reject_large and (tonumber(ngx.var.content_length) or 0) > limit then
    return policy_response("body_limit", limit_detail, 413, "413 Content Too Large")
end
local body, body_err = read_request_body(limit)
if body_err then
    ngx.log(ngx.ERR, "KunPanel WAF could not inspect request body: ", body_err)
    return ngx.exit(503)
end
if body and body ~= "" then
    local truncated = #body > limit
    if truncated then
        if reject_large then
            return policy_response("body_limit", limit_detail, 413, "413 Content Too Large")
        end
        write_log("body_limit", limit_detail, "notice")
        body = body:sub(1, limit)
    end
    local content_type_header = ngx.var.content_type or ""
    local content_type = content_type_header:match("^%s*([^;%s]+)")
    content_type = content_type and content_type:lower()
    if conf.upload_enabled ~= false and content_type == "multipart/form-data" then
        inspect_uploads(conf, body, content_type_header)
    end
    if content_type == "application/x-www-form-urlencoded" then
        add_target(body, "请求体", true)
    else
        add_unique(body, "请求体")
        if not truncated and content_type and (content_type == "application/json" or content_type:match("^application/.+%+json$")) then
            add_json_body(body)
        end
    end
end

local rg = conf.rule_groups or {}
local rules = conf.rules or {}
local raw_path = raw_uri:match("^[^?]*")
local path_targets = {{value = request_path, source = "请求路径", raw = raw_path}}
if raw_path ~= request_path then
    path_targets[#path_targets + 1] = {value = raw_path, source = "请求路径", raw = raw_path}
end
local function log_detail(target, offset)
    local start = target.raw == target.value and math.max(1, offset - 100) or 1
    return target.source .. " | " .. target.raw:sub(start, start + 511)
end
for group, pats in pairs(rules) do
    -- 规则组独立开关
    if rg[group] ~= false and type(pats) == "table" then
        for _, target in ipairs(group == "sensitive" and path_targets or targets) do
            local matched
            -- Scanner product names in documentation paths and search queries
            -- are ordinary content. Match these signatures in the client UA.
            if group ~= "scan" or target.source == "User-Agent" then
                for _, pat in ipairs(pats) do
                    local offset = rule_match(target.value, pat)
                    if offset then
                        block_or_alert(conf, group, log_detail(target, offset))
                        matched = true
                        break
                    end
                end
            end
            if matched then break end
        end
    end
end

-- 用户自定义规则(面板可增删,保存即热更新)
-- 注意:Go 侧 nil 切片序列化为 null,而 ngx.null 是真值 userdata,必须显式判型
local customs = conf.custom_rules
if type(customs) ~= "table" then customs = {} end
for _, cr in ipairs(customs) do
    if cr and cr.pattern and cr.pattern ~= "" then
        for _, target in ipairs(targets) do
            local offset = rule_match(target.value, cr.pattern)
            if offset then
                local label = cr.label ~= "" and cr.label
                block_or_alert(conf, "custom", (label and (label .. " | ") or "") .. log_detail(target, offset))
                break
            end
        end
    end
end
if challenge then
    local return_to
    if challenge == "captcha" and ngx.req.get_method() == "GET" and ngx.var.arg___kcc_ans then
        return_to = cc_captcha_verify(conf)
    end
    return serve_challenge(conf, challenge, return_to)
end
