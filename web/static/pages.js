/* ============ 坤面板 - 页面渲染(骨架屏 + 渐入动效 + 全 SVG 图标) ============ */
"use strict";

const PAGES = {};
const _pageTimers = [];

function setPageTimer(fn, ms) { const id = setInterval(fn, ms); _pageTimers.push(id); return id; }
function clearPageTimers() { _pageTimers.forEach(clearInterval); _pageTimers.length = 0; }

/* ================= 工具 ================= */
PAGES.tools = {
  title: "工具",
  render(el) {
    return this.renderGuardPanel(el);
  },
  renderGuardPanel(el, site) {
    const base = site ? "/websites/" + encodeURIComponent(site.id) + "/queues" : "/tools/supervisor";
    const endpoint = name => base + "/" + encodeURIComponent(name);
    el.innerHTML = (site ? '<div class="settings-section">' : '<div class="card"><div class="hub-tabs"><span class="hub-tab active">进程守护</span></div>') +
      '<div class="tool-guard-top"><div>' + (site ? '<div data-guard-runtime class="help" aria-live="polite"></div>' : '<h3>守护进程</h3><p class="help">通过 systemd 管理需要持续运行的程序。</p>') + '</div>' +
      '<div class="am-ops"><button type="button" class="btn btn-plain btn-sm" data-refresh>' + I("refresh") + ' 刷新</button>' +
      '<button type="button" class="btn btn-primary btn-sm" data-add disabled>' + I("plus") + (site ? ' 添加队列' : ' 添加守护进程') + '</button></div></div>' +
      '<div data-guard-list>' + skeletonTable(4, 5) + '</div></div>';
    const list = qs("[data-guard-list]", el);
    const add = qs("[data-add]", el);
    let revision = 0, loading = false, pending = 0, maxProcesses = 1, siteRuntime;
    const label = p => p.label || p.name;

    async function refresh(quiet) {
      if (!list.isConnected || (quiet && (loading || pending))) return;
      const current = ++revision;
      loading = true;
      try {
        const data = await api(base);
        if (current !== revision || !list.isConnected) return;
        siteRuntime = data.runtime;
        add.disabled = !data.available || !!site && !siteRuntime;
        if (site) {
          const runtime = qs("[data-guard-runtime]", el);
          runtime.innerHTML = siteRuntime ? '运行用户 <code>' + esc(siteRuntime.user) + '</code><br>PHP CLI <code>' + esc(siteRuntime.php) + '</code>' : esc(data.runtime_error || "");
        }
        if (!data.available) {
          list.innerHTML = emptyState("server", "进程守护不可用", "此功能需要面板以 root 身份运行在使用 systemd 的 Linux 上。");
          return;
        }
        maxProcesses = data.max_processes;
        renderRows(data.processes);
      } catch (e) {
        if (!quiet && current === revision && list.isConnected) {
          list.innerHTML = emptyState("warn", "读取守护进程失败", e.message);
        }
      } finally {
        if (current === revision) loading = false;
      }
    }
    function renderRows(processes) {
      if (!processes.length) {
        list.innerHTML = emptyState("tool", site ? "暂无队列守护" : "暂无守护进程", site ? "添加 Laravel 队列、Horizon 或自定义启动命令。" : "添加一个程序，设置它的启动命令和运行用户。");
        return;
      }
      const labels = { start: "启动", stop: "停止", restart: "重启", logs: "日志", edit: "编辑", delete: "删除" };
      const states = { active: "运行中", inactive: "已停止", failed: "运行失败", activating: "启动中", deactivating: "停止中", reloading: "重载中" };
      list.innerHTML = '<div class="table-wrap"><table class="table tool-guard-table"><thead><tr>' +
        '<th scope="col">名称 / 启动命令</th><th scope="col">运行用户</th><th scope="col">状态 / PID</th>' +
        '<th scope="col">开机自启</th><th scope="col">操作</th></tr></thead><tbody>' + processes.map((p, i) => {
          const started = p.instances.filter(instance => ["active", "activating", "reloading"].includes(instance.state)).length;
          const running = p.instances.filter(instance => instance.state === "active").length;
          const stateLabel = instance => instance.sub_state === "auto-restart" ? "等待重启" : states[instance.state] || "未知";
          const state = p.instances.every(instance => stateLabel(instance) === stateLabel(p)) ? stateLabel(p) : "状态不一致";
          const tag = running === p.process_count ? "tag-success" :
            p.instances.some(instance => instance.state === "failed") ? "tag-danger" : "tag-info";
          const ops = started < p.process_count ? ["start"] : [];
          if (started) ops.push("stop", "restart");
          const pids = p.instances.map(instance => instance.pid).filter(Boolean);
          const restarts = p.instances.reduce((total, instance) => total + instance.restarts, 0);
          return '<tr><td><strong>' + esc(label(p)) + '</strong>' +
            (p.note ? '<span class="help tool-guard-note">' + esc(p.note) + '</span>' : '') +
            '<code title="' + esc(p.command) + '">' + esc(p.command) + '</code>' +
            '<a class="mono" href="#/files?path=' + encodeURIComponent(p.directory) + '">' + esc(p.directory) + '</a></td>' +
            '<td class="mono">' + esc(p.user) + '</td><td><span class="tag ' + tag + '">' + state + '</span>' +
            '<div class="help">' + (p.process_count > 1 ? '运行 ' + running + ' / ' + p.process_count + ' · ' : '') +
            (pids.length ? 'PID ' + esc(pids.join(", ")) : '—') + (restarts ? ' · 重启 ' + esc(restarts) + ' 次' : '') + '</div></td>' +
            '<td>' + (p.auto_start ? "已启用" : "已关闭") + '</td><td><div class="am-ops">' +
            ops.concat(["logs"], site ? (siteRuntime ? ["edit"] : []) : p.site_id ? [] : ["edit"], ["delete"]).map(action => '<button type="button" class="btn btn-xs ' +
              (action === "delete" ? "btn-danger-plain" : "btn-plain") + '" data-index="' + i + '" data-action="' + action + '">' +
              labels[action] + '</button>').join("") + (!site && p.site_id ? '<a class="btn btn-xs btn-plain" href="#/websites?queues=' + encodeURIComponent(p.site_id) + '">网站设置</a>' : '') + '</div></td></tr>';
        }).join("") + '</tbody></table></div>';
      qsa("[data-action]", list).forEach(button => {
        button.onclick = async () => {
          const p = processes[Number(button.dataset.index)], action = button.dataset.action;
          if (action === "edit") return editGuard(p);
          if (action === "logs") return showLogs(p);
          if (action === "delete" && !(await confirmDlg("删除守护进程 <b>" + esc(label(p)) + "</b>？该进程会先停止。"))) return;
          await mutate(button, endpoint(p.name) + (action === "delete" ? "" : "/" + action),
            { method: action === "delete" ? "DELETE" : "POST", body: {}, timeout: 0 }, labels[action] + "操作已完成");
        };
      });
    }
    async function mutate(button, path, options, message, layer) {
      button.disabled = true;
      pending++;
      try {
        const result = await api(path, options);
        if (layer) layer.close();
        if (result && result.warning) toast(result.warning, "error", 6000);
        else toast(message);
        await refresh();
      } catch (e) {
        toast(e.message, "error", 6000);
        if (!layer) await refresh();
      } finally {
        pending--;
        button.disabled = false;
      }
    }
    async function editGuard(p) {
      const m = (site ? openLayer : modal)({
        title: p ? "编辑守护进程 · " + label(p) : site ? "添加队列守护" : "添加守护进程", width: 620,
        body: '<form id="guard-form"><div class="form-grid">' +
          '<div class="form-item required"><label for="guard-name">名称</label><input class="input mono" id="guard-name" name="name" required maxlength="' + (site ? 30 : 48) + '" pattern="[A-Za-z0-9][A-Za-z0-9_\\-]*" placeholder="例如 queue-worker"' + (p ? ' readonly' : '') + '></div>' +
          '<div class="form-item required"><label for="guard-user">运行用户</label>' + (site ? '<input class="input mono" id="guard-user" name="user" readonly>' : '<select class="select" id="guard-user" name="user" required disabled><option value="">正在读取系统用户…</option></select><div class="help" id="guard-user-warning" role="status" hidden></div>') + '</div></div>' +
          '<div class="form-item required"><label for="guard-dir">运行目录</label><input class="input mono" id="guard-dir" name="directory" required maxlength="4096" placeholder="/srv/my-app"' + (site ? ' readonly' : '') + '></div>' +
          (site && !p ? '<div class="form-item"><label for="guard-preset">队列预设</label><select class="select" id="guard-preset"><option value="">自定义命令</option><option value="queue-worker">Laravel Queue Worker</option><option value="horizon">Laravel Horizon</option></select></div>' : '') +
          '<div class="form-item required"><label for="guard-command">启动命令</label><input class="input mono" id="guard-command" name="command" required maxlength="4096" spellcheck="false" placeholder="' + (site ? 'php artisan queue:work' : '/usr/bin/python3 worker.py') + '">' +
          '<div class="help">填写前台运行命令，例如直接启动应用脚本。</div></div>' +
          '<div class="form-item required"><label for="guard-count">进程数量</label><input class="input" id="guard-count" name="process_count" type="number" min="1" max="' +
          esc(maxProcesses) + '" step="1" required><div class="help">运行同一条命令的实例数。</div></div>' +
          '<div class="form-item"><label for="guard-note">备注</label><input class="input" id="guard-note" name="note" maxlength="512"></div>' +
          '<div class="tool-guard-options"><label><input type="checkbox" name="restart_on_failure"> ' + (site ? '退出后自动重启' : '异常退出后重启') + '</label>' +
          '<label><input type="checkbox" name="auto_start"> 开机自启</label>' +
          (p ? '<div class="help">保存后，正在运行的进程会重启以加载新配置。</div>' :
            '<label><input type="checkbox" name="start_now" checked> 保存后启动</label>') +
          '</div></form>',
        footer: '<button type="button" class="btn btn-plain" data-cancel>取消</button>' +
          '<button type="submit" class="btn btn-primary" form="guard-form" data-save disabled>保存</button>'
      });
      const form = qs("form", m.el);
      const fields = form.elements;
      const save = qs("[data-save]", m.el);
      for (const field of ["name", "directory", "command", "note"]) {
        fields[field].value = p ? p[field] : "";
      }
      if (p) fields.name.value = label(p);
      fields.process_count.value = p ? p.process_count : 1;
      fields.restart_on_failure.checked = !p || p.restart_on_failure;
      fields.auto_start.checked = !!p && p.auto_start;
      qs("[data-cancel]", m.el).onclick = m.close;
      form.onsubmit = event => {
        event.preventDefault();
        if (save.disabled || !form.reportValidity()) return;
        const body = { name: fields.name.value.trim(), user: fields.user.value.trim(), directory: fields.directory.value.trim(),
          command: fields.command.value, note: fields.note.value.trim(), restart_on_failure: fields.restart_on_failure.checked,
          process_count: fields.process_count.valueAsNumber,
          auto_start: fields.auto_start.checked, start_now: !!fields.start_now && fields.start_now.checked };
        mutate(save, p ? endpoint(p.name) : base,
          { method: p ? "PUT" : "POST", body: body, timeout: 0 }, "守护进程已保存", m);
      };
      if (site) {
        fields.user.value = siteRuntime.user;
        fields.directory.value = siteRuntime.directory;
        save.disabled = false;
        const preset = qs("#guard-preset", m.el);
        if (preset) preset.onchange = () => {
          if (preset.value === "") return;
          if (!fields.name.value) fields.name.value = preset.value;
          fields.command.value = preset.value === "horizon" ? "exec php artisan horizon" : "exec php artisan queue:work";
          fields.process_count.value = 1;
        };
        return;
      }
      try {
        const data = await api(base + "/users?details=1");
        if (!form.isConnected) return;
        fields.user.replaceChildren(new Option("请选择运行用户", ""));
        const users = data.users;
        if (p && !users.includes(p.user)) users.push(p.user);
        users.forEach(name => {
          const label = name === data.default_user ? name + "（守护专用）" : name === "root" ? "root（管理员）" : name;
          fields.user.add(new Option(label, name));
        });
        fields.user.value = p ? p.user : data.default_user || "";
        if (data.warning && (!p || p.user === "kunpanel-supervisor")) {
          const warning = qs("#guard-user-warning", form);
          warning.textContent = data.warning;
          warning.hidden = false;
        }
        fields.user.disabled = save.disabled = false;
      } catch (e) {
        if (form.isConnected) fields.user.options[0].textContent = "读取系统用户失败：" + e.message;
      }
    }
    function showLogs(p) {
      const m = (site ? openLayer : modal)({
        title: "运行日志 · " + label(p), width: 840,
        body: '<p class="help">最近 200 行，包含程序输出和 systemd 运行记录。</p>' +
          (p.process_count > 1 ? '<div class="form-item"><label for="guard-log-instance">进程实例</label><select id="guard-log-instance" class="select">' +
            '<option value="">全部实例</option>' + p.instances.map(instance =>
              '<option value="' + esc(instance.index) + '">实例 ' + esc(instance.index) + '</option>').join("") + '</select></div>' : '') +
          '<pre class="log-view tool-guard-log" tabindex="0">加载中…</pre>',
        footer: '<button type="button" class="btn btn-plain" data-close>关闭</button>' +
          '<button type="button" class="btn btn-primary" data-reload>刷新日志</button>'
      });
      const log = qs("pre", m.el), button = qs("[data-reload]", m.el), instance = qs("#guard-log-instance", m.el);
      let logRevision = 0;
      async function fetchLogs() {
        const request = ++logRevision;
        button.disabled = true;
        try {
          const data = await api(endpoint(p.name) + "/logs" + (instance && instance.value ? "?instance=" + encodeURIComponent(instance.value) : ""));
          if (request === logRevision) {
            log.textContent = data.content || "暂无日志";
            log.scrollTop = log.scrollHeight;
          }
        } catch (e) { if (request === logRevision) log.textContent = e.message; }
        finally { if (request === logRevision) button.disabled = false; }
      }
      qs("[data-close]", m.el).onclick = m.close;
      button.onclick = fetchLogs;
      if (instance) instance.onchange = fetchLogs;
      fetchLogs();
    }
    add.onclick = () => editGuard();
    qs("[data-refresh]", el).onclick = () => refresh();
    if (!site) setPageTimer(() => { if (document.visibilityState === "visible") refresh(true); }, 5000);
    return refresh();
  },
};

/* ================= 概览 ================= */
PAGES.dashboard = {
  title: "概览",
  async render(el) {
    var skLight = "background:linear-gradient(90deg,rgba(255,255,255,.10) 25%,rgba(255,255,255,.22) 45%,rgba(255,255,255,.10) 65%);background-size:400% 100%";
    el.innerHTML = '<div class="kpi-strip">' + Array(6).fill('<div class="card kpi-card"><div class="sk" style="height:40px"></div></div>').join("") + "</div>" +
      '<div class="dash-hero"><div class="sk" style="height:22px;width:200px;margin:6px 0 14px;' + skLight + '"></div><div class="sk" style="height:13px;width:320px;max-width:75%;' + skLight + '"></div></div>' +
      '<div class="dash-info">' + skeletonTable(4, 2, 110) + skeletonTable(5, 2, 110) + skeletonTable(4, 2, 110) + "</div>";
    // 快速切走再返回时，旧请求也可能看到 dashboard，只更新本次加载的页面。
    const loading = el.firstElementChild;
    let results;
    try {
      results = await Promise.all([
        api("/dashboard"),
        api("/websites").catch(function() { return []; }),
        api("/db/instances").catch(function() { return []; }),
        api("/crons").catch(function() { return []; }),
        api("/uptime/monitors").catch(function() { return []; }),
        api("/ssl/certs").catch(function() { return []; }),
        api("/settings").catch(function() { return {}; }),
      ]);
    } catch (e) {
      if (!loading.isConnected) return;
      el.innerHTML = emptyState("warn", "概览加载失败", e.message,
        '<button class="btn btn-sm btn-plain" id="dash-retry">' + I("refresh") + ' 重试</button>');
      qs("#dash-retry", el).onclick = () => App.route();
      return;
    }
    if (!loading.isConnected) return;
    var d = results[0], sites = results[1] || [], dbs = results[2] || [], crons = results[3] || [],
        ups = results[4] || [], certs = results[5] || [], st = results[6] || {};
    var s = d.system, p = d.panel, dk = d.docker;
    App.updateMonitor(s, p.panelName);
    var disk = s.disks && s.disks[0] ? s.disks[0] : { used: 0, total: 0, free: 0, usage_percent: 0 };
    var upDown = 0;
    ups.forEach(function(m) { if (m.enabled && !m.up) upDown++; });

    function kpi(icon, color, num, label, go) {
      return '<div class="card kpi-card card-hover" data-go="' + go + '"><span class="kpi-ico" style="--ic1:' + color + '">' + I(icon) + "</span>" +
        '<div class="kpi-num"><b>' + num + "</b><span>" + label + "</span></div></div>";
    }
    var expiring = 0;
    certs.forEach(function(c) {
      if (!c.expire) return;
      var days = Math.round((new Date(c.expire) - new Date()) / 86400000);
      // shortlived 短期证书(IP 证书)约 6 天且自动续期,按半衰期判定临期
      if (days <= (c.profile === "shortlived" ? 3 : 30)) expiring++;
    });
    var memPct = s.mem_percent || 0, cpuPct = s.cpu_percent || 0;
    var hasSwap = (s.swap_total || 0) > 0;
    var swapPct = hasSwap ? (s.swap_percent || 0) : 0;
    // 数据库 KPI = 各运行实例的业务库总数(与数据库页口径一致;databases 由后端统计)
    var dbTotal = dbs.reduce(function(a, r) { return a + (r.running ? r.databases || 0 : 0); }, 0);

    // 新手引导(四步上手;全部完成或手动关闭后不再显示)
    var guideSteps = [
      { no: 1, done: !!(dk && dk.installed), title: "安装 Docker", desc: "当前数据库等容器应用需要 Docker；原生 Nginx 和 PHP 无需 Docker", go: "docker", btn: "去安装" },
      { no: 2, done: sites.length > 0, title: "创建第一个网站", desc: "填个域名就行,支持静态页面、PHP 程序和反向代理", go: "websites", btn: "去建站" },
      { no: 3, done: dbs.some(function(r) { return r.running; }), title: "安装数据库或应用", desc: "MySQL、PostgreSQL 等软件一键安装", go: "apps", btn: "去商店" },
      { no: 4, done: !!((st.entrance && st.entrance !== "-") || st.ssl || st.totp_enabled), title: "加固面板安全", desc: "开启安全入口 / HTTPS / 两步验证,任一项即可", go: "settings", btn: "去设置" },
    ];
    var guideDone = guideSteps.filter(function(x) { return x.done; }).length;
    var guideHide = false;
    try { guideHide = localStorage.getItem("kp_guide_hide") === "1"; } catch (e2) {}
    var guideHtml = "";
    if (!guideHide && guideDone < guideSteps.length) {
      guideHtml = '<div class="card guide-card" id="guide-card">' +
        '<div class="guide-head"><span class="guide-ico">' + I("bolt") + '</span><div class="guide-title"><b>欢迎使用坤面板,四步完成部署</b>' +
        "<span>已完成 " + guideDone + " / " + guideSteps.length + ' 步,点「去操作」直达对应页面,不需要按顺序</span></div>' +
        '<button class="btn btn-xs btn-plain" id="guide-hide">不再显示</button></div>' +
        '<div class="guide-steps">' + guideSteps.map(function(g) {
          return '<div class="guide-step' + (g.done ? " done" : "") + '">' +
            '<span class="gs-mark">' + (g.done ? I("shield") : g.no) + "</span>" +
            '<div class="gs-body"><b>' + g.title + "</b><span>" + g.desc + "</span></div>" +
            (g.done ? '<span class="gs-done">' + I("shield") + " 已完成</span>" : '<a class="btn btn-xs btn-primary" href="#/' + g.go + '">' + g.btn + "</a>") +
            "</div>";
        }).join("") + "</div></div>";
    }

    // 环形进度(首页监控可视化;r=26,周长 163.36;渐变描边)
    var RING_C = 163.36;
    var ringSeq = 0;
    function ring(label, pct, sub, liveId) {
      pct = Math.max(0, Math.min(100, pct));
      var pctCls = pct >= 90 ? "danger" : pct >= 75 ? "warn" : "";
      var off = (RING_C * (1 - pct / 100)).toFixed(1);
      var gid = "rg" + (ringSeq++);
      return '<div class="ring-item"><div class="ring-box">' +
        '<svg class="ring" viewBox="0 0 64 64">' +
        '<defs><linearGradient id="' + gid + '" x1="0%" y1="0%" x2="100%" y2="100%">' +
        '<stop offset="0%" stop-color="#3b82f6"/><stop offset="100%" stop-color="#22d3ee"/></linearGradient></defs>' +
        '<circle class="ring-bg" cx="32" cy="32" r="26"></circle>' +
        '<circle class="ring-fg ' + pctCls + '"' + (liveId ? ' id="' + liveId + '-ring"' : "") + ' cx="32" cy="32" r="26" stroke="url(#' + gid + ')" stroke-dasharray="' + RING_C + '" stroke-dashoffset="' + off + '"></circle></svg>' +
        '<div class="ring-val" ' + (liveId ? 'id="' + liveId + '"' : "") + ">" + pct.toFixed(1) + '<i>%</i></div></div>' +
        '<div class="ring-label">' + label + "</div>" +
        '<div class="ring-sub"' + (liveId ? ' id="' + liveId + '-sub"' : "") + '>' + sub + "</div></div>";
    }
    function memoryText(used, total) {
      return fmtBytes(used) + " / " + fmtBytes(total);
    }
    // 圆环数量不定(CPU/内存/可选 Swap/负载/最多两块盘),列数随数量走,换行也保持等宽整齐
    var rings = [
      ring("CPU", cpuPct, (s.cpu_cores || "-") + " 核 · " + esc((s.cpu_model || "-").split("@")[0].trim().slice(0, 18)), "live-cpu"),
      ring("内存", memPct, memoryText(s.mem_used, s.mem_total), "live-mem"),
    ];
    if (hasSwap) rings.push(ring("Swap", swapPct, memoryText(s.swap_used, s.swap_total), "live-swap"));
    rings.push(ring("负载", Math.min(100, (s.load1 / Math.max(1, s.cpu_cores)) * 100), "1/5/15: " + s.load1 + " / " + s.load5 + " / " + s.load15, "live-load"));
    (s.disks || []).slice(0, 2).forEach(function(dk2, i) {
      rings.push(ring(dk2.path === "/" ? "系统盘" : "盘 " + dk2.path, dk2.usage_percent || 0, "已用 " + fmtBytes(dk2.used), i === 0 ? "live-disk" : ""));
    });

    var html = '<div class="dash-wrap">' + guideHtml + '<div class="kpi-strip">' +
      kpi("globe", "#38bdf8", sites.length, "网站", "websites") +
      kpi("database", "#60a5fa", dbTotal, "数据库", "databases") +
      kpi("cube", "#0ea5e9", dk.running ? dk.runningCount + "/" + dk.containers : "-", "容器", "docker") +
      kpi("clock", "#fb923c", crons.length, "计划任务", "cron") +
      kpi("key", "#a78bfa", certs.length + (expiring ? '<i class="kpi-warn">' + expiring + " 项临期</i>" : ""), "SSL 证书", "websites") +
      kpi("pulse", upDown ? "#f56c6c" : "#4ade80", ups.length ? (ups.length - upDown) + "/" + ups.length : "-", "拨测正常", "monitorhub") +
      "</div>" +

      '<div class="dash-hero">' +
      '<div class="hero-left">' +
      '<div class="hero-host">' + esc(s.hostname) + '<span class="hero-os">' + esc(s.platform) + ' ' + esc(s.platform_v) + '</span></div>' +
      '<div class="hero-meta">' +
      '<span>' + I("globe") + ' 公网 <b>' + esc(s.public_ip || s.ip) + '</b></span>' +
      '<span>' + I("clock") + ' 运行 ' + fmtUptime(s.uptime) + '</span>' +
      '<span>' + I("cube") + ' Docker ' + (dk.installed ? dk.runningCount + '/' + dk.containers : '未安装') + '</span>' +
      '</div>' +
      '<div class="hero-net">' +
      '<span class="net-line down">' + I("netDown") + ' <b id="live-rx">' + fmtSpeed(s.net_rx_speed) + '</b></span>' +
      '<span class="net-line up">' + I("netUp") + ' <b id="live-tx">' + fmtSpeed(s.net_tx_speed) + '</b></span></div></div>' +
      '<div class="hero-rings" style="--ring-n:' + rings.length + ';flex-basis:' + (rings.length * 104 - 8) + 'px">' + rings.join("") + "</div></div>" +

      '<div class="dash-info">' +
      '<div class="card card-hover"><div class="card-title">网络与内核</div><table class="info-table">' +
      "<tr><td>操作系统</td><td>" + esc(s.platform) + " " + esc(s.platform_v) + " (" + esc(s.os) + ")</td></tr>" +
      "<tr><td>内核 / 架构</td><td>" + esc(s.kernel) + ' <span class="help">· ' + esc(s.arch) + "</span></td></tr>" +
      "<tr><td>IP 地址</td><td><span class=\"help\">内网</span> <span class=\"mono\">" + esc(s.ip) + "</span>" +
      (s.public_ip ? ' &nbsp;<span class="help">公网</span> <b class="mono">' + esc(s.public_ip) + "</b>" : ' &nbsp;<span class="help">公网获取中…</span>') + "</td></tr>" +
      '<tr><td>累计流量</td><td>收 ' + fmtBytes(s.net_rx_total) + " / 发 " + fmtBytes(s.net_tx_total) + "</td></tr>" +
      "</table></div>" +
      '<div class="card card-hover"><div class="card-title">面板信息</div><table class="info-table">' +
      "<tr><td>面板版本</td><td>" + esc(p.version) + "</td></tr>" +
      "<tr><td>启动时间</td><td>" + esc(p.started) + "</td></tr>" +
      "<tr><td>运行时长</td><td>" + fmtUptime(s.uptime) + "</td></tr>" +
      "<tr><td>容器状态</td><td>" + (dk.installed
        ? stateTag(dk.running, "Docker " + esc(dk.version) + " · " + dk.runningCount + "/" + dk.containers + " 运行中", "Docker 已安装未运行")
        : '<span class="tag tag-warning">未安装 Docker</span>') + "</td></tr>" +
      '<tr><td id="ssl-alert-td">证书状态</td><td id="ssl-alert-box"><span class="help">检查中...</span></td></tr>' +
      "</table></div>" +

      '<div class="card card-hover card-quick"><div class="card-title">快捷入口</div><div class="quick-grid">' +
      [["globe", "网站", "websites", "#38bdf8"], ["store", "应用商店", "apps", "#a78bfa"], ["cube", "容器", "docker", "#0ea5e9"],
       ["clock", "计划任务", "cron", "#fb923c"], ["folder", "文件", "files", "#4ade80"], ["shield", "安全中心", "securityhub", "#f87171"],
       ["pulse", "监控中心", "monitorhub", "#f59e0b"], ["terminal", "终端", "terminal", "#64748b"]]
        .map(function(x) { return '<div class="quick-item" data-go="' + x[2] + '"><span class="qi-icon" style="color:' + x[3] + '">' + I(x[0]) + "</span><span>" + x[1] + "</span></div>"; }).join("") +
      "</div></div></div></div>";

    el.innerHTML = html;
    el.querySelectorAll("[data-go]").forEach(function(n) {
      n.onclick = function() { location.hash = "#/" + n.getAttribute("data-go"); };
    });

    // 新手引导:关闭后记住
    (function() {
      var gh = document.getElementById("guide-hide");
      if (gh) gh.onclick = function() {
        try { localStorage.setItem("kp_guide_hide", "1"); } catch (e) {}
        var g = document.getElementById("guide-card");
        if (g) g.remove();
      };
    })();

    // 证书状态
    (function() {
      var box = document.getElementById("ssl-alert-box");
      if (!box) return;
      var warns = [];
      certs.forEach(function(c) {
        if (!c.expire) return;
        var days = Math.round((new Date(c.expire) - new Date()) / 86400000);
        if (days < 0) warns.push('<span style="color:var(--danger)">' + esc(c.name) + " 已过期</span>");
        else if (days < 30) warns.push('<span style="color:var(--warning)">' + esc(c.name) + " 剩余 " + days + " 天</span>");
      });
      box.innerHTML = warns.length ? warns.join("<br>") : '<span style="color:var(--success)">正常(LE 证书自动续期)</span>';
    })();

    // 24h 趋势(挂到概览底部;自适应 3/2/1 列)
    const wrap = el.querySelector(".dash-wrap");
    fetch("/api/v1/mon/history?n=180", { headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY) } })
      .then(function(r) { return r.json() }).then(function(hist) {
        if (!wrap.isConnected) return;
        hist = hist || [];
        if (hist.length < 2) return;
        function spark(data, label, color) {
          var w = 200, h = 54, max = Math.max.apply(null, data) || 1;
          var pts = data.map(function(v, i) { return (i/(data.length-1)*w).toFixed(1)+","+(h-v/max*(h-6)-3).toFixed(1); }).join(" ");
          var last = data[data.length-1];
          return '<div class="spark-item"><div class="spark-head">' + esc(label) + ' <b style="color:' + color + '">' + (last<10?last.toFixed(1):Math.round(last)) + "</b></div>" +
            '<svg class="spark-svg" viewBox="0 0 ' + w + " " + h + '" preserveAspectRatio="none">' +
            '<polygon points="0,' + h + " " + pts + " " + w + "," + h + '" fill="' + color + '" opacity=".10"/>' +
            '<polyline points="' + pts + '" fill="none" stroke="' + color + '" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke"/></svg></div>';
        }
        wrap.insertAdjacentHTML("beforeend", '<div class="card card-hover"><div class="card-title">24 小时监控趋势</div><div class="dash-trend">' +
          spark(hist.map(function(p2){return p2.cpu}), "CPU %", "#3b82f6") +
          spark(hist.map(function(p2){return p2.mem}), "内存 %", "#22c55e") +
          spark(hist.map(function(p2){return Math.min(p2.net_rx/1024, 9999)}), "下行 KB/s", "#06b6d4") +
          spark(hist.map(function(p2){return Math.min(p2.net_tx/1024, 9999)}), "上行 KB/s", "#8b5cf6") +
          spark(hist.map(function(p2){return Math.min((p2.disk_r||0)/1024, 9999)}), "磁盘读 KB/s", "#f59e0b") +
          spark(hist.map(function(p2){return Math.min((p2.disk_w||0)/1024, 9999)}), "磁盘写 KB/s", "#ec4899") +
          "</div></div>");
      });

    // 实时字段局部刷新(不重建页面,避免闪烁)
    let fetching = false;
    setPageTimer(async function() {
      if (!wrap.isConnected || document.visibilityState === "hidden" || fetching) return;
      fetching = true;
      try {
        var d2 = await api("/dashboard");
        if (!wrap.isConnected) return;
        var s2 = d2.system;
        App.updateMonitor(s2, d2.panel.panelName);
        var pairs = [["live-cpu", (s2.cpu_percent || 0).toFixed(1) + "%"], ["live-mem", (s2.mem_percent || 0).toFixed(1) + "%"],
          ["live-mem-sub", memoryText(s2.mem_used, s2.mem_total)],
          ["live-swap", (s2.swap_percent || 0).toFixed(1) + "%"],
          ["live-swap-sub", memoryText(s2.swap_used, s2.swap_total)],
          ["live-load", Math.min(100, (s2.load1 / Math.max(1, s2.cpu_cores)) * 100).toFixed(1) + "%"],
          ["live-rx", fmtSpeed(s2.net_rx_speed)], ["live-tx", fmtSpeed(s2.net_tx_speed)]];
        pairs.forEach(function(pr) {
          var n = document.getElementById(pr[0]);
          if (n) n.textContent = pr[1];
        });
        [["live-cpu", s2.cpu_percent || 0], ["live-mem", s2.mem_percent || 0], ["live-swap", s2.swap_percent || 0],
         ["live-load", Math.min(100, (s2.load1 / Math.max(1, s2.cpu_cores)) * 100)],
         ["live-disk", s2.disks && s2.disks[0] ? s2.disks[0].usage_percent : 0]].forEach(function(pr) {
          var c = document.getElementById(pr[0] + "-ring");
          if (c) {
            var pct = Math.max(0, Math.min(100, pr[1] || 0));
            c.style.strokeDashoffset = (163.36 * (1 - pct / 100)).toFixed(1);
            c.setAttribute("class", "ring-fg " + (pct >= 90 ? "danger" : pct >= 75 ? "warn" : ""));
          }
        });
      } catch (e) {}
      finally { fetching = false; }
    }, 5000);
  },
};

/* ================= 网站 ================= */
function websiteFilesLink(site, path) {
  const params = new URLSearchParams({ path });
  if (site.type === "php" && site.php_mode === "native") params.set("site", site.id);
  return "#/files?" + params;
}

PAGES.websites = {
  title: "网站",
  async render(el) {
    var self = this;
    const route = location.hash;
    el.innerHTML = skeletonTable(4, 5);
    let data = [], nginx = { mode: "none" }, certs = [];
    try {
      [data, nginx, certs] = await Promise.all([api("/websites"), api("/websites/nginx"), api("/ssl/certs").catch(() => [])]);
    } catch (e) { el.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    data = data || [];
    certs = certs || [];
    // PHP 实例键 → 版本映射(站点列表显示所用版本)
    const phpVerMap = {};
    try {
      const phps = (await api("/apps/instances").catch(() => [])) || [];
      phps.forEach((x) => { if (x.key === "php" || /^php[0-9]+$/.test(x.key)) phpVerMap[x.key] = (x.params && x.params.Version) || x.key.replace("php", ""); });
    } catch (e) {}
    window.__phpVerMap = phpVerMap;
    const certMap = {};
    certs.forEach((c) => (certMap[c.id] = c));
    const daysLeft = (c) => {
      if (!c || !c.expire) return null;
      return Math.round((new Date(c.expire) - new Date()) / 86400000);
    };

    const nginxAlert = nginx.mode === "none"
      ? '<div class="alert alert-warning page-fade"><span class="alert-ico">' + I("warn") + '</span>未检测到网站网关，请先安装 Nginx。<button class="btn btn-sm btn-primary" id="btn-install-openresty">去应用商店安装</button></div>'
      : '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>当前使用 " + (nginx.mode === "container" ? (nginx.target === "kun-nginx" ? "面板管理的 Nginx 容器 (kun-nginx)" : "面板管理的 OpenResty 容器 (kun-openresty)") : "宿主机 Nginx") + "</div>";

    el.innerHTML = nginxAlert + `
      <div class="card page-fade" style="animation-delay:.08s">
        <div class="card-title">网站列表<div style="display:flex;gap:8px;align-items:center">
            <button class="btn btn-sm btn-plain" id="site-btmig" style="display:none">${I("shuffle")} 宝塔迁移</button><button class="btn btn-sm btn-plain" id="site-p1mig">${I("shuffle")} 1Panel 迁移</button>
            <button class="btn btn-sm btn-plain" id="site-global">${I("gear")} 全局设置</button>
            <button class="btn btn-sm btn-plain" id="site-php-cli">${I("terminal")} PHP CLI</button>
            <button class="btn btn-sm btn-plain" id="site-logs">${I("logs")} 站点日志</button>
            <button class="btn btn-sm btn-plain" id="site-ssl">${I("key")} SSL 证书</button><button class="btn btn-sm btn-plain" id="site-stats">${I("pulse")} 访问统计</button><button class="btn btn-sm btn-danger-plain" id="site-batch-del" style="display:none">${I("trash")} 批量删除</button><button class="btn btn-sm btn-primary" id="btn-add-site">${I("plus")} 创建网站</button></div></div>
        <div class="store-toolbar" style="margin-bottom:12px"><input class="input" type="search" id="site-search" aria-label="搜索域名或备注" placeholder="搜索域名或备注"></div>
        <div id="site-search-empty" class="help" hidden>没有匹配的网站</div>
        <div id="site-table">${tableHTML([
          { title: '<input type="checkbox" id="site-sel-all" title="全选">', width: "36px", render: (r) => '<input type="checkbox" class="site-sel" data-id="' + r.id + '">' },
          { title: "域名", width: "190px", render: (r) => '<span class="ellipsis" title="' + esc(r.domain) + '">' + esc(r.domain) + "</span>" },
          { title: "备注", width: "140px", render: (r) => {
              const remark = esc((r.remark || "").trim());
              return remark ? '<span title="' + remark + '">' + remark + "</span>" : "—";
            } },
          { title: "类型", width: "100px", render: (r) => (r.type === "proxy" ? '<span class="tag tag-primary">反向代理</span>' : r.type === "php" ? '<span class="tag tag-purple">PHP 站点</span>' : '<span class="tag tag-success">静态站点</span>') },
          { title: "端口", width: "70px", render: (r) => r.port },
          { title: "根目录 / 目标", width: "260px", render: (r) => {
              // 反代站显示上游;静态/PHP 站显示根目录路径,点击直达文件管理器该目录
              if (r.type === "proxy") return '<span class="mono ellipsis" title="' + esc(r.proxy_to || "") + '">' + esc(r.proxy_to || "-") + "</span>";
              if (!r.root) return "-";
              return '<span class="mono ellipsis root-link" data-root="' + esc(r.id) + '" title="点击打开文件管理">' + esc(r.root) + "</span>";
            } },
          { title: "状态", width: "110px", render: (r) => '<span class="switch ' + (r.enabled ? "on" : "") + '" data-id="' + r.id + '"></span>' },
          { title: "HTTPS", width: "110px", render: (r) => {
              if (!r.ssl_cert_id) return '<span class="tag tag-info">未启用</span>';
              const c = certMap[r.ssl_cert_id];
              if (!c) return '<span class="tag tag-warning">证书缺失</span>';
              const days = daysLeft(c);
              if (days === null) return '<span class="tag tag-success">已启用</span>';
              if (days < 0) return '<span class="tag tag-danger">已过期</span>';
              if (days < 30) return '<span class="tag tag-warning">' + days + " 天后到期</span>";
              return '<span class="tag tag-success">' + days + " 天</span>";
            } },
          { title: "创建时间", width: "110px", render: (r) => { var d = new Date(r.created_at); return isNaN(d) ? "-" : (d.getMonth()+1 + "/" + d.getDate() + " " + String(d.getHours()).padStart(2,"0") + ":" + String(d.getMinutes()).padStart(2,"0")); } },
          { title: "操作", width: "330px", render: (r) =>
            '<div class="ops"><button class="btn btn-xs btn-primary" data-files="' + r.id + '" title="管理网站文件">' + I("folderOpen") + ' 文件</button>' +
            '<button class="btn btn-xs btn-plain" data-visit="' + r.id + '">访问</button>' +
            '<button class="btn btn-xs btn-plain" data-ssl="' + r.id + '">HTTPS</button>' +
            '<button class="btn btn-xs btn-plain" data-edit="' + r.id + '">设置</button>' +
            '<button class="btn btn-xs btn-plain" data-backup="' + r.id + '">备份</button>' +
            '<button class="btn btn-xs btn-danger-plain" data-del="' + r.id + '">删除</button></div>' },
        ], data, "还没有网站,点击右上角创建", "globe")}</div>
      </div>`;

    bindSwitch("#site-table .switch", async (id, on) => {
      await api("/websites/" + id + "/toggle", { method: "POST", body: { enabled: on } });
      toast(on ? "已启用" : "已禁用");
    });
    // 全局设置弹窗
    qs("#site-p1mig", el).onclick = () => this.p1MigrateDialog(el);
    qs("#site-global", el).onclick = () => this.globalDialog(el);
    qs("#site-php-cli", el).onclick = () => this.phpCLIDialog();
    // 宝塔迁移入口(检测到宝塔环境才显示)
    api("/migration/bt/scan").then(function(res) {
        if (res && res.found) {
            var b = qs("#site-btmig", el);
            if (b) { b.style.display = ""; b.onclick = () => self.btMigrateDialog(res, el); }
        }
    }).catch(function() {});
    const site = (id) => data.find((x) => x.id === id);
    // 批量删除:勾选 → 按钮浮现 → 确认后一次请求(服务端单次 reload)
    const syncBatchBtn = () => {
      const n = qsa(".site-sel", el).filter((c) => c.checked).length;
      qs("#site-batch-del", el).style.display = n ? "" : "none";
      // 必须用 innerHTML:textContent 会把 SVG 图标渲染成原始字符串
      qs("#site-batch-del", el).innerHTML = I("trash") + " 批量删除(" + n + ")";
    };
    const selAll = qs("#site-sel-all", el);
    const siteRows = qsa(".site-sel", el);
    if (selAll) {
      selAll.onclick = () => {
        siteRows.forEach(c => { c.checked = selAll.checked && !c.closest("tr").hidden; });
        syncBatchBtn();
      };
      siteRows.forEach(c => (c.onclick = syncBatchBtn));
    }
    qs("#site-search", el).oninput = function() {
      const query = this.value.trim().toLowerCase();
      let matches = 0;
      for (const checkbox of siteRows) {
        const record = site(checkbox.dataset.id);
        const visible = [record.domain, record.remark].some(value => (value || "").toLowerCase().includes(query));
        checkbox.closest("tr").hidden = !visible;
        if (!visible) checkbox.checked = false;
        else matches++;
      }
      qs("#site-search-empty", el).hidden = !siteRows.length || matches > 0;
      if (selAll) selAll.checked = matches > 0 && siteRows.filter(c => c.checked).length === matches;
      syncBatchBtn();
    };
    qs("#site-batch-del", el).onclick = async () => {
      const ids = qsa(".site-sel", el).filter((c) => c.checked).map((c) => c.getAttribute("data-id"));
      if (!ids.length) return;
      const domains = ids.map((id) => { const s = site(id); return s ? s.domain.split(" ")[0] : id; });
      const m = modal({
        title: "批量删除网站(" + ids.length + ")", width: 480,
        body: '<div style="line-height:1.7">确定删除选中的 <b>' + ids.length + "</b> 个网站吗?</div>" +
          '<div class="help" style="margin:4px 0 2px">' + esc(domains.join("、")) + "</div>" +
          '<label class="radio-line" style="color:var(--danger);margin-top:8px"><input type="checkbox" id="ws-del-files"> 同时删除各站点根目录(<b>不可恢复</b>)</label>' +
          '<div class="help" style="margin-top:6px">不勾选时根目录数据保留;位于其他站点目录下的根目录会自动跳过并提示</div>',
        footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-danger-plain" data-act="yes">确认删除</button>',
      });
      qs('[data-act="no"]', m.el).onclick = m.close;
      qs('[data-act="yes"]', m.el).onclick = async () => {
        const removeFiles = qs("#ws-del-files", m.el).checked;
        try {
          const r = await api("/websites/batch-delete", { method: "POST", body: { ids: ids, remove_files: removeFiles } });
          toast("已删除 " + (r.deleted || 0) + " 个网站" + (r.warning ? "(" + r.warning + ")" : ""), r.warning ? "info" : "success", 6000);
          m.close();
          this.render(el);
        } catch (e) { toast(e.message, "error", 6000); }
      };
    };
    qsa("[data-del]", el).forEach((b) => (b.onclick = async () => {
      const st = site(b.dataset.del);
      const m = modal({
        title: "删除网站 · " + (st.domain || "").split(" ")[0], width: 480,
        body: '<div style="line-height:1.7">确定删除网站 <b>' + esc(st.domain) + "</b> 吗?</div>" +
          '<label class="radio-line" style="color:var(--danger);margin-top:10px"><input type="checkbox" id="ws-del-files"> 同时删除网站根目录(<span class="mono">' + esc(st.root || "-") + '</span>,<b>不可恢复</b>)</label>' +
          '<div id="ws-del-resources" class="help" aria-live="polite">正在读取关联资源…</div>',
        footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-danger-plain" data-act="yes" disabled>确认删除</button>',
      });
      qs('[data-act="no"]', m.el).onclick = m.close;
      const confirm = qs('[data-act="yes"]', m.el), resources = qs("#ws-del-resources", m.el);
      const path = "/websites/" + encodeURIComponent(st.id);
      let info = {};
      confirm.onclick = async () => {
        confirm.disabled = true;
        const body = { remove_files: qs("#ws-del-files", m.el).checked };
        if (qs("#ws-del-db", resources)?.checked) {
          body.remove_database = info.database;
          body.remove_database_account = !!qs("#ws-del-db-account", resources)?.checked;
        }
        body.remove_ftp_accounts = qsa("[data-delete-ftp]:checked", resources).map(input => input.dataset.deleteFtp);
        try {
          const result = await api(path, { method: "DELETE", body, timeout: 0 });
          m.close();
          this.render(el);
          if (result?.warnings?.length) {
            modal({title: "网站已删除，部分清理未完成", body: result.warnings.map(message => '<p>' + esc(message) + '</p>').join("")});
          } else toast("网站已删除");
        } catch (e) { toast(e.message, "error", 6000); confirm.disabled = false; }
      };
      try {
        info = await api(path + "/resources");
        if (!resources.isConnected) return;
        resources.innerHTML = (info.database ? '<label class="radio-line" style="color:var(--danger);margin-top:8px"><input type="checkbox" id="ws-del-db"> 同时删除数据库 ' + esc(info.database.name) + '</label>' : "") +
          (info.database_account ? '<label class="radio-line" style="margin-left:18px"><input type="checkbox" id="ws-del-db-account" disabled> 同时删除应用账号 ' + esc(info.database_account) + '</label>' : "") +
          (info.ftp_accounts || []).map(account => '<label class="radio-line" style="color:var(--danger);margin-top:8px"><input type="checkbox" data-delete-ftp="' + esc(account.name) + '"> 同时删除 FTP 账号 ' + esc(account.name) + '</label>').join("") +
          '<p>勾选的资源会随网站删除。备份会保留。</p>' +
          [info.database_warning, info.ftp_warning].filter(Boolean).map(message => '<p>' + esc(message) + '</p>').join("");
        const dbAccount = qs("#ws-del-db-account", resources);
        if (dbAccount) qs("#ws-del-db", resources).onchange = function() {
          dbAccount.disabled = !this.checked;
          if (dbAccount.disabled) dbAccount.checked = false;
        };
      } catch (e) { resources.textContent = "读取关联资源失败，将保留数据库和 FTP 账号。" + e.message; }
      if (confirm.isConnected) confirm.disabled = false;
    }));
    qsa("[data-files]", el).forEach((b) => (b.onclick = function() {
      var st = site(b.dataset.files);
      location.hash = websiteFilesLink(st, st.root);
    }));
    // 列表里的根目录路径:点击直达文件管理器该目录(与「文件」按钮同效)
    qsa("[data-root]", el).forEach((b) => (b.onclick = function() {
      var st = site(b.dataset.root);
      location.hash = websiteFilesLink(st, st.root);
    }));
    qsa("[data-ssl]", el).forEach((b) => (b.onclick = () => this.sslDialog(site(b.dataset.ssl), el)));
    qsa("[data-edit]", el).forEach((b) => (b.onclick = () => this.settingsDialog(site(b.dataset.edit), el)));
    qsa("[data-backup]", el).forEach((b) => (b.onclick = () => this.siteBackupDialog(site(b.dataset.backup))));
    qsa("[data-visit]", el).forEach((b) => (b.onclick = () => {
      const s = site(b.dataset.visit);
      let host = s.domain.trim().split(/\s+/)[0];
      if (host.includes(":") && !host.startsWith("[")) host = "[" + host + "]";
      const address = s.ssl_cert_id ? "https://" + host : "http://" + host + (s.port !== 80 ? ":" + s.port : "");
      window.open(address, "_blank", "noopener");
    }));
    qs("#btn-add-site", el).onclick = () => this.addDialog(el);
    qs("#site-logs", el).onclick = () => this.logsDialog();
    qs("#site-ssl", el).onclick = () => this.sslManagerDialog(el);
    qs("#site-stats", el).onclick = () => this.statsDialog();
    const io = qs("#btn-install-openresty", el);
    if (io) io.onclick = () => { location.hash = "#/apps"; };
    if (location.hash === route && route.includes("?")) {
      const queueSite = new URLSearchParams(route.split("?")[1]).get("queues");
      const target = queueSite && data.find(item => item.id === queueSite && item.php_mode === "native");
      if (target) {
        history.replaceState(history.state, "", "#/websites");
        this.settingsDialog(target, el, "queues");
      }
    }
  },
  /* SSL 证书管理(全局,独立于站点) */
  async sslManagerDialog(el) {
    var m = modal({
      title: "SSL 证书管理", width: 760,
      body: '<div id="ssl-mgr-body">' + skeletonTable(4, 4) + "</div>",
      footer: '<button class="btn btn-plain" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    var body = qs("#ssl-mgr-body", m.el); // 修复:此前误写 #am-body(从 PHP 管理弹窗复制的残留),写入 null 静默失败,弹窗永远停在骨架屏
    var self = this;
    var origAmClose = m.close;
    m.close = function() {
      if (self._amPollTimer) { clearInterval(self._amPollTimer); self._amPollTimer = null; }
      origAmClose();
    };

    async function load() {
      var certs = [], sites = [];
      try {
        var rs = await Promise.all([api("/ssl/certs"), api("/websites").catch(function() { return []; })]);
        certs = rs[0] || []; sites = rs[1] || [];
      } catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
      var bound = {};
      sites.forEach(function(s) { if (s.ssl_cert_id) bound[s.ssl_cert_id] = s.domain; });
      var rows = certs.map(function(c) {
        var days = c.expire ? Math.round((new Date(c.expire) - new Date()) / 86400000) : null;
        var due = c.profile === "shortlived" ? 3 : 30;
        var expTag = days === null ? "" : days < 0 ? '<span class="tag tag-danger">已过期</span>'
          : days <= due ? '<span class="tag tag-warning">剩 ' + days + " 天</span>"
          : '<span class="tag tag-success">剩 ' + days + " 天</span>";
        return "<tr><td><b>" + esc(c.name) + "</b>" + (c.profile === "shortlived" ? '<span class="tag tag-info" style="margin-left:6px" title="Let\'s Encrypt IP 证书,6 天有效期,自动续期">短期</span>' : "") + "</td><td class=\"mono\">" + esc(c.domains) + "</td>" +
          "<td>" + esc(c.expire || "-") + "</td><td>" + expTag + "</td>" +
          "<td>" + (bound[c.id] ? esc(bound[c.id]) : '<span class="help" style="margin:0">未绑定</span>') + "</td>" +
          '<td><div class="ops"><button class="btn btn-xs btn-danger-plain" data-delcert="' + esc(c.id) + '" data-name="' + esc(c.name) + '">删除</button></div></td></tr>';
      }).join("");
      var certRows = certs.map(function(c) {
        var days = c.expire ? Math.round((new Date(c.expire) - new Date()) / 86400000) : null;
        var due = c.profile === "shortlived" ? 3 : 30;
        var expTag = days === null ? '<span class="tag tag-info">-</span>' : days < 0 ? '<span class="tag tag-danger">已过期</span>'
          : days <= due ? '<span class="tag tag-warning">剩 ' + days + " 天</span>"
          : '<span class="tag tag-success">剩 ' + days + " 天</span>";
        return '<tr><td><input type="checkbox" class="cert-sel" data-id="' + esc(c.id) + '"></td><td><b>' + esc(c.name) + '</b>' + (c.profile === "shortlived" ? '<span class="tag tag-info" style="margin-left:6px" title="Let\'s Encrypt IP 证书,6 天有效期,自动续期">短期</span>' : "") + '<span class="tag tag-purple" style="margin-left:6px">SSL</span></td>' +
          '<td class="mono">' + esc(c.domains) + "</td><td>" + esc(c.expire || "-") + "</td><td>" + expTag + "</td>" +
          "<td>" + (bound[c.id] ? '<span class="mono">' + esc(bound[c.id]) + "</span>" : '<span class="help" style="margin:0">未绑定</span>') + "</td>" +
          '<td><button class="btn btn-xs btn-danger-plain" data-delcert="' + esc(c.id) + '" data-name="' + esc(c.name) + '">删除</button></td></tr>';
      }).join("");
      body.innerHTML =
        '<div class="ssl-grid">' +
          '<div class="ssl-card"><div class="ssl-card-title">' + I("upload") + ' 上传证书(PEM)</div>' +
            '<input class="input" id="ssl-up-name" placeholder="证书名称,如 demo.com">' +
            '<textarea class="textarea mono" id="ssl-up-cert" rows="4" placeholder="证书内容(BEGIN CERTIFICATE ...)"></textarea>' +
            '<textarea class="textarea mono" id="ssl-up-key" rows="3" placeholder="私钥内容(BEGIN PRIVATE KEY ...)"></textarea>' +
            '<button class="btn btn-primary btn-sm" id="ssl-up-btn" style="margin-top:10px;width:100%">上传证书</button>' +
          '</div>' +
          '<div class="ssl-card"><div class="ssl-card-title">' + I("key") + ' 自签证书</div>' +
            '<p class="help" style="margin:4px 0 8px">一键生成本地测试证书(10 年)。浏览器会提示不安全,生产环境请上传正式证书或在站点 HTTPS 中申请 Let\'s Encrypt。</p>' +
            '<input class="input" id="ssl-ss-domain" placeholder="域名,如 demo.com">' +
            '<button class="btn btn-sm btn-plain" id="ssl-ss-btn" style="margin-top:10px;width:100%">生成自签证书(10 年)</button>' +
            '<div class="help" style="margin-top:10px">生成的证书同样出现在下方列表,可在各站点「HTTPS」设置中绑定。</div>' +
          '</div>' +
        '</div>' +
        '<div class="ssl-card" style="margin-top:16px"><div class="ssl-card-title">' + I("shield") + ' 证书列表(' + certs.length + ')<span style="margin-left:auto"></span><button class="btn btn-sm btn-danger-plain" id="cert-batch-del" style="display:none">批量删除</button></div>' +
        (certs.length
          ? '<div class="table-wrap"><table class="table"><thead><tr><th style="width:36px"><input type="checkbox" id="cert-sel-all" title="全选"></th><th>名称</th><th>域名</th><th style="width:110px">到期</th><th style="width:120px">状态</th><th style="width:160px">绑定站点</th><th style="width:70px">操作</th></tr></thead><tbody>' + certRows + "</tbody></table></div>"
          : '<div class="ssl-empty">' + I("key") + '<p>暂无证书</p><p>上传 PEM 证书或生成自签证书后,可在各站点的「HTTPS」设置中绑定</p></div>') +
        '</div>';
      // 批量删除:被站点占用的证书逐项报错,其余照删
      var selAllC = qs("#cert-sel-all", body);
      if (selAllC) {
        selAllC.onclick = function() { qsa(".cert-sel", body).forEach(function(c) { c.checked = selAllC.checked; }); syncCertBatch(); };
        qsa(".cert-sel", body).forEach(function(c) { c.onclick = syncCertBatch; });
      }
      function syncCertBatch() {
        var n = qsa(".cert-sel", body).filter(function(c) { return c.checked; }).length;
        var btn = qs("#cert-batch-del", body);
        btn.style.display = n ? "" : "none";
        btn.textContent = "批量删除(" + n + ")";
      }
      qs("#cert-batch-del", body).onclick = async function() {
        var ids = qsa(".cert-sel", body).filter(function(c) { return c.checked; }).map(function(c) { return c.getAttribute("data-id"); });
        if (!ids.length) return;
        var names = ids.map(function(id) { var c = certs.find(function(x) { return x.id === id; }); return c ? c.name : id; });
        if (!(await confirmDlg("确定删除选中的 <b>" + ids.length + "</b> 张证书吗?<br><span style='font-size:12px;color:var(--text-3)'>" + esc(names.join("、")) + "<br>被站点绑定的证书会删除失败并逐项提示。</span>", { danger: true }))) return;
        try {
          var r = await api("/ssl/certs/batch-delete", { method: "POST", body: { ids: ids } });
          var fails = Object.keys(r.failed || {});
          if (fails.length) {
            toast("已删除 " + (r.deleted || 0) + " 张;" + fails.length + " 张失败:" + esc(fails.map(function(id) { return (certs.find(function(x) { return x.id === id; }) || {}).name || id; }).join("、")), "error", 8000);
          } else {
            toast("已删除 " + (r.deleted || 0) + " 张证书");
          }
          load();
        } catch (e) { toast(e.message, "error"); }
      };
      qs("#ssl-up-btn", body).onclick = async function() {
        var name = qs("#ssl-up-name", body).value.trim(),
            cert = qs("#ssl-up-cert", body).value.trim(),
            key = qs("#ssl-up-key", body).value.trim();
        if (!name || !cert || !key) { toast("请填写名称、证书和私钥", "error"); return; }
        try {
          await api("/ssl/upload", { method: "POST", body: { name: name, cert: cert, key: key } });
          toast("证书上传成功");
          load();
        } catch (e) { toast(e.message, "error"); }
      };
      qs("#ssl-ss-btn", body).onclick = async function() {
        var d = qs("#ssl-ss-domain", body).value.trim();
        if (!d) { toast("请填写域名", "error"); return; }
        try {
          await api("/ssl/selfsign", { method: "POST", body: { domain: d, days: 3650 } });
          toast("自签证书已生成");
          load();
        } catch (e) { toast(e.message, "error"); }
      };
      qsa("[data-delcert]", body).forEach(function(b) {
        b.onclick = async function() {
          if (!(await confirmDlg("确定删除证书 <b>" + esc(b.getAttribute("data-name")) + "</b> 吗?", { danger: true }))) return;
          try { await api("/ssl/certs/" + b.getAttribute("data-delcert"), { method: "DELETE" }); toast("已删除"); load(); }
          catch (e) { toast(e.message, "error", 5000); }
        };
      });
    }
    load();
  },
  /* 宝塔面板一键迁移向导 */
  /* 1Panel 迁移(独立于宝塔迁移) */
  p1MigrateDialog(el) {
    var self = this;
    var m = modal({
      title: "1Panel 迁移 ⇄ 坤面板", width: 880,
      body: '<div class="hub-tabs" style="margin-bottom:14px">' +
        '<div class="hub-tab active" data-dir="p1in">1Panel → 坤面板(本机)</div>' +
        '<div class="hub-tab" data-dir="p1remote">远程 1Panel → 本面板(输入 IP 密码)</div>' +
        '<div class="hub-tab" data-dir="p1out">坤面板 → 1Panel</div></div>' +
        '<div id="p1mig-body"><div class="boot-loading" style="height:80px"><div class="spinner"></div></div></div>',
      footer: '<span class="help" style="margin-right:auto">迁移不动 1Panel 原有站点与数据,可随时回退</span>' +
        '<button class="btn btn-plain" data-act="no">取 消</button>' +
        '<button class="btn btn-primary" data-act="go" style="display:none">开始迁移</button>',
    });
    var body = qs("#p1mig-body", m.el);
    var goBtn = qs('[data-act="go"]', m.el);
    qs('[data-act="no"]', m.el).onclick = m.close;

    var p1cred = { host: "", port: 22, user: "root", pass: "", fingerprint: "" };

    function switchP1Dir(dir) {
      qsa(".hub-tab", m.el).forEach(function(x) { x.classList.toggle("active", x.getAttribute("data-dir") === dir); });
      if (dir === "p1in") { drawP1In(); return; }
      if (dir === "p1remote") { drawP1Remote(); return; }
      if (dir === "p1out") { drawP1Out(); return; }
    }
    qsa(".hub-tab", m.el).forEach(function(t) {
      t.onclick = function() { switchP1Dir(t.getAttribute("data-dir")); };
    });

    /* ---------- 方向四:1Panel → 坤面板(本机) ---------- */
    function drawP1In() {
      goBtn.style.display = "none";
      body.innerHTML = '<div class="boot-loading" style="height:80px"><div class="spinner"></div><p>读取 1Panel 信息...</p></div>';
      api("/migration/p1/scan").then(function(res) {
        if (!res.found) {
          body.innerHTML = '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + '</span>未检测到本机 1Panel(需已安装在本服务器 /opt/1panel)。1Panel 与本面板不在同一台机器时暂不支持远程迁移。</div>';
          return;
        }
        goBtn.textContent = "开始迁移";
        goBtn.style.display = "";
        var rows = (res.sites || []).map(function(s2) {
          var typeTxt = s2.type === "php" ? "PHP" + (s2.fpm_unix ? "(unix socket)" : "") : s2.type === "proxy" ? "反向代理" : "静态";
          var warn = s2.warnings ? '<div class="help" style="color:var(--warning)">' + esc(s2.warnings) + "</div>" : "";
          return '<tr><td><label class="radio-line"><input type="checkbox" checked data-p1site="' + esc(s2.domain) + '"> <b>' + esc(s2.domain) + "</b>" + warn + "</label></td>" +
            '<td><span class="tag tag-info">' + typeTxt + "</span>" + (s2.ssl ? '<span class="tag tag-success">SSL</span>' : "") + "</td>" +
            '<td class="mono fm-ellipsis" style="max-width:200px" title="' + esc(s2.root || s2.proxy_to || "") + '">' + esc(s2.root || s2.proxy_to || "-") + "</td></tr>";
        }).join("");
        var dbChecks = (res.dbs || []).map(function(d0) {
          return '<label class="radio-line" style="display:inline-flex;margin:2px 18px 2px 0"><input type="checkbox" data-p1db="' + esc(d0.name) + '"> <span class="mono">' + esc(d0.name) + "</span>" + (d0.host ? '<span class="help" style="margin:0 0 0 6px">' + esc(d0.host) + "</span>" : "") + "</label>";
        }).join("");
        body.innerHTML =
          '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>" +
          "迁移 1Panel 站点的<b>域名、目录/反代目标、SSL 证书</b>;静态站直接服务原目录,PHP 站按 fastcgi 上游迁移(unix socket 上游会明确提示),数据库从 1Panel MySQL 容器导出导入。" +
          "迁移不动 1Panel 原站点与数据,可随时回退。</div>" +
          '<div class="settings-section"><div class="settings-section-title">站点(' + (res.sites || []).length + ')<span class="help" style="margin:0">勾选要迁移的站点</span></div>' +
          '<div class="table-wrap"><table class="table"><thead><tr><th>域名</th><th>类型</th><th>根目录/目标</th></tr></thead><tbody>' + (rows || '<tr><td colspan=3 class=help>未检测到站点</td></tr>') + "</tbody></table></div></div>" +
          '<div class="settings-section"><div class="settings-section-title">数据库(' + (res.dbs || []).length + ')<span class="help" style="margin:0">默认不迁移;勾选则从 1Panel MySQL 容器导出并导入面板 MySQL,之后站点需改连接串</span></div>' +
          (dbChecks || '<div class="help">1Panel 暂无 MySQL 数据库</div>') + "</div>" +
          ((res.warnings || []).length ? '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>" + res.warnings.map(function(x) { return esc(x); }).join("<br>") + "</div>" : "");
        goBtn.onclick = async function() {
          var sites = [], dbs = [];
          qsa("[data-p1site]", m.el).forEach(function(cb) { if (cb.checked) sites.push(cb.getAttribute("data-p1site")); });
          qsa("[data-p1db]", m.el).forEach(function(cb) { if (cb.checked) dbs.push(cb.getAttribute("data-p1db")); });
          if (!sites.length) { toast("请至少勾选一个站点", "error"); return; }
          if (!(await confirmDlg("开始迁移所选 <b>" + sites.length + "</b> 个站点?" + (dbs.length ? "<br>同时迁移 " + dbs.length + " 个数据库到面板 MySQL。" : "") + "<br><span style='font-size:12px;color:var(--text-3)'>过程中 1Panel 站点继续运行,不影响现网。</span>"))) return;
          m.close();
          try {
            var d = await api("/migration/p1/apply", { method: "POST", body: { sites: sites, import_certs: true, databases: dbs } });
            taskModal(d.task_id, async function(st) {
              if (st !== "success") return;
              confirmDlg("迁移完成!<br><span style='font-size:12.5px'>现在将停止 1Panel OpenResty(并禁自启),由坤面板接管 80/443 流量。如遇问题可一键回滚到 1Panel。</span>", { danger: true }).then(async function(ok) {
                if (!ok) { toast("未切换流量。1Panel 网关仍在服务,可稍后切换", "info", 8000); self.render(el); return; }
                try {
                  var d2 = await api("/migration/p1/switch", { method: "POST", body: {} });
                  taskModal(d2.task_id, function(st2) {
                    if (st2 === "success") { toast("流量已切换到坤面板", "success", 8000); self.render(el); }
                  });
                } catch (e2) { toast(e2.message, "error", 8000); self.render(el); }
              });
            });
          } catch (e) { toast(e.message, "error", 8000); }
        };
      }).catch(function(e) {
        body.innerHTML = emptyState("warn", "扫描失败", e.message);
        goBtn.style.display = "none";
      });
    }

    /* ---------- 方向五:坤面板 → 1Panel ---------- */
    function drawP1Out() {
      goBtn.style.display = "none";
      body.innerHTML = '<div class="boot-loading" style="height:80px"><div class="spinner"></div><p>读取 1Panel 信息...</p></div>';
      api("/migration/p1/reverse-plan").then(function(plan) {
        if (!plan.p1_ready) {
          body.innerHTML = '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + '</span>未检测到本机 1Panel(需已安装在本服务器 /opt/1panel)。</div>';
          return;
        }
        goBtn.textContent = "导出到 1Panel";
        goBtn.style.display = "";
        var rows = (plan.sites || []).map(function(s2) {
          var typeTxt = s2.type === "php" ? "PHP(容器)" : s2.type === "phpfpm" ? "PHP-FPM" : s2.type === "proxy" ? "反向代理" : "静态";
          return '<tr><td><label class="radio-line"><input type="checkbox" data-pnsite1="' + esc(s2.id) + '"> <b>' + esc(s2.domain) + "</b></label></td>" +
            '<td><span class="tag tag-info">' + typeTxt + "</span></td></tr>";
        }).join("");
        body.innerHTML =
          '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>" +
          "把坤面板站点导出为 1Panel OpenResty 可直接生效的形态(目录拷贝 + conf + 证书),并重载 1Panel OpenResty。<b>注意:这些站点不会出现在 1Panel 面板界面里</b>(由外部写入,功能不受影响;1Panel 重装 OpenResty 时会丢失)。</div>" +
          '<div class="settings-section"><div class="settings-section-title">面板站点(' + (plan.sites || []).length + ')</div>' +
          '<div class="table-wrap"><table class="table"><thead><tr><th>域名</th><th>类型</th></tr></thead><tbody>' + (rows || '<tr><td colspan=2 class=help>面板暂无站点</td></tr>') + "</tbody></table></div></div>" +
          ((plan.warnings || []).length ? '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>" + plan.warnings.map(function(x) { return esc(x); }).join("<br>") + "</div>" : "");
        goBtn.onclick = async function() {
          var sites = [];
          qsa("[data-pnsite1]", m.el).forEach(function(cb) { if (cb.checked) sites.push(cb.getAttribute("data-pnsite1")); });
          if (!sites.length) { toast("请至少勾选一个站点", "error"); return; }
          if (!(await confirmDlg("开始导出所选 <b>" + sites.length + "</b> 个站点到 1Panel?<br><span style='font-size:12px;color:var(--text-3)'>1Panel 现有站点不受影响。</span>"))) return;
          m.close();
          try {
            var d = await api("/migration/p1/reverse-apply", { method: "POST", body: { sites: sites } });
            taskModal(d.task_id, function(st) {
              if (st === "success") { toast("已导出到 1Panel", "success", 8000); self.render(el); }
            });
          } catch (e) { toast(e.message, "error", 8000); }
        };
      }).catch(function(e) {
        body.innerHTML = emptyState("warn", "预检失败", e.message);
        goBtn.style.display = "none";
      });
    }

    function switchDir(dir) {
      curDir = dir;
      qsa(".hub-tab", m.el).forEach(function(x) { x.classList.toggle("active", x.getAttribute("data-dir") === dir); });
      if (dir === "in") { drawIn(); return; }
      if (dir === "remote") { goBtn.textContent = "开始迁移"; goBtn.style.display = "none"; drawRemote(); return; }
      body.innerHTML = '<div class="boot-loading" style="height:80px"><div class="spinner"></div><p>读取面板与宝塔信息...</p></div>';
      goBtn.style.display = "none";
      api("/migration/bt/reverse-plan").then(function(plan) {
        if (curDir !== "out") return;
        if (!plan.bt_ready) { body.innerHTML = '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>未检测到宝塔面板,无法导出</div>"; return; }
        drawOut(plan);
      }).catch(function(e) { body.innerHTML = emptyState("warn", "加载失败", e.message); });
    }

    /* --- 远程 1Panel:凭据表单 + 扫描 + 迁移 --- */
    function drawP1Remote() {
      goBtn.style.display = "none";
      body.innerHTML =
        '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>" +
        "输入装有 <b>1Panel</b> 的远程服务器 IP 和 root 密码,面板通过 SSH 自动对接:探测站点/SSL 证书/MySQL 数据库,流式搬运站点文件,反代与 PHP 上游回源远程机(DNS 切换前零停机),数据库从远程 MySQL 容器导出导入。</div>" +
        '<div class="alert alert-warning page-fade"><span class="alert-ico">' + I("warn") + "</span><b>防拉黑提醒:</b>长时间 SSH 迁移可能触发远程服务器防爆破,开始前请把本服务器出口 IP 加入远程白名单(1Panel → 主机安全 → SSH 防爆破白名单,或 fail2ban 忽略列表)。</div>" +
        '<div class="settings-section"><div class="settings-section-title">第一步 · 连接远程服务器</div>' +
        '<div class="waf-params-row" style="gap:10px">' +
        '<span class="waf-param" style="flex:1;min-width:150px">服务器 IP<input class="input" id="p1r-host" placeholder="如 123.45.67.89"></span>' +
        '<span class="waf-param" style="width:110px">SSH 端口<input class="input" id="p1r-port" type="number" value="22"></span>' +
        '<span class="waf-param" style="width:130px">用户名<input class="input" id="p1r-user" value="root"></span>' +
        '<span class="waf-param" style="flex:1;min-width:150px">root 密码<input class="input" type="password" id="p1r-pass" placeholder="SSH 密码"></span>' +
        '<button class="btn btn-primary btn-sm" id="p1r-check" style="margin-top:18px">连接检测</button></div>' +
        '<div class="help" style="margin-top:8px">首次连接采用指纹信任机制:连接成功后回显服务器指纹,迁移时自动校验,防中间人劫持。需要远程服务器允许密码登录。</div>' +
        '<div id="p1r-fp" class="help mono" style="margin-top:6px"></div></div>' +
        '<div id="p1r-result"></div>';
      qs("#p1r-check", body).onclick = async function() {
        p1cred.host = qs("#p1r-host", body).value.trim();
        p1cred.port = Number(qs("#p1r-port", body).value) || 22;
        p1cred.user = qs("#p1r-user", body).value.trim() || "root";
        p1cred.pass = qs("#p1r-pass", body).value;
        if (!p1cred.host || !p1cred.pass) { toast("请填写服务器 IP 与密码", "error"); return; }
        this.disabled = true;
        try {
          var r = await api("/migration/p1/remote/scan", { method: "POST", body: p1cred });
          p1cred.fingerprint = r.fingerprint || "";
          qs("#p1r-fp", body).innerHTML = "✓ 指纹: <span class='mono'>" + esc(p1cred.fingerprint) + "</span>";
          drawP1RemoteResult(r);
        } catch (e) {
          toast(e.message, "error", 6000);
          qs("#p1r-fp", body).innerHTML = '<span style="color:var(--danger)">✗ 连接失败: ' + esc(e.message) + "</span>";
        }
        this.disabled = false;
      };
      function drawP1RemoteResult(res) {
        var rows = (res.sites || []).map(function(s2) {
          var typeTxt = s2.type === "php" ? "PHP" + (s2.fpm_unix ? "(unix socket)" : "") : s2.type === "proxy" ? "反向代理" : "静态";
          var warn = s2.warnings ? '<div class="help" style="color:var(--warning)">' + esc(s2.warnings) + "</div>" : "";
          return '<tr><td><label class="radio-line"><input type="checkbox" checked data-p1site="' + esc(s2.domain) + '"> <b>' + esc(s2.domain) + "</b>" + warn + "</label></td>" +
            '<td><span class="tag tag-info">' + typeTxt + "</span>" + (s2.ssl ? '<span class="tag tag-success">SSL</span>' : "") + "</td></tr>";
        }).join("");
        var dbChecks = (res.dbs || []).map(function(d0) {
          return '<label class="radio-line" style="display:inline-flex;margin:2px 18px 2px 0"><input type="checkbox" checked data-p1db="' + esc(d0.name) + '"> <span class="mono">' + esc(d0.name) + "</span></label>";
        }).join("");
        qs("#p1r-result", body).innerHTML =
          '<div class="settings-section"><div class="settings-section-title">第二步 · 选择要迁移的站点(' + (res.sites || []).length + ')</div>' +
          '<div class="table-wrap"><table class="table"><thead><tr><th>域名</th><th>类型</th></tr></thead><tbody>' + (rows || '<tr><td colspan=2 class=help>远程未检测到站点</td></tr>') + "</tbody></table></div></div>" +
          '<div class="settings-section"><div class="settings-section-title">数据库(' + (res.dbs || []).length + ')</div>' +
          (dbChecks || '<div class="help">远程暂无 MySQL 数据库</div>') + "</div>";
        goBtn.onclick = async function() {
          var sites = [], dbs = [];
          qsa("[data-p1site]", body).forEach(function(cb) { if (cb.checked) sites.push(cb.getAttribute("data-p1site")); });
          qsa("[data-p1db]", body).forEach(function(cb) { if (cb.checked) dbs.push(cb.getAttribute("data-p1db")); });
          if (!sites.length) { toast("请至少勾选一个站点", "error"); return; }
          if (!(await confirmDlg("开始迁移远程 1Panel 的 <b>" + sites.length + "</b> 个站点?" + (dbs.length ? "<br>同时迁移 " + dbs.length + " 个数据库。" : "")))) return;
          m.close();
          try {
            var d = await api("/migration/p1/remote/apply", { method: "POST", body: {
              host: p1cred.host, port: p1cred.port, user: p1cred.user, pass: p1cred.pass, fingerprint: p1cred.fingerprint,
              sites: sites, import_certs: true, databases: dbs,
            }});
            taskModal(d.task_id, async function(st) {
              if (st !== "success") return;
              confirmDlg("远程迁移完成!<br><span style='font-size:12.5px'>反代/PHP 上游当前回源远程机(零停机);确认站点正常后,将停止远程 1Panel OpenResty 并由坤面板接管 80/443。</span>", { danger: true }).then(async function(ok) {
                if (!ok) { toast("未切换流量", "info", 8000); self.render(el); return; }
                try {
                  var d2 = await api("/migration/p1/switch", { method: "POST", body: {} });
                  taskModal(d2.task_id, function(st2) {
                    if (st2 === "success") { toast("流量已切换到坤面板", "success", 8000); self.render(el); }
                  });
                } catch (e2) { toast(e2.message, "error", 8000); self.render(el); }
              });
            });
          } catch (e) { toast(e.message, "error", 8000); }
        };
      }
    }

    drawP1In();
  },

  btMigrateDialog(scan, el) {
    var self = this;
    var m = modal({
      title: "面板互通迁移 · 宝塔 ⇄ 坤面板", width: 880,
      body: '<div class="hub-tabs" style="margin-bottom:14px">' +
        '<div class="hub-tab active" data-dir="in">宝塔 → 坤面板(本机)</div>' +
        '<div class="hub-tab" data-dir="out">坤面板 → 宝塔</div>' +
        '<div id="btmig-body"><div class="boot-loading" style="height:80px"><div class="spinner"></div></div></div>',
      footer: '<span class="help" style="margin-right:auto">随时可一键回滚;迁移不动宝塔原有站点与数据</span>' +
        '<button class="btn btn-plain" data-act="no">取 消</button>' +
        '<button class="btn btn-primary" data-act="go" style="display:none">开始迁移</button>',
    });
    var body = qs("#btmig-body", m.el);
    var goBtn = qs('[data-act="go"]', m.el);
    qs('[data-act="no"]', m.el).onclick = m.close;
    var curDir = "in";

    /* ---------- 方向一:宝塔 → 坤面板 ---------- */
    function drawIn() {
      goBtn.textContent = "开始迁移";
      goBtn.style.display = "";
      var rows = (scan.sites || []).map(function(s2) {
        var typeTxt = s2.type === "php" ? "PHP " + (s2.php_ver || "") : s2.type === "proxy" ? "反向代理" : "静态";
        var sslTxt = s2.ssl ? '<span class="tag tag-success">SSL</span>' : "";
        return '<tr><td><label class="radio-line"><input type="checkbox" checked data-btsite="' + esc(s2.domain) + '"> <b>' + esc(s2.domain) + "</b></label></td>" +
          '<td><span class="tag tag-info">' + typeTxt + "</span> " + sslTxt + "</td>" +
          '<td class="mono fm-ellipsis" style="max-width:200px" title="' + esc(s2.root) + '">' + esc(s2.root) + "</td></tr>";
      }).join("");
      var cronRows = (scan.crons || []).map(function(c0) {
        var tag;
        if (c0.internal) tag = '<span class="tag tag-info" title="依赖宝塔面板自身(/www/server/panel 脚本或 database/site/path 专属类型),迁移出去大概率不可用">宝塔内部</span>';
        else if (c0.mig) tag = '<span class="tag tag-success">可迁移</span>';
        else tag = '<span class="tag tag-info">仅展示</span>';
        var cb = c0.mig
          ? '<input type="checkbox" data-btcron="' + esc(c0.echo || c0.name) + '"' + (c0.internal ? "" : " checked") + '> '
          : "";
        return "<tr><td>" + cb + esc(c0.name) + "</td><td>" + esc(c0.cycle) + "</td><td>" + tag + "</td></tr>";
      }).join("");
      var dbChecks = (scan.dbs || []).map(function(d0) {
        return '<label class="radio-line" style="display:inline-flex;margin:2px 18px 2px 0"><input type="checkbox" data-btdb="' + esc(d0.name) + '"> <span class="mono">' + esc(d0.name) + "</span>" + (d0.ps ? '<span class="help" style="margin:0 0 0 6px">' + esc(d0.ps) + "</span>" : "") + "</label>";
      }).join("");
      body.innerHTML =
        '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>" +
        "迁移宝塔站点的<b>域名、证书、伪静态、自定义反代/子目录规则(保真保留)</b>;PHP 站点 FastCGI 直连宿主机 php-fpm,版本不变;" +
        "迁移完成后自动<b>接管证书续期</b>(面板重签并自动续期),流量切换与回滚走系统服务,重启不抢 80/443。</div>" +
        '<div class="settings-section"><div class="settings-section-title">站点(' + (scan.sites || []).length + ')<span class="help" style="margin:0">勾选要迁移的站点</span></div>' +
        '<div class="table-wrap"><table class="table"><thead><tr><th>域名</th><th>类型</th><th>原目录</th></tr></thead><tbody>' + (rows || '<tr><td colspan=3 class=help>未检测到站点</td></tr>') + "</tbody></table></div></div>" +
        '<div class="settings-section"><div class="settings-section-title">计划任务(' + (scan.crons || []).length + ')<span class="help" style="margin:0">默认勾选「可迁移」项;宝塔内部任务(依赖宝塔自身)默认不勾选;迁移后自动注释宝塔原 crontab,不会双跑</span></div>' +
        (cronRows ? '<div class="table-wrap"><table class="table"><thead><tr><th>名称</th><th>周期</th><th>状态</th></tr></thead><tbody>' + cronRows + "</tbody></table></div>" : '<div class="help">无</div>') + "</div>" +
        '<div class="settings-section"><div class="settings-section-title">数据库(' + (scan.dbs || []).length + ')<span class="help" style="margin:0">默认不迁移:站点继续连宿主机 MySQL(连接串零改动)。勾选则<b>复制一份到面板 MySQL</b>,之后站点需自行改连接串,两边是独立数据</span></div>' +
        (dbChecks || '<div class="help">宝塔暂无数据库</div>') + "</div>" +
        '<div id="btmig-warn"></div>';
      var warnBox = qs("#btmig-warn", m.el);
      if (warnBox && (scan.warnings || []).length) {
        warnBox.innerHTML = '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>" + (scan.warnings || []).map(function(x) { return esc(x); }).join("<br>") + "</div>";
      }
      goBtn.onclick = async function() {
        var sites = [], dbs = [], crons = [];
        qsa("[data-btsite]", m.el).forEach(function(cb) { if (cb.checked) sites.push(cb.getAttribute("data-btsite")); });
        qsa("[data-btdb]", m.el).forEach(function(cb) { if (cb.checked) dbs.push(cb.getAttribute("data-btdb")); });
        qsa("[data-btcron]", m.el).forEach(function(cb) { if (cb.checked) crons.push(cb.getAttribute("data-btcron")); });
        if (!sites.length) { toast("请至少勾选一个站点", "error"); return; }
        var dbNote = dbs.length ? "<br><span style='color:var(--warning)'>将复制 " + dbs.length + " 个数据库到面板 MySQL,完成后站点需改连接串。</span>" : "";
        if (!(await confirmDlg("开始迁移所选 <b>" + sites.length + "</b> 个站点、<b>" + crons.length + "</b> 条计划任务?" + dbNote + "<br><span style='font-size:12px;color:var(--text-3)'>过程中原宝塔站点继续运行,不影响现网;完成后需确认切换流量。</span>"))) return;
        m.close();
        try {
          var d = await api("/migration/bt/apply", { method: "POST", body: { sites: sites, import_certs: true, migrate_cron: crons.length > 0, crons: crons, databases: dbs } });
          taskModal(d.task_id, async function(st) {
            if (st !== "success") return;
            confirmDlg("迁移完成!<br><span style='font-size:12.5px'>现在将停止宝塔 Nginx(并禁用其自启),由坤面板接管 80/443 流量;<br>切换后面板会自动为迁移站点重新签发证书接管续期。如遇问题可一键回滚到宝塔。</span>", { danger: true }).then(async function(ok) {
              if (!ok) { toast("未切换流量。原宝塔 Nginx 仍在服务,可稍后在网站页执行切换", "info", 8000); self.render(el); return; }
              try {
                var d2 = await api("/migration/bt/switch", { method: "POST", body: {} });
                taskModal(d2.task_id, function(st2) {
                  if (st2 === "success") { toast("流量已切换到坤面板,证书续期已接管", "success", 8000); self.render(el); }
                });
              } catch (e2) { toast(e2.message, "error", 8000); self.render(el); }
            });
          });
        } catch (e) { toast(e.message, "error", 8000); }
      };
    }

    /* ---------- 方向二:坤面板 → 宝塔 ---------- */
    function drawOut(plan) {
      goBtn.textContent = "导出到宝塔";
      goBtn.style.display = "";
      var rows = (plan.sites || []).map(function(s2) {
        var typeTxt = s2.type === "php" ? "PHP(容器)" : s2.type === "phpfpm" ? "PHP-FPM" : s2.type === "proxy" ? "反向代理" : "静态";
        var sslTxt = s2.ssl_cert_id ? '<span class="tag tag-success">SSL</span>' : "";
        var rootTxt = s2.type === "proxy" ? "-" : s2.root;
        return '<tr><td><label class="radio-line"><input type="checkbox" data-pnsite="' + esc(s2.id) + '"> <b>' + esc(s2.domain) + "</b></label></td>" +
          '<td><span class="tag tag-info">' + typeTxt + "</span> " + sslTxt + "</td>" +
          '<td class="mono fm-ellipsis" style="max-width:200px" title="' + esc(rootTxt) + '">' + esc(rootTxt) + "</td></tr>";
      }).join("");
      var sysDbs = { information_schema: 1, mysql: 1, performance_schema: 1, sys: 1 };
      var dbs = (plan.dbs || []).filter(function(d) { return !sysDbs[d]; });
      var dbChecks = dbs.map(function(d) {
        return '<label class="radio-line" style="display:inline-flex;margin:2px 18px 2px 0"><input type="checkbox" data-pndb="' + esc(d) + '"> <span class="mono">' + esc(d) + "</span></label>";
      }).join("");
      body.innerHTML =
        '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>" +
        "把坤面板的站点(域名/目录/SSL/伪静态/自定义规则)与数据库导出到本机宝塔;宝塔 Nginx 运行状态不变,导出后在宝塔里重载即可生效。</div>" +
        '<div class="settings-section"><div class="settings-section-title">面板站点(' + (plan.sites || []).length + ')<span class="help" style="margin:0">宝塔未装的 PHP 版本站点将以静态方式导出并提示</span></div>' +
        '<div class="table-wrap"><table class="table"><thead><tr><th>域名</th><th>类型</th><th>目录</th></tr></thead><tbody>' + (rows || '<tr><td colspan=3 class=help>面板暂无站点</td></tr>') + "</tbody></table></div></div>" +
        '<div class="settings-section"><div class="settings-section-title">面板数据库(' + dbs.length + ')<span class="help" style="margin:0">导出到宝塔宿主机 MySQL;勾选才迁移</span></div>' +
        (dbChecks || '<div class="help">面板 MySQL 暂无业务库或未安装</div>') + "</div>" +
        ((plan.warnings || []).length ? '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>" + plan.warnings.map(function(x) { return esc(x); }).join("<br>") + "</div>" : "");
      goBtn.onclick = async function() {
        var sites = [], dbs2 = [];
        qsa("[data-pnsite]", m.el).forEach(function(cb) { if (cb.checked) sites.push(cb.getAttribute("data-pnsite")); });
        qsa("[data-pndb]", m.el).forEach(function(cb) { if (cb.checked) dbs2.push(cb.getAttribute("data-pndb")); });
        if (!sites.length && !dbs2.length) { toast("请至少勾选一项", "error"); return; }
        if (!(await confirmDlg("开始导出所选 <b>" + sites.length + "</b> 个站点、<b>" + dbs2.length + "</b> 个数据库到宝塔?<br><span style='font-size:12px;color:var(--text-3)'>宝塔现有站点不受影响;同名站点目录/证书将被覆盖。</span>"))) return;
        m.close();
        try {
          var d = await api("/migration/bt/reverse-apply", { method: "POST", body: { sites: sites, dbs: dbs2 } });
          taskModal(d.task_id, function(st) {
            if (st === "success") { toast("已导出到宝塔", "success", 8000); self.render(el); }
          });
        } catch (e) { toast(e.message, "error", 8000); }
      };
    }

    /* ---------- 方向三:远程宝塔 → 本面板(SSH 对接) ---------- */
    function drawRemote() {
      goBtn.style.display = "none";
      body.innerHTML =
        '<div class="alert alert-info page-fade"><span class="alert-ico">' + I("info") + "</span>" +
        "输入装有宝塔的远程服务器的 <b>IP 和 root 密码</b>,面板通过 SSH 自动对接:探测站点/证书/伪静态/自定义规则/计划任务/数据库," +
        "流式搬运网站文件;PHP 网站需已有与远程版本相同的 PHP 容器运行时,暂不支持迁移至原生 PHP-FPM。证书导入后自动重签接管续期,数据库自动导入面板 MySQL 并重建账号授权。</div>" +
        '<div class="alert alert-warning page-fade" id="rm-whitelist" style="display:none"><span class="alert-ico">' + I("warn") + "</span>" +
        "<b>防拉黑提醒:</b>长时间 SSH 迁移可能触发远程宝塔的 SSH 防爆破。开始前请先把本服务器出口 IP " +
        '<b class="mono" id="rm-myip"></b> 加入远程服务器的白名单(宝塔面板 → SSH 防爆破 → 白名单,或 fail2ban 忽略列表)。</div>' +
        '<div class="settings-section"><div class="settings-section-title">第一步 · 连接远程服务器</div>' +
        '<div style="display:grid;grid-template-columns:1.4fr .7fr .8fr 1.2fr auto;gap:10px;align-items:end">' +
        '<div><label>服务器 IP</label><input class="input" id="rm-host" placeholder="如 123.45.67.89"></div>' +
        '<div><label>SSH 端口</label><input class="input" id="rm-port" type="number" value="22"></div>' +
        '<div><label>用户名</label><input class="input" id="rm-user" value="root"></div>' +
        '<div><label>root 密码</label><input class="input" id="rm-pass" type="password" placeholder="SSH 密码"></div>' +
        '<button class="btn btn-primary" id="rm-scan" style="height:38px">连接检测</button></div>' +
        '<div class="help" style="margin-top:8px">首次连接采用指纹信任机制:连接成功后回显服务器指纹,迁移时自动校验,防中间人劫持。需要远程服务器允许密码登录。</div>' +
        '<div id="rm-fp" class="help" style="margin-top:4px"></div></div>' +
        '<div id="rm-result"></div>';
      // 白名单提醒:带出本服务器出口 IP(/system/quick 嵌套在 system 里)
      api("/system/quick").then(function(q) {
        var ip = q && q.system && q.system.public_ip;
        if (ip) {
          qs("#rm-myip", body).textContent = ip;
          qs("#rm-whitelist", body).style.display = "";
        }
      }).catch(function() {});
      qs("#rm-scan", body).onclick = async function() {
        var host = qs("#rm-host", body).value.trim();
        var pass = qs("#rm-pass", body).value;
        if (!host || !pass) { toast("请填写 IP 与密码", "error"); return; }
        this.disabled = true; this.textContent = "连接检测中...";
        try {
          var scan = await api("/migration/bt/remote/scan", { method: "POST", body: {
            host: host, port: Number(qs("#rm-port", body).value) || 22,
            user: qs("#rm-user", body).value.trim() || "root", pass: pass } });
          qs("#rm-fp", body).innerHTML = '服务器指纹: <span class="mono">' + esc(scan.fingerprint) + "</span>(已记录,迁移时自动校验)";
          drawRemoteResult(scan);
        } catch (e) {
          qs("#rm-result", body).innerHTML = '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>" + esc(e.message) + "</div>";
        }
        this.disabled = false; this.textContent = "连接检测";
      };
      function drawRemoteResult(scan) {
        // 白名单提醒补全出口 IP(连接检测后端已回传)
        if (scan.local_ip) {
          var ipEl = qs("#rm-myip", body);
          if (ipEl && !ipEl.textContent) ipEl.textContent = scan.local_ip;
          var wl = qs("#rm-whitelist", body);
          if (wl) wl.style.display = "";
        }
        var rows = (scan.sites || []).map(function(s2) {
          var typeTxt = s2.type === "php" ? "PHP " + (s2.php_ver ? phpDirDisp(s2.php_ver) : "") : s2.type === "proxy" ? "反向代理" : "静态";
          var sslTxt = s2.ssl ? '<span class="tag tag-success">SSL</span>' : "";
          return '<tr><td><label class="radio-line"><input type="checkbox" checked data-rmsite="' + esc(s2.domain) + '"> <b>' + esc(s2.domain) + "</b></label></td>" +
            '<td><span class="tag tag-info">' + typeTxt + "</span> " + sslTxt + "</td>" +
            '<td class="mono fm-ellipsis" style="max-width:200px" title="' + esc(s2.root) + '">' + esc(s2.root) + "</td></tr>";
        }).join("");
        var dbChecks = (scan.dbs || []).map(function(d0) {
          return '<label class="radio-line" style="display:inline-flex;margin:2px 18px 2px 0"><input type="checkbox" data-rmdb="' + esc(d0.name) + '"> <span class="mono">' + esc(d0.name) + "</span>" + (d0.ps ? '<span class="help" style="margin:0 0 0 6px">' + esc(d0.ps) + "</span>" : "") + "</label>";
        }).join("");
        qs("#rm-result", body).innerHTML =
          '<div class="settings-section"><div class="settings-section-title">第二步 · 勾选要迁移的内容</div>' +
          '<div class="settings-section-title" style="margin-top:4px">远程站点(' + (scan.sites || []).length + ')<span class="help" style="margin:0">自动搬运网站文件，PHP 站点需要已有的同版本 PHP 容器，自定义反代规则会保留</span></div>' +
          '<div class="table-wrap"><table class="table"><thead><tr><th>域名</th><th>类型</th><th>原目录</th></tr></thead><tbody>' + (rows || '<tr><td colspan=3 class=help>未检测到站点</td></tr>') + "</tbody></table></div></div>" +
          '<div class="settings-section"><div class="settings-section-title">计划任务(' + (scan.crons || []).length + ')<span class="help" style="margin:0">自动迁移并改写站点路径;旧服务器定时需手动停用</span></div>' +
          '<div class="settings-section"><div class="settings-section-title">第三步 · 开始迁移</div>' +
          '<div class="help" style="margin:0">迁移在后台运行并显示实时进度条(每搬完一个站点/数据库推进一格),可随时关闭窗口从顶栏「后台任务」查看;' +
          '完成后把域名 DNS 的 A 记录指向本服务器即完成切换,切换前旧站照常服务。</div></div>' +
          '<div class="help">' + (scan.crons || []).map(function(c0) { return esc(c0.name + " " + c0.cycle); }).join("、") + '</div></div>' +
          '<div class="settings-section"><div class="settings-section-title">远程数据库(' + (scan.dbs || []).length + ')<span class="help" style="margin:0">勾选则导出并导入面板 MySQL(账号密码不变,站点连接串 host 需改 172.17.0.1);不勾选则站点继续连旧服务器数据库</span></div>' +
          (dbChecks || '<div class="help">远程无数据库或未启用 MySQL</div>') + "</div>" +
          ((scan.warnings || []).length ? '<div class="alert alert-warning"><span class="alert-ico">' + I("warn") + "</span>" + scan.warnings.map(function(x) { return esc(x); }).join("<br>") + "</div>" : "");
        goBtn.textContent = "开始迁移";
        goBtn.style.display = "";
        goBtn.onclick = async function() {
          var sites = [], dbs = [];
          qsa("[data-rmsite]", body).forEach(function(cb) { if (cb.checked) sites.push(cb.getAttribute("data-rmsite")); });
          qsa("[data-rmdb]", body).forEach(function(cb) { if (cb.checked) dbs.push(cb.getAttribute("data-rmdb")); });
          if (!sites.length && !dbs.length) { toast("请至少勾选一项", "error"); return; }
          if (!(await confirmDlg("开始迁移远程宝塔(" + esc(host) + ")?<br>站点 " + sites.length + " 个、数据库 " + dbs.length + " 个<br><span style='font-size:12px;color:var(--text-3)'>迁移全程不影响旧服务器运行;完成后需把域名 DNS 指向本服务器。</span>"))) return;
          m.close();
          try {
            var d = await api("/migration/bt/remote/apply", { method: "POST", body: {
              host: host, port: Number(qs("#rm-port", body).value) || 22, user: qs("#rm-user", body).value.trim() || "root",
              pass: pass, fingerprint: scan.fingerprint, sites: sites, databases: dbs } });
            taskModal(d.task_id, function(st) {
              if (st === "success") { toast("远程迁移完成,记得切换域名 DNS", "success", 10000); self.render(el); }
            });
          } catch (e) { toast(e.message, "error", 8000); }
        };
      }
    }
    // 宝塔目录名(74)→ 显示版本(7.4)
    function phpDirDisp(d) { return d.length === 2 ? d[0] + "." + d[1] : d; }

    qsa(".hub-tab", m.el).forEach(function(t) {
      t.onclick = function() { switchDir(t.getAttribute("data-dir")); };
    });
    drawIn();
  },

  addDialog(el) {
    var self = this;
    var m = modal({
      title: "创建网站", width: 640,
      body: '<div id="w-nginx-status" class="help" aria-live="polite"></div>' +
        '<div class="wz-sec"><span class="ws-n">1</span>选择站点类型</div>' +
        '<div class="wz-types">' +
        '<div class="wz-type-card active" data-t="static"><span class="wt-ico" style="--ic1:#22c55e">' + I("globe") + '</span><b>静态站点</b><div>HTML/CSS/JS 纯静态页面,最快最省资源</div></div>' +
        '<div class="wz-type-card" data-t="php"><span class="wt-ico" style="--ic1:#8b5cf6">' + I("file") + '</span><b>PHP 站点</b><div>WordPress/ThinkPHP 等程序<br><span class="help" style="margin:0">需安装 PHP 运行时</span></div></div>' +
        '<div class="wz-type-card" data-t="proxy"><span class="wt-ico" style="--ic1:#06b6d4">' + I("shuffle") + '</span><b>反向代理</b><div>把域名转发到本机端口或外部服务<br><span class="help" style="margin:0">Go/Node/Java 常用</span></div></div></div>' +
        '<div class="wz-sec"><span class="ws-n">2</span>域名与端口</div>' +
        '<div class="form-item required" style="margin-top:0"><div class="wz-domain-row">' +
        '<textarea class="textarea mono" id="w-domain" rows="3" placeholder="域名，每行一个"></textarea>' +
        '<input class="input" id="w-port" type="number" value="80" title="监听端口"></div>' +
        '<div class="help">请先把域名解析到本服务器;右侧为监听端口(默认 80)</div></div>' +
        '<div class="wz-sec"><span class="ws-n">3</span>站点配置</div>' +
        '<div id="w-dyn"></div>' +
        '<div class="wz-sec"><span class="ws-n">4</span>可选项</div>' +
        '<div class="wz-db-card"><label class="radio-line"><input type="checkbox" id="w-db-sw" aria-controls="w-db-fields"> 同时创建数据库</label>' +
        '<div id="w-db-fields" style="display:none;margin-top:12px">' +
        '<div class="form-item"><label>数据库实例</label><select class="select" id="w-db-inst"></select></div>' +
        '<div id="w-db-status" class="help" aria-live="polite"></div>' +
        '<div class="form-item"><label>数据库名</label><input class="input mono" id="w-db-name" placeholder="小写字母/数字/下划线"></div>' +
        '<div class="form-row2"><div class="form-item"><label for="w-db-user">数据库用户名</label><input class="input mono" id="w-db-user" placeholder="留空自动生成"></div>' +
        '<div class="form-item"><label for="w-db-password">数据库密码</label><input class="input" id="w-db-password" type="password" autocomplete="new-password" placeholder="留空自动生成"></div></div>' +
        '<div class="help">面板生成密码，网站创建后会显示连接信息。</div></div></div>' +
        '<div class="wz-db-card" style="margin-top:10px"><label class="radio-line">' +
        '<input type="checkbox" id="w-ftp" aria-controls="w-ftp-fields"> 同时创建 FTP 账号</label>' +
        '<div id="w-ftp-fields" hidden><div class="form-item"><label for="w-ftp-name">FTP 用户名</label>' +
        '<input class="input mono" id="w-ftp-name" maxlength="32" placeholder="留空自动生成"></div>' +
        '<div class="form-item"><label for="w-ftp-password">FTP 密码</label><input class="input" type="password" id="w-ftp-password" autocomplete="new-password" maxlength="128" placeholder="留空自动生成"></div>' +
        '<div class="help" id="w-ftp-status">账号只能访问网站目录，需要先安装 Pure-FTPd。</div></div></div>' +
        '<div class="form-item" style="margin-top:14px"><label>备注</label><input class="input" id="w-remark" placeholder="站点用途说明(可选)"></div>',
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">' + I("plus") + ' 创 建</button>',
    });
    var curType = "static";
    var gatewayMode = "";
    var defaultRoot = "";
    var phpDetectSeq = 0;
    var dyn = qs("#w-dyn", m.el);
    const rootFields = '<div class="form-item"><label for="w-root">网站目录</label>' +
      '<input class="input mono" id="w-root" placeholder="留空自动生成，也可填写已有目录">' +
      '<div class="help" id="w-default-root"></div></div>' +
      '<label class="radio-line"><input type="checkbox" id="w-homepage" checked> 生成默认首页</label>';
    function showDefaultRoot() {
      const box = qs("#w-default-root", dyn);
      if (box && defaultRoot) box.textContent = "默认根目录 " + defaultRoot;
    }
    function wizardOpen() { return dyn.isConnected; }
    function setupNginx() {
      PAGES.apps.installNativeNginxDialog(el, { key: "nginx", name: "Nginx" }, null, function() {
        if (wizardOpen()) { checkNginx(); if (curType === "php") refreshPHP(); }
      });
    }
    async function checkNginx() {
      const box = qs("#w-nginx-status", m.el);
      if (!box) return;
      gatewayMode = "";
      box.textContent = "正在检测网站网关…";
      try {
        const gateway = await api("/websites/nginx");
        if (!box.isConnected) return;
        gatewayMode = gateway.mode;
        defaultRoot = gateway.web_root || "";
        showDefaultRoot();
        box.innerHTML = gateway.mode === "none" ? '未安装网站网关。 <button type="button" class="btn btn-xs btn-plain">安装 Nginx</button>' : "";
        const button = qs("button", box);
        if (button) button.onclick = setupNginx;
      } catch (e) {
        if (!box.isConnected) return;
        box.textContent = e.message + " ";
        const retry = document.createElement("button");
        retry.type = "button";
        retry.className = "btn btn-xs btn-plain";
        retry.textContent = "重新检测";
        retry.onclick = checkNginx;
        box.appendChild(retry);
      }
    }
    async function refreshPHP() {
      const seq = ++phpDetectSeq;
      const sel = qs("#w-php-key", dyn), box = qs("#w-php-status", dyn);
      if (!sel || !box) return;
      const selected = sel.value;
      sel.disabled = true;
      box.textContent = "正在检测 PHP 运行时…";
      try {
        const insts = await api("/apps/instances");
        if (seq !== phpDetectSeq || !wizardOpen()) return;
        const phps = (insts || []).filter(x => /^php[0-9]*$/.test(x.key));
        const php = phps.filter(x => x.status === "running");
        const stopped = phps.find(x => x.status === "exited");
        sel.innerHTML = php.length ? php.map(function(x) {
          return '<option value="' + esc(x.key) + '">PHP ' + esc((x.params && x.params.Version) || x.key) + (x.install_mode === "native" ? '（原生）' : '（容器）') + '</option>';
        }).join("") : '<option value="">无可用版本</option>';
        if (php.some(x => x.key === selected)) sel.value = selected;
        sel.disabled = !php.length;
        box.innerHTML = php.length ? "" : '请先安装或启动 PHP。 <button type="button" class="btn btn-xs btn-plain">' + (stopped ? "启动 PHP" : "安装 PHP") + '</button>';
        const button = qs("button", box);
        if (stopped && button) {
          button.onclick = async function() {
            button.disabled = true;
            try {
              await api("/apps/instances/" + encodeURIComponent(stopped.key) + "/start", { method: "POST", timeout: 0, body: {} });
              if (wizardOpen() && curType === "php") refreshPHP();
            } catch (e) { button.disabled = false; toast(e.message, "error"); }
          };
        } else if (button) {
          button.onclick = () => PAGES.apps.installNativePHPDialog(el, null, function() {
            if (wizardOpen() && curType === "php") refreshPHP();
          });
        }
      } catch (e) { if (seq === phpDetectSeq && wizardOpen()) box.textContent = e.message; }
    }
    // 类型卡片切换
    function renderDyn(t) {
      qs("#w-domain", m.el).placeholder = t === "proxy" ? "域名，每行一个" : "域名，每行一个，可填 example.com:8080";
      curType = t;
      ++phpDetectSeq;
      qsa(".wz-type-card", m.el).forEach(function(x) { x.classList.toggle("active", x.getAttribute("data-t") === t); });
      if (t === "static") {
        dyn.innerHTML = rootFields;
      } else if (t === "php") {
        dyn.innerHTML = '<div class="form-item"><label>PHP 版本</label><select class="select" id="w-php-key" style="max-width:320px"></select>' +
          '<div id="w-php-status" class="help" style="margin-top:6px" aria-live="polite"></div></div>' +
          rootFields;
        refreshPHP();
      } else {
        dyn.innerHTML = '<div class="form-item required"><label>目标 URL</label><input class="input mono" id="w-proxy" placeholder="如: http://127.0.0.1:3000">' +
          '<div class="help">Go / Node / Java 等应用先在本机或容器中启动,再反代到其端口</div></div>' +
          '<div class="form-item"><label>发送域名 Host</label><input class="input mono" id="w-proxy-host" placeholder="$http_host(默认;可写域名如 api.example.com 或 $host)">' +
          '<div class="help">转发给上游的 Host 请求头;留空使用访客原始域名。上游按域名区分站点时需在此指定</div></div>';
      }
      showDefaultRoot();
      if (qs("#w-db-sw", m.el).checked) refreshDatabases();
    }
    qsa(".wz-type-card", m.el).forEach(function(c) { c.onclick = function() { renderDyn(c.getAttribute("data-t")); }; });
    renderDyn("static");
    checkNginx();
    async function refreshDatabases() {
      const sel = qs("#w-db-inst", m.el), box = qs("#w-db-status", m.el);
      if (!sel || !box) return;
      const selected = sel.value;
      sel.disabled = true;
      box.textContent = "正在读取数据库实例…";
      try {
        const list = await api("/db/instances");
        if (!sel.isConnected) return;
        const running = (list || []).filter(x => x.running);
        sel.innerHTML = running.length ? running.map(x => '<option value="' + esc(x.key) + '">' + esc(x.name || x.key) + '</option>').join("") :
          '<option value="">无可用数据库实例</option>';
        if (running.some(x => x.key === selected)) sel.value = selected;
        sel.disabled = !running.length;
        box.innerHTML = running.length ? "" : '请先安装或启动数据库。 <button type="button" class="btn btn-xs btn-plain">安装 MySQL</button>';
        const button = qs("button", box);
        if (button) button.onclick = () => PAGES.apps.installNativeMySQLDialog(el, null, false, function() {
          if (wizardOpen()) refreshDatabases();
        });
      } catch (e) { if (box.isConnected) box.textContent = e.message; }
    }
    qs("#w-db-sw", m.el).onchange = function() {
      qs("#w-db-fields", m.el).style.display = this.checked ? "" : "none";
      if (this.checked) refreshDatabases();
    };
    qs("#w-ftp", m.el).onchange = async function() {
      qs("#w-ftp-fields", m.el).hidden = !this.checked;
      if (!this.checked) return;
      const status = qs("#w-ftp-status", m.el);
      try {
        const instances = await api("/apps/instances");
        status.innerHTML = (instances || []).some(instance => PAGES.apps.isNativeFTP(instance)) ?
          '账号只能访问网站目录。' : '请先在 <a href="#/apps" target="_blank" rel="noopener">应用商店</a> 安装 Pure-FTPd，或建站后再创建 FTP 账号。';
      } catch (e) { status.textContent = e.message; }
    };
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="yes"]', m.el).onclick = async function() {
      var domain = qs("#w-domain", m.el).value.trim();
      if (!domain) { toast("域名不能为空", "error"); return; }
      if (!gatewayMode || gatewayMode === "none") { toast("请先完成网站网关检查", "error"); return; }
      var port = Number(qs("#w-port", m.el).value) || 80;
      if (curType === "php") {
        var phpSelect = qs("#w-php-key", m.el);
        if (!phpSelect || phpSelect.disabled || !phpSelect.value) { toast("请等待 PHP 运行时加载并选择可用版本", "error"); return; }
      }
      var body = {
        domain: domain, type: curType, port: port,
        proxy_to: curType === "proxy" ? qs("#w-proxy", m.el).value.trim() : "",
        proxy_host: curType === "proxy" && qs("#w-proxy-host", m.el) ? qs("#w-proxy-host", m.el).value.trim() : "",
        root_dir: qs("#w-root", m.el) ? qs("#w-root", m.el).value.trim() : "",
        skip_homepage: qs("#w-homepage", m.el)?.checked === false,
        remark: qs("#w-remark", m.el).value.trim(),
      };
      if (curType === "php") {
        var pk = qs("#w-php-key", m.el);
        if (pk && pk.value) body.php_key = pk.value;
      }
      // 可选数据库
      if (qs("#w-db-sw", m.el).checked) {
        var inst = qs("#w-db-inst", m.el).value;
        var dbname = qs("#w-db-name", m.el).value.trim();
        if (!inst || qs("#w-db-inst", m.el).disabled) { toast("没有可用的数据库实例", "error"); return; }
        if (!dbname) { toast("请填写数据库名", "error"); return; }
        body.db_instance = inst;
        body.db_name = dbname;
        body.db_account = { user: qs("#w-db-user", m.el).value.trim(), password: qs("#w-db-password", m.el).value };
      }
      if (qs("#w-ftp", m.el).checked) {
        body.ftp_account = {
          name: qs("#w-ftp-name", m.el).value.trim(),
          password: qs("#w-ftp-password", m.el).value,
        };
      }
      this.disabled = true;
      try {
        var d = await api("/websites", { method: "POST", timeout: 0, body: body });
        toast("网站创建成功");
        m.close();
        self.render(el);
        if (body.db_account || body.ftp_account) self.siteCreationResult(d, el, !!body.db_account, !!body.ftp_account);
        else if (d.site.database) self.settingsDialog(d.site, el, "database");
      } catch (e) { toast(e.message, "error", 5000); this.disabled = false; }
    };
  },
  siteCreationResult(result, el, databaseRequested, ftpRequested) {
    const site = result.site;
    function row(key, label, name, error) {
      return '<div class="settings-section"><div class="settings-section-title">' + label + '</div>' +
        (error ? '<p class="help">' + esc(error) + '</p>' : '<p class="mono">' + esc(name) + '</p>') +
        '<button class="btn btn-sm btn-plain" data-resource="' + key + '">' + (error ? '前往设置' : '查看连接信息') + '</button></div>';
    }
    const m = modal({
      title: "网站已创建 · " + site.alias, width: 550,
      body: (databaseRequested ? row("database", "数据库", result.db_connection?.database, result.db_error || (!result.db_connection && "数据库账号尚未创建")) : "") +
        (ftpRequested ? row("ftp", "FTP 账号", result.ftp_account, result.ftp_error || (!result.ftp_account && "FTP 账号尚未创建")) : ""),
      footer: '<button class="btn btn-plain" data-act="close">关闭</button><button class="btn btn-primary" data-act="settings">网站设置</button>',
    });
    const settings = (tab) => { m.close(); this.settingsDialog(site, el, tab); };
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="settings"]', m.el).onclick = () => settings("base");
    if (databaseRequested) qs('[data-resource="database"]', m.el).onclick = () => {
      if (result.db_connection) PAGES.databases.connectionDialog(result.db_connection, true);
      else settings("database");
    };
    if (ftpRequested) qs('[data-resource="ftp"]', m.el).onclick = async (event) => {
      if (!result.ftp_account) { settings("ftp"); return; }
      const button = event.currentTarget;
      try {
        const data = await api("/apps/instances/pure-ftpd-native/runtime");
        const account = data.accounts.find(a => a.name === result.ftp_account && a.site_id === site.id);
        if (!account) throw new Error("FTP 账号已更改，请在网站设置中检查");
        if (button.isConnected) PAGES.apps.ftpConnectionDialog(data, account);
      } catch (e) { toast(e.message, "error"); }
    };
  },
  /* 网站设置(宝塔式页签) */
  /* 站点备份管理:留存/下载/恢复/上传 */
  siteBackupDialog(s, layered = false) {
    var m = (layered ? openLayer : modal)({
      title: "站点备份 · " + s.alias, width: 700,
      body: '<div id="sb-database"></div><div class="settings-section"><div class="settings-section-title">网站文件</div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">' +
        '<button class="btn btn-primary btn-sm" id="sb-create">' + I("archive") + ' 备份到服务端</button>' +
        '<button class="btn btn-plain btn-sm" id="sb-dl-now">' + I("download") + ' 打包并下载到本地</button>' +
        '<button class="btn btn-plain btn-sm" id="sb-upload">' + I("upload") + ' 上传备份包</button>' +
        '<input type="file" id="sb-file" accept=".tar.gz,.tgz" style="display:none"></div>' +
        '<div class="help" style="margin-top:8px">恢复会替换网站目录。数据库备份可通过上方入口单独恢复。</div></div>' +
        '<div class="settings-section"><div class="settings-section-title">定时备份</div><div id="sb-schedule" aria-live="polite"></div></div>' +
        '<div class="settings-section"><div class="settings-section-title">备份列表</div><div class="ops" style="margin-bottom:10px">' +
        '<select class="select" style="width:auto" id="sb-source" aria-label="备份来源"><option value="site">本站备份</option><option value="all">所有网站备份</option></select>' +
        '<button class="btn btn-sm btn-plain" id="sb-refresh">刷新</button></div><div id="sb-list">' + skeletonTable(4, 4) + "</div></div>",
      footer: '<button class="btn btn-plain" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    const token = encodeURIComponent(localStorage.getItem(TOKEN_KEY));
    const databaseBox = qs("#sb-database", m.el);
    api("/websites/" + encodeURIComponent(s.id) + "/database").then(info => {
      if (!databaseBox.isConnected || !info.ready) return;
      databaseBox.innerHTML = '<div class="settings-section"><div class="settings-section-title">关联数据库 · ' + esc(info.database.name) + '</div>' +
        '<button class="btn btn-sm btn-plain">数据库备份</button></div>';
      qs("button", databaseBox).onclick = () => PAGES.databases.backupDialog(info.database.instance, info.database.name);
    }).catch(e => { if (databaseBox.isConnected) databaseBox.textContent = e.message; });

    const siteBase = "/websites/" + encodeURIComponent(s.id) + "/backups";
    const scheduleBox = qs("#sb-schedule", m.el), source = qs("#sb-source", m.el);
    let loadSequence = 0;
    async function loadSchedule() {
      try {
        const jobs = await api("/crons");
        if (!scheduleBox.isConnected) return;
        const job = (jobs || []).find(item => item.type === "sitebackup" && item.site_id === s.id);
        scheduleBox.innerHTML = (job ? '<p class="help">' + (job.enabled ? "已启用" : "已停用") + ' · 保留 ' + esc(job.keep) + ' 份' +
          (job.enabled && job.next_run ? ' · 下次 ' + esc(job.next_run) : '') +
          (job.last_run ? ' · 上次 ' + esc(job.last_run) + (job.last_status === "success" ? ' 成功' : ' 失败') : '') + '</p>' : '') +
          '<button class="btn btn-sm btn-plain" data-schedule-edit>' + (job ? "编辑定时备份" : "设置定时备份") + '</button>' +
          (job ? ' <button class="btn btn-sm btn-plain" data-schedule-toggle>' + (job.enabled ? "停用" : "启用") + '</button>' : '');
        qs("[data-schedule-edit]", scheduleBox).onclick = () => PAGES.cron.jobDialog(job, null, { site: s, onSave: loadSchedule });
        const toggle = qs("[data-schedule-toggle]", scheduleBox);
        if (toggle) toggle.onclick = async () => {
          toggle.disabled = true;
          try {
            await api("/crons/" + encodeURIComponent(job.id) + "/toggle", { method:"POST", body:{ enabled: !job.enabled } });
            loadSchedule();
          } catch (e) { toast(e.message, "error"); toggle.disabled = false; }
        };
      } catch (e) { if (scheduleBox.isConnected) scheduleBox.textContent = e.message; }
    }

    function restore(item) {
      const layer = openLayer({
        title: "恢复网站文件 · " + s.alias,
        body: '<p>恢复后会替换当前网站目录的文件。</p><p class="mono">' + esc(item.file) + '</p>' +
          '<div class="form-item"><label for="sb-layout">备份目录层级</label><select class="select" id="sb-layout">' +
          '<option value="auto">自动识别</option><option value="unwrap">跳过最外层目录（旧备份或迁入其他目录）</option>' +
          '<option value="keep">保留压缩包的目录层级</option></select></div>',
        footer: '<button class="btn btn-plain" data-act="cancel">取消</button><button class="btn btn-danger" data-act="restore">确认恢复</button>',
      });
      qs('[data-act="cancel"]', layer.el).onclick = layer.close;
      qs('[data-act="restore"]', layer.el).onclick = async function() {
        this.disabled = true;
        const layout = qs("#sb-layout", layer.el).value;
        try {
          const body = { file: item.file, source_site: item.site_id || s.id };
          if (layout !== "auto") body.unwrap = layout === "unwrap";
          const result = await api(siteBase + "/restore", { method: "POST", body });
          layer.close();
          taskModal(result.task_id, state => { if (state === "success") toast("站点文件已恢复"); });
        } catch (e) { toast(e.message, "error", 6000); this.disabled = false; }
      };
    }

    async function load() {
      const box = qs("#sb-list", m.el);
      if (!box) return;
      const sequence = ++loadSequence;
      try {
        const list = (await api(siteBase + (source.value === "all" ? "?all=1" : ""))) || [];
        if (sequence !== loadSequence || !box.isConnected) return;
        if (!list.length) { box.innerHTML = emptyState("archive", "暂无备份", "点击上方「备份到服务端」立即创建"); return; }
        box.innerHTML = '<div class="table-wrap"><table class="table"><thead><tr><th>文件</th><th style="width:100px">大小</th><th style="width:150px">时间</th><th style="width:210px">操作</th></tr></thead><tbody>' +
          list.map((r, index) => '<tr><td class="mono fm-ellipsis" style="max-width:220px" title="' + esc(r.file) + '">' + esc(r.file) + "</td>" +
            "<td>" + fmtBytes(r.size) + '</td><td class="waf-nowrap">' + esc(r.time) + "</td>" +
            '<td><div class="ops"><button class="btn btn-xs btn-plain" data-sb-dl="' + index + '">下载</button>' +
            '<button class="btn btn-xs btn-plain" data-sb-restore="' + index + '">恢复</button>' +
            ((!r.site_id || r.site_id === s.id) ? '<button class="btn btn-xs btn-danger-plain" data-sb-del="' + esc(r.file) + '">删除</button>' : '') + '</div></td></tr>').join("") +
          "</tbody></table></div>";
        qsa("[data-sb-dl]", box).forEach(button => (button.onclick = () => {
          const item = list[Number(button.dataset.sbDl)];
          window.open("/api/v1/websites/" + encodeURIComponent(item.site_id || s.id) + "/backups/" + encodeURIComponent(item.file) + "/download?token=" + token, "_blank");
        }));
        box.querySelectorAll("[data-sb-del]").forEach((b) => (b.onclick = async () => {
          if (!(await confirmDlg("确定删除该备份吗?", { danger: true }))) return;
          try { await api(siteBase + "/" + encodeURIComponent(b.dataset.sbDel), { method: "DELETE" }); toast("已删除"); load(); }
          catch (e) { toast(e.message, "error"); }
        }));
        qsa("[data-sb-restore]", box).forEach(button => (button.onclick = () => restore(list[Number(button.dataset.sbRestore)])));
      } catch (e) { if (sequence === loadSequence && box.isConnected) box.innerHTML = emptyState("warn", "加载失败", e.message); }
    }

    qs("#sb-create", m.el).onclick = async function() {
      this.disabled = true; this.textContent = "备份中...";
      try { await api(siteBase, { method: "POST", body: {}, timeout: 0 }); toast("备份完成"); load(); }
      catch (e) { toast(e.message, "error", 6000); }
      finally { this.disabled = false; this.textContent = "备份到服务端"; }
    };
    qs("#sb-dl-now", m.el).onclick = function() {
      window.open("/api/v1/websites/" + s.id + "/backup?token=" + token, "_blank");
    };
    qs("#sb-upload", m.el).onclick = function() { qs("#sb-file", m.el).click(); };
    qs("#sb-file", m.el).onchange = async function() {
      const f = this.files[0];
      if (!f) return;
      const fd = new FormData();
      fd.append("file", f);
      toast("上传中...", "info");
      try {
        await api(siteBase + "/upload", { method: "POST", body: fd, timeout: 0 });
        toast("已上传"); load();
      } catch (e) { toast(e.message, "error"); }
      this.value = "";
    };
    source.onchange = load;
    qs("#sb-refresh", m.el).onclick = () => { load(); loadSchedule(); };
    load();
    loadSchedule();
  },
  settingsDialog(s, el, initialTab = "base") {
    var self = this;
    var directoryChanged = false;
    const nativeSite = s.type === "php" && s.php_mode === "native";
    const terminalLink = '<a class="btn btn-sm btn-plain" href="#/terminal?site=' + encodeURIComponent(s.id) + '" target="_blank" rel="noopener">' + I("terminal") + ' 站点终端</a>';
    var m = modal({
      title: "网站设置 · " + s.alias, width: 880,
      body: '<div class="hub-tabs" style="margin-bottom:14px">' +
        '<div class="hub-tab" data-t="base">基本</div>' +
        '<div class="hub-tab" data-t="directory">网站目录</div>' +
        '<div class="hub-tab" data-t="database">数据库</div>' +
        '<div class="hub-tab" data-t="ftp">FTP</div>' +
        (nativeSite ? '<div class="hub-tab" data-t="queues">队列守护</div>' : '') +
        '<div class="hub-tab" data-t="index">默认文档</div>' +
        '<div class="hub-tab" data-t="conf">配置文件</div>' +
        '<div class="hub-tab" data-t="auth">密码访问</div>' +
        '<div class="hub-tab" data-t="hotlink">防护与缓存</div>' +
        '<div class="hub-tab" data-t="rewrite">伪静态</div>' +
        '<div class="hub-tab" data-t="subs">子域名</div>' +
        '<div class="hub-tab" data-t="logs">网站日志</div></div>' +
        '<div id="ws-body"></div>',
      footer: '<button class="btn btn-plain" data-act="backup">站点备份</button><button class="btn btn-plain" data-act="close">关 闭</button>',
      onClose: function() { if (directoryChanged) self.render(el); },
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="backup"]', m.el).onclick = () => self.siteBackupDialog(s, true);
    var body = qs("#ws-body", m.el);
    var cur = initialTab;
    qsa(".hub-tab", m.el).forEach(function(t) {
      t.classList.toggle("active", t.dataset.t === cur);
      t.onclick = function() {
        cur = t.getAttribute("data-t");
        qsa(".hub-tab", m.el).forEach(function(x) { x.classList.remove("active"); });
        t.classList.add("active");
        render();
      };
    });
    var RW_PRESETS = {
      // 全部为 server 级写法(站点已有 location /,预设不能再声明同名 location)
      wordpress: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php?$args last;\n}",
      thinkphp: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php?s=$1 last;\n}",
      laravel: s.type === "php" && s.php_mode === "native"
        ? "location / {\n    try_files $uri $uri/ /index.php$is_args$query_string;\n}"
        : "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php?$query_string last;\n}",
      typecho: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php last;\n}",
      empire: "rewrite ^([^\?]*)\\.html$ $1.php last;\nif (!-e $request_filename) {\n    return 404;\n}",
      denyuploads: "location ~* ^/uploads/.*\\.php$ {\n    deny all;\n}",
      redirect301: "# 整站 301 重定向:把 new-domain.com 换成目标域名\nreturn 301 https://new-domain.com$request_uri;"
    };
    function renderRewrite() {
      body.innerHTML = '<div class="settings-section"><div class="settings-section-title">伪静态 / URL 重写</div>' +
        '<div class="form-item"><label>常用预设</label><select class="select" id="ws-rw-preset" style="max-width:240px">' +
        '<option value="">-- 选择预设 --</option>' +
        '<option value="wordpress">WordPress</option><option value="thinkphp">ThinkPHP</option>' +
        '<option value="laravel">Laravel</option><option value="typecho">Typecho</option>' +
        '<option value="empire">帝国 CMS</option><option value="denyuploads">禁止执行 uploads 目录 PHP</option>' +
        '<option value="redirect301">整站 301 重定向(改域名用)</option>' +
        "</select></div>" +
        '<div class="form-item"><label for="ws-rw-text">重写规则</label>' +
        '<p class="help">可粘贴 <code>location /</code> 规则来替换默认路由。保存时校验配置，失败自动回滚。</p>' +
        '<textarea class="textarea mono" id="ws-rw-text" rows="12" spellcheck="false" style="font-size:12px;line-height:1.55">加载中…</textarea></div>' +
        '<div style="display:flex;gap:10px;align-items:center">' +
        '<button class="btn btn-primary btn-sm" id="ws-rw-save">' + I("edit") + " 保存并生效</button>" +
        '<button class="btn btn-plain btn-sm" id="ws-rw-clear">清空(恢复默认)</button></div></div>';
      api("/websites/" + s.id + "/rewrite").then(function(d) {
        var ta = qs("#ws-rw-text", body);
        if (ta) ta.value = d.content || "";
      }).catch(function() {});
      qs("#ws-rw-preset", body).onchange = function() {
        var tpl = RW_PRESETS[this.value];
        if (tpl) qs("#ws-rw-text", body).value = tpl;
      };
      qs("#ws-rw-save", body).onclick = async function() {
        try {
          await api("/websites/" + s.id + "/rewrite", { method: "POST", body: { content: qs("#ws-rw-text", body).value } });
          toast("伪静态规则已保存并生效");
        } catch (e) { toast(e.message, "error", 8000); }
      };
      qs("#ws-rw-clear", body).onclick = async function() {
        qs("#ws-rw-text", body).value = "";
        try {
          await api("/websites/" + s.id + "/rewrite", { method: "POST", body: { content: "" } });
          toast("已恢复默认");
        } catch (e) { toast(e.message, "error", 6000); }
      };
    }
    function render() {
      if (cur === "base") return renderBase();
      if (cur === "database") return renderDatabase();
      if (cur === "ftp") return renderFTP();
      if (cur === "queues") return PAGES.tools.renderGuardPanel(body, s);
      if (cur === "directory" || cur === "index") return loadSiteOptions(cur);
      if (cur === "logs") return renderSiteLogs();
      if (cur === "conf") return renderConf();
      if (cur === "hotlink") return renderHotlink();
      if (cur === "rewrite") return renderRewrite();
      if (cur === "subs") return renderSubs();
      renderAuth();
    }
    const siteBase = "/websites/" + encodeURIComponent(s.id);
    const importButtons = '<button type="button" class="btn btn-sm btn-plain" data-project-import="git">导入 Git 仓库</button>' +
      '<button type="button" class="btn btn-sm btn-plain" data-project-import="archive">导入压缩包</button>';
    function wireProjectImport() {
      qsa("[data-project-import]", body).forEach(button => {
        button.onclick = () => projectImportDialog(button.dataset.projectImport);
      });
    }
    function projectImportDialog(kind) {
      const git = kind === "git";
      const layer = openLayer({
        title: git ? "导入 Git 仓库" : "导入项目压缩包", width: 620,
        body: '<form id="ws-project-import"><p class="help">目标目录 <code>' + esc(s.root) + '</code>。请使用空的网站根目录。</p>' +
          (git ? '<div class="form-item required"><label for="ws-import-url">HTTPS 仓库地址</label><input class="input mono" id="ws-import-url" type="url" name="url" placeholder="https://github.com/owner/project.git" required></div>' +
            '<div class="form-item"><label for="ws-import-ref">分支或标签</label><input class="input mono" id="ws-import-ref" name="ref" placeholder="留空使用默认分支"></div>' :
            '<div class="form-item required"><label for="ws-import-file">项目压缩包</label><input id="ws-import-file" name="file" type="file" accept=".zip,.tar.gz,.tgz,.tar" required></div>' +
            '<label><input type="checkbox" name="strip_outer"> 移除压缩包的单一外层目录</label><div><progress max="1" value="0" hidden></progress></div>') +
          '<p class="help" role="status" data-import-status></p></form>',
        footer: '<button class="btn btn-plain" type="button" data-import-close>关闭</button><button class="btn btn-primary" type="submit" form="ws-project-import" data-import-submit>开始导入</button>',
      });
      const form = qs("form", layer.el);
      const submit = qs("[data-import-submit]", layer.el);
      const status = qs("[data-import-status]", layer.el);
      qs("[data-import-close]", layer.el).onclick = layer.close;
      const complete = () => toast("项目已导入网站目录");
      form.onsubmit = async event => {
        event.preventDefault();
        if (submit.disabled) return;
        submit.disabled = true;
        try {
          if (git) {
            const result = await api(siteBase + "/project/git", { method: "POST", body: { url: form.elements.url.value.trim(), ref: form.elements.ref.value.trim() } });
            layer.close();
            taskModal(result.task_id, result => { if (result === "success") complete(); });
          } else {
            const data = new FormData(form);
            data.set("strip_outer", form.elements.strip_outer.checked ? "1" : "0");
            const bar = qs("progress", form);
            bar.hidden = false;
            status.textContent = "正在上传…";
            await uploadForm(siteBase + "/project/archive", data, fraction => {
              bar.value = fraction;
              status.textContent = fraction === 1 ? "正在解包并设置文件属主…" : "上传 " + Math.round(fraction * 100) + "%";
            }).done;
            layer.close();
            complete();
          }
        } catch (e) {
          status.textContent = e.message;
          submit.disabled = false;
        }
      };
    }
    async function renderFTP() {
      body.innerHTML = '<div class="help" aria-live="polite">正在读取 FTP 账号…</div>';
      const state = body.firstElementChild;
      try {
        const info = await api(siteBase + "/resources");
        if (!state.isConnected) return;
        if (!info.ftp_installed) {
          state.innerHTML = '请先在 <a href="#/apps">应用商店</a> 安装 Pure-FTPd。';
          qs("a", state).onclick = m.close;
          return;
        }
        const accounts = info.ftp_accounts || [];
        state.innerHTML = '<div class="settings-section"><div class="settings-section-title">站点 FTP 账号</div><p>' +
          esc(info.ftp_warning || (accounts.length ? accounts.map(a => a.name).join("、") : "暂无账号")) + '</p>' +
          '<button class="btn btn-sm btn-primary">管理 FTP 账号</button></div>';
        qs("button", state).onclick = () => PAGES.apps.nativeFTPManagerDialog({key:"pure-ftpd-native"}, el, s, () => {
          if (state.isConnected) renderFTP();
        });
      } catch (e) { if (state.isConnected) state.textContent = e.message; }
    }
    async function renderDatabase() {
      body.innerHTML = '<div class="help" id="ws-db-state" aria-live="polite">正在读取数据库…</div>';
      const state = qs("#ws-db-state", body);
      try {
        const [info, instances] = await Promise.all([api(siteBase + "/database"), api("/db/instances")]);
        if (!state.isConnected) return;
        const database = info.database || {};
        if (info.ready) {
          state.innerHTML = '<div class="settings-section"><div class="settings-section-title">' + esc(database.name) + '</div>' +
            '<div class="ops"><button type="button" class="btn btn-sm btn-primary" id="ws-db-connection">查看连接信息</button>' +
            '<button type="button" class="btn btn-sm btn-plain" id="ws-db-backup">数据库备份</button></div></div>';
          qs("#ws-db-connection", body).onclick = async function() {
            try { PAGES.databases.connectionDialog(await api(siteBase + "/database?reveal=1"), true); }
            catch (e) { toast(e.message, "error"); }
          };
          qs("#ws-db-backup", body).onclick = () => PAGES.databases.backupDialog(database.instance, database.name);
          return;
        }
        const available = (instances || []).filter(item => item.running);
        state.innerHTML = '<form class="settings-section" id="ws-db-form">' +
          '<div class="form-item"><label for="ws-db-mode">数据库来源</label><select class="select" id="ws-db-mode"><option value="new">创建数据库</option><option value="existing">关联已有数据库</option></select></div>' +
          '<div class="form-item"><label for="ws-db-instance">数据库实例</label><select class="select" id="ws-db-instance" required>' +
          (available.length ? available.map(item => '<option value="' + esc(item.key) + '">' + esc(item.name || item.key) + '</option>').join("") :
            '<option value="">没有运行中的数据库</option>') + '</select></div>' +
          '<div class="form-item"><label for="ws-db-name">数据库名</label><input id="ws-db-name" class="input mono" maxlength="64" required value="' + esc(database.name || "") + '"></div>' +
          '<div class="form-item" hidden><label for="ws-db-existing">选择数据库</label><select class="select" id="ws-db-existing" required disabled></select></div>' +
          '<div class="form-item"><label for="ws-db-user">应用用户名</label><input id="ws-db-user" class="input mono" maxlength="32" placeholder="留空时根据数据库名生成"></div>' +
          '<p class="help" id="ws-db-error">' + esc(info.error || (database.name ? "该站点还未创建数据库，可以在此重试。" : "创建数据库时会同时生成应用账号和密码。")) + '</p>' +
          '<button class="btn btn-sm btn-primary" type="submit"' + (available.length ? "" : " disabled") + '>创建数据库</button></form>';
        const form = qs("#ws-db-form", body);
        const instance = qs("#ws-db-instance", form), mode = qs("#ws-db-mode", form);
        const name = qs("#ws-db-name", form), existing = qs("#ws-db-existing", form);
        const button = qs('[type="submit"]', form), status = qs("#ws-db-error", form);
        let request = 0;
        if (available.some(item => item.key === database.instance)) instance.value = database.instance;
        async function updateMode() {
          const current = ++request, attach = mode.value === "existing";
          name.disabled = name.parentElement.hidden = attach;
          existing.parentElement.hidden = !attach;
          existing.disabled = true;
          button.disabled = !instance.value || attach;
          button.textContent = attach ? "关联数据库" : "创建数据库";
          status.textContent = attach ? "面板会沿用已有应用账号，或为该库创建专用账号。" : "创建数据库时会同时生成应用账号和密码。";
          if (!attach || !instance.value) return;
          existing.innerHTML = '<option value="">读取数据库…</option>';
          try {
            const databases = await api("/db/" + encodeURIComponent(instance.value) + "/databases");
            if (request !== current || !state.isConnected) return;
            const names = (databases || []).filter(db => !PAGES.databases.SYSTEM_DBS.includes(db));
            existing.innerHTML = '';
            for (const db of names) existing.add(new Option(db, db));
            if (names.includes(database.name)) existing.value = database.name;
            if (!names.length) existing.add(new Option("没有可用的数据库", ""));
            existing.disabled = button.disabled = !names.length;
          } catch (e) { if (request === current && state.isConnected) status.textContent = e.message; }
        }
        mode.onchange = instance.onchange = updateMode;
        form.onsubmit = async function(event) {
          event.preventDefault();
          const attach = mode.value === "existing";
          button.disabled = true;
          mode.disabled = instance.disabled = true;
          try {
            await api(siteBase + "/database", { method: "POST", timeout: 0, body: {
              instance: instance.value, name: attach ? existing.value : name.value.trim(),
              existing: attach, username: qs("#ws-db-user", form).value.trim(),
            } });
            toast(attach ? "数据库已关联" : "站点数据库已创建");
            if (state.isConnected) renderDatabase();
          } catch (e) {
            if (state.isConnected) status.textContent = e.message;
            button.disabled = mode.disabled = instance.disabled = false;
          }
        };
      } catch (e) {
        if (state.isConnected) state.textContent = e.message;
      }
    }
    async function loadSiteOptions(tab) {
      body.innerHTML = '<div class="boot-loading" style="height:80px"><div class="spinner"></div></div>';
      var loading = body.firstElementChild;
      try {
        var data = await api("/websites/" + s.id + "/settings");
        if (loading.isConnected) renderSiteOptions(tab, data);
      } catch (e) {
        if (loading.isConnected) loading.textContent = e.message;
      }
    }
    function renderSiteOptions(tab, data) {
      var isDirectory = tab === "directory";
      if (!isDirectory && !data.has_index) {
        body.innerHTML = '<p class="help">该站点的默认文档由上游服务设置。</p>';
        return;
      }
      body.innerHTML = '<form id="ws-options">' + (isDirectory
        ? '<div class="form-item"><label for="ws-root">网站目录</label>' +
          '<input class="input mono" id="ws-root" required value="' + esc(data.root) + '">' +
          '<div class="help">填写服务器上已存在的绝对路径，文件会留在原位置。</div></div>' +
          (data.has_run_dir
            ? '<div class="form-item"><label for="ws-run-dir">运行目录</label>' +
              '<input class="input mono" id="ws-run-dir" list="ws-run-dirs" value="' + esc(data.run_dir) + '" placeholder="例如 public">' +
              '<datalist id="ws-run-dirs"><option value="/">站点根目录</option>' +
              (data.run_dirs || []).map(dir => '<option value="' + esc(dir) + '"></option>').join("") + '</datalist>' +
              '<div class="help">填写相对于网站目录的子目录。留空直接使用网站目录。此设置仅作用于主站。</div></div>' +
              '<p class="help">当前运行路径 <code>' + esc(data.document_root) + '</code></p>'
            : '<p class="help">反向代理的网站目录用于证书验证，页面内容由上游服务提供。</p>') +
          (data.has_php_basedir ? '<div class="form-item"><label class="radio-line"><input type="checkbox" id="ws-php-basedir" ' +
            (data.php_open_basedir ? 'checked' : '') + '> PHP 防跨站（open_basedir）</label>' +
            '<div class="help">限制站点 PHP 的文件访问范围为网站目录和 /tmp，适用于当前站点和其绑定的子域名。</div></div>' : '') +
          (data.ftp_accounts?.length ? '<div class="form-item"><label class="radio-line"><input type="checkbox" id="ws-sync-ftp"> 同步关联 FTP 账号的根目录</label>' +
            '<div class="help">' + data.ftp_accounts.map(a => esc(a.name) + ' · ' + esc(a.home)).join('<br>') + '</div></div>' : '') +
          (data.ftp_warning ? '<p class="help">读取 FTP 账号失败。' + esc(data.ftp_warning) + '</p>' : '') +
          (data.php_login
            ? '<div class="form-item"><label for="ws-php-login">站点终端命令</label>' +
              '<div style="display:flex;gap:8px"><input class="input mono" id="ws-php-login" readonly value="' + esc(data.php_login) + '">' +
              '<button class="btn btn-plain" type="button" id="ws-php-copy">复制命令</button></div>' +
              '<p class="help">运行用户 <code>' + esc(data.php_user) + '</code> · PHP CLI <code style="overflow-wrap:anywhere">' + esc(data.php_cli) + '</code></p>' +
              '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:8px">' + terminalLink + '</div></div>'
            : '')
        : '<div class="form-item"><label for="ws-index">首页文件</label>' +
          '<textarea class="textarea mono" id="ws-index" rows="5" spellcheck="false">' +
          esc(data.index_files.split(/\s+/).join("\n")) + '</textarea>' +
          '<div class="help">每行填写一个文件名，Nginx 按顺序查找。留空使用默认顺序 <code>' +
          esc(data.default_index) + '</code>。</div></div>') +
        '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<button class="btn btn-primary btn-sm" type="submit">' + I("edit") + ' 保存并生效</button>' +
        (isDirectory ? '<a class="btn btn-plain btn-sm" href="' +
          esc(websiteFilesLink(s, data.root)) + '">' + I("folder") + ' 打开文件管理</a>' + (nativeSite ? importButtons : '') : '') +
        '</div></form>';
      if (isDirectory) wireProjectImport();
      var form = qs("#ws-options", body);
      var copyPHPLogin = qs("#ws-php-copy", form);
      if (copyPHPLogin) {
        copyPHPLogin.onclick = async function() {
          var input = qs("#ws-php-login", form);
          try {
            await copyInputValue(input);
            toast("已复制站点终端命令");
          } catch (e) {
            input.select();
            toast("请手动复制已选中的命令", "info");
          }
        };
      }
      form.onsubmit = async function(event) {
        event.preventDefault();
        var button = qs('[type="submit"]', form);
        var runDir = qs("#ws-run-dir", form);
        var payload = isDirectory
          ? { root: qs("#ws-root", form).value, run_dir: runDir ? runDir.value : "",
              sync_ftp: !!qs("#ws-sync-ftp", form)?.checked }
          : { index_files: qs("#ws-index", form).value };
        if (isDirectory && data.has_php_basedir) payload.php_open_basedir = qs("#ws-php-basedir", form).checked;
        button.disabled = true;
        try {
          var updated = await api("/websites/" + s.id + "/" + tab, { method: "POST", body: payload });
          directoryChanged = directoryChanged || updated.root !== s.root;
          s.root = updated.root;
          s.run_dir = updated.run_dir;
          s.index_files = updated.index_files;
          toast(isDirectory ? "网站目录已保存" : "默认文档已保存");
          if (updated.ftp_synced) toast("已同步 " + updated.ftp_synced + " 个 FTP 账号的根目录");
          if (form.isConnected) renderSiteOptions(tab, updated);
        } catch (e) {
          toast(e.message, "error", 8000);
        } finally {
          button.disabled = false;
        }
      };
    }
    function renderSiteLogs() {
      body.innerHTML = '<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">' +
        '<select class="select" id="ws-log-type" aria-label="日志类型" style="width:auto">' +
        '<option value="access">访问日志</option><option value="error">错误日志</option></select>' +
        '<button type="button" class="btn btn-plain btn-sm" id="ws-log-refresh">' + I("refresh") + ' 刷新</button></div>' +
        '<p class="help mono" id="ws-log-path" style="overflow-wrap:anywhere"></p>' +
        '<pre class="am-raw" id="ws-log-content" tabindex="0" style="max-height:45vh"></pre>';
      var type = qs("#ws-log-type", body);
      var path = qs("#ws-log-path", body);
      var content = qs("#ws-log-content", body);
      var request = 0;
      async function refresh() {
        var current = ++request;
        path.textContent = "";
        content.textContent = "加载中…";
        try {
          var data = await api("/websites/" + s.id + "/logs?type=" + type.value);
          if (current !== request || !content.isConnected) return;
          path.textContent = data.path ? data.path + "（最近 300 行）" : "";
          content.textContent = data.disabled ? "当前配置已关闭此日志。" : (data.content || "暂无日志");
          content.scrollTop = content.scrollHeight;
        } catch (e) {
          if (current === request && content.isConnected) content.textContent = e.message;
        }
      }
      type.onchange = qs("#ws-log-refresh", body).onclick = refresh;
      refresh();
    }
    function renderSubs() {
      body.innerHTML = '<div id="ws-subs"><div class="boot-loading" style="height:80px"><div class="spinner"></div></div></div>';
      api("/websites/" + s.id + "/subs").then(function(subs) {
        var list = subs || [];
        var html = '<div class="alert alert-info site-subdomain-tip"><span class="alert-ico">' + I("info") + "</span>" +
          "<div><p>将子域名绑定到当前站点的子目录。例如，设置 <strong>m.example.com → m</strong> 后，访问 m.example.com 即可打开 example.com/m 的内容。</p>" +
          "<p>请先把子域名解析到本服务器。如需独立证书，可为该子域名单独创建站点。</p></div></div>" +
          '<div id="subs-list"></div>' +
          '<div class="settings-section"><div class="settings-section-title">添加绑定</div>' +
          '<div style="display:flex;gap:10px;align-items:center;flex-wrap:wrap">' +
          '<input class="input" id="sub-domain" placeholder="子域名,如 m.example.com" style="max-width:280px">' +
          '<span style="color:var(--text-3)">→</span>' +
          '<input class="input mono" id="sub-dir" placeholder="默认同名,可自定义;填 / = 站点根目录" style="max-width:280px">' +
          '<button class="btn btn-sm btn-primary" id="sub-add">' + I("plus") + " 添加</button></div>" +
          '<div class="help">子域名会生成独立的 server 块(共享主站证书与 WAF);目录默认与子域名同名(如 m.example.com → m)并自动创建,也可自定义站点根目录下的其他相对路径,填 / 则绑定站点根目录</div></div>';
        var box = document.getElementById("ws-subs") || document.getElementById("ws-body");
        box.innerHTML = html;
        var renderList = function() {
          var el0 = document.getElementById("subs-list");
          if (!el0) return;
          if (!list.length) { el0.innerHTML = '<div class="settings-section"><div class="help">暂无子域名绑定</div></div>'; return; }
          el0.innerHTML = '<div class="settings-section"><div class="table-wrap"><table class="table"><thead><tr><th>子域名</th><th>绑定目录</th><th style="width:80px">操作</th></tr></thead><tbody>' +
            list.map(function(x, i) {
              return "<tr><td><b class=mono>" + esc(x.sub_domain) + "</b></td><td class=mono>" + esc(x.dir || "(站点根)") + '</td><td><button class="btn btn-xs btn-danger-plain" data-subdel="' + i + '">删除</button></td></tr>';
            }).join("") + "</tbody></table></div></div>";
          el0.querySelectorAll("[data-subdel]").forEach(function(btn) {
            btn.onclick = function() {
              list.splice(parseInt(btn.getAttribute("data-subdel"), 10), 1);
              save(list);
            };
          });
        };
        var save = function(l) {
          return api("/websites/" + s.id + "/subs", { method: "POST", body: { subs: l } }).then(function(ret) {
            list = ret || [];
            toast("已保存并生效");
            renderList();
          }).catch(function(e) { toast(e.message, "error", 6000); });
        };
        renderList();
        var subDom = document.getElementById("sub-domain");
        var subDir = document.getElementById("sub-dir");
        // 目录默认与子域名同名(a.kun.bh.cx → a):跟随子域名自动填,手动改过
        // 之后不再覆盖;清空目录则回退"站点根目录"语义
        var dirAuto = true;
        if (subDom && subDir) {
          subDom.addEventListener("input", function() {
            var label = (subDom.value || "").trim().toLowerCase().split(".")[0].replace(/[^a-z0-9_-]/g, "");
            if (dirAuto && label) subDir.value = label;
          });
          subDir.addEventListener("input", function() {
            dirAuto = subDir.value.trim() === "";
          });
        }
        var addBtn = document.getElementById("sub-add");
        if (addBtn) addBtn.onclick = function() {
          var dom = (subDom || {}).value || "";
          var raw = (subDir || {}).value || "";
          dom = dom.trim().toLowerCase();
          var rootBind = raw.trim() === "/"; // 输入 / = 显式绑定站点根目录
          var dir = raw.trim().replace(/^\/+|\/+$/g, "");
          if (!dom || dom.indexOf(".") < 0) { toast("请输入合法子域名", "error"); return; }
          if (!dir && !rootBind) {
            // 目录留空默认同名子目录
            dir = dom.split(".")[0].replace(/[^a-z0-9_-]/g, "") || dir;
          }
          var dup = list.some(function(x) { return x.sub_domain === dom; });
          if (dup) { toast("该子域名已存在", "error"); return; }
          list.push({ sub_domain: dom, dir: dir });
          save(list);
          subDom.value = ""; subDir.value = ""; dirAuto = true;
        };
      }).catch(function(e) {
        var box = document.getElementById("ws-subs");
        if (box) box.innerHTML = emptyState("warn", "加载失败", e.message);
      });
    }
    function renderHotlink() {
      body.innerHTML = '<div class="settings-section"><div class="settings-section-title">资源防盗链</div>' +
        '<div class="form-item"><label style="display:flex;gap:8px;align-items:center"><input type="checkbox" id="ws-hl-on" ' + (s.hotlink_protect ? "checked" : "") + "> 启用防盗链</label>" +
        '<div class="help">图片/音视频/字体等静态资源被其它网站直接引用时返回 403,节省流量;本站页面与搜索引擎正常访问不受影响</div></div>' +
        '<div class="form-item"><label>额外允许的域名(空格分隔)</label>' +
        '<input class="input mono" id="ws-hl-allow" value="' + esc(s.hotlink_allow || "") + '" placeholder="如 partner.com cdn.example.com">' +
        '<div class="help">自身域名与搜索引擎始终放行;此处填写允许引用资源的合作站点域名</div></div></div>' +
        '<div class="settings-section"><div class="settings-section-title">浏览器静态缓存</div>' +
        '<div class="form-item"><label style="display:flex;gap:8px;align-items:center"><input type="checkbox" id="ws-bc-on" ' + (s.browser_cache ? "checked" : "") + "> 启用静态资源 30 天缓存</label>" +
        '<div class="help">css/js/图片/字体等响应头附加 Cache-Control,回访用户不再重复下载,显著提速;站点改版后用户需强刷一次</div></div></div>' +
        '<div class="settings-section"><div class="settings-section-title">流量限制</div>' +
        '<div class="form-item"><label style="display:flex;gap:10px;align-items:center;flex-wrap:wrap"><input type="checkbox" id="ws-rl-on" ' + (s.rate_limit > 0 ? "checked" : "") + '> 启用限速</label>' +
        '<input class="input" type="number" min="1" id="ws-rl-val" value="' + (s.rate_limit > 0 ? s.rate_limit : "") + '" placeholder="如 512" style="max-width:120px"> KB/s' +
        '<div class="help">限制该站点单连接下载速度;0 或关闭 = 不限速。适合控制大文件下载占满带宽的场景</div></div></div>' +
        '<div class="settings-section"><div class="settings-section-title">维护模式</div>' +
        '<div class="form-item"><label style="display:flex;gap:10px;align-items:center"><input type="checkbox" id="ws-maint-on" ' + (s.maintenance ? "checked" : "") + '> 开启维护页</label>' +
        '<div class="help">开启后所有访问返回 503「网站维护中」页面,适合改版/调试时挂出;注意维护期间 Let\'s Encrypt 续期验证也会被拦</div></div></div>' +
        '<div class="settings-section"><div class="settings-section-title">安全响应头</div>' +
        '<div class="form-item"><label style="display:flex;gap:10px;align-items:center"><input type="checkbox" id="ws-sec-on" ' + (s.sec_headers ? "checked" : "") + '> 添加基础安全响应头</label>' +
        '<div class="help">X-Frame-Options(防点击劫持)+ X-Content-Type-Options(防 MIME 嗅探)+ Referrer-Policy(限制 referer 泄露)</div></div></div>' +
        '<button class="btn btn-primary btn-sm" id="ws-hl-save">' + I("edit") + " 保存并生效</button>";
      qs("#ws-hl-save", body).onclick = async function() {
        try {
          await api("/websites/" + s.id + "/hotlink", { method: "POST", body: {
            enabled: qs("#ws-hl-on", body).checked,
            allow: qs("#ws-hl-allow", body).value.trim(),
          }});
          await api("/websites/" + s.id + "/extras", { method: "POST", body: {
            http2: !!s.http2, hsts: !!s.hsts,
            browser_cache: qs("#ws-bc-on", body).checked,
            rate_limit: qs("#ws-rl-on", body).checked ? (parseInt(qs("#ws-rl-val", body).value) || 0) : 0,
            maintenance: qs("#ws-maint-on", body).checked,
            sec_headers: qs("#ws-sec-on", body).checked,
          }});
          toast("设置已保存并生效");
          s.hotlink_protect = qs("#ws-hl-on", body).checked;
          s.hotlink_allow = qs("#ws-hl-allow", body).value.trim();
          s.browser_cache = qs("#ws-bc-on", body).checked;
          s.rate_limit = qs("#ws-rl-on", body).checked ? (parseInt(qs("#ws-rl-val", body).value) || 0) : 0;
          s.maintenance = qs("#ws-maint-on", body).checked;
          s.sec_headers = qs("#ws-sec-on", body).checked;
        } catch (e) { toast(e.message, "error", 6000); }
      };
    }
    async function renderBase() {
      let upstreamsText = "";
      if (s.type === "proxy") {
        try { upstreamsText = (await api("/websites/" + s.id + "/upstreams")).content || ""; } catch (e) {}
      }
      if (cur !== "base" || !body.isConnected) return;
      const domainsText = s.type !== "proxy" && s.domain_bindings?.length ?
        s.domain_bindings.map(binding => binding.name + (binding.port === s.port ? "" : ":" + binding.port)).join("\n") :
        s.domain.split(/\s+/).join("\n");
      body.innerHTML = '<div class="form-item"><label>域名(每行一个)</label>' +
        '<textarea class="textarea mono" id="ws-domains" rows="3">' + esc(domainsText) + "</textarea>" +
        '<div class="help">' + (s.type === "proxy" ? "请确保域名已解析到本服务器。" : "可填 example.com:8080，未写端口时使用本站监听端口。") + '</div></div>' +
        '<div class="form-item"><label>转换站点类型</label><select class="select" id="ws-type" style="max-width:320px">' +
          ["static", "php", "proxy"].map(function(t) {
            var names = { static: "静态站点", php: "PHP 站点", proxy: "反向代理" };
            return '<option value="' + t + '"' + (t === s.type ? " selected" : "") + ">" + names[t] + (t === s.type ? "(当前)" : "") + "</option>";
          }).join("") + '</select>' +
          '<div id="ws-type-params"></div>' +
          '<div class="help">转换即改写站点配置并立即生效,原目录与数据保留;PHP 站点可选择原生或容器运行时</div></div>' +
        (s.type === "proxy"
          ? '<div class="form-item required"><label>代理目标</label><input class="input mono" id="ws-proxy" value="' + esc(s.proxy_to || "") + '" placeholder="http://127.0.0.1:8080"></div>' +
            '<div class="form-item"><label>发送域名 Host</label><input class="input mono" id="ws-proxy-host" value="' + esc(s.proxy_host || "") + '" placeholder="$http_host(默认;可写域名如 api.example.com 或 $host)">' +
            '<div class="help">转发给上游的 Host 请求头;留空使用访客原始域名</div></div>' +
            '<div class="form-item"><label>负载均衡后端(可选)</label>' +
            '<textarea class="textarea mono" id="ws-upstreams" rows="3" placeholder="每行一个:\nhttp://127.0.0.1:8080 5\nhttp://127.0.0.1:8081">' + esc(upstreamsText) + '</textarea>' +
            '<div class="help">每行「地址 [权重]」,多个后端自动加权轮询;配置后替代上方代理目标。格式错误会被 nginx 校验拦截并回滚</div></div>'
          : s.type === "php"
          ? '<div class="form-item"><label>PHP 版本</label><select class="select" id="ws-php-key" style="max-width:320px"></select>' +
            '<div class="help">切换后自动重载 Nginx 生效;选项为当前运行中的 PHP 版本(多版本可在应用商店安装)</div></div>' +
            '<div class="form-item"><label>容器 PHP 上游 Host</label><input class="input mono" id="ws-proxy-host" value="' + esc(s.proxy_host || "") + '" placeholder="$http_host(默认;可写域名如 api.example.com 或 $host)">' +
            '<div class="help">仅用于 PHP 容器的反向代理；原生 PHP-FPM 使用原始请求头。</div></div>'
          : "") +
        '<div class="form-item"><label>监听端口</label><input class="input" id="ws-port" type="number" value="' + (s.port || 80) + '" style="max-width:180px"></div>' +
        '<div class="form-item"><label>备注</label><input class="input" id="ws-remark" value="' + esc(s.remark || "") + '"></div>' +
        '<button class="btn btn-primary btn-sm" id="ws-base-save">' + I("edit") + " 保存并生效</button>";
      if (s.type === "php") {
        (async function() {
          var sel = document.getElementById("ws-php-key");
          if (!sel) return;
          try {
            var insts = await api("/apps/instances");
            var phps = (insts || []).filter(function(x) { return (x.key === "php" || /^php[0-9]+$/.test(x.key)) && x.status === "running"; });
            var cur = s.php_key || "php";
            if (!phps.some(function(x) { return x.key === cur; })) phps.unshift({ key: cur, params: { Version: cur === "php" ? "默认" : cur.replace("php", "") }, install_mode: s.php_mode === "native" ? "native" : "", status: "exited" });
            sel.innerHTML = phps.map(function(x) {
              var v = (x.params && x.params.Version) || x.key;
              return '<option value="' + esc(x.key) + '"' + (x.key === cur ? " selected" : "") + '>PHP ' + esc(v) + (x.install_mode === "native" ? ' (原生)' : ' (容器)') + (x.status === "running" ? '' : '（未运行）') + '</option>';
            }).join("");
          } catch (e) { sel.innerHTML = '<option value="' + esc(s.php_key || "php") + '">PHP(当前)</option>'; }
        })();
      }
      // 转换类型:选择非当前类型时,渲染对应的目标参数输入
      var typeSel = document.getElementById("ws-type");
      if (typeSel) {
        var renderTypeParams = function() {
          var box = document.getElementById("ws-type-params");
          var nt = typeSel.value;
          if (nt === s.type) { box.innerHTML = ""; return; }
          if (nt === "proxy") {
            box.innerHTML = '<div class="form-item required" style="margin-top:8px"><label>反代目标</label><input class="input mono" id="ws-type-target" placeholder="http://127.0.0.1:8080"></div>' +
              '<div class="form-item"><label>容器 PHP 上游 Host</label><input class="input mono" id="ws-type-host" placeholder="$http_host(默认)"><div class="help">仅用于 PHP 容器的反向代理；原生 PHP-FPM 使用原始请求头。</div></div>';
          } else if (nt === "php") {
            box.innerHTML = '<div class="form-item" style="margin-top:8px"><label>PHP 版本</label><select class="select" id="ws-type-php" style="max-width:320px"><option value="">正在检测 PHP 运行时…</option></select></div>' +
              '<div class="form-item"><label>发送域名 Host</label><input class="input mono" id="ws-type-host" placeholder="$http_host(默认)"></div>';
            (async function() {
              var sel2 = document.getElementById("ws-type-php");
              try {
                var insts = await api("/apps/instances");
                var phps = (insts || []).filter(function(x) { return (x.key === "php" || /^php[0-9]+$/.test(x.key)) && x.status === "running"; });
                if (sel2 && document.getElementById("ws-type-php") === sel2) sel2.innerHTML = phps.length ? phps.map(function(x) {
                  var v = (x.params && x.params.Version) || x.key;
                  return '<option value="' + esc(x.key) + '">PHP ' + esc(v) + (x.install_mode === "native" ? ' (原生)' : ' (容器)') + '</option>';
                }).join("") : '<option value="">无可用 PHP 运行时</option>';
              } catch (e) { if (sel2) sel2.innerHTML = '<option value="">获取 PHP 运行时失败</option>'; }
            })();
          } else {
            box.innerHTML = '<div class="help" style="margin-top:8px">转静态后将按站点根目录提供文件</div>';
          }
        };
        typeSel.onchange = renderTypeParams;
        renderTypeParams();
      }
      qs("#ws-base-save", body).onclick = async function() {
        var domains = qs("#ws-domains", body).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean).join(" ");
        if (!domains) { toast("域名不能为空", "error"); return; }
        // 类型转换:先转换(带目标参数与 Host),完成后整页刷新
        var nt = typeSel ? typeSel.value : s.type;
        if (nt !== s.type) {
          var phpTarget = document.getElementById("ws-type-php");
          if (nt === "php" && (!phpTarget || !phpTarget.value)) { toast("请等待 PHP 运行时加载并选择可用版本", "error"); return; }
          try {
            await api("/websites/" + s.id + "/type", { method: "POST", body: {
              type: nt,
              target: document.getElementById("ws-type-target") ? document.getElementById("ws-type-target").value.trim() : "",
              php_key: document.getElementById("ws-type-php") ? document.getElementById("ws-type-php").value : "",
              proxy_host: document.getElementById("ws-type-host") ? document.getElementById("ws-type-host").value.trim() : "",
            }});
            toast("已转换为 " + nt + " 类型");
            m.close();
            self.render(el);
          } catch (e) { toast(e.message, "error", 6000); }
          return;
        }
        try {
          const php = qs("#ws-php-key", body);
          const host = qs("#ws-proxy-host", body);
          await api("/websites/" + s.id, { method: "PUT", body: {
            domain: domains,
            proxy_to: s.type === "proxy" ? qs("#ws-proxy", body).value.trim() : (s.proxy_to || ""),
            proxy_host: host ? host.value.trim() : (s.proxy_host || ""),
            port: Number(qs("#ws-port", body).value) || 80,
            remark: qs("#ws-remark", body).value.trim(),
            php_key: s.type === "php" ? (php?.value || s.php_key || "php") : "",
          }});
          if (s.type === "proxy") {
            await api("/websites/" + s.id + "/upstreams", { method: "POST", body: { content: qs("#ws-upstreams", body) ? qs("#ws-upstreams", body).value : "" } });
          }
          toast("网站设置已保存并生效");
          m.close();
          self.render(el);
        } catch (e) { toast(e.message, "error", 5000); }
      };
    }
    function renderConf() {
      body.innerHTML = '<div class="help" style="margin-bottom:8px">站点 Nginx 配置,保存前自动校验语法,失败会还原并提示</div>' +
        '<textarea class="textarea mono" id="ws-conf" rows="20" readonly spellcheck="false" style="font-size:12px;line-height:1.55">加载中…</textarea>' +
        '<div style="margin-top:10px"><button class="btn btn-primary btn-sm" id="ws-conf-save" disabled>' + I("edit") + " 保存并重载</button></div>";
      const ta = qs("#ws-conf", body);
      const save = qs("#ws-conf-save", body);
      const url = "/websites/" + s.id + "/conf";
      let revision;
      api(url).then(function(d) {
        if (!body.contains(ta)) return;
        if (!d.revision) throw new Error("无法获取配置版本，请刷新页面");
        revision = d.revision;
        ta.value = d.content || "";
        ta.readOnly = false;
        const cm = cmUpgrade(ta, "nginx", { "Ctrl-S": () => save.click() });
        if (cm) {
          m.setVeto(function() {
            if (cm.isClean()) return false;
            confirmDlg("配置文件有<b>未保存的修改</b>,确定放弃并关闭吗?", { danger: true }).then(function(ok) {
              if (ok) { cm.markClean(); m.doClose(); }
            });
            return true;
          });
        }
        save.disabled = false;
      }).catch(function(e) {
        ta.value = "加载失败: " + e.message;
      });
      save.onclick = async function() {
        if (save.disabled || !revision) return;
        const content = ta.value;
        save.disabled = true;
        try {
          const result = await api(url, { method: "POST", body: { content, revision } });
          revision = result.revision;
          if (ta._cm && ta.value === content) ta._cm.markClean();
          toast("配置已保存并重载 Nginx");
        } catch (e) { toast(e.message, "error", 6000); }
        finally { save.disabled = false; }
      };
    }
    function renderAuth() {
      body.innerHTML = '<div class="form-item"><label class="radio-line"><input type="checkbox" id="ws-auth-on" ' + (s.auth_enabled ? "checked" : "") + "> 启用密码访问(浏览器标准弹窗认证)</label></div>" +
        '<div id="ws-auth-fields" style="' + (s.auth_enabled ? "" : "display:none") + '">' +
        '<div class="form-item"><label>用户名</label><input class="input" id="ws-auth-user" value="' + esc(s.auth_user || "") + '"></div>' +
        '<div class="form-item"><label>密码</label><input class="input" id="ws-auth-pass" type="password" placeholder="' + (s.auth_enabled ? "留空沿用已有密码" : "至少 4 位") + '"></div>' +
        '<div class="help">启用后访问站点需输入账号密码;关闭密码登录不影响面板</div></div>' +
        '<button class="btn btn-primary btn-sm" id="ws-auth-save">保 存</button>';
      qs("#ws-auth-on", body).onchange = function() { qs("#ws-auth-fields", body).style.display = this.checked ? "" : "none"; };
      qs("#ws-auth-save", body).onclick = async function() {
        try {
          await api("/websites/" + s.id + "/auth", { method: "POST", body: {
            enabled: qs("#ws-auth-on", body).checked,
            user: qs("#ws-auth-user", body).value.trim(),
            password: qs("#ws-auth-pass", body).value,
          }});
          toast("密码访问已更新");
        } catch (e) { toast(e.message, "error"); }
      };
    }
    render();
  },
  logsDialog() {
    var self = this;
    const m = modal({
      title: "站点日志(全部站点)", width: 860,
      body: `
        <div style="display:flex;align-items:center;gap:10px;margin-bottom:12px;flex-wrap:wrap">
          <div class="tabs" style="margin-bottom:0;flex:1">
            <div class="tab active" data-t="access">访问日志</div>
            <div class="tab" data-t="error">错误日志</div>
          </div>
          <button class="btn btn-sm btn-plain" data-act="autoclean">${I("clock")} 自动清理</button>
          <button class="btn btn-sm btn-danger-plain" data-act="clear">${I("trash")} 清空当前日志</button>
        </div>
        <div class="log-view" id="site-log-view" style="max-height:56vh">加载中...</div>`,
      footer: '<button class="btn btn-sm btn-plain" data-act="refresh">刷新</button><button class="btn btn-primary" data-act="close">关 闭</button>',
    });
    var logType = "access";
    var load = function () {
      fetch("/api/v1/websites/nginx-logs?type=" + logType + "&tail=300", { headers: { Authorization: "Bearer " + localStorage.getItem(TOKEN_KEY) } })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          qs("#site-log-view", m.el).textContent = d.code === 0 ? (d.data.content || "(空)") : d.message;
        });
    };
    load();
    qsa(".tab", m.el).forEach(function (t) {
      t.onclick = function () {
        qsa(".tab", m.el).forEach(function (x) { x.classList.remove("active"); });
        t.classList.add("active");
        logType = t.dataset.t;
        load();
      };
    });
    qs('[data-act="refresh"]', m.el).onclick = load;
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="clear"]', m.el).onclick = async function () {
      var name = logType === "access" ? "访问日志" : "错误日志";
      if (!(await confirmDlg("清空全部站点的<b>" + name + "</b>?<br><span style='font-size:12px;color:var(--text-3)'>日志文件将被清空(保留文件本身),站点继续写入口常;此操作不可恢复。</span>", { danger: true }))) return;
      var btn = this;
      btn.disabled = true;
      try {
        await api("/websites/nginx-logs/clear", { method: "POST", body: { type: logType } });
        toast("日志已清空");
        load();
      } catch (e) { toast(e.message, "error", 6000); }
      btn.disabled = false;
    };
    qs('[data-act="autoclean"]', m.el).onclick = function () {
      var cfg = modal({
        title: "站点日志自动清理", width: 460,
        body: '<div id="lgac-body">' + skeletonTable(2, 3) + "</div>",
        footer: '<button class="btn btn-plain" data-act="close">取 消</button><button class="btn btn-primary" data-act="save">保 存</button>',
      });
      qs('[data-act="close"]', cfg.el).onclick = cfg.close;
      (async function() {
        var d = {};
        try { d = await api("/websites/nginx-logs/autoclean"); } catch (e) { qs("#lgac-body", cfg.el).innerHTML = emptyState("warn", "加载失败", e.message); return; }
        qs("#lgac-body", cfg.el).innerHTML =
          '<div class="form-item"><label style="display:flex;align-items:center;gap:8px"><span class="switch' + (d.enabled ? " on" : "") + '" id="lgac-on"></span><span>启用每日自动清理</span></label>' +
          '<div class="help">每天自动检查一次:修改时间超过保留天数的站点日志文件将被清空(文件保留,站点继续写入口常)</div></div>' +
          '<div class="form-item"><label>日志保留天数</label><input class="input" id="lgac-days" type="number" value="' + (d.keep_days || 7) + '" style="max-width:140px"> <span class="help" style="margin:0">天(1-365)</span></div>' +
          (d.last_run ? '<div class="help">上次执行:' + esc(d.last_run) + "</div>" : "");
        var sw = qs("#lgac-on", cfg.el);
        sw.onclick = function() { sw.classList.toggle("on"); };
      })();
      qs('[data-act="save"]', cfg.el).onclick = async function() {
        var enabled = qs("#lgac-on", cfg.el).classList.contains("on");
        var days = parseInt(qs("#lgac-days", cfg.el).value, 10) || 7;
        var btn = this;
        btn.disabled = true;
        try {
          var d = await api("/websites/nginx-logs/autoclean", { method: "POST", body: { enabled: enabled, keep_days: days } });
          toast(enabled ? "自动清理已启用,本次已清理 " + (d.cleaned || 0) + " 个过期日志" : "自动清理已关闭");
          cfg.close();
        } catch (e) { toast(e.message, "error", 6000); btn.disabled = false; }
      };
    };
  },
  statsDialog(siteID = "") {
    WebsiteReport.open(siteID);
  },
  async phpCLIDialog() {
    const m = modal({
      title: "PHP CLI", width: 480,
      body: '<form id="site-php-cli-form"><div class="form-item"><label for="site-php-cli-version">系统命令行 PHP</label>' +
        '<select class="select" id="site-php-cli-version" disabled></select><p class="help" id="site-php-cli-status">正在读取…</p></div></form>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button>' +
        '<button class="btn btn-primary" type="submit" form="site-php-cli-form" disabled>保存</button>',
    });
    const form = qs("#site-php-cli-form", m.el);
    const select = qs("#site-php-cli-version", m.el);
    const status = qs("#site-php-cli-status", m.el);
    const save = qs('[type="submit"]', m.el);
    qs('[data-act="close"]', m.el).onclick = m.doClose;
    try {
      const data = await api("/websites/php-cli");
      select.add(new Option("系统原有 PHP", ""));
      for (const item of data.versions || []) select.add(new Option("PHP " + item.version, item.minor));
      select.value = data.selected || "";
      select.disabled = !data.available;
      save.disabled = !data.available || (!data.versions.length && !data.selected);
      status.textContent = !data.available ? "需要 Linux root 权限。" :
        (save.disabled ? "请先在应用商店安装原生 PHP。" : "更新 /usr/bin/php，供 SSH 和计划任务中的 php 命令使用。");
    } catch (e) {
      status.textContent = e.message;
    }
    form.onsubmit = async function(event) {
      event.preventDefault();
      if (save.disabled) return;
      save.disabled = true;
      try {
        await api("/websites/php-cli", { method: "POST", body: { minor: select.value } });
        toast(select.value ? "PHP CLI 已切换" : "已恢复系统原有 PHP 入口");
        m.doClose();
      } catch (e) {
        toast(e.message, "error", 8000);
        save.disabled = false;
      }
    };
  },
  /* 网站全局设置:防恶意解析 / 全站 Gzip / Nginx 管理入口 */
  async globalDialog(el) {
    let ap = false, gz = false;
    try {
      const results = await Promise.all([api("/websites/anti-parsing"), api("/websites/gzip")]);
      ap = !!results[0].enabled; gz = !!results[1].enabled;
    } catch (e) {}
    const m = modal({
      title: "网站全局设置", width: 620,
      body: `
        <div class="settings-section"><div class="settings-section-title">防恶意解析</div>
          <div class="form-item"><label style="display:flex;gap:10px;align-items:center"><span class="switch" id="gp-anti"></span><span>拦截未绑定的域名与裸 IP 访问</span></label>
          <div class="help">开启后,别人把垃圾域名解析到本机 IP 或直接用 IP 访问时,连接将被直接断开(不返回任何内容),防止蹭流量/蹭证书;面板入口不受影响</div></div></div>
        <div class="settings-section"><div class="settings-section-title">Gzip 压缩</div>
          <div class="form-item"><label style="display:flex;gap:10px;align-items:center"><span class="switch" id="gp-gzip"></span><span>全站文本资源压缩传输</span></label>
          <div class="help">HTML/CSS/JS/JSON/SVG/字体等启用 gzip,传输体积平均减少 60% 以上,回访加载更快;图片视频等已压缩格式不重复处理</div></div></div>
        <div class="settings-section"><div class="settings-section-title">Nginx 管理</div>
          <div class="form-item" style="margin-bottom:0"><a class="btn btn-sm btn-plain" href="#/apps" id="gp-nginx-link">${I("tool")} Nginx 主配置 / 负载状态 / 错误日志(在 应用商店→已安装 中管理)</a></div></div>`,
      footer: '<button class="btn btn-plain" data-act="close">关 闭</button>',
    });
    qs("#gp-anti", m.el).classList.toggle("on", ap);
    qs("#gp-gzip", m.el).classList.toggle("on", gz);
    qs("#gp-anti", m.el).onclick = async function() {
      const on = !this.classList.contains("on");
      try {
        await api("/websites/anti-parsing", { method: "POST", body: { enabled: on } });
        this.classList.toggle("on", on);
        toast(on ? "防恶意解析已开启" : "防恶意解析已关闭");
      } catch (e) { toast(e.message, "error"); }
    };
    qs("#gp-gzip", m.el).onclick = async function() {
      const on = !this.classList.contains("on");
      try {
        await api("/websites/gzip", { method: "POST", body: { enabled: on } });
        this.classList.toggle("on", on);
        toast(on ? "Gzip 压缩已开启" : "Gzip 压缩已关闭");
      } catch (e) { toast(e.message, "error"); }
    };
    const nl = qs("#gp-nginx-link", m.el);
    if (nl) nl.onclick = function(e) { e.preventDefault(); m.close(); location.hash = "#/apps"; };
    qs('[data-act="close"]', m.el).onclick = m.close;
  },
  /* HTTPS 证书绑定弹窗:免费证书 / 自有证书 / 自签 三区分离,新手按需选择 */
  async sslDialog(site, el) {
    let certs = [];
    let acmeCfg = { email: "", staging: false, registered: false };
    try {
      const results = await Promise.all([api("/ssl/certs"), api("/ssl/acme/config").catch(() => null)]);
      certs = results[0] || [];
      if (results[1]) acmeCfg = results[1];
    } catch (e) {}
    const mainDomain = site.domain.split(" ")[0];
    const m = modal({
      title: "HTTPS 设置 · " + mainDomain, width: 660,
      body: `
        <div class="ssl-head-card">
          <span class="ssl-head-ico" style="--ic1:${site.ssl_cert_id ? "#22c55e" : "#94a3b8"}">${I("key")}</span>
          <div class="ssl-head-txt"><b>${site.ssl_cert_id ? "HTTPS 已启用" : "HTTPS 未启用"}</b>
          <span>${esc(mainDomain)} · ${site.ssl_cert_id ? "更换证书或调整下方选项后保存" : "选择下方任一方式开启 HTTPS"}</span></div>
        </div>
        <div id="ssl-renew-status" aria-live="polite"></div>
        <div class="wz-types" style="margin:14px 0 4px">
          <div class="wz-type-card ssl-tab active" data-ssl-tab="acme"><span class="wt-ico" style="--ic1:#22c55e">${I("bolt")}</span><b>免费证书</b><div>Let's Encrypt 自动续期<span class="help" style="margin:0">推荐</span></div></div>
          <div class="wz-type-card ssl-tab" data-ssl-tab="upload"><span class="wt-ico" style="--ic1:#8b5cf6">${I("upload")}</span><b>自有证书</b><div>商业证书上传<span class="help" style="margin:0">PEM 格式</span></div></div>
          <div class="wz-type-card ssl-tab" data-ssl-tab="selfsign"><span class="wt-ico" style="--ic1:#f59e0b">${I("key")}</span><b>自签证书</b><div>本地测试用<span class="help" style="margin:0">浏览器会提示不安全</span></div></div>
        </div>

        <div id="ssl-tab-acme">
        <div class="wz-sec"><span class="ws-n">1</span>申请免费证书(Let's Encrypt / ZeroSSL / Google)</div>
        <div class="settings-hint" style="margin:0 0 10px">自动申请、自动续期;Let's Encrypt 适合绝大多数网站;ZeroSSL 填申请邮箱即可自动注册(自动获取 EAB);Google Trust Services 需在其控制台手动获取 EAB 凭据</div>
        ${/^\d{1,3}(\.\d{1,3}){3}$/.test(mainDomain) ? '<div class="help" style="margin:-4px 0 10px;color:var(--warn,#f59e0b)">当前站点绑定的是 IP 地址:将自动申请 Let\'s Encrypt IP 证书(shortlived 档案,有效期约 6 天,到期前 3 天自动续期;需该 IP 的 80 端口对外开放)</div>' : ""}
        <div class="form-item"><label>证书服务商(CA)</label>
          <select class="select" id="acme-provider" style="max-width:320px"></select>
          <div class="help" id="acme-provider-hint"></div></div>
        <div class="form-item"><label>申请邮箱</label>
          <input class="input" id="acme-email" value="${esc(acmeCfg.email || "")}" placeholder="用于到期提醒,如 me@example.com"></div>
        <div class="form-item"><label>申请域名(站点绑定的域名,勾选要签入证书的)</label>
          <div id="acme-domain-list" style="display:flex;flex-direction:column;gap:2px"></div>
          <label class="radio-line" style="margin-top:6px"><input type="checkbox" id="acme-wildcard"> 自动组合泛域名(*.主域:一张证书覆盖主域和所有子域名,只需一条 CNAME/TXT;HTTP 验证下勾选会自动切换到 DNS API)</label>
          <div class="help" id="acme-domain-plan"></div></div>
        <details class="hc-item" style="margin:10px 0"><summary>高级选项(验证方式 / DNS API / 测试环境)</summary>
          <div class="hc-a">
          <div class="form-item"><label>验证方式</label>
            <select class="select" id="acme-method" style="max-width:320px">
              <option value="http">HTTP 文件验证(推荐,需域名解析到本服务器且 80 端口可达)</option>
              <option value="dnsapi">DNS API 自动验证(支持通配符,TXT 记录自动添加,推荐批量/通配符场景)</option>
              <option value="dns">DNS 手动验证(支持通配符/无法开放 80 端口的场景,签发时需手动添加 TXT 记录)</option>
            </select></div>
          <div id="acme-dnsapi-row" style="display:none">
            <div class="form-item"><label>DNS 服务商</label>
              <select class="select" id="acme-dnsapi-provider" style="max-width:320px"></select>
              <div class="help">凭据保存后面板自动添加/清理 TXT 记录,并支持通配符证书;API 凭据在服务商控制台创建(如阿里云 AccessKey、Cloudflare API Token)</div></div>
            <div id="acme-dnsapi-fields"></div>
            <div class="form-item"><label>DNS 别名记录(域名 DNS 不在该服务商时填写)</label>
              <input class="input mono" id="acme-dnsapi-alias" placeholder="如 acme.677778.xyz(CNAME 指向的自定义记录名,原样使用)" style="max-width:320px">
              <div class="help">两种用法:①域名的 DNS 已托管在该服务商 → 留空;②域名 DNS 在别处(如注册商自带解析)→ 先在主域 DNS 加 CNAME(_acme-challenge.主域名 → 你自定义的别名记录,每个域名一条,可指向不同记录),TXT 将写到 CNAME 指向的记录名(取填写的值原样使用,不自动加 _acme-challenge 前缀)</div></div></div>
          <div id="acme-alias-row" style="display:none">
            <div class="form-item"><label>DNS 别名记录(可选)</label>
              <input class="input" id="acme-alias" placeholder="可留空;面板自动跟随主域 CNAME" style="max-width:320px">
              <div class="help">可选:把主域挑战名(_acme-challenge.主域名)CNAME 到你控制的自定义记录,TXT 记录统一维护在该记录下;面板会自动跟随 CNAME 并提示 TXT 应加在哪条记录上</div></div>
          </div>
          <div id="acme-eab-row" style="display:none">
            <div class="form-item"><label>EAB KeyID</label><input class="input" id="acme-eab-kid" value="${esc(acmeCfg.eab_key_id || "")}" placeholder="在 CA 官网获取" style="max-width:320px"></div>
            <div class="form-item"><label>EAB HMAC</label><input class="input" id="acme-eab-hmac" value="${esc(acmeCfg.eab_hmac || "")}" placeholder="在 CA 官网获取" style="max-width:320px"></div>
          </div>
          <label class="radio-line"><input type="checkbox" id="acme-staging" ${acmeCfg.staging ? "checked" : ""}> 使用测试环境(staging,不限频但浏览器不信任,验证流程用)</label>
          </div></details>
        <div style="margin-top:12px"><button class="btn btn-primary" id="ssl-acme-issue">${I("bolt")} 申请证书并启用 HTTPS</button></div></div>

        <div id="ssl-tab-upload" style="display:none">
        <div class="wz-sec"><span class="ws-n">1</span>上传自有证书(商业证书)</div>
        <div class="settings-hint" style="margin:0 0 10px">已购买的商业证书(如阿里云/腾讯云/StormBytes 签发):下载 PEM 格式后,选择文件或直接粘贴内容</div>
        <div style="margin-bottom:8px"><button class="btn btn-sm btn-plain" id="ssl-pick-file">${I("upload")} 选择证书文件</button>
          <span class="help" style="margin:0 0 0 8px">支持 .pem / .crt / .key / .txt,自动区分证书与私钥</span></div>
        <textarea class="textarea" id="ssl-cert-pem" rows="3" placeholder="证书内容(BEGIN CERTIFICATE ...)"></textarea>
        <textarea class="textarea" id="ssl-key-pem" rows="3" placeholder="私钥内容(BEGIN PRIVATE KEY ...)" style="margin-top:6px"></textarea>
        <div style="margin-top:10px"><button class="btn btn-primary" id="ssl-upload">${I("bolt")} 保存并启用 HTTPS</button></div></div>

        <div id="ssl-tab-selfsign" style="display:none">
        <div class="wz-sec"><span class="ws-n">1</span>生成自签证书(测试用)</div>
        <div class="settings-hint" style="margin:0 0 10px">一键生成本地测试证书(10 年),浏览器会提示不安全,生产环境请用前两种方式</div>
        <button class="btn btn-primary" id="ssl-selfsign">${I("key")} 生成自签证书(10年)并启用</button></div>

        <div class="wz-sec"><span class="ws-n">2</span>HTTPS 选项与证书库</div>
        <div class="form-item"><label class="radio-line"><input type="checkbox" id="ssl-redirect" ${site.ssl_redirect ? "checked" : ""}> HTTP 强制跳转 HTTPS(仅监听 80 端口时生效)</label></div>
        <div class="form-item"><label class="radio-line"><input type="checkbox" id="ssl-http2" ${site.http2 ? "checked" : ""}> HTTP/2(多路复用,页面加载更快)</label></div>
        <div class="form-item"><label class="radio-line"><input type="checkbox" id="ssl-hsts" ${site.hsts ? "checked" : ""}> HSTS(强制浏览器一年内只用 HTTPS 访问本站,开启后短期难以回退)</label></div>
        <div class="form-item"><label>当前使用的证书</label>
          <select class="select" id="ssl-cert"><option value="">不启用 HTTPS</option>
            ${certs.map((c) => '<option value="' + esc(c.id) + '"' + (c.id === site.ssl_cert_id ? " selected" : "") + ">" + esc(c.name) + (c.expire ? "(到期 " + esc(c.expire) + (c.acme ? " · LE" : "") + (c.profile === "shortlived" ? " · 短期" : "") + ")" : "") + "</option>").join("")}
          </select>
          <div style="margin-top:6px"><button class="btn btn-xs btn-danger-plain" id="ssl-cert-del">删除选中的证书</button>
          <span class="help" style="margin:0 0 0 8px">在上方列表选中要删除的证书再点删除;文件一并移除,不可恢复</span></div>
          <div class="help" id="ssl-cert-count">已有 ${certs.length} 张证书;LE 证书剩余不足 30 天自动续期(IP 短期证书不足 3 天自动续期)</div></div>`,
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">保 存</button>',
    });
    const renewal = qs("#ssl-renew-status", m.el);
    const renderRenewal = bound => {
      if (!bound) { renewal.innerHTML = ""; return; }
      const providers = {letsencrypt:"Let's Encrypt", letsencrypt_test:"Let's Encrypt 测试", zerossl:"ZeroSSL", google:"Google Trust Services", buypass:"BuyPass Go SSL"};
      const method = {http:"HTTP 文件", dns:"DNS 手动", dnsapi:"DNS API"}[bound.v_method || "http"];
      renewal.innerHTML = '<div class="settings-section" style="margin-top:12px"><div class="settings-section-title">当前证书</div>' +
        '<p>' + esc(providers[bound.provider] || bound.name) + (bound.acme ? ' · ' + esc(method || bound.v_method) : '') +
        (bound.expire ? ' · 有效期至 ' + esc(bound.expire) : '') + '</p>' +
        (bound.last_renewal_at ? '<p class="help">上次续期 ' + esc(bound.last_renewal_at) + ' · ' + (bound.last_renewal_status === "success" ? '成功' : '失败') + '</p>' : '') +
        (bound.last_renewal_error ? '<p class="help" style="color:var(--danger)">' + esc(bound.last_renewal_error) + '</p>' : '') +
        (bound.acme ? '<button type="button" class="btn btn-sm btn-plain" id="ssl-renew-now">立即续期</button>' : '') + '</div>';
      const button = qs("#ssl-renew-now", renewal);
      if (button) button.onclick = async () => {
        button.disabled = true;
        try {
          const job = await api("/ssl/acme/renew", {method:"POST", body:{cert_id:bound.id}});
          taskModal(job.task_id, async () => {
            try {
              const updated = (await api("/ssl/certs") || []).find(cert => cert.id === bound.id);
              if (renewal.isConnected) renderRenewal(updated);
            } catch (e) { if (renewal.isConnected) toast(e.message, "error"); }
            finally { button.disabled = false; }
          });
        } catch (e) { toast(e.message, "error"); button.disabled = false; }
      };
    };
    renderRenewal(certs.find(cert => cert.id === site.ssl_cert_id));
    // 三种证书方式 tab 切换(免费/自有/自签)
    qsa(".ssl-tab", m.el).forEach(function(c) {
      c.onclick = function() {
        qsa(".ssl-tab", m.el).forEach(function(x) { x.classList.toggle("active", x === c); });
        ["acme", "upload", "selfsign"].forEach(function(t) {
          var d = qs("#ssl-tab-" + t, m.el);
          if (d) d.style.display = c.getAttribute("data-ssl-tab") === t ? "" : "none";
        });
      };
    });
    if (site.ssl_cert_id) {
      const dl = document.createElement("button");
      dl.className = "btn btn-plain";
      dl.style.marginRight = "auto";
      dl.innerHTML = I("download") + " 下载证书";
      dl.onclick = () => window.open("/api/v1/ssl/certs/" + site.ssl_cert_id + "/download?token=" + encodeURIComponent(localStorage.getItem(TOKEN_KEY)), "_blank");
      const foot = m.el.querySelector(".modal-footer");
      foot.insertBefore(dl, foot.firstChild);
    }
    qs('[data-act="no"]', m.el).onclick = m.close;
    const persist = async (certId, redirect) => {
      try {
        await api("/websites/" + site.id + "/ssl", { method: "POST", body: { cert_id: certId, redirect } });
        try {
          await api("/websites/" + site.id + "/extras", { method: "POST", body: {
            http2: qs("#ssl-http2", m.el).checked,
            hsts: qs("#ssl-hsts", m.el).checked,
            index_files: site.index_files || "",
          }});
        } catch (e2) { toast(e2.message, "error", 6000); }
        toast("HTTPS 设置已保存并生效");
        m.close();
        this.render(el);
      } catch (e) { toast(e.message, "error", 5000); }
    };
    // ⓪ 删除选中的证书(本站在用则先解绑)
    qs("#ssl-cert-del", m.el).onclick = async () => {
      const cid = qs("#ssl-cert", m.el).value;
      if (!cid) { toast("请先在上方列表选中要删除的证书", "error"); return; }
      const meta = (certs.find((c) => c.id === cid)) || {};
      const isBound = site.ssl_cert_id === cid;
      if (!(await confirmDlg("确定删除证书 <b>" + esc(meta.name || cid) + "</b> 吗?" +
        (isBound ? "<br>该证书正被本站使用,将同时解除 HTTPS 绑定" : "") +
        "<br><span style=\"font-size:12px;color:var(--danger)\">证书文件将一并删除,不可恢复</span>", { danger: true }))) return;
      try {
        if (isBound) await api("/websites/" + site.id + "/ssl", { method: "POST", body: { cert_id: "", redirect: false } });
        await api("/ssl/certs/" + cid, { method: "DELETE" });
        toast("证书已删除");
        m.close();
        this.sslDialog(site, el);
      } catch (e) { toast(e.message, "error", 6000); }
    };
    // ① CA 下拉与联动
    var providerMeta = {};
    (async function() {
      try {
        var list = await api("/ssl/acme/providers");
        var sel = qs("#acme-provider", m.el);
        sel.innerHTML = list.map(function(p2) {
          var k = p2.key || p2.name; // value 必须是小写键;旧版后端无 key 字段时回退 name
          providerMeta[k] = p2;
          return '<option value="' + esc(k) + '"' + ((acmeCfg.provider || "letsencrypt") === k ? " selected" : "") + ">" + esc(p2.name) + (p2.staging ? "(测试)" : "") + "</option>";
        }).join("");
        var sync = function() {
          var key = sel.value;
          var meta = providerMeta[key] || {};
          qs("#acme-provider-hint", m.el).textContent = meta.hint || (meta.need_eab ? "该服务商需要在官网获取 EAB 凭据后填写到下方" : "无需额外凭据,填邮箱即可申请");
          qs("#acme-eab-row", m.el).style.display = meta.need_eab ? "" : "none";
        };
        sel.onchange = sync;
        sync();
      } catch (e) { /* 下拉失败时保底 letsencrypt */ }
    })();
    var methodSel = qs("#acme-method", m.el);
    var dnsapiLoaded = false;
    // 申请域名勾选 + 泛域名组合预览(与后端 expandWildcardDomains 同规则)
    var planDomains = function(domains, wildcard) {
      var out = [], seen = {};
      var put = function(x) { if (x && !seen[x]) { seen[x] = 1; out.push(x); } };
      if (!wildcard) { domains.forEach(put); return out; }
      var bare = domains.map(function(d) { return d.replace(/^\*\./, ""); });
      bare.forEach(function(d) {
        var isSub = bare.some(function(o) { return o && o !== d && d.length > o.length + 1 && d.slice(-(o.length + 1)) === "." + o; });
        put(d);
        if (!isSub) put("*." + d);
      });
      var wildBases = out.filter(function(x) { return x.indexOf("*.") === 0; }).map(function(x) { return x.slice(2); });
      return out.filter(function(x) {
        if (x.indexOf("*.") === 0) return true;
        return !wildBases.some(function(b) { return x.length > b.length + 1 && x.slice(-(b.length + 1)) === "." + b; });
      });
    };
    var siteDomains = (site.domain || "").split(/\s+/).filter(Boolean);
    var domainListEl = qs("#acme-domain-list", m.el);
    domainListEl.innerHTML = siteDomains.map(function(d) {
      return '<label class="radio-line" style="margin:0"><input type="checkbox" class="acme-dom" value="' + esc(d) + '" checked> <span class="mono">' + esc(d) + "</span></label>";
    }).join("") || '<div class="help">站点没有绑定域名</div>';
    // 行可见性统一切换(程序赋值不会触发 onchange,必须显式调用)
    var applyMethodUI = function(v) {
      qs("#acme-alias-row", m.el).style.display = v === "dns" ? "" : "none";
      qs("#acme-dnsapi-row", m.el).style.display = v === "dnsapi" ? "" : "none";
      if (v === "dnsapi") loadDNSAPIPanel();
    };
    var syncDomainPlan = function() {
      var wc = qs("#acme-wildcard", m.el);
      // 泛域名仅 DNS/DNS API 验证可签:HTTP 模式下勾选时自动切换验证方式
      // (不禁用复选框——禁用会让用户以为功能不可用)
      if (wc.checked && methodSel.value === "http") {
        methodSel.value = "dnsapi";
        toast("泛域名仅 DNS/DNS API 验证支持,已自动切换验证方式", "info", 4000);
      }
      applyMethodUI(methodSel.value);
      var checked = qsa(".acme-dom:checked", m.el).map(function(x) { return x.value; });
      var plan = planDomains(checked, wc.checked);
      qs("#acme-domain-plan", m.el).textContent = plan.length ? "实际申请: " + plan.join(" ") : "";
    };
    qsa(".acme-dom", m.el).forEach(function(x) { x.onchange = syncDomainPlan; });
    qs("#acme-wildcard", m.el).onchange = syncDomainPlan;
    methodSel.onchange = function() {
      applyMethodUI(this.value);
      syncDomainPlan();
    };
    syncDomainPlan();
    // DNS API 服务商列表与凭据表单(懒加载一次)
    var dnsapiMeta = {};
    var renderDNSAPIFields = function(key, creds) {
      var box = qs("#acme-dnsapi-fields", m.el);
      if (!box) return;
      var def = dnsapiMeta[key];
      if (!def) { box.innerHTML = ""; return; }
      box.innerHTML = def.fields.map(function(f) {
        var v = creds && creds[f.key] ? esc(creds[f.key]) : "";
        return '<div class="form-item"><label>' + esc(f.name) + (f.required ? ' <span style="color:var(--danger)">*</span>' : "") + '</label>' +
          '<input class="input mono" data-cred="' + esc(f.key) + '" value="' + v + '"' + (f.secret ? ' type="password"' : "") + ' style="max-width:320px"></div>';
      }).join("");
    };
    var loadDNSAPIPanel = function() {
      if (dnsapiLoaded) return;
      dnsapiLoaded = true;
      api("/ssl/dnsapi").then(function(d) {
        var sel = qs("#acme-dnsapi-provider", m.el);
        (d.providers || []).forEach(function(p2) { dnsapiMeta[p2.key] = p2; });
        sel.innerHTML = (d.providers || []).map(function(p2) {
          return '<option value="' + esc(p2.key) + '">' + esc(p2.name) + "</option>";
        }).join("");
        if (d.provider) sel.value = d.provider;
        var sync2 = function() { renderDNSAPIFields(sel.value, d.provider === sel.value ? d.creds : null); };
        sel.onchange = sync2;
        sync2();
      }).catch(function(e) {
        var box = qs("#acme-dnsapi-fields", m.el);
        if (box) box.innerHTML = '<div class="help">服务商列表加载失败: ' + esc(e.message) + "</div>";
      });
    };
    // ② 一键申请
    qs("#ssl-acme-issue", m.el).onclick = async () => {
      const email = qs("#acme-email", m.el).value.trim();
      const provider = qs("#acme-provider", m.el).value;
      const staging = qs("#acme-staging", m.el).checked || (providerMeta[provider] || {}).staging || false;
      const method = methodSel.value;
      const alias = qs("#acme-alias", m.el).value.trim();
      const dnsAlias = qs("#acme-dnsapi-alias", m.el).value.trim();
      const certDomains = qsa(".acme-dom:checked", m.el).map((x) => x.value);
      if (!certDomains.length) { toast("请至少勾选一个要申请的域名", "error"); return; }
      const wildcard = qs("#acme-wildcard", m.el).checked;
      if (wildcard && method === "http") { toast("泛域名仅 DNS/DNS API 验证支持,请切换验证方式", "error"); return; }
      if (!email) { toast("请填写申请邮箱", "error"); return; }
      const body = { email, staging, provider, eab_key_id: qs("#acme-eab-kid", m.el).value.trim(), eab_hmac: qs("#acme-eab-hmac", m.el).value.trim() };
      try { await api("/ssl/acme/config", { method: "POST", body }); }
      catch (e) { toast(e.message, "error", 6000); return; }
      if (method === "dnsapi") {
        // DNS API:先保存凭据,再发起自动验证
        const dp = qs("#acme-dnsapi-provider", m.el).value;
        const creds = {};
        qsa("#acme-dnsapi-fields [data-cred]", m.el).forEach(function(inp) { creds[inp.getAttribute("data-cred")] = inp.value.trim(); });
        try { await api("/ssl/dnsapi", { method: "POST", body: { provider: dp, creds: creds } }); }
        catch (e) { toast(e.message, "error", 6000); return; }
      }
      toast(method === "dns" ? "正在创建订单,请在任务日志中查看需要添加的 TXT 记录..." : "正在发起申请...", "info", 6000);
      try {
        const d = await api("/ssl/acme/issue", { method: "POST", body: { site_id: site.id, staging, provider, method, alias, dns_alias: dnsAlias, dns_api: method === "dnsapi", domains: certDomains, wildcard } });
        m.close();
        taskModal(d.task_id, (status) => {
          if (status === "success") {
            toast("证书申请成功,已启用 HTTPS");
            setTimeout(() => window.location.reload(), 800);
          }
        });
      } catch (e) { toast(e.message, "error", 6000); }
    };
    // ② 自有证书:本地文件选择(自动识别证书/私钥并填充)
    qs("#ssl-pick-file", m.el).onclick = () => {
      const inp = document.createElement("input");
      inp.type = "file"; inp.multiple = true;
      inp.accept = ".pem,.crt,.cer,.key,.txt";
      inp.onchange = () => {
        let pending = inp.files.length;
        [...inp.files].forEach((f) => {
          const reader = new FileReader();
          reader.onload = () => {
            const txt = String(reader.result || "").trim();
            if (/PRIVATE KEY/.test(txt)) {
              qs("#ssl-key-pem", m.el).value = txt;
              toast(f.name + " 已识别为私钥", "success");
            } else if (/BEGIN CERTIFICATE/.test(txt)) {
              qs("#ssl-cert-pem", m.el).value = txt;
              toast(f.name + " 已识别为证书", "success");
            } else {
              toast(f.name + ": 无法识别(需 PEM 格式的证书或私钥)", "error", 6000);
            }
            if (--pending === 0) inp.remove();
          };
          reader.readAsText(f);
        });
      };
      document.body.appendChild(inp);
      inp.click();
      setTimeout(function() { if (inp.parentNode) inp.remove(); }, 60000);
    };
    // ② 保存自有证书
    qs("#ssl-upload", m.el).onclick = async () => {
      const cert = qs("#ssl-cert-pem", m.el).value.trim(), key = qs("#ssl-key-pem", m.el).value.trim();
      if (!cert || !key) { toast("请填写(或选择)证书与私钥内容", "error"); return; }
      b_dis: {
        const btn = qs("#ssl-upload", m.el);
        btn.disabled = true;
        try {
          const info = await api("/ssl/upload", { method: "POST", body: { name: mainDomain, cert, key } });
          toast("证书上传成功");
          await persist(info.id, qs("#ssl-redirect", m.el).checked);
        } catch (e) {
          toast(e.message, "error");
          btn.disabled = false;
        }
      }
    };
    // ③ 自签
    qs("#ssl-selfsign", m.el).onclick = async () => {
      try {
        const info = await api("/ssl/selfsign", { method: "POST", body: { domain: mainDomain, days: 3650 } });
        toast("自签证书已生成");
        await persist(info.id, qs("#ssl-redirect", m.el).checked);
      } catch (e) { toast(e.message, "error"); }
    };
    qs('[data-act="yes"]', m.el).onclick = () => persist(qs("#ssl-cert", m.el).value, qs("#ssl-redirect", m.el).checked);
  },
  editDialog(s, el) {
    const m = modal({
      title: "编辑站点 · " + s.alias, width: 520,
      body: `
        <div class="form-item"><label>域名</label><input class="input" value="${esc(s.domain)}" disabled>
          <div class="help">域名创建后不可修改;如需变更请新建站点</div></div>
        ${s.type === "proxy" ? '<div class="form-item required"><label>代理目标</label><input class="input" id="w-edit-proxy" value="' + esc(s.proxy_to || "") + '" placeholder="如: http://127.0.0.1:8080"></div>' : ""}
        <div class="form-item"><label>监听端口</label><input class="input" id="w-edit-port" type="number" value="${s.port || 80}"></div>
        <div class="form-item"><label>备注</label><input class="input" id="w-edit-remark" value="${esc(s.remark || "")}" placeholder="站点用途说明"></div>
        <div class="settings-section-title">密码访问(HTTP Basic Auth)</div>
        <div class="form-item"><label class="radio-line"><input type="checkbox" id="w-auth-on" ${s.auth_enabled ? "checked" : ""}> 启用后访问站点需输入账号密码</label></div>
        <div id="w-auth-fields" style="${s.auth_enabled ? "" : "display:none"}">
          <div class="form-item"><label>用户名</label><input class="input" id="w-auth-user" value="${esc(s.auth_user || "")}" placeholder="如 admin"></div>
          <div class="form-item"><label>密码</label><input class="input" id="w-auth-pass" type="password" placeholder="${s.auth_enabled ? "留空则沿用已有密码" : "至少 4 位"}"></div>
        </div>`,
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">保 存</button>',
    });
    qs("#w-auth-on", m.el).onchange = function() { qs("#w-auth-fields", m.el).style.display = this.checked ? "" : "none"; };
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="yes"]', m.el).onclick = async () => {
      try {
        await api("/websites/" + s.id, { method: "PUT", body: {
          proxy_to: s.type === "proxy" ? qs("#w-edit-proxy", m.el).value.trim() : (s.proxy_to || ""),
          port: Number(qs("#w-edit-port", m.el).value) || 80,
          remark: qs("#w-edit-remark", m.el).value.trim(),
        }});
        // 密码访问单独保存
        const authOn = qs("#w-auth-on", m.el).checked;
        if (authOn !== !!s.auth_enabled || (authOn && qs("#w-auth-pass", m.el).value)) {
          await api("/websites/" + s.id + "/auth", { method: "POST", body: {
            enabled: authOn,
            user: qs("#w-auth-user", m.el).value.trim(),
            password: qs("#w-auth-pass", m.el).value,
          }});
        }
        toast("站点已更新");
        m.close();
        this.render(el);
      } catch (e) { toast(e.message, "error"); }
    };
  },
};

/* ================= 应用商店 ================= */
PAGES.apps = {
  isNativeFTP(instance) {
    return !!instance && instance.key === "pure-ftpd-native" && instance.install_mode === "native";
  },
  isNativeRedis(instance) {
    return !!instance && instance.key === "redis-native" && instance.install_mode === "native";
  },
  isNativePG(instance) {
    return !!instance && instance.key === "postgresql-native" && instance.install_mode === "native";
  },
  isNativePMA(instance) {
    return !!instance && instance.key === "phpmyadmin-native" && instance.install_mode === "native";
  },
  isNativeMySQL(instance) {
    return !!instance && instance.install_mode === "native" && (instance.key === "mysql" || instance.key === "mysql-native");
  },
  isNewerVersion(latest, current) {
    var valid = /^\d+\.\d+(?:\.\d+){0,2}$/;
    if (!valid.test(latest) || !valid.test(current)) return false;
    var left = latest.split(".").map(Number), right = current.split(".").map(Number);
    for (var i = 0; i < Math.max(left.length, right.length); i++) {
      var diff = (left[i] || 0) - (right[i] || 0);
      if (diff !== 0) return diff > 0;
    }
    return false;
  },
  title: "应用商店",
  tab: "store",
  keyword: "",
  category: "",
  async render(el) {
    el.innerHTML = '<div class="app-grid">' + Array(8).fill(0).map(function(){
      return '<div class="card" style="margin:0;height:150px"><div class="sk" style="height:44px;width:44px;border-radius:12px;margin-bottom:12px"></div><div class="sk" style="height:14px;width:55%;margin-bottom:10px"></div><div class="sk" style="height:12px;width:90%"></div><div class="sk" style="height:12px;width:70%"></div></div>';
    }).join("") + "</div>";
    var self = this;
    // 深链支持:#/apps?tab=installed 直达已安装列表(数据库页空态"前往重建"入口)
    var q = (location.hash || "").split("?")[1] || "";
    if (q.indexOf("tab=installed") >= 0) this.tab = "installed";
    else if (q.indexOf("tab=store") >= 0) this.tab = "store";
    var templates = [], instances = [];
    try {
      var results = await Promise.all([api("/apps/templates"), api("/apps/instances")]);
      templates = results[0] || []; instances = results[1] || [];
    } catch (e) { el.innerHTML = emptyState("warn", "加载失败", e.message); return; }

    // 顶部 Tab + 动作组(左导航右按钮,一条基线)
    var tabsHtml = '<div class="tab ' + (this.tab === "store" ? "active" : "") + '" data-tab="store">应用商店 (' + templates.length + ')</div>';
    tabsHtml += '<div class="tab ' + (this.tab === "installed" ? "active" : "") + '" data-tab="installed">已安装 (' + instances.length + ')</div>';
    var actionsHtml = "";
    if (this.tab === "installed") actionsHtml += '<button class="btn btn-sm btn-plain" id="apps-check-upd">' + I("refresh") + ' 检查更新</button>';
    actionsHtml += '<button class="btn btn-sm btn-primary" id="apps-custom-add">' + I("plus") + ' 自定义应用</button>';
    var html = '<div class="page-head"><div class="tabs">' + tabsHtml + '</div><div class="tabs-actions">' + actionsHtml + "</div></div><div id=\"apps-body\"></div>";
    el.innerHTML = html;

    var body = document.getElementById("apps-body");
    var self = this;
    qs("#apps-custom-add", el).onclick = function() { addCustomDialog(); };

    // 分类/搜索状态
    self.storeCat = self.storeCat || "全部";
    self.storeKw = self.storeKw || "";

    function drawStore() {
      var cats = ["全部"];
      templates.forEach(function(t) { if (cats.indexOf(t.category) < 0) cats.push(t.category); });
      var kw = self.storeKw.trim().toLowerCase();
      var shown = templates.filter(function(t) {
        if (self.storeCat !== "全部" && t.category !== self.storeCat) return false;
        if (kw && (t.name + " " + t.desc + " " + t.key).toLowerCase().indexOf(kw) < 0) return false;
        return true;
      });
      var html = '<div class="store-toolbar">' +
        '<div class="chips">' + cats.map(function(c) {
          return '<span class="tag ' + (self.storeCat === c ? "tag-primary" : "tag-info") + '" data-cat="' + esc(c) + '">' + esc(c) + "</span>";
        }).join("") + "</div>" +
        '<input class="input" id="store-kw" placeholder="搜索应用名称 / 描述..." value="' + esc(self.storeKw) + '"></div>';
      html += '<div class="app-grid">';
      if (!shown.length) html += '<div class="help" style="padding:30px;text-align:center;width:100%">没有匹配的应用</div>';
      shown.forEach(function(t, i) {
        var inst = t.key === "mysql" && instances.find(function(x) { return self.isNativeMySQL(x); });
        if (t.key === "phpmyadmin") inst = instances.find(function(x) { return self.isNativePMA(x); });
        if (t.key === "postgresql") inst = instances.find(function(x) { return self.isNativePG(x); });
        if (t.key === "redis") inst = instances.find(function(x) { return self.isNativeRedis(x); });
        if (t.key === "pure-ftpd") inst = instances.find(function(x) { return self.isNativeFTP(x); });
        if (!inst) inst = instances.find(function(x) { return t.key === "php" ? /^php[0-9]*$/.test(x.key) : x.key === t.key; });
        // 新手推荐标识:建站三件套
        var rec = { php: "建站必装", mysql: "网站数据库", wordpress: "一键建站" }[t.key];
        html += '<div class="app-card" style="animation-delay:' + Math.min(i * 0.04, 0.4) + 's">';
        html += '<div class="app-head">' + appIcon(t, 44);
        html += '<div><h4 style="font-size:14px;font-weight:600">' + esc(t.name) + (rec ? ' <span class="tag tag-success" title="新手建站推荐">' + esc(rec) + "</span>" : "") + '</h4><span class="tag tag-primary">' + esc(t.category) + '</span></div></div>';
        html += '<p style="font-size:12px;color:var(--text-3);flex:1;min-height:32px;line-height:1.5;margin:6px 0">' + esc(t.key === "php" ? "从官方源码编译原生 PHP-FPM，支持多个版本共存" : t.desc) + '</p>';
        html += '<div style="display:flex;align-items:center;justify-content:space-between;margin-top:auto">';
        html += '<span class="tag tag-info">' + esc(t.version) + '</span>';
        // PHP 多版本:已装时仍可安装其他版本(卡片保留安装按钮)
        var instMissing = !!inst && inst.status === "missing";
        var phpMulti = t.key === "php" && inst;
        if (t.key.indexOf("custom_") === 0) {
          html += '<span style="display:flex;gap:6px;align-items:center">' +
            (inst ? (instMissing ? '<span class="tag tag-danger" title="容器已不存在,点「重建」按原配置恢复">容器已删除</span>' : '<span class="tag tag-success">已安装</span>') : '<button class="btn btn-sm btn-primary" data-install="' + t.key + '">安装</button>') +
            '<button class="btn btn-xs btn-danger-plain" data-custom-del="' + t.key + '" title="删除该自定义应用">删除</button></span>';
        } else if (phpMulti) {
          html += '<span style="display:flex;gap:6px;align-items:center">' + (instMissing ? '<span class="tag tag-danger">安装异常</span>' : '<span class="tag tag-success">已安装</span>') +
            '<button class="btn btn-sm btn-primary" data-install="php" title="可共存不同版本">装其他版本</button></span>';
        } else if (t.key === "mysql" && inst && !self.isNativeMySQL(inst)) {
          html += '<span style="display:flex;gap:6px;align-items:center"><span class="tag tag-info">已有容器版</span>' +
            '<button class="btn btn-sm btn-primary" data-install="mysql" data-mysql-side-by-side>安装原生版</button></span>';
        } else if (t.key === "phpmyadmin" && inst && !self.isNativePMA(inst)) {
          html += '<span style="display:flex;gap:6px;align-items:center"><span class="tag tag-info">已有容器版</span>' +
            '<button class="btn btn-sm btn-primary" data-install="phpmyadmin">安装原生版</button></span>';
        } else if (t.key === "postgresql" && inst && !self.isNativePG(inst)) {
          html += '<span style="display:flex;gap:6px;align-items:center"><span class="tag tag-info">已有容器版</span>' +
            '<button class="btn btn-sm btn-primary" data-install="postgresql" data-pg-side-by-side>安装原生版</button></span>';
        } else if (t.key === "redis" && inst && !self.isNativeRedis(inst)) {
          html += '<span style="display:flex;gap:6px;align-items:center"><span class="tag tag-info">已有容器版</span>' +
            '<button class="btn btn-sm btn-primary" data-install="redis" data-redis-side-by-side>安装原生版</button></span>';
        } else if (instMissing && inst.install_mode === "native") {
          html += '<span class="tag tag-danger" title="请在已安装列表检查原生应用">安装异常</span>';
        } else if (instMissing) {
          html += '<span style="display:flex;gap:6px;align-items:center"><span class="tag tag-danger" title="安装记录还在,容器已不存在(可能被手动删除)">容器已删除</span>' +
            '<button class="btn btn-sm btn-primary" data-rebuild="' + t.key + '">重建</button></span>';
        } else if (inst) { html += '<span class="tag tag-success">已安装</span>'; }
        else { html += '<button class="btn btn-sm btn-primary" data-install="' + t.key + '">安装</button>'; }
        html += '</div></div>';
      });
      html += '</div>';
      body.innerHTML = html;
      body.querySelectorAll("[data-cat]").forEach(function(c) {
        c.onclick = function() {
          self.storeCat = c.getAttribute("data-cat");
          drawStore();
        };
      });
      var kwInput = qs("#store-kw", body);
      if (kwInput) {
        kwInput.oninput = function() {
          self.storeKw = this.value;
          clearTimeout(self._kwTimer);
          self._kwTimer = setTimeout(drawStore, 250);
          // 重绘后焦点回填到搜索框并置于末尾
          setTimeout(function() {
            var inp = qs("#store-kw", body);
            if (inp) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
          }, 0);
        };
      }
      body.querySelectorAll("[data-rebuild]").forEach(function(b) {
        b.onclick = function() {
          var key = b.getAttribute("data-rebuild");
          b.disabled = true; b.textContent = "重建中...";
          api("/apps/instances/" + key + "/start", { method: "POST", body: {} })
            .then(function() { toast("重建完成"); self.render(el); })
            .catch(function(e) { toast(e.message || "重建失败", "error", 6000); b.disabled = false; b.textContent = "重建"; });
        };
      });
      body.querySelectorAll("[data-install]").forEach(function(b) {
        b.onclick = function() {
          var tpl = null;
          templates.forEach(function(t) { if (t.key === b.getAttribute("data-install")) tpl = t; });
          if (tpl && b.hasAttribute("data-mysql-side-by-side")) self.installNativeMySQLDialog(el, null, true);
          else if (tpl && b.hasAttribute("data-pg-side-by-side")) self.installNativePGDialog(el, null, true);
          else if (tpl && b.hasAttribute("data-redis-side-by-side")) self.installNativeRedisDialog(el, null, true);
          else if (tpl) self.installDialog(el, tpl);
        };
      });
      body.querySelectorAll("[data-custom-del]").forEach(function(b) {
        b.onclick = async function() {
          var key = b.getAttribute("data-custom-del");
          var inst = instances.find(function(x) { return x.key === key; });
          if (!(await confirmDlg("删除该自定义应用?" + (inst ? "<br><span style='color:var(--danger);font-size:12px'>它已安装,须先在「已安装」中卸载。</span>" : ""), { danger: true }))) return;
          try { await api("/apps/custom/" + key, { method: "DELETE" }); toast("已删除"); self.render(el); }
          catch (e) { toast(e.message, "error", 6000); }
        };
      });
    }

    function addCustomDialog() {
      var m = modal({
        title: "添加自定义应用", width: 680,
        body: '<div class="form-item required"><label>应用名称</label><input class="input" id="ca-name" placeholder="如 我的博客"></div>' +
          '<div class="form-item"><label>描述</label><input class="input" id="ca-desc" placeholder="可选"></div>' +
          '<div class="form-item required"><label>docker-compose.yml 内容</label>' +
          '<textarea class="textarea mono" id="ca-compose" rows="14" spellcheck="false" style="font-size:12px;line-height:1.5" placeholder="services:\n  app:\n    image: your-image:latest\n    ..."></textarea>' +
          '<div class="help">与内置应用同等管理能力:安装/停止/重启/卸载/配置编辑;保存时自动用 Docker 校验语法</div></div>',
        footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">保存到应用商店</button>',
      });
      qs('[data-act="no"]', m.el).onclick = m.close;
      var cmC = cmUpgrade(qs("#ca-compose", m.el), "yaml");
      if (cmC) {
        m.setVeto(function() {
          if (cmC.isClean()) return false;
          confirmDlg("compose 配置有<b>未保存的修改</b>,确定放弃并关闭吗?", { danger: true }).then(function(ok) {
            if (ok) { cmC.markClean(); m.doClose(); }
          });
          return true;
        });
      }
      qs('[data-act="yes"]', m.el).onclick = async function() {
        try {
          await api("/apps/custom", { method: "POST", body: {
            name: qs("#ca-name", m.el).value.trim(),
            desc: qs("#ca-desc", m.el).value.trim(),
            compose: qs("#ca-compose", m.el).value,
          }});
          if (cmC) cmC.markClean();
          toast("自定义应用已保存");
          m.close();
          self.render(el);
        } catch (e) { toast(e.message, "error", 8000); }
      };
    }

    function drawInstalled() {
      var html = '<div class="card">';
      if (!instances.length) {
        html += emptyState("inbox", "暂无已安装应用", "去商店逛逛吧");
      } else {
        html += '<div class="table-wrap"><table class="table"><thead><tr><th>应用</th><th>标识</th><th>状态</th><th>操作</th></tr></thead><tbody>';
        instances.forEach(function(r) {
          var tpl = templates.find(function(x) { return x.key === r.key; }) || {};
          var nativeNginx = r.key === "nginx" && r.install_mode === "native";
          var nativePHP = /^php[0-9]*$/.test(r.key) && r.install_mode === "native";
          var nativeMySQL = self.isNativeMySQL(r);
          var nativePMA = self.isNativePMA(r);
          var nativePG = self.isNativePG(r);
          var nativeRedis = self.isNativeRedis(r);
          var nativeFTP = self.isNativeFTP(r);
          var nativeApp = nativeNginx || nativePHP || nativeMySQL || nativePMA || nativePG || nativeRedis || nativeFTP;
          var statusTag = r.status === "running"
            ? '<span class="tag tag-success"><span class="dot on"></span>运行中</span>'
            : (r.status === "missing"
              ? (nativeApp ? '<span class="tag tag-danger" title="原生应用文件或服务不存在">安装异常</span>' : '<span class="tag tag-danger" title="安装记录还在,但容器已不存在(可能被手动删除)。点「重建」可按原配置恢复,数据目录保留">容器已删除</span>')
              : '<span class="tag tag-info"><span class="dot off"></span>未运行</span>');
          var ver = r.params && r.params.Version ? '<span class="tag tag-info" style="margin-left:6px">' + esc(r.params.Version) + '</span>' : "";
          html += '<tr><td><b>' + esc(r.name) + '</b>' + ver + (nativeApp ? ' <span class="tag tag-info">原生</span>' : '') + '<span data-upd-badge="' + r.key + '" style="margin-left:6px"></span></td><td><span class="mono">' + esc(r.key) + '</span></td>';
          html += '<td>' + statusTag + '</td>';
          var canManage = nativePMA || nativePG || nativeRedis || nativeFTP || r.key === "nginx" || r.key === "openresty" ||
            nativeMySQL || r.key === "mysql" || r.key === "mariadb" || r.key === "postgresql" || r.key === "redis" ||
            r.key === "python" || r.key === "nodejs" || r.key === "golang" ||
            /^php[0-9]*$/.test(r.key);
          html += '<td><div style="display:flex;gap:4px;flex-wrap:wrap">';
          if (canManage) html += '<button class="btn btn-sm btn-primary" data-app-mgr="' + r.key + '">管理</button>';
          else if (r.key === "phpmyadmin" && r.status === "running") {
            // 纯 Web 应用没有运行时管理对话框,「管理」= 打开其 Web 界面
            var pmaURL = "http://" + location.hostname + ":" + ((r.params && r.params.Port) || "8082") + "/";
            html += '<a class="btn btn-sm btn-primary" href="' + esc(pmaURL) + '" target="_blank" rel="noopener">管理</a>';
          }
          if (!nativeApp) html += '<button class="btn btn-sm btn-plain" data-app-cfg="' + r.key + '" data-app-name="' + esc(r.name) + '">配置</button>';
          var running = r.status === "running";
          var missing = r.status === "missing";
          var actNames = { start: missing && !nativeApp ? "重建" : "启动", stop: "停止", restart: "重启" };
          ["start","stop","restart"].forEach(function(a) {
            // 状态感知:运行中禁用启动;容器已删除时禁用停止/重启,「重建」按原配置重新创建容器
            var dis = (a === "start" && (running || (missing && nativeApp))) || (a !== "start" && missing) || (a === "stop" && !running);
            html += '<button class="btn btn-sm btn-plain" data-app-act="' + a + '" data-app-key="' + r.key + '"' + (dis ? " disabled" : "") + ">" + actNames[a] + '</button>';
          });
          html += '<button class="btn btn-sm btn-danger-plain" data-app-act="uninstall" data-app-key="' + r.key + '"' + (missing && !nativeApp ? ' title="清除安装记录' + '" data-clear="1"' : '') + '>' + (missing && !nativeApp ? "清除" : "卸载") + '</button>';
          if (r.status === "running" && (r.key === "python" || r.key === "nodejs" || r.key === "golang")) {
            html += '<a class="btn btn-sm btn-plain" href="#/terminal?container=kun-' + esc(r.key) + '">终端</a>';
          }
          html += '</div></td></tr>';
        });
        html += '</tbody></table></div>';
      }
      html += '</div>';
      body.innerHTML = html;
      body.querySelectorAll("[data-app-mgr]").forEach(function(b) {
        b.onclick = function() { var key = b.getAttribute("data-app-mgr"); self.appManagerDialog(key, instances.find(function(x) { return x.key === key; }), el, templates.find(function(x) { return x.key === key; })); };
      });
      body.querySelectorAll("[data-app-cfg]").forEach(function(b) {
        b.onclick = function() { self.composeDialog(b.getAttribute("data-app-cfg"), b.getAttribute("data-app-name")); };
      });
      // 检查更新:逐实例对比 Docker Hub 最新标签(PHP 多版本实例共用 php 的标签)。
      // 此前按钮无任何事件绑定(v2.35 的实现早已丢失),点击毫无反应、徽标永远为空
      var updBtn = qs("#apps-check-upd", el);
      if (updBtn) updBtn.onclick = async function() {
        this.disabled = true; this.innerHTML = "检查中...";
        var upd = 0, checked = 0, unavailable = 0;
        // WAF 状态只取一次:nginx 升级会换掉 Lua 定制镜像,需要提醒
        var wafOn = false;
        try { var wf = await api("/waf"); wafOn = !!((wf.settings || wf).enabled); } catch (e) {}
        var nativePHPVersions = null;
        // 并行拉取各实例的 Hub 标签(此前串行,4 个实例要串 4 次外网请求)
        var checks = instances.map(function(r) {
          var badge = body.querySelector('[data-upd-badge="' + r.key + '"]');
          if (!badge) return null;
          var base = /^php[0-9]*$/.test(r.key) ? "php" : r.key;
          if (self.isNativeFTP(r)) {
            return api("/apps/pure-ftpd/versions").then(function(result) {
              return {r: r, badge: badge, tags: [result.latest], native: true};
            }).catch(function() { return {r: r, badge: badge, tags: [], native: true}; });
          }
          if (self.isNativeRedis(r)) {
            return api("/apps/redis/versions").then(function(result) {
              var major = ((r.params && r.params.Version) || "").split(".")[0];
              var tags = result.releases.filter(function(v) { return v.version.split(".")[0] === major; });
              return { r: r, badge: badge, tags: tags.map(function(v) { return v.version; }), native: true };
            }).catch(function() { return { r: r, badge: badge, tags: [], native: true }; });
          }
          if (self.isNativePG(r)) {
            return api("/apps/postgresql/versions").then(function(result) {
              var major = ((r.params && r.params.Version) || "").split(".")[0];
              var release = result.releases.find(function(v) { return v.major === major; });
              return {r: r, badge: badge, tags: release ? [release.version] : [], native: true};
            }).catch(function() { return {r: r, badge: badge, tags: [], native: true}; });
          }
          if (self.isNativePMA(r)) {
            return api("/apps/phpmyadmin/versions").then(function(result) {
              return { r: r, badge: badge, tags: result.version ? [result.version] : [], native: true };
            }).catch(function() { return { r: r, badge: badge, tags: [], native: true }; });
          }
          if (self.isNativeMySQL(r)) {
            return api("/apps/mysql/versions").then(function(list) {
              var branch = ((r.params && r.params.Version) || "").split(".").slice(0, 2).join(".");
              var release = list.find(function(v) { return v.branch === branch && v.version; });
              return { r: r, badge: badge, tags: release ? [release.version] : [], native: true };
            }).catch(function() { return { r: r, badge: badge, tags: [], native: true }; });
          }
          if (r.key === "nginx" && r.install_mode === "native") {
            return api("/apps/nginx/versions").then(function(v) {
              var channel = (r.params && r.params.Channel) || "stable";
              return { r: r, badge: badge, tags: (v && v[channel]) || [], native: true };
            }).catch(function() { return { r: r, badge: badge, tags: [], native: true }; });
          }
          if (/^php[0-9]*$/.test(r.key) && r.install_mode === "native") {
            if (!nativePHPVersions) nativePHPVersions = api("/apps/php/versions");
            return nativePHPVersions.then(function(v) {
              var branch = ((r.params && r.params.Version) || "").split(".").slice(0, 2).join(".");
              return { r: r, badge: badge, tags: v && v[branch] ? [v[branch]] : [], native: true, nativePHP: true };
            }).catch(function() { return { r: r, badge: badge, tags: [], native: true, nativePHP: true }; });
          }
          return api("/apps/hub-tags?key=" + encodeURIComponent(base))
            .then(function(tags) { return { r: r, badge: badge, tags: tags || [] }; })
            .catch(function() { return { r: r, badge: badge, tags: [] }; });
        }).filter(Boolean);
        var results = await Promise.all(checks);
        for (var i = 0; i < results.length; i++) {
          var r = results[i].r, badge = results[i].badge, tags = results[i].tags;
          var cur = (r.params && r.params.Version) || "";
          if (!tags.length || !cur) { if (results[i].native) { unavailable++; badge.innerHTML = '<span class="tag tag-info">版本检查失败</span>'; } else badge.innerHTML = ""; continue; }
          var rolling = /^(latest|edge|alpine|stable|slim.*|bookworm|bullseye)$/i.test(cur);
          if (rolling) { badge.innerHTML = ""; continue; }
          // php 标签形态是 8.4-apache,归一后与实例版本比对
          var tagsN = tags.map(function(t) { return String(t).replace(/-apache$/, ""); });
          var idx = tagsN.indexOf(cur);
          checked++;
          if (idx === 0) { badge.innerHTML = ""; continue; }
          if (results[i].native) {
            var latest = tagsN[0], newer = self.isNewerVersion(latest, cur);
            if (newer) {
              upd++;
              badge.innerHTML = '<button class="btn btn-xs btn-plain" data-native-upgrade>发现新版本 → ' + esc(latest) + '</button>';
              (function(inst, targetBadge, isPHP) {
                var button = qs('[data-native-upgrade]', targetBadge);
                button.onclick = function() {
                  if (self.isNativePMA(inst)) self.installNativePMADialog(el, inst);
                  else if (self.isNativePG(inst)) self.installNativePGDialog(el, inst);
                  else if (self.isNativeRedis(inst)) self.installNativeRedisDialog(el, inst);
                  else if (self.isNativeFTP(inst)) self.installNativeFTPDialog(el, inst);
                  else if (self.isNativeMySQL(inst)) self.installNativeMySQLDialog(el, inst);
                  else if (isPHP) self.installNativePHPDialog(el, inst);
                  else self.installNativeNginxDialog(el, templates.find(function(x) { return x.key === "nginx"; }), inst);
                };
              })(r, badge, results[i].nativePHP);
            }
            else badge.innerHTML = "";
            continue;
          }
          // WAF 启用时 nginx 跑的是面板自编译的 Lua 定制镜像(版本与官方标签无对应),
          // "可更新 → 官方版"的提示具有误导性且照做会丢 WAF——直接标注定制镜像
          if (r.key === "nginx" && !results[i].native && wafOn) {
            badge.innerHTML = '<span class="tag tag-info" title="WAF 启用中:当前为面板自编译的 Lua 定制镜像,官方标签版本不适用。如需升级请升级后重装 WAF">WAF 定制镜像</span>';
            continue;
          }
          if (idx > 0) {
            upd++;
            badge.innerHTML = '<span class="tag tag-warning">可更新 → ' + esc(tagsN[0]) + "</span>";
          } else {
            badge.innerHTML = '<span class="tag tag-info">当前版本已下架</span>';
          }
        }
        toast("检查完成: " + checked + " 个已检查," + upd + " 个有新版本" + (unavailable ? "," + unavailable + " 个检查失败" : ""), (upd || unavailable) ? "info" : "success", 6000);
        this.disabled = false; this.innerHTML = I("refresh") + " 检查更新";
      };
      body.querySelectorAll("[data-app-act]").forEach(function(b) {
        b.onclick = function() {
          var key = b.getAttribute("data-app-key"), act = b.getAttribute("data-app-act");
          if (act === "uninstall") {
            if (b.getAttribute("data-clear")) {
              // 容器已删除:专用「彻底清除」弹窗(清安装记录,可选删数据目录)
              var pm = modal({
                title: "彻底清除 · " + key, width: 470,
                body: '<div class="help" style="margin-bottom:12px">该应用的容器已不存在，清除将移除安装记录。</div>' +
                  '<label class="radio-line" style="color:var(--danger)"><input type="checkbox" id="un-del-data"> 同时删除数据目录(含数据库文件/配置,<b>不可恢复</b>)</label>',
                footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-danger" data-act="yes">确认清除</button>'
              });
              qs('[data-act="no"]', pm.el).onclick = pm.close;
              qs('[data-act="yes"]', pm.el).onclick = async function() {
                var delData = qs("#un-del-data", pm.el).checked;
                if (delData && !(await confirmDlg("再次确认:将删除该应用在服务器上的全部数据文件,<b>不可恢复</b>!", { danger: true }))) return;
                pm.close();
                b.disabled = true;
                api("/apps/instances/" + key + "/uninstall", { method: "POST", body: { remove_data: delData }, timeout: 0 })
                  .then(function() { toast(delData ? "已彻底清除(含数据目录)" : "已清除安装记录"); self.render(el); })
                  .catch(function(e) { toast(e.message || "清除失败", "error", 6000); b.disabled = false; });
              };
              return;
            }
            var target = instances.find(function(x) { return x.key === key; });
            var uninstallText = self.isNativePMA(target)
              ? "卸载原生 <b>phpMyAdmin</b>？卸载会关闭 HTTPS 入口，数据库与账号会保留。"
              : self.isNativePG(target)
              ? "卸载原生 <b>PostgreSQL</b>？服务将停止，数据库文件、角色和配置会保留。"
              : self.isNativeRedis(target)
              ? "卸载原生 <b>Redis</b>？服务将停止，持久化数据、端口和密码会保留。"
              : self.isNativeFTP(target)
              ? "卸载原生 <b>Pure-FTPd</b>？服务将停止，FTP 账号、目录和文件会保留。"
              : self.isNativeMySQL(target)
              ? "卸载原生 <b>MySQL</b>？服务会停止，数据库文件、账号和配置会保留。重新安装时可恢复原实例。"
              : target && target.install_mode === "native" && key === "nginx"
              ? "卸载原生 <b>Nginx</b>? 服务将停止,网站配置与数据会保留。"
              : target && target.install_mode === "native" && /^php[0-9]*$/.test(key)
              ? "卸载原生 <b>PHP</b>? 服务将停止，网站文件会保留；被网站使用的版本不可卸载。"
              : "卸载 <b>" + key + "</b>?容器将停止并移除(站点配置保留)。";
            confirmDlg(uninstallText, { danger: true }).then(function(ok) {
              if (!ok) return;
              b.disabled = true;
              api("/apps/instances/" + key + "/uninstall", { method: "POST", body: { remove_data: false }, timeout: 0 })
                .then(function(d) {
                  if (d && d.task_id) {
                    taskModal(d.task_id, function() { toast("卸载完成"); self.render(el); });
                  } else {
                    toast("卸载完成");
                    setTimeout(function(){ self.render(el); }, 1500);
                  }
                })
                .catch(function(e) { toast(e.message || "卸载失败", "error", 6000); b.disabled = false; });
            });
            return;
          }
          api("/apps/instances/" + key + "/" + act, { method: "POST", body: {} })
            .then(function(d) {
              if (d && d.task_id) {
                taskModal(d.task_id, function() { toast("操作成功"); self.render(el); });
                return;
              }
              toast("操作成功"); setTimeout(function(){ self.render(el); }, 1500);
            })
            .catch(function(e) { toast(e.message || "操作失败", "error", 6000); });
        };
      });
    }

    function render() {
      var body = document.getElementById("apps-body");
      if (self.tab === "store") drawStore(); else drawInstalled();
    }

    // Tab 切换(整页重绘,让头部动作组跟随 tab 变化)
    el.querySelectorAll(".tab").forEach(function(t) {
      t.onclick = function() {
        if (self.tab === t.getAttribute("data-tab")) return;
        self.tab = t.getAttribute("data-tab");
        self.render(el);
      };
    });
    render();
  },
  /* 应用运行时管理(PHP/Nginx/OpenResty) */
  nativePHPManagerDialog(key, instance, pageEl) {
    var self = this;
    var m = modal({
      title: "应用管理 · 原生 PHP", width: 780,
      body: '<div class="hub-tabs" style="margin-bottom:14px"><div class="hub-tab active" data-native-php-tab="info">运行信息</div><div class="hub-tab" data-native-php-tab="extensions">扩展</div><div class="hub-tab" data-native-php-tab="functions">禁用函数</div><div class="hub-tab" data-native-php-tab="ini">配置文件</div><div class="hub-tab" data-native-php-tab="tuning">性能与限制</div><div class="hub-tab" data-native-php-tab="logs">错误日志</div></div><div id="native-php-view"></div>',
      footer: '<button class="btn btn-plain" data-act="close">关 闭</button><button class="btn btn-primary" data-act="upgrade">检查更新 / 升级</button>'
    });
    var view = qs("#native-php-view", m.el), currentTab = "info", original = null, sequence = 0;
    function dirty() { var input = qs("#native-php-editor", view); return !!(input && original !== null && input.value !== original); }
    m.setVeto(function() {
      if (!dirty()) return false;
      confirmDlg("PHP 配置有未保存的修改，确定放弃并关闭吗？", { danger: true }).then(function(ok) { if (ok) m.doClose(); });
      return true;
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="upgrade"]', m.el).onclick = async function() {
      if (dirty() && !(await confirmDlg("配置有未保存的修改，确定放弃并升级吗？", { danger: true }))) return;
      m.doClose();
      self.installNativePHPDialog(pageEl, instance);
    };
    function renderExtensions(entries, base) {
      view.innerHTML = '<div class="settings-section"><p class="help">面板从上游获取兼容当前 PHP 的正式版本。编译期间 PHP 继续运行，扩展变更成功后才重启运行中的服务。</p><div class="am-ext-grid">' +
        entries.map(function(ext) {
          var version = ext.version ? '<span class="tag tag-info">' + esc(ext.version) + '</span>' : '';
          var buttons = ext.version ? '<button class="btn btn-xs btn-plain" data-ext="' + esc(ext.name) + '">更新</button> <button class="btn btn-xs btn-danger" data-ext="' + esc(ext.name) + '" data-remove>卸载</button>' :
            ext.loaded ? '<span class="help">已由其他配置加载</span>' : '<button class="btn btn-xs btn-primary" data-ext="' + esc(ext.name) + '">安装</button>';
          var minimum = ext.minimum ? '<div>当前 PHP 需要扩展版本 ' + esc(ext.minimum) + ' 或更高</div>' : '';
          return '<div class="am-ext-card"><div class="am-ext-head"><b class="mono">' + esc(ext.name) + '</b>' + version +
            '</div><div class="am-ext-desc">' + esc(ext.desc) + ' <a href="' + esc(ext.source) + '" target="_blank" rel="noopener noreferrer">源码</a>' + minimum + '</div><div>' + buttons + '</div></div>';
        }).join("") + '</div></div>';
      var submitting = false;
      qsa("button[data-ext]", view).forEach(function(button) {
        button.onclick = async function() {
          if (submitting) return;
          var name = button.getAttribute("data-ext"), remove = button.hasAttribute("data-remove");
          submitting = true;
          try {
            if (remove && !(await confirmDlg("卸载 <b>" + esc(name) + "</b>？使用该扩展的站点可能受影响。", { danger: true }))) return;
            var task = await api(base + (remove ? "/php-ext-remove" : "/php-ext"), { method: "POST", body: { ext: name } });
            taskModal(task.task_id, function() { if (view.isConnected && currentTab === "extensions") show("extensions"); });
          } catch (e) {
            toast(e.message || "无法启动扩展任务", "error", 7000);
          } finally {
            submitting = false;
          }
        };
      });
    }
    function renderConfig(tab, data, base, seq) {
      var functions = tab === "functions";
      original = functions ? (data.functions || []).join("\n") : data.content || "";
      view.innerHTML = '<div class="settings-section"><div class="settings-section-title"><label for="native-php-editor">' + (functions ? "禁用的 PHP 函数" : "php.ini 配置") + '</label></div>' +
        (functions ? '<p class="help">填入 PHP 内置函数名，用逗号或换行分隔。设置作用于使用该版本的全部站点。清空后保存可解除列表里的限制。</p>' : '') +
        '<textarea class="textarea mono" id="native-php-editor" rows="' + (functions ? '9' : '22') + '" spellcheck="false"></textarea>' +
        '<div style="margin-top:10px;display:flex;gap:10px"><button class="btn btn-primary btn-sm" id="native-php-save">保存配置</button><button class="btn btn-plain btn-sm" id="native-php-reset">放弃修改</button></div></div>';
      var editor = qs("#native-php-editor", view);
      editor.value = original;
      qs("#native-php-save", view).onclick = async function() {
        var button = this, content = editor.value;
        button.disabled = true;
        try {
          var result = await api(base + (functions ? "/php-disabled-functions-save" : "/php-ini-file-save"), { method: "POST", body: { content: content } });
          if (seq === sequence) {
            original = functions ? result.functions.join("\n") : content;
            if (editor.value === content) editor.value = original;
          }
          toast((functions ? result.message : result) || "配置已保存");
        } catch (e) { toast(e.message || "保存失败", "error", 8000); }
        finally { button.disabled = false; }
      };
      qs("#native-php-reset", view).onclick = function() { editor.value = original; };
    }
    function renderTuning(data, base) {
      const field = (key, label, value, numeric = false) => '<div class="form-item"><label for="native-php-' + key + '">' + label + '</label>' +
        '<input required class="input mono" id="native-php-' + key + '" name="' + key + '" value="' + esc(value ?? "") + '"' +
        (numeric ? ' type="number" min="1" max="65535"' : '') + '></div>';
      view.innerHTML = '<form class="settings-section" id="native-php-limits"><div class="settings-section-title">PHP 限制</div>' +
        '<div class="form-row2">' + field("upload_max_filesize", "单个文件上传上限", data.limits.upload_max_filesize) +
        field("post_max_size", "POST 请求上限", data.limits.post_max_size) +
        field("memory_limit", "内存上限", data.limits.memory_limit) +
        field("max_execution_time", "执行超时（秒）", data.limits.max_execution_time) + '</div>' +
        '<p class="help">Nginx 全局请求体上限 <code>' + esc(data.nginx_limit || "未读取到") + '</code>，站点自定义上限可能覆盖此值。</p>' +
        '<button class="btn btn-sm btn-primary" type="submit">保存 PHP 限制</button></form>' +
        '<form class="settings-section" id="native-php-pool"><div class="settings-section-title">FPM 进程池</div>' +
        '<div class="form-row2"><div class="form-item"><label for="native-php-pool-mode">进程模式</label><select class="select" id="native-php-pool-mode" name="mode">' +
        '<option value="dynamic">动态</option><option value="static">固定</option><option value="ondemand">按需</option></select></div>' +
        field("max_children", "最大进程数", data.pool.max_children, true) + '</div>' +
        '<div class="form-row2" id="native-php-spare">' + field("start_servers", "启动进程数", data.pool.start_servers || 1, true) +
        field("min_spare_servers", "最小空闲进程数", data.pool.min_spare_servers || 1, true) +
        field("max_spare_servers", "最大空闲进程数", data.pool.max_spare_servers || 1, true) + '</div>' +
        '<button class="btn btn-sm btn-primary" type="submit">保存 FPM 设置</button></form>';
      const pool = qs("#native-php-pool", view), mode = pool.elements.mode;
      const dynamic = qs("#native-php-spare", pool);
      mode.onchange = () => {
        const active = mode.value === "dynamic";
        dynamic.style.display = active ? "" : "none";
        qsa("input", dynamic).forEach(input => { input.disabled = !active; });
      };
      mode.value = data.pool.mode;
      mode.onchange();
      function submit(form, endpoint, numeric) {
        form.onsubmit = async event => {
          event.preventDefault();
          const button = qs('[type="submit"]', form);
          button.disabled = true;
          const payload = Object.fromEntries(new FormData(form));
          if (numeric) for (const key of Object.keys(payload)) if (key !== "mode") payload[key] = Number(payload[key]);
          try {
            const result = await api(base + "/" + endpoint, { method:"POST", body:payload, timeout:0 });
            toast(result.restarted ? "配置已保存并重启 PHP-FPM" : "配置已保存");
            if (form.isConnected && currentTab === "tuning") show("tuning");
          } catch (e) { toast(e.message, "error", 8000); }
          finally { button.disabled = false; }
        };
      }
      submit(qs("#native-php-limits", view), "php-limits-save", false);
      submit(pool, "php-pool-save", true);
    }
    async function show(tab) {
      if (dirty() && (tab === currentTab || !(await confirmDlg("配置有未保存的修改，确定放弃吗？", { danger: true })))) return;
      currentTab = tab; original = null;
      var seq = ++sequence;
      qsa("[data-native-php-tab]", m.el).forEach(function(x) { x.classList.toggle("active", x.getAttribute("data-native-php-tab") === tab); });
      view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
      try {
        var base = "/apps/instances/" + encodeURIComponent(key) + "/runtime";
        var actions = { extensions: "php-ext-catalog", functions: "php-disabled-functions-get", ini: "php-ini-get", tuning: "php-tuning", logs: "php-error-log" };
        var d = tab === "info" ? await api(base) : await api(base + "/" + actions[tab], { method: "POST", body: {} });
        if (seq !== sequence) return;
        if (tab === "info") {
          var extensions = Array.isArray(d.extensions) ? d.extensions : [];
          view.innerHTML = '<div class="am-info-row"><div class="am-info-label">安装方式</div><div class="am-info-val">原生 PHP-FPM</div></div>' +
            '<div class="am-info-row"><div class="am-info-label">版本</div><div class="mono am-info-val">' + esc(d.version || (instance.params && instance.params.Version) || "-") + '</div></div>' +
            '<div class="am-info-row"><div class="am-info-label">服务状态</div><div class="am-info-val">' + (d.status === "running" ? "运行中" : "未运行") + '</div></div>' +
            '<div class="settings-section"><div class="settings-section-title">已加载扩展</div><div style="display:flex;flex-wrap:wrap;gap:6px">' + extensions.map(function(x) { return '<span class="tag tag-info">' + esc(x) + '</span>'; }).join("") + '</div></div>';
        } else if (tab === "extensions") {
          renderExtensions(d || [], base);
        } else if (tab === "tuning") {
          renderTuning(d, base);
        } else if (tab === "logs") {
          view.innerHTML = '<div class="ops"><button class="btn btn-sm btn-plain" data-php-refresh>刷新</button></div>' +
            '<p class="help mono">' + esc(d.path) + '</p><pre class="am-raw" tabindex="0" style="max-height:45vh"></pre>';
          const log = qs("pre", view);
          log.textContent = d.content || "暂无 PHP-FPM 错误日志";
          log.scrollTop = log.scrollHeight;
          qs("[data-php-refresh]", view).onclick = () => show("logs");
        } else {
          renderConfig(tab, d, base, seq);
        }
      } catch (e) { if (seq === sequence) view.innerHTML = emptyState("warn", "加载失败", e.message); }
    }
    qsa("[data-native-php-tab]", m.el).forEach(function(x) { x.onclick = function() { show(x.getAttribute("data-native-php-tab")); }; });
    show("info");
  },
  appManagerDialog(key, instance, pageEl, template) {
    if (this.isNativePMA(instance)) return this.nativePMAManagerDialog(instance, pageEl);
    if (this.isNativeRedis(instance)) return this.nativeRedisManagerDialog(instance, pageEl);
    if (this.isNativeFTP(instance)) return this.nativeFTPManagerDialog(instance, pageEl);
    if (this.isNativeMySQL(instance)) return this.nativeMySQLManagerDialog(instance, pageEl);
    if (this.isNativePG(instance)) return this.nativeDatabaseManagerDialog(instance, pageEl);
    if (/^php[0-9]*$/.test(key) && instance && instance.install_mode === "native") {
      return this.nativePHPManagerDialog(key, instance, pageEl);
    }
    if (key === "nginx" && instance && instance.install_mode === "native") {
      var nativeSeq = 0;
      var loadTimer;
      var nativeModal = modal({
        title: "应用管理 · NGINX", width: 780,
        body: '<div class="hub-tabs" style="margin-bottom:14px">' +
          '<div class="hub-tab active" data-native-tab="info">运行状态</div>' +
          '<div class="hub-tab" data-native-tab="conf">主配置</div>' +
          '<div class="hub-tab" data-native-tab="load">负载状态</div>' +
          '<div class="hub-tab" data-native-tab="performance">性能调整</div>' +
          '<div class="hub-tab" data-native-tab="log">错误日志</div></div><div id="native-nginx-view"></div>',
        footer: '<button class="btn btn-plain" data-act="close">关 闭</button><button class="btn btn-primary" data-act="upgrade">升级 / 切换版本</button>',
        onClose: function() { clearTimeout(loadTimer); nativeSeq++; }
      });
      var nativeView = qs("#native-nginx-view", nativeModal.el);
      var nativeOriginal = null;
      var nativeTab = "info";
      var performanceChanges = null;
      function nativeDirty() {
        var input = qs("#native-nginx-conf", nativeView);
        if (performanceChanges) return Object.keys(performanceChanges()).length > 0;
        return input && nativeOriginal !== null && input.value !== nativeOriginal;
      }
      nativeModal.setVeto(function() {
        if (!nativeDirty()) return false;
        confirmDlg("Nginx 配置有未保存的修改，确定放弃并关闭吗？", { danger: true }).then(function(ok) {
          if (ok) nativeModal.doClose();
        });
        return true;
      });
      qs('[data-act="close"]', nativeModal.el).onclick = nativeModal.close;
      var self = this;
      qs('[data-act="upgrade"]', nativeModal.el).onclick = async function() {
        if (nativeDirty() && !(await confirmDlg("配置有未保存的修改，确定放弃并切换版本吗？", { danger: true }))) return;
        nativeModal.doClose();
        self.installNativeNginxDialog(pageEl, template, instance);
      };
      function nativeAction(action) {
        return api("/apps/instances/nginx/runtime/" + action, { method: "POST", body: {} });
      }
      function showNativeLoad(seq) {
        var previous = null;
        var enable = qs("#native-nginx-status-enable", nativeView);
        var grid = qs("#native-nginx-load", nativeView);
        var message = qs("#native-nginx-load-message", nativeView);
        var metrics = [
          ["活动连接", "active"], ["每秒请求", "rate"], ["累计连接", "accepted"],
          ["已处理连接", "handled"], ["累计请求", "requests"], ["读取请求头", "reading"],
          ["写入响应", "writing"], ["空闲长连接", "waiting"]
        ];
        async function poll() {
          if (seq !== nativeSeq || !grid.isConnected) return;
          try {
            var data = await nativeAction("status");
            if (seq !== nativeSeq || !grid.isConnected) return;
            enable.hidden = !data.can_enable;
            message.textContent = data.stats ? "" : (data.can_enable ? "启用后，面板可读取本机 Nginx 的连接和请求统计。" : data.error || "暂无统计数据");
            grid.hidden = !data.stats;
            if (data.stats) {
              var stats = data.stats;
              var now = performance.now();
              stats.rate = previous && stats.requests >= previous.requests && stats.accepted >= previous.accepted
                ? ((stats.requests - previous.requests) * 1000 / (now - previous.time)).toFixed(1) : "—";
              previous = { requests: stats.requests, accepted: stats.accepted, time: now };
              grid.innerHTML = metrics.map(function(metric) {
                return '<div class="am-st-cell"><b>' + esc(String(stats[metric[1]])) + '</b><span>' + metric[0] + '</span></div>';
              }).join("");
            } else {
              previous = null;
            }
          } catch (e) {
            if (seq !== nativeSeq || !grid.isConnected) return;
            previous = null;
            grid.hidden = true;
            message.textContent = e.message;
          }
          if (seq === nativeSeq && grid.isConnected) loadTimer = setTimeout(poll, 4000);
        }
        enable.onclick = async function() {
          enable.disabled = true;
          clearTimeout(loadTimer);
          try {
            await nativeAction("status-enable");
            if (seq === nativeSeq) showNativeTab("load");
          } catch (e) {
            if (seq === nativeSeq) {
              toast(e.message, "error", 8000);
              clearTimeout(loadTimer);
              loadTimer = setTimeout(poll, 4000);
            }
          } finally {
            enable.disabled = false;
          }
        };
        poll();
      }
      function showNativePerformance(fields, seq) {
        nativeView.innerHTML = '<form id="native-nginx-tuning"><p class="help">调整全局参数。留空时沿用其他配置文件或 Nginx 默认值。保存前会校验配置。</p>' +
          '<div class="form-grid">' + fields.map(function(field) {
            var id = "native-tune-" + field.name;
            var control = field.name === "gzip"
              ? '<select class="input" id="' + id + '" name="' + field.name + '"><option value="">默认</option><option value="on">开启</option><option value="off">关闭</option></select>'
              : '<input class="input mono" id="' + id + '" name="' + field.name + '" spellcheck="false" placeholder="' + esc(field.placeholder || "") + '">';
            return '<div class="form-item"><label for="' + id + '">' + esc(field.label) +
              ' <small class="mono">' + esc(field.name) + '</small></label>' + control +
              (field.help ? '<div class="help">' + esc(field.help) + '</div>' : '') + '</div>';
          }).join("") + '</div><button type="submit" class="btn btn-primary btn-sm">保存参数</button></form>';
        var form = qs("#native-nginx-tuning", nativeView);
        fields.forEach(function(field) { form.elements[field.name].value = field.value; });
        performanceChanges = function() {
          var changes = {};
          fields.forEach(function(field) {
            var value = form.elements[field.name].value.trim();
            if (value !== field.value) changes[field.name] = value;
          });
          return changes;
        };
        form.onsubmit = async function(e) {
          e.preventDefault();
          var changes = performanceChanges();
          if (!Object.keys(changes).length) { toast("参数未更改"); return; }
          var button = qs('button[type="submit"]', form);
          button.disabled = true;
          try {
            var msg = await api("/apps/instances/nginx/runtime/performance-save", { method: "POST", body: { settings: changes } });
            if (seq !== nativeSeq) return;
            toast(msg);
            showNativeTab("performance");
          } catch (e) {
            if (seq === nativeSeq) toast(e.message, "error", 8000);
          } finally { button.disabled = false; }
        };
      }
      async function showNativeTab(tab) {
        if (tab !== nativeTab && nativeDirty() && !(await confirmDlg("配置有未保存的修改，确定放弃吗？", { danger: true }))) return;
        if (!nativeView.isConnected) return;
        clearTimeout(loadTimer);
        nativeTab = tab;
        nativeOriginal = null;
        performanceChanges = null;
        var seq = ++nativeSeq;
        qsa("[data-native-tab]", nativeModal.el).forEach(function(x) { x.classList.toggle("active", x.getAttribute("data-native-tab") === tab); });
        if (tab === "info") {
          nativeView.innerHTML = '<div class="am-info-row"><div class="am-info-label">安装方式</div><div class="am-info-val">原生源码编译</div></div>' +
            '<div class="am-info-row"><div class="am-info-label">版本</div><div class="mono am-info-val" id="native-nginx-version">' + esc((instance.params && instance.params.Version) || "-") + '</div></div>' +
            '<div class="am-info-row"><div class="am-info-label">服务状态</div><div class="am-info-val">' + (instance.status === "running" ? "运行中" : "未运行") + '</div></div>' +
            '<div class="am-ops" style="margin-top:12px"><button class="btn btn-sm btn-plain" id="native-nginx-test">测试当前配置</button>' +
            '<button class="btn btn-sm btn-plain" id="native-nginx-reload">重载配置</button>' +
            '<a class="btn btn-sm btn-primary" href="#/websites">' + I("globe") + ' 网站管理</a></div>' +
            '<div class="help" style="margin-top:14px">站点配置可在「网站」中管理，服务启停与卸载可在已安装列表操作。</div>';
          qs("#native-nginx-test", nativeView).onclick = function() { nativeAction("test").then(function(msg) { toast(msg || "配置检查通过"); }).catch(function(e) { toast(e.message, "error", 8000); }); };
          qs("#native-nginx-reload", nativeView).onclick = function() { nativeAction("reload").then(function(msg) { toast(msg || "配置已重载"); }).catch(function(e) { toast(e.message, "error", 8000); }); };
          api("/apps/instances/nginx/runtime").then(function(d) {
            var target = qs("#native-nginx-version", nativeView);
            if (target && d.version) target.textContent = d.version;
          }).catch(function() {});
          return;
        }
        if (tab === "load") {
          nativeView.innerHTML = '<div class="settings-section"><div class="settings-section-title">连接与请求<span class="help">每 4 秒刷新</span></div>' +
            '<p class="help" id="native-nginx-load-message" role="status">读取中…</p>' +
            '<div class="am-status-grid" id="native-nginx-load" hidden></div>' +
            '<button type="button" class="btn btn-primary btn-sm" id="native-nginx-status-enable" hidden>启用负载统计</button></div>';
          showNativeLoad(seq);
          return;
        }
        nativeView.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
        try {
          var action = { conf: "conf-get", performance: "performance-get", log: "errorlog" }[tab];
          var data = await nativeAction(action);
          if (seq !== nativeSeq) return;
          if (tab === "performance") {
            showNativePerformance(data, seq);
          } else if (tab === "conf") {
            nativeOriginal = data.content || "";
            nativeView.innerHTML = '<div class="settings-section"><div class="settings-section-title">nginx.conf 主配置<span class="help" style="margin:0">保存时校验配置；服务运行中则重载</span></div>' +
              '<textarea class="textarea mono" id="native-nginx-conf" rows="22" spellcheck="false" style="font-size:12px;line-height:1.5">' + esc(nativeOriginal) + '</textarea>' +
              '<div style="margin-top:10px;display:flex;gap:10px"><button class="btn btn-primary btn-sm" id="native-nginx-save">保存配置</button>' +
              '<button class="btn btn-plain btn-sm" id="native-nginx-reset">放弃修改</button></div></div>';
            qs("#native-nginx-save", nativeView).onclick = async function() {
              var button = this, input = qs("#native-nginx-conf", nativeView), content = input.value;
              button.disabled = true;
              try {
                var msg = await api("/apps/instances/nginx/runtime/conf-save", { method: "POST", body: { content: content } });
                if (seq === nativeSeq) nativeOriginal = content;
                toast(msg || "配置已保存并检查");
              } catch (e) { toast(e.message || "保存失败", "error", 8000); }
              finally { button.disabled = false; }
            };
            qs("#native-nginx-reset", nativeView).onclick = function() { qs("#native-nginx-conf", nativeView).value = nativeOriginal; };
          } else {
            nativeView.innerHTML = '<div class="settings-section"><div class="settings-section-title">错误日志（最近 120 行）</div>' +
              '<pre class="am-raw">' + esc(data.content || "（空）") + '</pre><div style="margin-top:10px"><button class="btn btn-plain btn-sm" id="native-nginx-log-refresh">刷新日志</button></div></div>';
            qs("#native-nginx-log-refresh", nativeView).onclick = function() { showNativeTab("log"); };
          }
        } catch (e) {
          if (seq === nativeSeq) nativeView.innerHTML = emptyState("warn", "加载失败", e.message);
        }
      }
      qsa("[data-native-tab]", nativeModal.el).forEach(function(x) { x.onclick = function() { showNativeTab(x.getAttribute("data-native-tab")); }; });
      showNativeTab("info");
      return;
    }
    var m = modal({
      title: "应用管理 · " + key.toUpperCase(), width: 780,
      body: '<div id="am-body">' + skeletonTable(3, 3) + "</div>",
      footer: '<button class="btn btn-plain" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    var body = qs("#am-body", m.el);
    // PHP 多版本实例(php/php82/…)共用 PHP 管理视图:扩展与 php.ini 按实例键操作
    var isPHP = /^php[0-9]*$/.test(key);
    var self = this;
    self._amTab = "info";
    self._amRT = null;   // 缓存 runtime info
    self._amCatalog = null;

    function tabsHTML() {
      if (!isPHP) return "";
      return '<div class="hub-tabs" style="margin-bottom:14px">' +
        '<div class="hub-tab" data-t="info">运行信息</div>' +
        '<div class="hub-tab" data-t="ext">扩展管理</div>' +
        '<div class="hub-tab" data-t="ini">配置文件</div></div><div id="am-view"></div>';
    }

    function switchTab(t) {
      self._amTab = t;
      qsa(".hub-tab", body).forEach(function(x) { x.classList.toggle("active", x.getAttribute("data-t") === t); });
      if (t === "info") renderInfo();
      else if (t === "ext") renderExt();
      else renderIni();
    }

    function fetchRT(force) {
      if (self._amRT && !force) return Promise.resolve(self._amRT);
      return api("/apps/instances/" + key + "/runtime").then(function(d) { self._amRT = d; return d; });
    }

    function loadedChips(exts, removable) {
      removable = removable || [];
      // PHP 8.4 的 opcache 在 php -m 固有输出两次,显示去重
      exts = exts.filter(function(e2, i) { return exts.indexOf(e2) === i; });
      return '<div class="settings-section"><div class="settings-section-title">已加载扩展(' + exts.length + ')<span class="help" style="margin:0">带 × 的为面板安装,可卸载;其余为内置模块</span></div>' +
        '<div style="display:flex;flex-wrap:wrap;gap:6px">' + exts.map(function(e2) {
          var low = e2.toLowerCase().replace(/\s+/g, "");
          // 卸载必须传 removable 的原始键(= ini 文件名),不能传显示名(如 "Zend OPcache")
          var matchR = removable.find(function(r) { return low === r || low === "zend" + r; }) || "";
          if (matchR) {
            return '<span class="tag tag-info am-ext-chip">' + esc(e2) +
              '<i class="am-ext-del" data-unload="' + esc(matchR) + '" title="卸载该扩展">&times;</i></span>';
          }
          return '<span class="tag tag-info am-ext-chip">' + esc(e2) + "</span>";
        }).join("") + "</div></div>";
    }

    function wireUnloadChips(scope) {
      qsa("[data-unload]", scope).forEach(function(x) {
        x.onclick = function(ev) {
          ev.stopPropagation();
          var ext = x.getAttribute("data-unload");
          confirmDlg("卸载扩展 <b>" + esc(ext) + "</b>?<br><span style='font-size:12px;color:var(--text-3)'>将移除扩展文件并重启 PHP;依赖它的站点代码会立即报错,请确认没有站点在使用</span>", { danger: true }).then(function(ok) {
            if (!ok) return;
            api("/apps/instances/" + key + "/runtime/php-ext-remove", { method: "POST", body: { ext: ext } }).then(function(d) {
              toast("开始卸载 " + ext, "info");
              taskModal(d.task_id, function() { self._amRT = null; renderExt(); });
            }).catch(function(e) { toast(e.message, "error", 6000); });
          });
        };
      });
    }

    /* ---- Tab 1: 运行信息 ---- */
    function renderInfo() {
      var view = qs("#am-view", body);
      view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
      fetchRT(true).then(function(d) {
          var html = '<div class="am-info-row"><div class="am-info-label">当前版本</div><div class="mono am-info-val">' + esc(d.version || "-") + "</div></div>" +
          '<div class="am-ops"><button class="btn btn-sm btn-plain" id="am-restart">' + I("restart") + " 重启应用</button>" +
          '<button class="btn btn-sm btn-plain" id="am-reload">' + I("refresh") + " 重载配置</button>" +
          '<button class="btn btn-sm btn-plain" id="am-rebuild">' + I("refresh") + " 重建镜像(内置常用扩展)</button></div>";
        html += loadedChips(d.extensions || [], d.removable);
        if (d.settings) {
          html += '<div class="settings-section"><div class="settings-section-title">面板快捷设置(写入独立覆盖文件,不影响 php.ini)</div>' +
            '<div class="settings-grid">' +
            '<div><label>上传大小限制 (upload_max_filesize)</label><input class="input" id="am-s-upload" value="' + esc(d.settings.upload_max_filesize || "") + '" placeholder="2M"></div>' +
            '<div><label>POST 大小限制 (post_max_size)</label><input class="input" id="am-s-post" value="' + esc(d.settings.post_max_size || "") + '" placeholder="8M"></div>' +
            '<div><label>执行超时秒 (max_execution_time)</label><input class="input" id="am-s-exec" value="' + esc(d.settings.max_execution_time || "") + '" placeholder="30"></div>' +
            '<div><label>内存限制 (memory_limit)</label><input class="input" id="am-s-mem" value="' + esc(d.settings.memory_limit || "") + '" placeholder="128M"></div></div>' +
            '<button class="btn btn-primary btn-sm" id="am-ini-save" style="margin-top:10px">保存快捷设置并重启 PHP</button></div>';
        }
        view.innerHTML = html + '<div id="am-task"></div>';
        wireUnloadChips(view);
        qs("#am-restart", view).onclick = function() {
          api("/apps/instances/" + key + "/runtime/restart", { method: "POST", body: {} }).then(function() { toast("已重启"); switchTab(self._amTab); }).catch(function(e) { toast(e.message, "error"); });
        };
        qs("#am-reload", view).onclick = function() {
          api("/apps/instances/" + key + "/runtime/reload", { method: "POST", body: {} }).then(function(d2) { toast(d2 || "已重载"); }).catch(function(e) { toast(e.message, "error", 5000); });
        };
        var rb = qs("#am-rebuild", view);
        if (rb) rb.onclick = function() {
          confirmDlg("重建 PHP 定制镜像?<br><span style='font-size:12px;color:var(--text-3)'>内置 gd/zip/intl/bcmath/redis 等常用扩展,保留 php.ini 与已装扩展;容器会短暂重启,构建约 5~10 分钟(同一版本仅需一次)</span>").then(function(ok) {
            if (!ok) return;
            api("/apps/instances/" + key + "/runtime/php-rebuild-image", { method: "POST", body: {} }).then(function(d2) {
              toast("开始重建镜像", "info");
              taskModal(d2.task_id, function() { self._amRT = null; switchTab(self._amTab); });
            }).catch(function(e) { toast(e.message, "error", 6000); });
          });
        };
        var ib = qs("#am-ini-save", view);
        if (ib) ib.onclick = function() {
          api("/apps/instances/" + key + "/runtime/php-ini", { method: "POST", body: { settings: {
            upload_max_filesize: qs("#am-s-upload", view).value.trim(),
            post_max_size: qs("#am-s-post", view).value.trim(),
            max_execution_time: qs("#am-s-exec", view).value.trim(),
            memory_limit: qs("#am-s-mem", view).value.trim(),
          }}}).then(function() { toast("设置已保存并重启 PHP"); switchTab("info"); }).catch(function(e) { toast(e.message, "error", 5000); });
        };
      }).catch(function(e) { view.innerHTML = emptyState("warn", "加载失败", e.message); });
    }

    /* ---- Tab 2: 扩展管理 ---- */
    function renderExt() {
      var view = qs("#am-view", body);
      view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
      Promise.all([fetchRT(), api("/apps/instances/" + key + "/runtime/php-ext-catalog", { method: "POST", body: {} }).catch(function() { return {}; })])
        .then(function(rs) {
          // 归一化:php -m 的 "Zend OPcache" 对应目录键 "opcache"(去空格 + 可选 zend 前缀)
          var loaded = (rs[0].extensions || []).map(function(x) { return x.toLowerCase().replace(/\s+/g, ""); });
          var cat = rs[1] || {};
          self._amCatalog = cat;
          // 分组:已加载在上,可安装按类目
          var html = loadedChips(rs[0].extensions || [], rs[0].removable);
          html += '<div class="settings-section"><div class="settings-section-title">可安装扩展 <span class="help" style="margin:0">点卡片安装;源码/PECL 编译约 1~5 分钟,自动重启生效 · 新装实例已内置常用扩展,旧实例可在「运行信息」重建镜像升级</span></div>';
          var cats = [];
          Object.keys(cat).forEach(function(name) {
            var c = cat[name].cat || "其他";
            if (cats.indexOf(c) < 0) cats.push(c);
          });
          cats.forEach(function(c) {
            var hasLoaded = function(n) { var k = n.toLowerCase(); return loaded.indexOf(k) >= 0 || loaded.indexOf("zend" + k) >= 0; };
          var items = Object.keys(cat).filter(function(n) { return (cat[n].cat || "其他") === c && !hasLoaded(n); });
            if (!items.length) return;
            html += '<div class="am-cat">' + esc(c) + "</div>" +
              '<div class="am-ext-grid">' + items.map(function(n) {
                var it = cat[n];
                return '<div class="am-ext-card" data-ext="' + esc(n) + '">' +
                  '<div class="am-ext-head"><b class="mono">' + esc(n) + "</b>" + (it.pecl ? '<span class="tag tag-purple am-ext-src">PECL</span>' : "") + "</div>" +
                  '<div class="am-ext-desc">' + esc(it.desc || "") + "</div>" +
                  '<button class="btn btn-xs btn-primary am-ext-install">' + I("download") + " 安装</button></div>";
              }).join("") + "</div>";
          });
          html += "</div>";
          view.innerHTML = html + '<div id="am-task"></div>';
          wireUnloadChips(view);
          qsa(".am-ext-install", view).forEach(function(btn) {
            btn.onclick = function() {
              var card = btn.closest(".am-ext-card");
              var ext = card.getAttribute("data-ext");
              btn.disabled = true;
              btn.innerHTML = "安装中...";
              api("/apps/instances/" + key + "/runtime/php-ext", { method: "POST", body: { ext: ext } }).then(function(d2) {
                toast("开始安装 " + ext, "info");
                taskModal(d2.task_id, function() { self._amRT = null; renderExt(); });
              }).catch(function(e) {
                toast(e.message, "error", 6000);
                btn.disabled = false;
                btn.innerHTML = I("download") + " 安装";
              });
            };
          });
        }).catch(function(e) { view.innerHTML = emptyState("warn", "加载失败", e.message); });
    }

    /* ---- Tab 3: 配置文件 (php.ini) ---- */
    function renderIni() {
      var view = qs("#am-view", body);
      view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
      api("/apps/instances/" + key + "/runtime/php-ini-get", { method: "POST", body: {} }).then(function(d) {
        view.innerHTML = '<div class="settings-section"><div class="settings-section-title">php.ini 编辑器' +
          '<span class="help" style="margin:0">完整配置文件,保存后自动重启 PHP;改错参数可能导致站点异常,请谨慎修改</span></div>' +
          '<textarea class="textarea mono" id="am-ini-editor" rows="20" spellcheck="false" style="font-size:12px;line-height:1.5">' + esc(d.content || "") + "</textarea>" +
          '<div style="margin-top:10px;display:flex;gap:10px;align-items:center">' +
          '<button class="btn btn-primary btn-sm" id="am-ini-file-save">' + I("edit") + " 保存并重启 PHP</button>" +
          '<button class="btn btn-plain btn-sm" id="am-ini-reload">放弃修改</button></div></div>';
        qs("#am-ini-file-save", view).onclick = function() {
          api("/apps/instances/" + key + "/runtime/php-ini-file-save", { method: "POST", body: { content: qs("#am-ini-editor", view).value } })
            .then(function() { toast("php.ini 已保存并重启生效"); fetchRT(true); })
            .catch(function(e) { toast(e.message, "error", 6000); });
        };
        qs("#am-ini-reload", view).onclick = function() { renderIni(); };
      }).catch(function(e) { view.innerHTML = emptyState("warn", "加载失败", e.message); });
    }

    /* ---- 组装 ---- */
    if (!isPHP) {
      var isNgin = key === "nginx" || key === "openresty";
      var isMySqlLike = key === "mysql" || key === "mariadb";
      var isDb = isMySqlLike || key === "postgresql" || key === "redis";
      var view;

      function stopPoll() { if (self._amPollTimer) { clearInterval(self._amPollTimer); self._amPollTimer = null; } }

      if (isNgin) {
        renderNginxTabs();
        return;
      }

      function renderNginxTabs() {
        stopPoll();
        body.innerHTML = '<div class="hub-tabs" style="margin-bottom:14px">' +
          '<div class="hub-tab" data-t="info">运行状态</div>' +
          '<div class="hub-tab" data-t="conf">配置文件</div>' +
          '<div class="hub-tab" data-t="log">错误日志</div></div><div id="am-view">' + skeletonTable(3, 3) + "</div>";
        var nview = qs("#am-view", body);

        function parseStub(raw) {
          var o = {};
          var m1 = raw.match(/Active connections:\s*(\d+)/);
          if (m1) o.active = m1[1];
          var m2 = raw.match(/accepts handled requests\s*\n?\s*(\d+)\s+(\d+)\s+(\d+)/);
          if (m2) { o.accepts = m2[1]; o.handled = m2[2]; o.requests = m2[3]; }
          var m3 = raw.match(/Reading:\s*(\d+)\s+Writing:\s*(\d+)\s+Waiting:\s*(\d+)/);
          if (m3) { o.reading = m3[1]; o.writing = m3[2]; o.waiting = m3[3]; }
          return o;
        }
        function renderNginxInfo() {
          stopPoll();
          nview.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
          fetchRT(true).then(function(d) {
            var html = '<div class="am-info-row"><div class="am-info-label">当前版本</div><div class="mono am-info-val">' + esc(d.version || "-") + "</div></div>" +
              '<div class="am-ops"><button class="btn btn-sm btn-plain" id="am-restart">' + I("restart") + " 重启应用</button>" +
              '<button class="btn btn-sm btn-plain" id="am-reload">' + I("refresh") + " 重载配置</button>" +
              '<a class="btn btn-sm btn-primary" href="#/websites">' + I("globe") + " 网站管理</a></div>";
            html += '<div class="settings-section"><div class="settings-section-title">负载状态<span class="help" style="margin:0">每 4 秒自动刷新(stub_status,仅容器内网可达)</span></div>' +
              '<div class="am-status-grid" id="am-status"><div class="help">读取中...</div></div></div>';
            html += '<div class="settings-section"><div class="settings-section-title">编译模块(nginx -V)</div><pre class="am-raw" id="am-modules">读取中...</pre></div>';
            nview.innerHTML = html;
            qs("#am-restart", nview).onclick = function() {
              api("/apps/instances/" + key + "/runtime/restart", { method: "POST", body: {} }).then(function() { toast("已重启"); renderNginxInfo(); }).catch(function(e) { toast(e.message, "error"); });
            };
            qs("#am-reload", nview).onclick = function() {
              api("/apps/instances/" + key + "/runtime/reload", { method: "POST", body: {} }).then(function(d2) { toast(d2 || "已重载"); }).catch(function(e) { toast(e.message, "error", 5000); });
            };
            function pollStatus() {
              api("/apps/instances/" + key + "/runtime/status", { method: "POST", body: {} }).then(function(d3) {
                var box = qs("#am-status", nview);
                if (!box || !document.body.contains(box)) { stopPoll(); return; }
                if (!d3 || !d3.raw) { box.innerHTML = '<div class="help">' + esc((d3 && d3.error) || "暂无数据") + "</div>"; return; }
                var st = parseStub(d3.raw);
                function cell(k, v, hint) {
                  return '<div class="am-st-cell"><b>' + (v === undefined ? "-" : v) + "</b><span>" + k + (hint ? '<i class="help">' + hint + "</i>" : "") + "</span></div>";
                }
                box.innerHTML = cell("活动连接", st.active) + cell("总连接数", st.accepts, "已接受") + cell("总请求数", st.requests) +
                  cell("读取中", st.reading) + cell("写入中", st.writing) + cell("长连接等待", st.waiting);
              }).catch(function() {});
            }
            pollStatus();
            stopPoll();
            self._amPollTimer = setInterval(pollStatus, 4000);
            api("/apps/instances/" + key + "/runtime/modules", { method: "POST", body: {} }).then(function(d4) {
              var el2 = qs("#am-modules", nview);
              if (el2) el2.textContent = (d4.raw || "").trim() || "无信息";
            }).catch(function() {});
          }).catch(function(e) { nview.innerHTML = emptyState("warn", "加载失败", e.message); });
        }
        function renderNginxConf() {
          stopPoll();
          nview.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
          api("/apps/instances/" + key + "/runtime/conf-get", { method: "POST", body: {} }).then(function(d) {
            nview.innerHTML = '<div class="settings-section"><div class="settings-section-title">nginx.conf 主配置编辑器<span class="help" style="margin:0">保存时自动 nginx -t 校验,失败会回滚不会应用</span></div>' +
              '<textarea class="textarea mono" id="am-conf-editor" rows="22" spellcheck="false" style="font-size:12px;line-height:1.5">' + esc(d.content || "") + "</textarea>" +
              '<div style="margin-top:10px;display:flex;gap:10px;align-items:center">' +
              '<button class="btn btn-primary btn-sm" id="am-conf-save">' + I("edit") + " 保存并重载</button>" +
              '<button class="btn btn-plain btn-sm" id="am-conf-reload">放弃修改</button></div>' +
              '<div class="settings-hint">站点级配置请在【网站】页每个站点中编辑;改错配置会被自动回滚,可放心尝试</div></div>';
            qs("#am-conf-save", nview).onclick = function() {
              api("/apps/instances/" + key + "/runtime/conf-save", { method: "POST", body: { content: qs("#am-conf-editor", nview).value } })
                .then(function(msg) { toast(msg || "已保存并重载"); })
                .catch(function(e) { toast(e.message, "error", 8000); });
            };
            qs("#am-conf-reload", nview).onclick = function() { renderNginxConf(); };
          }).catch(function(e) { nview.innerHTML = emptyState("warn", "加载失败", e.message); });
        }
        function renderNginxLog() {
          stopPoll();
          nview.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
          api("/apps/instances/" + key + "/runtime/errorlog", { method: "POST", body: {} }).then(function(d) {
            nview.innerHTML = '<div class="settings-section"><div class="settings-section-title">错误日志(最近 120 行)<span class="help" style="margin:0">/var/log/nginx/error.log</span></div>' +
              '<pre class="am-raw" id="am-errlog">' + esc(d.content || "(空)") + "</pre>" +
              '<div style="margin-top:10px;display:flex;gap:8px"><button class="btn btn-plain btn-sm" id="am-log-refresh">' + I("refresh") + ' 刷新</button><button class="btn btn-danger-plain btn-sm" id="am-log-clear">' + I("trash") + " 清空日志</button></div></div>";
            qs("#am-log-refresh", nview).onclick = function() { renderNginxLog(); };
            qs("#am-log-clear", nview).onclick = async function() {
              if (!(await confirmDlg("确定清空网关错误日志吗?清空后不可恢复(不影响站点访问日志)。"))) return;
              try {
                await api("/apps/instances/" + key + "/runtime/errorlog-clear", { method: "POST", body: {} });
                toast("错误日志已清空");
                renderNginxLog();
              } catch (e) { toast(e.message, "error"); }
            };
            var pre = qs("#am-errlog", nview);
            if (pre) pre.scrollTop = pre.scrollHeight;
          }).catch(function(e) { nview.innerHTML = emptyState("warn", "加载失败", e.message); });
        }
        var nginxTabs = { info: renderNginxInfo, conf: renderNginxConf, log: renderNginxLog };
        qsa(".hub-tab", body).forEach(function(t) {
          t.onclick = function() {
            qsa(".hub-tab", body).forEach(function(x) { x.classList.toggle("active", x === t); });
            (nginxTabs[t.getAttribute("data-t")] || renderNginxInfo)();
          };
        });
        renderNginxInfo();
      }
      // ---- 通用容器管理(数据库/Redis/WordPress 等所有应用)----
      stopPoll();
      body.innerHTML = '<div id="am-view">' + skeletonTable(4, 4) + "</div>";
      view = qs("#am-view", body);
      renderGeneric();

      function renderGeneric() {
        view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
        api("/apps/instances/" + key + "/container-info").then(function(d) {
          var running = d.status === "running";
          var html = '<div class="am-info-row"><div class="am-info-label">镜像</div><div class="mono am-info-val">' + esc(d.image) + "</div>" +
            '<span class="tag ' + (running ? "tag-success" : "tag-info") + '" style="margin-left:auto">' + (running ? "运行中" : d.status) + "</span></div>";
          html += '<div class="am-status-grid">' +
            '<div class="am-st-cell"><b>' + esc(d.cpu || "-") + "</b><span>CPU 占用</span></div>" +
            '<div class="am-st-cell"><b style="font-size:14px">' + esc(d.mem || "-") + '</b><span>内存 / 上限 ' + esc(d.mem_limit || "-") + "</span></div>" +
            '<div class="am-st-cell"><b>' + esc((d.started_at || "").slice(0, 10)) + '</b><span>启动日期 ' + esc((d.started_at || "").slice(11, 19)) + "</span></div>" +
            '<div class="am-st-cell"><b>' + (d.restarts || 0) + "</b><span>重启次数</span></div></div>";
          html += '<div class="am-ops" style="margin-top:14px"><button class="btn btn-sm btn-plain" id="am-restart">' + I("restart") + " 重启应用</button>" +
            '<button class="btn btn-sm btn-plain" id="am-log-btn">' + I("logs") + " 容器日志</button>" +
            '<button class="btn btn-sm btn-plain" id="am-term">' + I("terminal") + " 容器终端</button>";
          if (Object.keys(d.ports || {}).length) html += '<span class="help" style="margin:0">端口映射: ' + esc(Object.keys(d.ports).map(function(hp) { return hp + " → " + d.ports[hp].join("/"); }).join("  ")) + "</span>";
          html += "</div>";
          // 数据库专属功能
          if (isMySqlLike) {
            html += '<div class="settings-section" style="margin-top:14px"><div class="settings-section-title">修改 root 密码<span class="help" style="margin:0">需先用当前记录的密码校验,改完同步面板记录</span></div>' +
              '<div class="settings-grid"><div><label>新密码</label><input class="input" type="password" id="am-db-p1"></div>' +
              '<div><label>确认新密码</label><input class="input" type="password" id="am-db-p2"></div></div>' +
              '<button class="btn btn-primary btn-sm" id="am-db-pwd" style="margin-top:10px">确认修改</button></div>';
          }
          if (isDb && key !== "redis") {
            html += '<div class="am-ops" style="margin-top:6px"><a class="btn btn-sm btn-primary" href="#/databases">' + I("database") + " 前往数据库管理(建库 / 备份 / 导入 / SQL)</a></div>";
          }
          // 挂载卷
          if ((d.mounts || []).length) {
            html += '<div class="settings-section" style="margin-top:14px"><div class="settings-section-title">数据目录(挂载卷)</div>' +
              d.mounts.map(function(mt, i) {
                return '<div class="waf-dist-row"><span class="mono am-mount-host" style="flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(mt.host) + '">' + esc(mt.host) + '</span><span class="help" style="margin:0 10px">→ ' + esc(mt.container) + '</span><button class="btn btn-xs btn-plain" data-mount-open="' + i + '">文件</button></div>';
              }).join("") + "</div>";
          }
          // 容器日志
          html += '<div class="settings-section" style="margin-top:14px"><div class="settings-section-title">容器日志(最近 150 行)</div>' +
            '<pre class="am-raw" id="am-clog" style="max-height:260px">读取中...</pre>' +
            '<div style="margin-top:10px"><button class="btn btn-plain btn-sm" id="am-clog-refresh">' + I("refresh") + " 刷新日志</button></div></div>";
          view.innerHTML = html;
          qs("#am-restart", view).onclick = function() {
            api("/apps/instances/" + key + "/restart", { method: "POST", body: {} }).then(function() { toast("已重启"); renderGeneric(); }).catch(function(e) { toast(e.message, "error"); });
          };
          qs("#am-log-btn", view).onclick = function() { loadLog(); };
          qs("#am-term", view).onclick = function() {
            window.open(location.pathname + location.search + "#/terminal?container=" + encodeURIComponent(container), "_blank");
          };
          var logBtn2 = qs("#am-clog-refresh", view);
          if (logBtn2) logBtn2.onclick = function() { loadLog(); };
          function loadLog() {
            var pre = qs("#am-clog", view);
            if (pre) pre.textContent = "读取中...";
            api("/apps/instances/" + key + "/container-log?tail=150").then(function(d2) {
              var pre2 = qs("#am-clog", view);
              if (!pre2) return;
              pre2.textContent = d2.content || "(空)";
              pre2.scrollTop = pre2.scrollHeight;
            }).catch(function(e) {
              var pre2 = qs("#am-clog", view);
              if (pre2) pre2.textContent = "读取失败: " + e.message;
            });
          }
          loadLog();
          stopPoll();
          self._amPollTimer = setInterval(async function() {
            const box = qs("#am-view", body);
            if (!box || !document.body.contains(box)) { stopPoll(); return; }
            try {
              const d3 = await api("/apps/instances/" + key + "/container-info");
              const cells = box.querySelectorAll(".am-st-cell b");
              if (cells.length >= 4) {
                cells[0].textContent = d3.cpu || cells[0].textContent;
                cells[1].textContent = d3.mem || cells[1].textContent;
                cells[3].textContent = d3.restarts || 0;
              }
            } catch (e) {}
          }, 5000);
          qsa("[data-mount-open]", view).forEach(function(b) {
            b.onclick = function() {
              var mt = (d.mounts || [])[Number(b.getAttribute("data-mount-open"))];
              if (mt && mt.host) {
                location.hash = "#/files?path=" + encodeURIComponent(mt.host);
              }
            };
          });
          var pb = qs("#am-db-pwd", view);
          if (pb) pb.onclick = async function() {
            var p1 = qs("#am-db-p1", view).value, p2 = qs("#am-db-p2", view).value;
            if (p1.length < 6) { toast("新密码至少 6 位", "error"); return; }
            if (p1 !== p2) { toast("两次输入的密码不一致", "error"); return; }
            try {
              await api("/db/" + key + "/root-password", { method: "POST", body: { new_password: p1 } });
              toast("root 密码修改成功,请牢记新密码");
              qs("#am-db-p1", view).value = ""; qs("#am-db-p2", view).value = "";
            } catch (e) { toast(e.message, "error", 6000); }
          };
        }).catch(function(e) { view.innerHTML = emptyState("warn", "加载失败", e.message); });
      }
      return;
    }
    body.innerHTML = tabsHTML();
    qsa(".hub-tab", body).forEach(function(t) {
      t.onclick = function() { switchTab(t.getAttribute("data-t")); };
    });
    switchTab("info");
  },
  /* 编辑应用 docker-compose 配置(保存校验;重建容器生效) */
  async composeDialog(key, name) {
    var d;
    try { d = await api("/apps/instances/" + key + "/compose"); }
    catch (e) { toast(e.message, "error"); return; }
    var m = modal({
      title: "编辑配置 · " + (name || key), width: 860,
      body: '<div class="help" style="margin-bottom:10px">直接编辑 docker-compose.yml(端口 / 环境变量 / 挂载 / 镜像等)。<b>仅保存</b>只写入文件;<b>保存并重建容器</b>会按新配置重建,可能短暂中断服务。</div>' +
        '<textarea class="textarea mono" id="ac-yaml" rows="20" spellcheck="false" style="font-size:12.5px;line-height:1.55">' + esc(d.content || "") + "</textarea>",
      footer: '<button class="btn btn-plain" data-act="no">取 消</button>' +
        '<button class="btn btn-plain" data-act="save">仅保存</button>' +
        '<button class="btn btn-primary" data-act="apply">保存并重建容器</button>',
    });
    qs('[data-act="no"]', m.el).onclick = m.close;
    var cmY = cmUpgrade(qs("#ac-yaml", m.el), "yaml", {
      "Ctrl-S": function() { var b = qs('[data-act="save"]', m.el); if (b) b.click(); },
      "Cmd-S": function() { var b = qs('[data-act="save"]', m.el); if (b) b.click(); },
    });
    if (cmY) {
      m.setVeto(function() {
        if (cmY.isClean()) return false;
        confirmDlg("compose 配置有<b>未保存的修改</b>,确定放弃并关闭吗?", { danger: true }).then(function(ok) {
          if (ok) { cmY.markClean(); m.doClose(); }
        });
        return true;
      });
    }
    var save = async function() {
      try {
        await api("/apps/instances/" + key + "/compose", { method: "POST", body: { content: qs("#ac-yaml", m.el).value } });
        if (cmY) cmY.markClean();
        return true;
      } catch (e) { toast(e.message, "error", 6000); return false; }
    };
    qs('[data-act="save"]', m.el).onclick = async function() {
      if (await save()) { toast("配置已保存,重建容器后生效"); m.close(); }
    };
    qs('[data-act="apply"]', m.el).onclick = async function() {
      if (!(await save())) return;
      m.close();
      toast("正在按新配置重建容器...", "info");
      try {
        await api("/apps/instances/" + key + "/up", { method: "POST", body: {} });
        toast("容器已按新配置重建完成");
      } catch (e) { toast(e.message, "error", 6000); }
      var pel = document.querySelector('[data-route="apps"]');
      if (pel) PAGES.apps.render(pel);
    };
  },
  async openNativePMA(database, name, mode = "panel") {
    var tab = window.open("about:blank", "_blank");
    if (tab) tab.opener = null;
    try {
      var result = await api("/apps/instances/phpmyadmin-native/runtime/access", {method: "POST", body: {database: database || "", name: name || "", mode: mode}});
      if (tab) tab.location.replace(result.url);
      else location.assign(result.url);
    } catch (e) {
      if (tab) tab.close();
      toast(e.message || "无法打开 phpMyAdmin", "error", 6000);
    }
  },
  nativePMAManagerDialog(instance, pageEl) {
    var self = this;
    var base = "/apps/instances/phpmyadmin-native/runtime";
    var hidePassword;
    var m = modal({
      title: "应用管理 · phpMyAdmin", width: 560,
      body: '<div id="pma-info">' + skeletonTable(3, 2) + '</div>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button><button class="btn btn-primary" data-act="upgrade" disabled>检查版本 / 升级</button>',
      onClose: function() { if (hidePassword) hidePassword(); }
    });
    var view = qs("#pma-info", m.el), upgrade = qs('[data-act="upgrade"]', m.el);
    qs('[data-act="close"]', m.el).onclick = m.close;
    upgrade.onclick = function() { m.close(); self.installNativePMADialog(pageEl, instance); };
    function load() {
      return api(base).then(render).catch(function(e) { view.innerHTML = emptyState("warn", "加载失败", e.message); });
    }
    async function setPublicAccess(enabled, password, port) {
      await api(base + "/public-access", {method: "POST", body: {enabled: enabled, password: password || "", port: port || 0}});
      toast(enabled ? "公共访问已启用" : "公共访问已关闭");
      await load();
    }
    function render(result) {
      if (hidePassword) hidePassword();
      var status = {running: "运行中", exited: "已停止", missing: "安装异常"}[result.status] || "未知";
      var publicAccess = !result.settings.panel_only;
      view.innerHTML = '<div class="form-item"><label>版本与运行状态</label><div>phpMyAdmin ' + esc(result.version) + ' · PHP ' + esc(result.settings.php) + ' · ' + status + '</div></div>' +
        '<div class="form-item"><label class="radio-line"><input type="checkbox" data-act="public-access"' + (publicAccess ? ' checked' : '') + '> 启用公共访问</label></div>' +
        (publicAccess ? '<div class="form-item"><label>公共 HTTPS 地址</label><div class="mono" style="overflow-wrap:anywhere">' + esc(result.url) + '</div></div>' +
          '<div class="form-item"><label>访问账号</label><div class="mono">' + esc(result.username) + '</div><div class="help">通过访问认证后，用数据库账号登录。</div></div>' +
          currentPasswordField("当前访问密码") +
          (result.settings.self_signed ? '<div class="help" style="margin-bottom:12px">公共入口使用自签名证书。</div>' : '') : '') +
        '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<button class="btn btn-sm btn-primary" data-act="open"' + (result.status === "running" ? '' : ' disabled') + '>通过面板访问</button>' +
        '<button class="btn btn-sm btn-plain" data-act="open-public"' + (result.status === "running" && publicAccess ? '' : ' disabled') + '>通过公共访问</button>' +
        (publicAccess ? '<button class="btn btn-sm btn-plain" data-act="password">修改访问密码</button>' : '') + '</div>';
      qs('[data-act="open"]', view).onclick = function() { self.openNativePMA(); };
      qs('[data-act="open-public"]', view).onclick = function() { self.openNativePMA("", "", "public"); };
      var toggle = qs('[data-act="public-access"]', view);
      toggle.onchange = async function() {
        var enabled = toggle.checked;
        if (enabled) {
          toggle.checked = false;
          accessDialog(result);
          return;
        }
        toggle.disabled = true;
        try { await setPublicAccess(enabled); }
        catch (e) { toggle.checked = publicAccess; toggle.disabled = false; toast(e.message, "error"); }
      };
      if (publicAccess) {
        hidePassword = bindCurrentPassword(qs("[data-current-password]", view),
          function() { return api(base + "/access-password"); },
          "旧版只保存了密码哈希，请修改一次访问密码后再查看。");
        qs('[data-act="password"]', view).onclick = function() { accessDialog(); };
      }
      upgrade.disabled = result.status === "missing" || !result.version;
    }
    function accessDialog(options) {
      if (hidePassword) hidePassword();
      var pm = openLayer({title: options ? "启用 phpMyAdmin 公共访问" : "修改 phpMyAdmin 访问密码", width: 470,
        body: (options ? '<div class="form-item required"><label for="pma-public-port">HTTPS 端口</label><input class="input" id="pma-public-port" type="number" min="1" max="65535" value="' + esc(options.settings.port) + '"></div>' : '') +
          (!options || !options.public_password_configured ? '<div class="form-item required"><label for="pma-new-password">访问密码</label><input class="input" id="pma-new-password" type="password" autocomplete="new-password" minlength="12" maxlength="72"></div>' : ''),
        footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-primary" data-act="save">保存</button>',
        onClose: function() { if (input) input.value = ""; }
      });
      var input = qs("#pma-new-password", pm.el);
      var port = qs("#pma-public-port", pm.el);
      qs('[data-act="no"]', pm.el).onclick = pm.close;
      qs('[data-act="save"]', pm.el).onclick = async function() {
        var password = input ? input.value : "";
        if (input && password.length < 12) { toast("访问密码至少 12 位", "error"); return; }
        if (port && (!port.value || !port.checkValidity())) { toast("请输入有效的 HTTPS 端口", "error"); return; }
        this.disabled = true;
        try {
          if (options) await setPublicAccess(true, password, Number(port.value));
          else {
            await api(base + "/access-password", {method: "POST", body: {password: password}});
            toast("访问密码已更新");
          }
          pm.close();
        } catch (e) { toast(e.message, "error", 6000); }
        finally { this.disabled = false; }
      };
    }
    load();
  },
  installNativePMADialog(el, instance) {
    var self = this, upgrading = !!instance;
    var current = upgrading && instance.params ? instance.params.Version : "";
    var m = modal({
      title: upgrading ? "升级原生 phpMyAdmin" : "安装原生 phpMyAdmin", width: 560,
      body: '<div class="form-item"><label>官方正式版</label><div class="mono" id="pma-official-version">正在获取…</div><div class="help" id="pma-install-help"></div></div>' +
        (upgrading ? '<div class="help">当前版本 ' + esc(current || "-") + '。升级会短暂重启 phpMyAdmin 的 PHP-FPM 服务。</div>' :
          '<div class="form-item required"><label for="pma-php">原生 PHP 版本</label><select class="select" id="pma-php" disabled></select></div>' +
          '<div class="form-item"><label class="radio-line"><input id="pma-public" type="checkbox"> 启用公共访问</label></div><div id="pma-public-fields" hidden>' +
          '<div class="form-item required"><label for="pma-host">访问域名或 IP</label><input class="input" id="pma-host" value="' + esc(location.hostname.replace(/^\[|\]$/g, "")) + '"></div>' +
          '<div class="form-item required"><label for="pma-port">HTTPS 端口</label><input class="input" id="pma-port" type="number" min="1" max="65535" value="8082"><div class="help">优先使用匹配的面板证书，否则生成自签名证书。</div></div>' +
          '<div class="form-item required"><label for="pma-password">访问密码</label><input class="input" id="pma-password" type="password" autocomplete="new-password" minlength="12" maxlength="72" placeholder="至少 12 位"><div class="help">访问用户名为 phpmyadmin。随后使用 MySQL 或 MariaDB 账号登录。</div></div></div>'),
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-plain" data-act="retry">刷新</button><button class="btn btn-primary" data-act="yes" disabled>' + (upgrading ? '开始升级' : '开始安装') + '</button>'
    });
    var version = "", ready = false;
    var label = qs("#pma-official-version", m.el), help = qs("#pma-install-help", m.el);
    var retry = qs('[data-act="retry"]', m.el), submit = qs('[data-act="yes"]', m.el);
    async function load() {
      retry.disabled = submit.disabled = true;
      help.textContent = "";
      label.textContent = "正在获取…";
      try {
        var results = await Promise.all([api("/apps/phpmyadmin/versions"), upgrading ? [] : api("/apps/instances")]);
        version = results[0].version;
        label.textContent = version || "暂不可用";
        ready = !!version && (!upgrading || self.isNewerVersion(version, current));
        if (upgrading && !ready) help.textContent = "已是当前官方正式版。";
        if (!upgrading) {
          var select = qs("#pma-php", m.el);
          var runtimes = results[1].filter(function(r) { return /^php[0-9]+$/.test(r.key) && r.install_mode === "native" && r.params.Minor && r.status !== "missing"; });
          runtimes.sort(function(a, b) { return a.params.Minor.localeCompare(b.params.Minor, undefined, {numeric: true}); });
          select.innerHTML = runtimes.map(function(r) { return '<option value="' + esc(r.params.Minor) + '">PHP ' + esc(r.params.Version) + '</option>'; }).join("");
          select.disabled = !runtimes.length;
          var nginx = results[1].some(function(r) { return r.key === "nginx" && r.install_mode === "native" && r.status === "running"; });
          if (!runtimes.length || !nginx) {
            help.textContent = "请先安装原生 PHP 和原生 Nginx，并启动 Nginx。";
            ready = false;
          }
          var port = qs("#pma-port", m.el);
          if (port.value === "8082" && results[1].some(function(r) { return r.key === "phpmyadmin" && ((r.params && r.params.Port) || "8082") === "8082"; })) port.value = "8083";
        }
        submit.disabled = !ready;
      } catch (e) { label.textContent = "版本获取失败"; help.textContent = e.message; }
      finally { retry.disabled = false; }
    }
    qs('[data-act="no"]', m.el).onclick = m.close;
    retry.onclick = load;
    if (!upgrading) qs("#pma-public", m.el).onchange = function() { qs("#pma-public-fields", m.el).hidden = !this.checked; };
    submit.onclick = async function() {
      if (!ready || submit.disabled) return;
      var params = {Version: version};
      if (upgrading) params.UpgradeKey = instance.key;
      else {
        params.PHP = qs("#pma-php", m.el).value;
        params.Host = qs("#pma-host", m.el).value.trim();
        var port = qs("#pma-port", m.el);
        params.Port = port.value;
        var publicAccess = qs("#pma-public", m.el).checked;
        params.PublicAccess = String(publicAccess);
        params.AccessPassword = publicAccess ? qs("#pma-password", m.el).value : "";
        if (publicAccess && (!params.Host || !port.value || !port.checkValidity() || params.AccessPassword.length < 12)) {
          toast("请填写访问地址、有效端口和至少 12 位的访问密码", "error");
          return;
        }
      }
      retry.disabled = submit.disabled = true;
      try {
        var task = await api("/apps/install", {method: "POST", body: {key: "phpmyadmin", params: params}});
        m.close();
        taskModal(task.id, function() { self.render(el); });
      } catch (e) {
        retry.disabled = submit.disabled = false;
        toast(e.message, "error", 6000);
      }
    };
    load();
  },
  redisRequest(action, body) {
    return api("/apps/instances/redis-native/runtime/" + action, {method: "POST", body: body || {}});
  },
  redisSnapshotDialog() {
    var self = this;
    var layer = openLayer({
      title: "Redis RDB 快照", width: 500,
      body: '<div id="redis-rdb-info" role="status"></div><p class="help">Redis 将当前实例的所有逻辑库写入同一个快照文件，每次生成会替换上一个快照。</p>',
      footer: '<button class="btn btn-plain" data-act="refresh">刷新</button><button class="btn btn-plain" data-act="download" disabled>下载快照</button><button class="btn btn-primary" data-act="create">生成快照</button>'
    });
    var info = qs("#redis-rdb-info", layer.el), download = qs('[data-act="download"]',layer.el);
    async function load() {
      try {
        var data = await self.redisRequest("snapshot-info");
        info.textContent = data.available ? new Date(data.modified_at).toLocaleString() + " · " + fmtBytes(data.size) : "暂无 RDB 快照";
        download.disabled = !data.available;
      } catch (e) { info.textContent = e.message; }
    }
    qs('[data-act="refresh"]',layer.el).onclick = load;
    qs('[data-act="create"]',layer.el).onclick = async function() {
      this.disabled = true;
      try {
        await self.redisRequest("snapshot");
        toast("快照已在后台生成，可刷新查看");
      } catch (e) { toast(e.message,"error"); }
      finally { this.disabled = false; }
    };
    download.onclick = async function() {
      try {
        var response = await fetch("/api/v1/apps/redis/snapshot", {headers:{Authorization:"Bearer " + localStorage.getItem(TOKEN_KEY)}});
        if (!response.ok) throw new Error("无法下载 Redis 快照");
        var link = document.createElement("a");
        link.href = URL.createObjectURL(await response.blob());
        link.download = "redis-dump.rdb";
        link.click();
        setTimeout(function() { URL.revokeObjectURL(link.href); }, 1000);
      } catch (e) { toast(e.message,"error"); }
    };
    load();
  },
  installNativeFTPDialog(el, instance) {
    var self = this, latest;
    var m = modal({
      title: instance ? "升级 Pure-FTPd" : "安装 Pure-FTPd",
      body: '<p id="ftp-release" class="help" role="status"></p>' +
        '<div class="form-item"><label for="ftp-install-port">FTP 控制端口</label>' +
        '<input type="number" class="input" id="ftp-install-port" value="21" min="1" max="65535" required></div>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button>' +
        '<button class="btn btn-plain" data-act="refresh">刷新版本</button>' +
        '<button class="btn btn-primary" data-act="install" disabled>' + (instance ? "升级" : "安装") + '</button>'
    });
    var state = qs("#ftp-release", m.el), port = qs("#ftp-install-port", m.el);
    var install = qs('[data-act="install"]', m.el), refresh = qs('[data-act="refresh"]', m.el);
    async function load() {
      install.disabled = refresh.disabled = true;
      state.textContent = "正在查询官方正式版…";
      try {
        var data = await api("/apps/pure-ftpd/versions");
        if (!state.isConnected) return;
        latest = data.latest;
        if (data.retained_port) port.value = data.retained_port;
        port.readOnly = !!data.retained_port || !!instance;
        var newer = !instance || self.isNewerVersion(latest, data.installed);
        state.textContent = (instance ? "当前版本 " + data.installed + " · " : "") +
          "官方正式版 " + latest + (newer ? "" : " · 已是最新版本");
        install.disabled = !newer;
      } catch (e) { state.textContent = e.message; }
      finally { refresh.disabled = false; }
    }
    qs('[data-act="close"]', m.el).onclick = m.close;
    refresh.onclick = load;
    install.onclick = async function() {
      if (!latest || !port.reportValidity()) return;
      install.disabled = true;
      try {
        var task = await api("/apps/install", {method:"POST", body:{key:"pure-ftpd", params:{
          Version:latest, Port:port.value, UpgradeKey:instance ? instance.key : ""
        }}});
        m.close();
        taskModal(task.id || task.task_id, function() { self.render(el); });
      } catch (e) { toast(e.message, "error"); install.disabled = false; }
    };
    load();
  },
  ftpConnectionDialog(data, account) {
    const details = "FTP 显式 TLS\n主机 " + location.hostname + "\n端口 " + data.settings.port +
      (account ? "\n用户名 " + account.name : "") +
      (data.fingerprint ? "\n证书 SHA-256 " + data.fingerprint.match(/.{1,2}/g).join(":") : "") +
      (data.tls_public_key_pin ? "\nFTPS 公钥指纹 " + data.tls_public_key_pin : "");
    let hidePassword;
    const layer = openLayer({
      title:"连接信息", width:560, body:'<pre class="am-raw">' + esc(details) + '</pre>' +
        (account ? currentPasswordField() : ""),
      footer:'<button class="btn btn-plain" data-act="close">关闭</button>',
      onClose:function() { if (hidePassword) hidePassword(); }
    });
    if (account) {
      hidePassword = bindCurrentPassword(qs("[data-current-password]", layer.el), function() {
        return api("/apps/instances/pure-ftpd-native/runtime/account-password", {method:"POST", body:{name:account.name}});
      }, "此账号仅保存了密码哈希，请在「编辑」中设置新密码。");
    }
    qs('[data-act="close"]', layer.el).onclick = layer.close;
  },
  nativeFTPManagerDialog(instance, pageEl, site, onClose) {
    var self = this, appURL = "/apps/instances/" + encodeURIComponent(instance.key);
    var runtimeURL = appURL + "/runtime";
    var tabs = {service:"服务", accounts:"用户管理", ports:"端口配置", config:"配置文件", logs:"日志管理"};
    var seq = 0;
    var m = (site ? openLayer : modal)({
      title:site ? "FTP 账号 · " + site.alias : "应用管理 · Pure-FTPd", width:850,
      body:(site ? '' : '<div class="hub-tabs">' + Object.keys(tabs).map(function(key) {
        return '<button type="button" class="hub-tab" data-ftp-tab="' + key + '">' + tabs[key] + '</button>';
      }).join("") + '</div>') + '<div id="ftp-view"></div>',
      footer:'<button class="btn btn-plain" data-act="close">关闭</button>',
      onClose:function() { seq++; if (onClose) onClose(); }
    });
    var view = qs("#ftp-view", m.el);
    qs('[data-act="close"]', m.el).onclick = m.close;
    function post(path, body) {
      return api(path, {method:"POST", body:body || {}, timeout:0});
    }
    function info(label, value) {
      return '<div class="am-info-row"><div class="am-info-label">' + label +
        '</div><div class="am-info-val mono">' + esc(value || "—") + '</div></div>';
    }
    async function run(button, path, data, tab, id, message) {
      if (id !== seq) return false;
      button.disabled = true;
      try {
        await post(path, data);
        if (message) toast(message);
        if (id === seq) show(tab);
        return true;
      } catch (e) {
        toast(e.message, "error");
        return false;
      } finally { button.disabled = false; }
    }
    function service(data, id) {
      var state = {running:"运行中", exited:"已停止", missing:"安装异常"}[data.status];
      view.innerHTML = info("服务状态", state) + info("当前版本", data.version) +
        info("连接方式", "FTP 显式 TLS · " + location.hostname + ":" + data.settings.port) +
        '<div class="am-ops">' + (data.status === "running"
          ? '<button class="btn btn-plain btn-sm" data-ftp-act="stop">停止</button><button class="btn btn-plain btn-sm" data-ftp-act="restart">重启</button>'
          : '<button class="btn btn-plain btn-sm" data-ftp-act="start">启动</button>') +
        '<button class="btn btn-plain btn-sm" id="ftp-connect">连接信息</button>' +
        '<button class="btn btn-plain btn-sm" id="ftp-upgrade">检查版本 / 升级</button></div>';
      qsa("[data-ftp-act]", view).forEach(function(button) {
        button.onclick = async function() {
          var action = button.dataset.ftpAct;
          if (action !== "start" && !(await confirmDlg("此操作会中断当前 FTP 连接，确定继续？"))) return;
          if (await run(button, appURL + "/" + action, {}, "service", id)) self.render(pageEl);
        };
      });
      qs("#ftp-connect", view).onclick = function() { self.ftpConnectionDialog(data); };
      qs("#ftp-upgrade", view).onclick = function() { m.close(); self.installNativeFTPDialog(pageEl, instance); };
    }
    async function accountDialog(account, id) {
      var layer = openLayer({
        title:account ? "编辑 FTP 账号" : "添加 FTP 账号", width:540,
        body:'<form id="ftp-account-form"><div class="form-item"><label for="ftp-user">用户名</label>' +
          '<input class="input mono" id="ftp-user" name="username" maxlength="32" required' + (account ? ' readonly' : '') + '></div>' +
          '<div class="form-item"><label for="ftp-password">' + (account ? "新密码（留空保留原密码）" : "密码") +
          '</label><input type="password" class="input" id="ftp-password" name="password" autocomplete="new-password"' + (account ? '' : ' required') +
          '><div class="help">设置后可在「连接信息」中查看和复制密码。</div></div>' +
          '<div class="form-item"><label for="ftp-home">根目录</label><select class="select" id="ftp-home" name="site" disabled>' +
          '<option value="">FTP 专用目录（自动创建）</option></select><div class="help" id="ftp-home-help">网站根目录沿用服务器文件权限。</div></div></form>',
        footer:'<button class="btn btn-plain" data-act="close">取消</button>' +
          '<button class="btn btn-primary" form="ftp-account-form" type="submit" disabled>保存</button>'
      });
      var form = qs("form", layer.el), button = qs('[type="submit"]', layer.el);
      form.elements.username.value = account ? account.name : "";
      qs('[data-act="close"]', layer.el).onclick = layer.close;
      form.onsubmit = async function(e) {
        e.preventDefault();
        var values = {name:form.elements.username.value.trim(), password:form.elements.password.value, site_id:form.elements.site.value};
        if (await run(button, runtimeURL + (account ? "/account-edit" : "/account-add"), values, "accounts", id, "FTP 账号已保存")) layer.close();
      };
      if (site) {
        form.elements.site.replaceChildren(new Option((site.alias || site.domain) + " · " + site.root, site.id));
        button.disabled = false;
        return;
      }
      try {
        var sites = await api("/websites");
        sites.forEach(function(site) {
          form.elements.site.add(new Option((site.alias || site.domain) + " · " + site.root, site.id));
        });
        if (account && account.site_id && !sites.some(function(site) { return site.id === account.site_id; })) {
          form.elements.site.add(new Option("原网站已移除，请选择根目录", account.site_id));
        }
        if (account) form.elements.site.value = account.site_id || "";
        form.elements.site.disabled = button.disabled = false;
      } catch (e) { qs("#ftp-home-help", layer.el).textContent = e.message; }
    }
    function accounts(data, id) {
      var accounts = (data.accounts || []).filter(a => !site || a.site_id === site.id);
      view.innerHTML = '<div class="store-toolbar" style="margin-bottom:12px"><button class="btn btn-primary" id="ftp-add">添加 FTP 账号</button>' +
        '<input class="input" id="ftp-search" aria-label="搜索 FTP 用户名" placeholder="搜索用户名"></div><div id="ftp-account-list"></div>';
      var list = qs("#ftp-account-list", view), filter = qs("#ftp-search", view);
      function rows() {
        var visible = accounts.filter(function(a) { return a.name.toLowerCase().includes(filter.value.trim().toLowerCase()); });
        list.innerHTML = visible.length ? '<div class="table-wrap"><table class="table"><thead><tr><th>用户名</th><th>状态</th><th>根目录</th><th>操作</th></tr></thead><tbody>' +
          visible.map(function(a, i) {
            return '<tr><td class="mono">' + esc(a.name) + '</td><td>' + stateTag(a.enabled,"已启用","已停用") + '</td>' +
              '<td><a class="mono" data-ftp-home href="#/files?path=' + esc(encodeURIComponent(a.home)) + '">' + esc(a.home) + '</a></td>' +
              '<td><div class="am-ops">' + Object.entries({connect:"连接信息", edit:"编辑", log:"传输日志", toggle:a.enabled ? "停用" : "启用", delete:"删除"}).map(function(pair) {
                return '<button class="btn btn-xs ' + (pair[0] === "delete" ? "btn-danger-plain" : "btn-plain") +
                  '" data-ftp-row="' + i + '" data-op="' + pair[0] + '">' + pair[1] + '</button>';
              }).join("") + '</div></td></tr>';
          }).join("") + '</tbody></table></div>' : '<p class="help">' + (accounts.length ? "没有匹配的账号" : "暂无 FTP 账号") + '</p>';
        qsa("[data-ftp-home]", list).forEach(function(link) { link.onclick = m.close; });
        qsa("[data-ftp-row]", list).forEach(function(button) {
          button.onclick = async function() {
            var a = visible[Number(button.dataset.ftpRow)], action = button.dataset.op;
            if (action === "connect") return self.ftpConnectionDialog(data, a);
            if (action === "edit") return accountDialog(a, id);
            if (action === "log") return accountLog(a);
            if (action === "delete" && !(await confirmDlg("删除 FTP 账号 <b>" + esc(a.name) + "</b>？目录和文件会保留。", {danger:true}))) return;
            run(button, runtimeURL + "/account-" + action, {name:a.name, enabled:!a.enabled}, "accounts", id,
              action === "toggle" && a.enabled ? "已停用，新登录将被拒绝" : "FTP 账号已更新");
          };
        });
      }
      filter.oninput = rows;
      qs("#ftp-add", view).onclick = function() { accountDialog(null, id); };
      rows();
    }
    function settings(data, tab, id) {
      var port = tab === "ports";
      var fields = port
        ? [["port","控制端口",1,65535], ["passive_first","被动端口起点",1024,65535], ["passive_last","被动端口终点",1024,65535], ["passive_ip","被动模式公网 IPv4（可选）"]]
        : [["max_clients","最大连接数",1,500], ["max_per_ip","单 IP 最大连接数",1,500], ["idle_minutes","空闲超时（分钟）",1,120]];
      view.innerHTML = '<form id="ftp-settings"><div class="form-grid">' + fields.map(function(field) {
        return '<div class="form-item"><label for="ftp-' + field[0] + '">' + field[1] + '</label><input class="input" id="ftp-' +
          field[0] + '" name="' + field[0] + '"' +
          (field.length > 2 ? ' type="number" min="' + field[2] + '" max="' + field[3] + '" required' : '') + '></div>';
      }).join("") + '</div>' + (port ? '<p class="help">远程使用时，防火墙和 NAT 需要允许控制端口及被动端口范围。</p>' :
        '<div class="form-item"><label for="ftp-conf">当前配置文件</label><p class="help mono">' + esc(data.path) +
        '</p><textarea class="textarea mono" id="ftp-conf" rows="10" readonly>' + esc(data.config) + '</textarea></div>') +
        '<button class="btn btn-primary" type="submit">保存设置</button></form>';
      var form = qs("#ftp-settings", view);
      fields.forEach(function(field) { form.elements[field[0]].value = data.settings[field[0]]; });
      form.onsubmit = async function(event) {
        event.preventDefault();
        if (data.status === "running" && !(await confirmDlg("保存后将重启服务并中断当前 FTP 连接，确定继续？"))) return;
        var values = {};
        fields.forEach(function(field) {
          var input = form.elements[field[0]];
          values[field[0]] = input.type === "number" ? input.valueAsNumber : input.value.trim();
        });
        run(qs('[type="submit"]', form), runtimeURL + (port ? "/ports" : "/limits"), values, tab, id, "Pure-FTPd 设置已保存");
      };
    }
    function logs(id) {
      view.innerHTML = '<div class="am-ops"><select class="select" id="ftp-log-kind" aria-label="日志类型" style="width:auto">' +
        '<option value="service-log">服务日志</option><option value="transfer-log">传输日志</option></select>' +
        '<button class="btn btn-plain btn-sm" id="ftp-log-refresh">刷新</button></div><pre class="am-raw" id="ftp-log-content" tabindex="0" style="max-height:45vh"></pre>';
      var kind = qs("#ftp-log-kind", view), content = qs("#ftp-log-content", view), revision = 0;
      async function refresh() {
        var current = ++revision;
        content.textContent = "加载中…";
        try {
          var result = await api(runtimeURL + "/" + kind.value, {method:"POST", body:{}});
          if (id === seq && current === revision) {
            content.textContent = result.content || "暂无日志";
            content.scrollTop = content.scrollHeight;
          }
        } catch (e) { if (id === seq && current === revision) content.textContent = e.message; }
      }
      kind.onchange = qs("#ftp-log-refresh", view).onclick = refresh;
      refresh();
    }
    function accountLog(account) {
      const layer = openLayer({
        title: "FTP 传输日志 · " + account.name, width: 760,
        body: '<pre class="am-raw" tabindex="0" style="max-height:45vh"></pre>',
        footer: '<button class="btn btn-plain" data-act="refresh">刷新</button><button class="btn btn-plain" data-act="close">关闭</button>',
      });
      const content = qs("pre", layer.el), refresh = qs('[data-act="refresh"]', layer.el);
      refresh.onclick = async () => {
        refresh.disabled = true;
        content.textContent = "加载中…";
        try {
          const result = await post(runtimeURL + "/transfer-log", {name: account.name});
          content.textContent = result.content || "暂无该账号的传输记录";
          content.scrollTop = content.scrollHeight;
        } catch (e) { content.textContent = e.message; }
        finally { refresh.disabled = false; }
      };
      qs('[data-act="close"]', layer.el).onclick = layer.close;
      refresh.click();
    }
    async function show(tab) {
      var id = ++seq;
      qsa("[data-ftp-tab]", m.el).forEach(function(button) {
        var active = button.dataset.ftpTab === tab;
        button.classList.toggle("active", active);
        button.setAttribute("aria-pressed", active);
      });
      view.innerHTML = '<div class="boot-loading" style="height:65px"><div class="spinner"></div></div>';
      if (tab === "logs") return logs(id);
      try {
        var data = await api(runtimeURL);
        if (id !== seq) return;
        if (tab === "service") service(data, id);
        else if (tab === "accounts") accounts(data, id);
        else settings(data, tab, id);
      } catch (e) { if (id === seq) view.innerHTML = emptyState("warn", "读取 Pure-FTPd 失败", e.message); }
    }
    qsa("[data-ftp-tab]", m.el).forEach(function(button) {
      button.onclick = function() { show(button.dataset.ftpTab); };
    });
    show(site ? "accounts" : "service");
  },
  nativeRedisManagerDialog(instance, pageEl) {
    var self = this, url = "/apps/instances/" + encodeURIComponent(instance.key) + "/runtime";
    var tabs = {service:"服务", version:"版本切换", performance:"性能调整", config:"配置文件", load:"负载状态", persistence:"持久化", logs:"日志"};
    var seq = 0, timer, tab, dirty;
    var m = modal({
      title:"应用管理 · Redis",width:850,
      body:'<div class="hub-tabs">' + Object.keys(tabs).map(function(key) {
        return '<button type="button" class="hub-tab" data-redis-tab="' + key + '">' + tabs[key] + '</button>';
      }).join("") + '<a class="hub-tab" href="#/databases" id="redis-key-entry">键管理</a></div><div id="native-redis-view"></div>',
      footer:'<button class="btn btn-plain" data-act="close">关闭</button>',
      onClose:function() { clearTimeout(timer); seq++; }
    });
    var view = qs("#native-redis-view",m.el);
    function confirmExit() { return !dirty || !dirty() ? Promise.resolve(true) : confirmDlg("有未保存的 Redis 配置，确定放弃吗？",{danger:true}); }
    m.setVeto(function() {
      if (!dirty || !dirty()) return false;
      confirmExit().then(function(ok) { if (ok) m.doClose(); }); return true;
    });
    qs('[data-act="close"]',m.el).onclick = m.close;
    qs("#redis-key-entry",m.el).onclick = async function(e) {
      e.preventDefault();
      if (await confirmExit()) { PAGES.databases.tab = {key:"redis-native"}; m.doClose(); location.hash = "#/databases"; }
    };
    function info(label,value) {
      return '<div class="am-info-row"><div class="am-info-label">' + esc(label) + '</div><div class="am-info-val mono" style="overflow-wrap:anywhere">' + esc(String(value || "—")) + '</div></div>';
    }
    async function task(request,button,id) {
      button.disabled = true;
      try {
        var data = await request();
        taskModal(data.task_id || data.id,function(status) {
          if (status === "success" && id === seq) show(tab);
        });
      } catch (e) { if (id === seq) toast(e.message,"error"); }
      finally { button.disabled = false; }
    }
    function formFields(fields) {
      return fields.map(function(field) {
        var id = "redis-setting-" + field.key;
        var options = {
          "maxmemory-policy":["noeviction","allkeys-lru","allkeys-lfu","allkeys-random","volatile-lru","volatile-lfu","volatile-random","volatile-ttl"],
          appendfsync:["always","everysec","no"],rdbcompression:["yes","no"]
        }[field.key];
        if (options && field.value && !options.includes(field.value)) options.push(field.value);
        var control = options
          ? '<select class="select" name="' + field.key + '" id="' + id + '"><option value="">默认（' + esc(field.default) + '）</option>' + options.map(function(option) { return '<option value="' + esc(option) + '">' + esc(option) + '</option>'; }).join("") + '</select>'
          : '<input class="input mono" name="' + esc(field.key) + '" id="' + esc(id) + '" placeholder="' + esc(field.default) + '">';
        return '<div class="form-item"><label for="' + esc(id) + '">' + esc(field.label) + ' <small class="mono">' + esc(field.key) + '</small></label>' + control + '</div>';
      }).join("");
    }
    async function show(next) {
      clearTimeout(timer);
      var id = ++seq;
      tab = next;
      dirty = null;
      qsa("[data-redis-tab]",m.el).forEach(function(button) {
        var active = button.dataset.redisTab === next;
        button.classList.toggle("active",active);
        button.setAttribute("aria-pressed",active);
      });
      view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
      if (next === "load") {
        async function poll() {
          if (seq !== id || !view.isConnected) return;
          try {
            var data = await api(url), metrics = data.metrics || {};
            if (seq !== id) return;
            if (data.status !== "running" || data.metrics_error) {
              view.innerHTML = emptyState("warn","无法读取 Redis 状态",data.metrics_error || "请先启动 Redis");
            } else {
              var fields = {used_memory_human:"已用内存",used_memory_peak_human:"峰值内存",connected_clients:"客户端连接",blocked_clients:"阻塞客户端",instantaneous_ops_per_sec:"每秒操作",total_commands_processed:"累计命令",total_connections_received:"累计连接",keyspace_hits:"键命中",keyspace_misses:"键未命中",evicted_keys:"淘汰键",expired_keys:"过期键"};
              view.innerHTML = '<div class="am-status-grid">' + Object.keys(fields).map(function(key) {
                return '<div class="am-st-cell"><b>' + esc(metrics[key] || "—") + '</b><span>' + fields[key] + '</span></div>';
              }).join("") + '</div><p class="help">每 4 秒刷新</p>';
            }
          } catch (e) { if (seq === id) view.innerHTML = emptyState("warn","读取失败",e.message); }
          if (seq === id && view.isConnected) timer = setTimeout(poll,4000);
        }
        poll(); return;
      }
      try {
        if (next === "service" || next === "version") {
          var data = await api(url);
          if (seq !== id) return;
          if (next === "version") {
            view.innerHTML = info("当前版本",data.version) + '<button class="btn btn-primary btn-sm" id="redis-upgrade">检查官方版本 / 升级</button>';
            qs("#redis-upgrade",view).onclick = function() { m.doClose(); self.installNativeRedisDialog(pageEl,instance); };
          } else {
            var running = data.status === "running";
            view.innerHTML = info("服务状态",running ? "运行中" : data.status === "missing" ? "安装异常" : "已停止") +
              info("本机连接地址",data.host + ":" + data.port) + info("数据目录",data.data_dir) + info("进程守护","systemd 在服务异常退出时重启") +
              '<div class="am-ops"><button class="btn btn-sm btn-plain" data-redis-service="' + (running ? "stop" : "start") + '">' + (running ? "停止" : "启动") + '</button>' +
              (running ? '<button class="btn btn-sm btn-plain" data-redis-service="restart">重启并应用配置</button>' : '') +
              '<button class="btn btn-sm btn-plain" id="redis-password">修改访问密码</button></div>';
            qsa("[data-redis-service]",view).forEach(function(button) {
              button.onclick = async function() {
                var action = button.dataset.redisService;
                if (action !== "start" && !(await confirmDlg("此操作会中断 Redis 客户端连接，确定继续？",{danger:true}))) return;
                if (seq === id) task(function() { return api("/apps/instances/redis-native/" + action,{method:"POST",body:{}}); },button,id);
              };
            });
            qs("#redis-password",view).onclick = async function() {
              var values = await promptDlg("修改 Redis 访问密码（服务运行中会重启）",[{key:"password",label:"新密码",required:true,type:"password",placeholder:"至少 8 字节"}]);
              if (values && seq === id) task(function() { return self.redisRequest("password",values); },this,id);
            };
          }
          return;
        }
        var result = await self.redisRequest(next);
        if (seq !== id) return;
        if (next === "logs") {
          view.innerHTML = '<p class="help">最近 120 行服务日志</p><pre class="am-raw">' + esc(result.logs || "暂无日志") + '</pre><button class="btn btn-plain btn-sm" id="redis-log-refresh">刷新</button>';
          qs("#redis-log-refresh",view).onclick = function() { show("logs"); };
          return;
        }
        var raw = next === "config";
        var help = raw ? esc(result.path) + " · 保存前校验配置。监听地址、认证文件和数据路径由面板管理。"
          : next === "persistence" ? 'AOF 保持启用。RDB 规则按“秒数 写入次数”成对填写，填两个半角引号关闭自动快照。' : "内存上限支持 mb、gb 等单位。修改淘汰策略可能导致缓存键被淘汰。";
        view.innerHTML = '<form id="redis-settings-form"><p class="help">' + help + '</p>' +
          (raw ? '<textarea name="content" class="textarea mono" aria-label="redis.conf" rows="18" spellcheck="false"></textarea>' : '<div class="form-grid">' + formFields(result) + '</div>') +
          '<div class="am-ops" style="margin-top:12px"><button type="submit" class="btn btn-primary btn-sm">保存配置</button>' +
          (next === "persistence" ? '<button type="button" class="btn btn-plain btn-sm" id="redis-rdb-open">RDB 快照</button>' : '') + '</div></form>';
        var form = qs("#redis-settings-form",view);
        if (raw) form.elements.content.value = result.content;
        else result.forEach(function(field) { form.elements[field.key].value = field.value; });
        function changes() {
          var values = {};
          result.forEach(function(field) {
            var value = form.elements[field.key].value.trim();
            if (value !== field.value) values[field.key] = value;
          });
          return values;
        }
        dirty = function() { return raw ? form.elements.content.value !== result.content : Object.keys(changes()).length > 0; };
        form.onsubmit = async function(e) {
          e.preventDefault();
          if (!dirty()) { toast("配置未修改"); return; }
          if (await confirmDlg("保存后会重启运行中的 Redis，确定继续？",{danger:true}) && seq === id) {
            task(function() { return self.redisRequest(next + "-save",raw ? {content:form.elements.content.value} : {settings:changes()}); },qs('button[type="submit"]',form),id);
          }
        };
        if (next === "persistence") qs("#redis-rdb-open",view).onclick = function() { self.redisSnapshotDialog(); };
      } catch (e) { if (seq === id) view.innerHTML = emptyState("warn","加载失败",e.message); }
    }
    qsa("[data-redis-tab]",m.el).forEach(function(button) {
      button.onclick = async function() { if (tab !== this.dataset.redisTab && await confirmExit() && this.isConnected) show(this.dataset.redisTab); };
    });
    show("service");
  },
  installNativeRedisDialog(el, instance, sideBySide) {
    var self = this, upgrading = !!instance;
    var current = upgrading && instance.params ? instance.params.Version || "" : "";
    var m = modal({
      title: upgrading ? "升级原生 Redis" : "安装原生 Redis", width: 540,
      body: '<div class="form-item required"><label for="native-redis-version">官方版本</label><select class="select" id="native-redis-version" disabled></select><div class="help" id="native-redis-help"></div></div>' +
        (upgrading ? '<div class="help">当前版本 ' + esc(current) + '。编译完成后，运行中的服务会暂停以复制数据并切换版本。</div>' :
          '<div class="form-item required"><label for="native-redis-port">本机端口</label><input class="input" id="native-redis-port" type="number" min="1" max="65535" value="' + (sideBySide ? "6380" : "6379") + '"><div class="help">服务监听 127.0.0.1，默认启用 AOF。</div></div>' +
          '<div class="form-item required" id="native-redis-password-row"><label for="native-redis-password">访问密码</label><input class="input" id="native-redis-password" type="password" autocomplete="new-password" placeholder="至少 8 位"></div>' +
          (sideBySide ? '<div class="help">原生实例使用独立的数据目录。</div>' : "")),
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-plain" data-act="retry">刷新版本</button><button class="btn btn-primary" data-act="yes" disabled>' + (upgrading ? "开始升级" : "开始安装") + '</button>'
    });
    var select = qs("#native-redis-version", m.el), help = qs("#native-redis-help", m.el);
    var retry = qs('[data-act="retry"]', m.el), submit = qs('[data-act="yes"]', m.el);
    var port = qs("#native-redis-port", m.el), retained = "";
    async function load() {
      retry.disabled = select.disabled = submit.disabled = true;
      help.textContent = "正在查询 Redis 官方版本…";
      try {
        var result = await api("/apps/redis/versions");
        retained = result.retained_version || "";
        var releases = (result.releases || []).filter(function(v) {
          return !upgrading || (v.version.split(".")[0] === current.split(".")[0] && self.isNewerVersion(v.version, current));
        });
        select.replaceChildren();
        if (retained) {
          select.add(new Option(retained, retained));
          port.value = result.retained_port;
          port.disabled = true;
          qs("#native-redis-password-row", m.el).hidden = true;
          submit.textContent = "重新启用";
        } else {
          releases.forEach(function(v) { select.add(new Option(v.version, v.version)); });
        }
        if (!select.options.length) select.add(new Option("无可用更新", ""));
        select.disabled = !releases.length;
        submit.disabled = !select.value;
        help.textContent = retained ? "重新启用已有数据，继续使用原访问密码。" :
          !select.value ? "当前大版本没有更新的正式版。" : "通过官方 SHA-256 校验后在本机编译。";
      } catch (e) { help.textContent = e.message || "无法获取 Redis 官方版本"; }
      finally { retry.disabled = false; }
    }
    qs('[data-act="no"]', m.el).onclick = m.close;
    retry.onclick = load;
    submit.onclick = async function() {
      var params = {Version: select.value};
      if (upgrading) params.UpgradeKey = instance.key;
      else if (!retained) {
        var password = qs("#native-redis-password", m.el).value;
        if (!port.value || !port.checkValidity() || new TextEncoder().encode(password).length < 8) {
          toast("请输入有效端口和至少 8 个字节的密码", "error");
          return;
        }
        params.Port = port.value;
        params.Password = password;
      }
      retry.disabled = select.disabled = submit.disabled = true;
      try {
        var task = await api("/apps/install", {method: "POST", body: {key: "redis", params: params}});
        m.close();
        taskModal(task.id || task.task_id, function() { self.render(el); });
      } catch (e) {
        retry.disabled = submit.disabled = false;
        select.disabled = !!retained;
        toast(e.message || "无法启动 Redis 任务", "error");
      }
    };
    load();
  },
  nativeMySQLManagerDialog(instance, pageEl) {
    var self = this;
    var base = "/apps/instances/" + encodeURIComponent(instance.key) + "/runtime";
    var tabs = {service:"服务", config:"配置文件", storage:"存储位置", port:"端口配置", status:"当前状态", tuning:"性能调整", log:"错误日志", slow:"慢查询日志"};
    var tab, seq = 0, timer, dirty, pending = false;
    var m = modal({
      title: "应用管理 · MySQL", width: 880,
      body: '<div class="hub-tabs">' + Object.keys(tabs).map(function(key) {
        return '<button type="button" class="hub-tab" data-mysql-tab="' + key + '">' + tabs[key] + '</button>';
      }).join("") + '</div><div id="native-mysql-view"></div>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button><button class="btn btn-primary" data-act="upgrade">检查版本 / 升级</button>',
      onClose: function() { clearTimeout(timer); seq++; }
    });
    var view = qs("#native-mysql-view", m.el);
    function row(label, value) {
      return '<div class="am-info-row"><div class="am-info-label">' + esc(label) +
        '</div><div class="am-info-val mono" style="overflow-wrap:anywhere">' + esc(String(value || "—")) + '</div></div>';
    }
    function runtime(action, body) {
      return api(base + "/" + action, {method:"POST", body:body || {}});
    }
    async function confirmDiscard() {
      return !dirty || !dirty() || await confirmDlg("有未保存的 MySQL 设置，确定放弃吗？", {danger:true});
    }
    m.setVeto(function() {
      if (!dirty || !dirty()) return false;
      confirmDiscard().then(function(ok) { if (ok) m.doClose(); });
      return true;
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="upgrade"]', m.el).onclick = async function() {
      if (!(await confirmDiscard())) return;
      m.doClose();
      self.installNativeMySQLDialog(pageEl, instance);
    };
    async function save(action, body, button, prompt, id) {
      if (pending || !(await confirmDlg(prompt, {danger:true})) || id !== seq) return;
      pending = true;
      button.disabled = true;
      try {
        var task = await runtime(action, body);
        taskModal(task.task_id, function(status) {
          if (status === "success" && id === seq) openTab(tab);
        });
      } catch (e) {
        if (id === seq) toast(e.message, "error");
      } finally {
        if (id === seq) button.disabled = false;
        pending = false;
      }
    }
    function form(title, content, label) {
      view.innerHTML = '<form id="native-mysql-form"><p class="help">' + title + '</p>' +
        content + '<button type="submit" class="btn btn-primary btn-sm">' + label + '</button></form>';
      return qs("#native-mysql-form", view);
    }
    function pollStatus(id) {
      var previous;
      async function poll() {
        if (seq !== id || !view.isConnected) return;
        try {
          var data = await runtime("status");
          if (seq !== id) return;
          var c = data.counters, earlier = previous && previous.counters;
          var elapsed = previous && c.uptime >= earlier.uptime ? (data.sampled_at - previous.sampled_at) / 1000 : 0;
          function rate(keys) {
            if (elapsed <= 0 || keys.some(function(key) { return c[key] == null || earlier[key] == null || c[key] < earlier[key]; })) return "—";
            return (keys.reduce(function(sum, key) { return sum + c[key] - earlier[key]; }, 0) / elapsed).toFixed(1);
          }
          function number(key) { return c[key] == null ? "—" : c[key].toLocaleString(); }
          function ratio(part, total) {
            return Number.isFinite(part) && total > 0 ? (Math.max(0, part) * 100 / total).toFixed(2) + "%" : "—";
          }
          var metrics = [
            ["启动时间", c.uptime == null ? "—" : new Date(data.sampled_at - c.uptime * 1000).toLocaleString()],
            ["运行时长", c.uptime == null ? "—" : fmtUptime(c.uptime)],
            ["总连接次数", number("connections")], ["累计发送", fmtBytes(c.bytes_sent)], ["累计接收", fmtBytes(c.bytes_received)],
            ["每秒查询", rate(["questions"])], ["每秒显式提交与回滚", rate(["com_commit","com_rollback"])],
            ["已连接 / 峰值", number("threads_connected") + " / " + number("max_used_connections")],
            ["运行中的线程", number("threads_running")]
          ];
          var details = [
            ["线程缓存命中率", ratio(c.connections - c.threads_created, c.connections)],
            ["MyISAM 键缓存命中率", ratio(c.key_read_requests - c.key_reads, c.key_read_requests)],
            ["InnoDB 缓冲池命中率", ratio(c.innodb_buffer_pool_read_requests - c.innodb_buffer_pool_reads, c.innodb_buffer_pool_read_requests)],
            ["磁盘临时表比例", ratio(c.created_tmp_disk_tables, c.created_tmp_tables)],
            ["已打开的表", number("open_tables")], ["首表全扫描次数", number("select_scan")],
            ["无索引 JOIN 次数", number("select_full_join")], ["排序合并次数", number("sort_merge_passes")]
          ];
          if (c.qcache_hits != null) details.push(["查询缓存命中率", ratio(c.qcache_hits, c.qcache_hits + c.com_select)]);
          view.innerHTML = '<div class="am-status-grid">' + metrics.map(function(metric) {
            return '<div class="am-st-cell"><b>' + esc(String(metric[1])) + '</b><span>' + metric[0] + '</span></div>';
          }).join("") + '</div><p class="help">每 4 秒刷新' +
            (data.binlog_file ? ' · Binlog ' + esc(data.binlog_file) + ' · 位置 ' + esc(data.binlog_position || "—") : '') +
            '</p><div class="table-scroll"><table class="table"><thead><tr><th>指标</th><th>当前值</th></tr></thead><tbody>' +
            details.map(function(item) { return '<tr><td>' + esc(item[0]) + '</td><td>' + esc(item[1]) + '</td></tr>'; }).join("") +
            '</tbody></table></div>';
          previous = data;
        } catch (e) {
          if (seq !== id) return;
          previous = null;
          view.innerHTML = emptyState("warn", "暂时无法读取 MySQL 状态", e.message);
        }
        if (seq === id && view.isConnected) timer = setTimeout(poll, 4000);
      }
      poll();
    }
    async function openTab(next) {
      clearTimeout(timer);
      tab = next;
      dirty = null;
      var id = ++seq;
      qsa("[data-mysql-tab]", m.el).forEach(function(el) {
        var active = el.dataset.mysqlTab === tab;
        el.classList.toggle("active", active);
        el.setAttribute("aria-pressed", active ? "true" : "false");
      });
      view.innerHTML = '<div class="boot-loading" style="height:60px"><div class="spinner"></div></div>';
      if (tab === "status") { pollStatus(id); return; }
      try {
        if (tab === "service" || tab === "port") {
          var info = await api(base);
          if (id !== seq) return;
          if (tab === "service") {
            var state = {running:"运行中", exited:"已停止", missing:"安装异常"}[info.status];
            view.innerHTML = row("版本", info.version) + row("服务状态", state) +
              row("本机连接", "127.0.0.1:" + info.port) + row("Unix Socket", info.socket) +
              '<a class="btn btn-primary btn-sm" href="#/databases" id="native-mysql-db-link">数据库管理</a>';
            qs("#native-mysql-db-link", view).onclick = function() { PAGES.databases.tab = {key:instance.key}; m.doClose(); };
          } else {
            var portForm = form("MySQL 监听 127.0.0.1。改端口后，使用 TCP 的应用需要更新连接配置。",
              '<div class="form-item"><label for="mysql-new-port">本机端口</label><input class="input mono" id="mysql-new-port" name="port" required type="number" min="1" max="65535" value="' + esc(String(info.port || "")) + '"></div>', "保存端口");
            portForm.onsubmit = function(e) {
              e.preventDefault();
              var port = Number(portForm.elements.port.value);
              if (port === Number(info.port)) { toast("端口未修改"); return; }
              save("port-save", {port:port}, e.submitter, "变更端口会中断现有连接。确定应用新端口吗？", id);
            };
          }
          return;
        }
        var action = {config:"conf-get", storage:"storage", tuning:"performance-get", log:"errorlog", slow:"slow-log"}[tab];
        var data = await runtime(action);
        if (id !== seq) return;
        if (tab === "config") {
          var configForm = form(esc(data.path) + " · 编辑 [mysqld] 中的选项。端口和数据目录有专用设置页。",
            '<div class="form-item"><label for="mysql-config-editor">my.cnf</label><textarea class="textarea mono" id="mysql-config-editor" name="content" rows="18" spellcheck="false"></textarea></div>', "保存配置");
          configForm.elements.content.value = data.content;
          dirty = function() { return configForm.elements.content.value !== data.content; };
          configForm.onsubmit = function(e) {
            e.preventDefault();
            if (!dirty()) { toast("配置未修改"); return; }
            save("conf-save", {content:configForm.elements.content.value}, e.submitter, "保存配置会重启运行中的 MySQL。确定继续吗？", id);
          };
        } else if (tab === "storage") {
          var storageForm = form("迁移会暂停数据库并复制数据。启动校验通过后使用新目录，原数据会保留。",
            row("数据目录",data.data) + row("配置文件",data.config) + row("错误日志",data.error_log) +
            '<div class="form-item"><label for="mysql-storage-path">新数据目录</label><input class="input mono" id="mysql-storage-path" name="destination" required placeholder="/mnt/database/mysql"><div class="help">填写尚未创建的绝对路径，上级目录须已存在且由 root 管理。</div></div>', "迁移数据");
          storageForm.onsubmit = function(e) {
            e.preventDefault();
            var destination = storageForm.elements.destination.value.trim();
            if (!destination) return;
            save("storage-move", {destination:destination}, e.submitter, "迁移到 " + destination + "？复制期间 MySQL 会暂停服务。", id);
          };
        } else if (tab === "tuning") {
          var tuneForm = form("大小可用 K、M、G，清空可恢复默认值。运行中的服务会重启。",
            '<div class="form-grid">' + data.map(function(field) {
              var name = esc(field.name);
              return '<div class="form-item"><label for="mysql-tune-' + name + '">' + esc(field.label) + ' <small class="mono">' + name + '</small></label>' +
                '<input class="input mono" id="mysql-tune-' + name + '" name="' + name + '" placeholder="' + esc(field.running || "服务器默认值") + '">' +
                (field.running ? '<div class="help">当前生效 ' + esc(field.kind === "size" ? fmtBytes(Number(field.running)) : field.running) + '</div>' : '') + '</div>';
            }).join("") + '</div>', "保存参数");
          data.forEach(function(field) { tuneForm.elements[field.name].value = field.value; });
          function changes() {
            var values = {};
            data.forEach(function(field) {
              var value = tuneForm.elements[field.name].value.trim();
              if (value !== field.value) values[field.name] = value;
            });
            return values;
          }
          dirty = function() { return Object.keys(changes()).length > 0; };
          tuneForm.onsubmit = function(e) {
            e.preventDefault();
            if (!dirty()) { toast("参数未修改"); return; }
            save("performance-save", {settings:changes()}, e.submitter, "保存参数会重启运行中的 MySQL。确定继续吗？", id);
          };
        } else if (tab === "slow") {
          const settings = data.settings;
          const slowForm = form("记录超过阈值的 SQL，保存时会重启运行中的 MySQL。",
            '<div class="form-item"><label class="radio-line"><input type="checkbox" name="enabled" ' + (settings.enabled ? 'checked' : '') + '> 启用慢查询日志</label></div>' +
            '<div class="form-item"><label for="mysql-slow-time">查询耗时阈值（秒）</label><input required class="input mono" id="mysql-slow-time" name="threshold" type="number" min="0" max="31536000" step="0.000001" value="' + esc(settings.long_query_time) + '"></div>', "保存日志设置");
          const log = document.createElement("div");
          log.className = "settings-section";
          log.innerHTML = '<div class="settings-section-title">最近的慢查询</div><p class="help mono">' +
            esc(settings.output.includes("FILE") ? settings.path : settings.output.includes("TABLE") ? "mysql.slow_log" : settings.output) + '</p>' +
            (data.warning ? '<p class="help">' + esc(data.warning) + '</p>' : '') +
            '<pre class="am-raw" tabindex="0">' + esc(data.content || "暂无慢查询记录") + '</pre>';
          view.appendChild(log);
          dirty = () => slowForm.elements.enabled.checked !== settings.enabled || Number(slowForm.elements.threshold.value) !== Number(settings.long_query_time);
          slowForm.onsubmit = function(e) {
            e.preventDefault();
            if (!dirty()) { toast("日志设置未修改"); return; }
            save("slow-log-save", {enabled: slowForm.elements.enabled.checked, long_query_time: slowForm.elements.threshold.value},
              e.submitter, "应用慢查询日志设置会重启运行中的 MySQL。确定继续吗？", id);
          };
          const refresh = document.createElement("button");
          refresh.type = "button";
          refresh.className = "btn btn-sm btn-plain";
          refresh.textContent = "刷新日志";
          refresh.onclick = async () => { if (await confirmDiscard()) openTab("slow"); };
          log.appendChild(refresh);
        } else {
          view.innerHTML = '<div class="settings-section-title">最近 150 行</div><p class="help mono">' + esc(data.path) +
            '</p><pre class="am-raw">' + esc(data.content || "（空）") + '</pre><button type="button" class="btn btn-plain btn-sm" id="mysql-log-refresh">刷新</button>';
          qs("#mysql-log-refresh", view).onclick = function() { openTab("log"); };
        }
      } catch (e) {
        if (id === seq) view.innerHTML = emptyState("warn", "加载失败", e.message);
      }
    }
    qsa("[data-mysql-tab]", m.el).forEach(function(el) {
      el.onclick = async function() {
        if (el.dataset.mysqlTab !== tab && await confirmDiscard() && el.isConnected) openTab(el.dataset.mysqlTab);
      };
    });
    openTab("service");
  },
  nativeDatabaseManagerDialog(instance, pageEl) {
    var self = this;
    var pg = this.isNativePG(instance);
    var m = modal({
      title: "应用管理 · " + (pg ? "PostgreSQL" : "MySQL"), width: 560,
      body: '<div id="native-mysql-info">' + skeletonTable(3, 2) + '</div>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button><button class="btn btn-primary" data-act="upgrade" disabled>检查版本 / 升级</button>'
    });
    var view = qs("#native-mysql-info", m.el), upgrade = qs('[data-act="upgrade"]', m.el);
    qs('[data-act="close"]', m.el).onclick = m.close;
    upgrade.onclick = function() {
      m.close();
      if (pg) self.installNativePGDialog(pageEl, instance);
      else self.installNativeMySQLDialog(pageEl, instance);
    };
    api("/apps/instances/" + encodeURIComponent(instance.key) + "/runtime").then(function(data) {
      var status = { running: "运行中", exited: "已停止", missing: "安装异常" }[data.status] || "未知";
      view.innerHTML = '<div class="form-item"><label>版本</label><div class="mono">' + esc(data.version || "-") + '</div></div>' +
        '<div class="form-item"><label>状态</label><div>' + esc(status) + '</div></div>' +
        '<div class="form-item"><label>本机连接地址</label><div class="mono">127.0.0.1:' + esc(data.port || "-") + '</div></div>' +
        '<div class="form-item"><label>Unix Socket</label><div class="mono" style="overflow-wrap:anywhere">' + esc(data.socket || "-") + '</div></div>' +
        (data.status === "running" ? '<a class="btn btn-sm btn-primary" href="#/databases" data-act="databases">数据库管理</a>' : '');
      upgrade.disabled = data.status === "missing" || !data.version;
      var dbLink = qs('[data-act="databases"]', view);
      if (dbLink) dbLink.onclick = function() { PAGES.databases.tab = {key: instance.key}; m.close(); };
    }).catch(function(e) { view.innerHTML = emptyState("warn", "加载失败", e.message); });
  },
  installNativePGDialog(el, instance, sideBySide) {
    var self = this, upgrading = !!instance;
    var current = upgrading && instance.params ? instance.params.Version || "" : "";
    var m = modal({
      title: upgrading ? "升级原生 PostgreSQL" : "安装原生 PostgreSQL", width: 540,
      body: '<div class="form-item required"><label for="native-pg-version">官方版本</label><select class="select" id="native-pg-version" disabled></select><div class="help" id="native-pg-help"></div></div>' +
        (upgrading ? '<div class="help">当前版本 ' + esc(current) + '。编译完成后，同一大版本的补丁会在短暂停机期间切换。</div>' :
          '<div class="form-item required"><label for="native-pg-port">本机端口</label><input class="input" id="native-pg-port" type="number" min="1" max="65535" value="' + (sideBySide ? '5433' : '5432') + '"><div class="help">服务仅监听 127.0.0.1，面板通过 Unix Socket 管理。</div></div>' +
          '<div class="form-item required" id="native-pg-password-row"><label for="native-pg-password">postgres 密码</label><input class="input" type="password" id="native-pg-password" autocomplete="new-password" placeholder="至少 6 位"></div>' +
          (sideBySide ? '<div class="help">在数据库页导出容器版的 SQL 备份后，可导入原生实例。</div>' : '')),
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-plain" data-act="retry">刷新版本</button><button class="btn btn-primary" data-act="yes" disabled>' + (upgrading ? '开始升级' : '开始安装') + '</button>'
    });
    var select = qs("#native-pg-version", m.el), help = qs("#native-pg-help", m.el);
    var retry = qs('[data-act="retry"]', m.el), submit = qs('[data-act="yes"]', m.el);
    var retained = "";
    function update() {
      submit.disabled = !select.value || (upgrading && !self.isNewerVersion(select.value, current));
      help.textContent = !select.value ? "该大版本暂无可用的官方版本。" :
        upgrading && submit.disabled ? "已是当前大版本的官方最新补丁。" :
        !upgrading && retained ? "重新启用已有数据，继续使用原 postgres 密码。" : "安装时会校验源码包的官方 SHA-256 并在本机编译。";
    }
    async function load() {
      retry.disabled = select.disabled = submit.disabled = true;
      help.textContent = "正在查询 PostgreSQL 官方版本…";
      try {
        var result = await api("/apps/postgresql/versions");
        retained = result.retained_major || "";
        var major = upgrading ? current.split(".")[0] : retained;
        var versions = result.releases.filter(function(r) { return !major || r.major === major; }).map(function(r) { return r.version; });
        if (!upgrading && result.retained_version) {
          versions = [result.retained_version].concat(versions.filter(function(v) { return v !== result.retained_version; }));
        }
        select.innerHTML = versions.length ? versions.map(function(v) { return '<option value="' + esc(v) + '">' + esc(v) + '</option>'; }).join("") : '<option value="">无可用版本</option>';
        if (!upgrading) qs("#native-pg-password-row", m.el).hidden = !!retained;
        select.disabled = !versions.length;
        update();
      } catch (e) { help.textContent = e.message || "无法获取官方版本"; }
      finally { retry.disabled = false; }
    }
    qs('[data-act="no"]', m.el).onclick = m.close;
    retry.onclick = load;
    select.onchange = update;
    submit.onclick = async function() {
      var params = {Version: select.value};
      if (upgrading) params.UpgradeKey = instance.key;
      else {
        var port = qs("#native-pg-port", m.el), password = qs("#native-pg-password", m.el).value;
        if (!port.value || !port.checkValidity() || (!retained && password.length < 6)) {
          toast("请输入有效端口，首次安装时需设置至少 6 位密码", "error");
          return;
        }
        params.Port = port.value;
        if (!retained) params.Password = password;
      }
      retry.disabled = select.disabled = submit.disabled = true;
      try {
        var task = await api("/apps/install", {method: "POST", body: {key: "postgresql", params: params}});
        m.close();
        taskModal(task.id || task.task_id, function() { self.render(el); });
      } catch (e) {
        retry.disabled = select.disabled = false;
        update();
        toast(e.message || "无法启动 PostgreSQL 任务", "error", 6000);
      }
    };
    load();
  },
  installNativeMySQLDialog(el, instance, sideBySide, onDone) {
    var self = this, upgrading = !!instance;
    var current = upgrading && instance.params ? instance.params.Version || "" : "";
    var branch = current.split(".").slice(0, 2).join(".");
    var m = (onDone ? openLayer : modal)({
      title: upgrading ? "升级原生 MySQL" : "安装原生 MySQL", width: 540,
      body: '<div class="form-item" id="native-mysql-mode-field" hidden><label for="native-mysql-mode">安装方式</label>' +
        '<select class="select" id="native-mysql-mode"><option value="restore">恢复原实例</option><option value="fresh">全新安装</option></select>' +
        '<div class="help" id="native-mysql-mode-help"></div></div>' +
        '<div class="form-item required"><label for="native-mysql-version">官方版本</label><select class="select" id="native-mysql-version" disabled></select><div class="help" id="native-mysql-help" role="status"></div></div>' +
        (upgrading ? '<div class="help">当前版本 ' + esc(current) + '。同一分支内升级会暂时停止服务，并保留旧版数据副本。</div>' :
          '<div class="form-item required"><label for="native-mysql-port">本机端口</label><input class="input" id="native-mysql-port" type="number" min="1" max="65535" value="' + (sideBySide ? '3308' : '3306') + '"><div class="help">服务仅监听 127.0.0.1。</div></div>' +
          '<div class="form-item required" id="native-mysql-password-field"><label for="native-mysql-password">root 密码</label><input class="input" id="native-mysql-password" type="password" autocomplete="new-password" placeholder="至少 6 位"></div>' +
          (sideBySide ? '<div class="help">安装后可在数据库页创建目标库，再导入容器版导出的 SQL 备份。</div>' : '')),
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-plain" data-act="retry">刷新版本</button><button class="btn btn-primary" data-act="yes" disabled>' + (upgrading ? '开始升级' : '开始安装') + '</button>'
    });
    var select = qs("#native-mysql-version", m.el), help = qs("#native-mysql-help", m.el);
    var retry = qs('[data-act="retry"]', m.el), submit = qs('[data-act="yes"]', m.el);
    var port = qs("#native-mysql-port", m.el), password = qs("#native-mysql-password", m.el);
    var mode = qs("#native-mysql-mode", m.el), modeHelp = qs("#native-mysql-mode-help", m.el);
    var missing = [], retained = null, versions = null, officialSelection = "";
    function restoring() { return retained && mode.value === "restore"; }
    function updateSelection() {
      submit.disabled = !select.value || (upgrading && !self.isNewerVersion(select.value, current));
      if (restoring()) {
        help.textContent = "";
        return;
      }
      officialSelection = select.value;
      help.textContent = !select.value ? "所选分支暂无可安装的官方版本。" :
        upgrading && submit.disabled ? "当前分支没有更新版本。" : "安装时会校验 MySQL 官方签名。";
      if (missing.length) help.textContent += " 以下分支暂不可用：" + missing.join("、") + "。";
    }
    async function load(refresh) {
      retry.disabled = mode.disabled = select.disabled = submit.disabled = true;
      var checked = upgrading || !refresh;
      try {
        if (refresh) versions = null;
        if (!checked) {
          help.textContent = "正在检查保留的 MySQL 实例…";
          var prior = retained;
          retained = await api("/apps/mysql/retained");
          if (retained) {
            mode.options[0].disabled = !!retained.restore_error;
            if (retained.restore_error) mode.value = "fresh";
            else if (!prior) mode.value = "restore";
            if (retained.port && (!prior || port.value === String(prior.port))) port.value = retained.port;
          }
          qs("#native-mysql-mode-field", m.el).hidden = !retained;
          checked = true;
        }
        if (!upgrading) {
          var restore = restoring();
          qs("#native-mysql-password-field", m.el).hidden = !!restore;
          qs('label[for="native-mysql-password"]', m.el).textContent = retained ? "新 root 密码" : "root 密码";
          qs('label[for="native-mysql-version"]', m.el).textContent = restore ? "保留版本" : "官方版本";
          submit.textContent = restore ? "恢复并启动" : "开始安装";
          if (retained) {
            modeHelp.textContent = restore ? "沿用原有数据和面板保存的 root 凭据。" :
              (retained.restore_error ? retained.restore_error + "。" : "") + "旧实例将归档，新实例将在原位置初始化。";
          }
          if (restore) {
            select.innerHTML = '<option value="' + esc(retained.version) + '">' + esc(retained.version) + '</option>';
            updateSelection();
            return;
          }
        }
        if (!versions) {
          help.textContent = "正在获取官方版本…";
          versions = (await api("/apps/mysql/versions")).filter(function(v) { return !upgrading || v.branch === branch; });
        }
        missing = versions.filter(function(v) { return !v.version; }).map(function(v) { return v.branch; });
        var available = versions.filter(function(v) { return !!v.version; });
        select.innerHTML = available.length ? available.map(function(v) {
          return '<option value="' + esc(v.version) + '">' + esc(v.version) + (v.legacy ? '（已停止常规更新）' : '（LTS）') + '</option>';
        }).join("") : '<option value="">无可用版本</option>';
        if (available.some(function(v) { return v.version === officialSelection; })) select.value = officialSelection;
        select.disabled = !available.length;
        updateSelection();
      } catch (e) {
        help.textContent = e.message || "读取 MySQL 安装信息失败，请重试。";
      } finally {
        retry.disabled = false;
        mode.disabled = !checked;
      }
    }
    qs('[data-act="no"]', m.el).onclick = m.close;
    retry.onclick = function() { load(true); };
    mode.onchange = function() { load(false); };
    select.onchange = updateSelection;
    submit.onclick = async function() {
      var params = {Version: select.value};
      if (upgrading) params.UpgradeKey = instance.key;
      else {
        if (!port.value || !port.checkValidity()) {
          toast("请输入有效的 MySQL 端口", "error");
          return;
        }
        params.Port = port.value;
        if (restoring()) params.RestoreRetained = "true";
        else {
          if (password.value.length < 6) { toast("请输入至少 6 位的 root 密码", "error"); return; }
          params.RootPassword = password.value;
          if (retained) params.FreshInstall = "true";
        }
      }
      retry.disabled = mode.disabled = select.disabled = submit.disabled = true;
      try {
        var task = await api("/apps/install", {method: "POST", body: {key: "mysql", params: params}});
        m.close();
        taskModal(task.id || task.task_id, onDone || function() { self.render(el); });
      } catch (e) {
        retry.disabled = mode.disabled = false;
        select.disabled = !!restoring();
        updateSelection();
        toast(e.message || "无法启动 MySQL 任务", "error", 6000);
      }
    };
    load(true);
  },
  installNativePHPDialog(el, instance, onDone) {
    var self = this, upgrading = !!instance;
    var current = upgrading && instance.params ? instance.params.Version || "" : "";
    var minor = upgrading ? ((instance.params && instance.params.Minor) || current.split(".").slice(0, 2).join(".")) : "";
    var m = (onDone ? openLayer : modal)({
      title: upgrading ? "升级原生 PHP" : "安装原生 PHP", width: 540,
      body: '<div class="install-head">' + appIcon({key: "php", icon: "bolt"}, 52) + '<div><b>原生 PHP-FPM</b><div class="help">从 PHP 官方获取源码并在本机编译安装。</div></div></div>' +
        (upgrading ? '<div class="help" style="margin-bottom:12px">当前版本：' + esc(current || "未知") + '。仅更新当前分支；配置会保留，服务可能短暂中断。</div>' : '') +
        '<div class="form-item required"><label>PHP 版本</label><select class="select" id="native-php-version" style="width:100%" disabled><option value="">正在获取官方版本…</option></select>' +
        '<div class="help" id="native-php-version-help">版本信息从 PHP 官方获取。</div></div>' +
        '<div class="help">安装需要下载源码并编译，耗时取决于服务器性能和网络。各版本使用独立服务。</div>',
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-plain" data-act="retry">刷新版本</button><button class="btn btn-primary" data-act="yes" disabled>' + (upgrading ? '开始升级' : '开始安装') + '</button>'
    });
    var select = qs("#native-php-version", m.el), help = qs("#native-php-version-help", m.el), submit = qs('[data-act="yes"]', m.el);
    var requestID = 0, missingBranches = [];
    function updateSelection() {
      var isCurrent = upgrading && select.value === current;
      submit.disabled = !select.value || isCurrent;
      help.textContent = (isCurrent ? "当前分支已是官方最新版本。" : "已从 PHP 官方获取版本。") +
        (missingBranches.length ? " 以下分支获取失败：" + missingBranches.join("、") + "，请点击刷新重试。" : "");
    }
    function loadVersions() {
      var request = ++requestID;
      submit.disabled = true; select.disabled = true; help.textContent = "正在获取官方版本…";
      api("/apps/php/versions").then(function(versions) {
        if (request !== requestID) return;
        var options = ["8.6", "8.5", "8.4", "8.3"].filter(function(branch) {
          return (!upgrading || branch === minor) && versions && typeof versions[branch] === "string" && new RegExp("^" + branch.replace(".", "\\.") + "\\.\\d+$").test(versions[branch]);
        });
        missingBranches = (upgrading ? [minor] : ["8.6", "8.5", "8.4", "8.3"]).filter(function(branch) { return options.indexOf(branch) < 0; });
        select.innerHTML = options.length ? options.map(function(branch) { return '<option value="' + esc(versions[branch]) + '">PHP ' + esc(versions[branch]) + '</option>'; }).join("") : '<option value="">没有可用版本</option>';
        select.disabled = !options.length;
        if (options.length) updateSelection();
        else { submit.disabled = true; help.textContent = "获取官方版本失败，请点击刷新重试。"; }
      }).catch(function(e) {
        if (request !== requestID) return;
        select.innerHTML = '<option value="">版本获取失败</option>';
        select.disabled = true; submit.disabled = true;
        help.textContent = "获取官方版本失败：" + (e.message || "请检查服务器网络") + "。可点击刷新重试。";
      });
    }
    select.onchange = updateSelection;
    qs('[data-act="retry"]', m.el).onclick = loadVersions;
    qs('[data-act="no"]', m.el).onclick = m.close;
    submit.onclick = function() {
      if (!select.value || submit.disabled) return;
      submit.disabled = true;
      var params = { Version: select.value };
      if (upgrading) params.UpgradeKey = instance.key;
      api("/apps/install", { method: "POST", body: { key: "php", params: params } }).then(function(d) {
        m.close();
        if (d && (d.id || d.task_id)) taskModal(d.id || d.task_id, onDone || function() { self.render(el); });
        else { toast(upgrading ? "升级任务已提交" : "安装任务已提交"); if (onDone) onDone(); else self.render(el); }
      }).catch(function(e) { submit.disabled = false; toast(e.message || (upgrading ? "升级失败" : "安装失败"), "error", 6000); });
    };
    loadVersions();
  },
  installNativeNginxDialog(el, t, instance, onDone) {
    var self = this;
    var upgrading = !!instance;
    var current = upgrading && instance.params ? instance.params.Version || "" : "";
    var m = (onDone ? openLayer : modal)({
      title: upgrading ? "升级 / 切换原生 Nginx" : "安装原生 Nginx", width: 540,
      body: '<div class="install-head">' + appIcon(t, 52) + '<div><b>原生 Nginx</b><div class="help">从 Nginx 官方获取源码并在本机编译安装。</div></div></div>' +
        (upgrading ? '<div class="help" style="margin-bottom:12px">当前版本：' + esc(current || "未知") + '。升级或切换版本时将保留现有网站配置和数据，服务可能短暂中断。</div>' : '') +
        '<div class="form-item required"><label>发布分支</label><select class="select" id="nginx-channel" style="width:100%"><option value="stable">Stable（稳定版）</option><option value="mainline">Mainline（主线版）</option></select></div>' +
        '<div class="form-item required"><label>版本</label><select class="select" id="nginx-version" style="width:100%" disabled><option value="">正在获取官方版本…</option></select>' +
        '<div class="help" id="nginx-version-help">版本列表从 Nginx 官方获取。</div></div>' +
        '<div class="help" style="margin-top:10px">安装需要下载源码并编译，耗时取决于服务器性能和网络。已有服务或端口冲突时将停止安装。</div>',
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-plain" data-act="retry">刷新版本</button><button class="btn btn-primary" data-act="yes" disabled>' + (upgrading ? '开始升级 / 切换' : '开始安装') + '</button>'
    });
    var channel = qs("#nginx-channel", m.el), select = qs("#nginx-version", m.el);
    var help = qs("#nginx-version-help", m.el), install = qs('[data-act="yes"]', m.el);
    if (upgrading && instance.params && instance.params.Channel === "mainline") channel.value = "mainline";
    var groups = null, loading = false;
    function showChannel() {
      var versions = groups && Array.isArray(groups[channel.value]) ? groups[channel.value] : [];
      versions = versions.filter(function(v) { return typeof v === "string" && /^\d+\.\d+\.\d+$/.test(v); });
      select.innerHTML = versions.length ? versions.map(function(v) { return '<option value="' + esc(v) + '">' + esc(v) + '</option>'; }).join("") : '<option value="">没有可用版本</option>';
      select.disabled = !versions.length;
      install.disabled = !versions.length || loading;
      help.textContent = versions.length ? "已从 Nginx 官方获取版本列表。" : "此分支暂无可用版本，请刷新重试。";
    }
    function loadVersions() {
      loading = true;
      install.disabled = true;
      select.disabled = true;
      help.textContent = "正在获取官方版本…";
      api("/apps/nginx/versions").then(function(v) {
        groups = v || {};
        loading = false;
        showChannel();
      }).catch(function(e) {
        loading = false;
        groups = null;
        select.innerHTML = '<option value="">版本获取失败</option>';
        help.textContent = "获取官方版本失败：" + (e.message || "请检查服务器网络") + "。可点击刷新重试。";
      });
    }
    channel.onchange = showChannel;
    qs('[data-act="retry"]', m.el).onclick = loadVersions;
    qs('[data-act="no"]', m.el).onclick = m.close;
    install.onclick = function() {
      if (!select.value || loading) return;
      install.disabled = true;
      api("/apps/install", { method: "POST", body: { key: "nginx", params: { Version: select.value, Channel: channel.value } } })
        .then(function(d) {
          m.close();
          if (d && (d.id || d.task_id)) taskModal(d.id || d.task_id, onDone || function() { self.render(el); });
          else { toast(upgrading ? "升级任务已提交" : "安装任务已提交"); self.render(el); }
        }).catch(function(e) { install.disabled = false; toast(e.message || (upgrading ? "升级失败" : "安装失败"), "error", 6000); });
    };
    loadVersions();
  },
  installDialog(el, t) {
    if (t.key === "pure-ftpd") return this.installNativeFTPDialog(el);
    if (t.key === "nginx") return this.installNativeNginxDialog(el, t);
    if (t.key === "php") return this.installNativePHPDialog(el);
    if (t.key === "mysql") return this.installNativeMySQLDialog(el);
    if (t.key === "postgresql") return this.installNativePGDialog(el);
    if (t.key === "phpmyadmin") return this.installNativePMADialog(el);
    if (t.key === "redis") return this.installNativeRedisDialog(el);
    var paramsHTML = (t.params || []).map(function(p) {
      var field;
      if (p.type === "select") {
        field = '<select class="select" data-k="' + esc(p.key) + '" style="width:100%">';
        (p.options || []).forEach(function(o) {
          field += '<option value="' + esc(o) + '"' + (o === p.default ? " selected" : "") + '>' + esc(o) + '</option>';
        });
        field += '</select>';
      } else {
        field = '<input class="input" data-k="' + esc(p.key) + '" type="' + (p.type === "password" ? "password" : "text") + '" value="' + esc(p.default || "") + '" placeholder="' + esc(p.default || "请输入") + '">';
      }
      var help = p.help ? '<div class="help">' + esc(p.help) + '</div>' : '';
      return '<div class="form-item ' + (p.required ? "required" : "") + '"><label>' + esc(p.label) + '</label>' + field + help + '</div>';
    }).join("");
    var m = modal({
      title: "安装 " + t.name, width: 540,
      body: '<div class="install-head">' + appIcon(t, 52) + '<div><b>' + esc(t.name) + '</b><div class="help">' + esc(t.desc) + '<br>版本: ' + esc(t.version) + '</div></div></div>' + paramsHTML +
        '<div class="help" style="margin-top:10px;color:var(--text-3)">安装过程将拉取镜像并启动容器,请耐心等待。</div>',
      footer: '<button class="btn btn-plain" data-act="no">取消</button><button class="btn btn-primary" data-act="yes">开始安装</button>',
    });
    // 动态合并 Docker Hub 最新版本标签(静态列表可能落后于官方发布)
    (function() {
      var sel = m.el.querySelector('select[data-k="Version"]');
      if (!sel) return;
      var tplP = (t.params || []).find(function(p) { return p.key === "Version"; });
      var def = tplP ? tplP.default : sel.value;
      api("/apps/hub-tags?key=" + encodeURIComponent(t.key)).then(function(tags) {
        if (!tags || !tags.length || !qs('select[data-k="Version"]', m.el)) return;
        var merged = tags.slice();
        (tplP && tplP.options ? tplP.options : []).forEach(function(o) {
          if (merged.indexOf(o) < 0) merged.push(o);
        });
        sel.innerHTML = merged.map(function(o) {
          return '<option value="' + esc(o) + '"' + (o === def ? " selected" : "") + ">" + esc(o) + "</option>";
        }).join("");
        var help = sel.parentElement.querySelector(".help");
        if (help) help.textContent = "已自动获取 Docker Hub 最新版本(" + tags.length + " 个),当前列表按新→旧排序";
      }).catch(function() {});
    })();
    m.el.querySelector('[data-act="no"]').onclick = m.close;
    m.el.querySelector('[data-act="yes"]').onclick = function() {
      var params = {};
      m.el.querySelectorAll("[data-k]").forEach(function(inp) { params[inp.getAttribute("data-k")] = inp.value.trim(); });
      for (var pi in t.params || []) {
        var pp = t.params[pi];
        if (pp.required && !params[pp.key]) { toast(pp.label + " 不能为空", "error"); return; }
      }
      fetch("/api/v1/apps/install", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" }, body: JSON.stringify({ key: t.key, params: params }) })
        .then(function(r) { return r.json() })
        .then(function(d) {
          m.close();
          if (d.code !== 0) { toast(d.message || "安装失败", "error", 5000); return; }
          taskModal(d.data.id, function() { self.render(el); });
        });
    };
  },
};


/* ================= 数据库 ================= */
PAGES.databases = {
  title: "数据库",
  tab: {},
  SYSTEM_DBS: ["information_schema", "mysql", "performance_schema", "sys", "postgres", "template0", "template1"],
  async renderRedis(el, instance, switcher) {
    var self = this, app = PAGES.apps;
    el.innerHTML = '<div class="waf-hero db-hero"><div class="waf-hero-left">' + iconBox("database",46) +
      '<div class="stat-meta"><h3>原生 Redis ' + stateTag(instance.status === "running","运行中","已停止") + '</h3></div></div>' +
      '<a class="btn btn-sm btn-plain" href="#/apps?tab=installed">应用管理</a></div>' + switcher +
      '<div class="card page-fade" style="margin-top:12px" id="redis-db-card"></div>';
    qsa("[data-inst]",el).forEach(function(button) {
      button.onclick = function() { self.tab = {key:this.dataset.inst}; self.render(el); };
    });
    var card = qs("#redis-db-card",el);
    if (instance.status !== "running") {
      card.innerHTML = emptyState("warn","Redis 未运行","请在应用商店启动 Redis 后管理键");
      return;
    }
    var catalog, db = 0, cursor = "0", next = "0", history = [], keys = [], sequence = 0;
    card.innerHTML = '<div class="card-title"><span>Redis 键管理</span></div><div id="redis-db-inner"></div>';
    var body = qs("#redis-db-inner",card);
    async function renderCatalog() {
      try {
        catalog = await app.redisRequest("databases");
        if (!body.isConnected) return;
        if (!catalog.enabled) {
          body.innerHTML = '<p class="help">首次启用会为面板专用账号增加键管理权限并重启 Redis。</p><button class="btn btn-primary btn-sm" id="redis-keys-enable">启用键管理</button>';
          qs("#redis-keys-enable",body).onclick = async function() {
            var button = this;
            if (!(await confirmDlg("启用键管理会重启 Redis，确定继续？",{danger:true}))) return;
            button.disabled = true;
            try {
              var task = await app.redisRequest("keys-enable");
              taskModal(task.task_id,function(status) { if (status === "success" && body.isConnected) renderCatalog(); });
            } catch (e) { toast(e.message,"error"); }
            finally { button.disabled = false; }
          };
          return;
        }
        setup();
      } catch (e) { body.innerHTML = emptyState("warn","读取 Redis 逻辑库失败",e.message); }
    }
    function setup() {
      body.innerHTML = '<div class="am-ops"><button class="btn btn-sm btn-primary" id="redis-key-add">添加键</button>' +
        '<button class="btn btn-sm btn-plain" id="redis-key-snapshot">RDB 快照</button>' +
        '<button class="btn btn-sm btn-plain" id="redis-key-delete" disabled>删除所选</button>' +
        '<button class="btn btn-sm btn-danger" id="redis-db-clear">清空当前库</button></div>' +
        '<form id="redis-key-filter" class="am-ops" style="margin:14px 0"><select name="db" class="select" aria-label="逻辑库"></select>' +
        '<input name="pattern" class="input" style="max-width:260px" placeholder="键名或模式，例如 session:*" aria-label="搜索键名">' +
        '<button class="btn btn-sm btn-plain" type="submit">搜索 / 刷新</button></form>' +
        '<div id="redis-db-table"></div><div class="am-ops" style="margin-top:12px">' +
        '<button class="btn btn-sm btn-plain" id="redis-key-prev" disabled>上一批</button>' +
        '<button class="btn btn-sm btn-plain" id="redis-key-next" disabled>下一批</button></div>';
      var filter = qs("#redis-key-filter",body);
      var selected = filter.elements.db;
      selected.innerHTML = catalog.databases.map(function(item) {
        return '<option value="' + item.index + '">DB' + item.index + '（' + item.keys + ' 个键）</option>';
      }).join("");
      selected.value = String(db);
      selected.onchange = function() { db = Number(this.value); reload(); };
      filter.onsubmit = function(e) { e.preventDefault(); reload(); };
      qs("#redis-key-prev",body).onclick = function() { if (history.length) { cursor = history.pop(); scan(); } };
      qs("#redis-key-next",body).onclick = function() { if (next !== "0") { history.push(cursor); cursor = next; scan(); } };
      qs("#redis-key-snapshot",body).onclick = function() { app.redisSnapshotDialog(); };
      qs("#redis-key-add",body).onclick = createKey;
      qs("#redis-key-delete",body).onclick = function() {
        var ids = qsa("[data-redis-selection]:checked",body).map(function(input) { return keys[Number(input.dataset.redisSelection)].id; });
        removeKeys(ids);
      };
      qs("#redis-db-clear",body).onclick = async function() {
        var active = db, label = "DB" + active;
        var values = await promptDlg("清空 " + label,[{key:"confirmation",label:"输入 " + label + " 确认永久删除本库所有键",required:true}]);
        if (!values || !body.isConnected) return;
        try {
          await app.redisRequest("keys-clear",{db:active,confirmation:values.confirmation.trim()});
          toast(label + " 已清空");
          reload();
        } catch (e) { toast(e.message,"error"); }
      };
      reload();
    }
    function reload() { cursor = "0"; next = "0"; history = []; scan(); }
    async function scan() {
      var id = ++sequence, filter = qs("#redis-key-filter",body);
      var table = qs("#redis-db-table",body), currentDB = db;
      qs("#redis-key-delete",body).disabled = true;
      qs("#redis-key-prev",body).disabled = qs("#redis-key-next",body).disabled = true;
      table.innerHTML = skeletonTable(3,4);
      try {
        var raw = await app.redisRequest("keys",{db:currentDB,cursor:cursor,pattern:filter.elements.pattern.value.trim()});
        if (id !== sequence || !table.isConnected) return;
        keys = raw.keys;
        next = raw.cursor;
        filter.elements.db.options[filter.elements.db.selectedIndex].text = "DB" + currentDB + "（" + raw.total + " 个键）";
        qs("#redis-key-prev",body).disabled = !history.length;
        qs("#redis-key-next",body).disabled = next === "0";
        if (!keys.length) {
          table.innerHTML = emptyState("database","本批没有匹配的键",next === "0" ? "" : "可继续查看下一批。");
          return;
        }
        table.innerHTML = '<div class="table-scroll"><table class="table"><thead><tr><th><input type="checkbox" id="redis-select-all" aria-label="选择本批键"></th><th>键名</th><th>类型</th><th>长度</th><th>有效期</th><th>操作</th></tr></thead><tbody>' +
          keys.map(function(key,i) {
            return '<tr><td><input type="checkbox" aria-label="选中键" data-redis-selection="' + i + '"></td>' +
              '<td class="mono" style="overflow-wrap:anywhere">' + esc(key.name || "（空键名）") + '</td><td>' + esc(key.type) + '</td><td>' +
              (key.length < 0 ? "—" : key.length) + '</td><td>' + (key.ttl_ms === -1 ? "永久" : Math.ceil(key.ttl_ms / 1000) + " 秒") +
              '</td><td><button class="btn btn-xs btn-plain" data-redis-open="' + i + '">查看</button> <button class="btn btn-xs btn-danger" data-redis-remove="' + i + '">删除</button></td></tr>';
          }).join("") + '</tbody></table></div>';
        var selections = qsa("[data-redis-selection]",table);
        function selectionChanged() { qs("#redis-key-delete",body).disabled = !selections.some(function(input) { return input.checked; }); }
        selections.forEach(function(input) { input.onchange = selectionChanged; });
        qs("#redis-select-all",table).onchange = function() { var checked = this.checked; selections.forEach(function(input) { input.checked = checked; }); selectionChanged(); };
        qsa("[data-redis-open]",table).forEach(function(button) { button.onclick = function() { detail(keys[Number(this.dataset.redisOpen)]); }; });
        qsa("[data-redis-remove]",table).forEach(function(button) { button.onclick = function() { removeKeys([keys[Number(this.dataset.redisRemove)].id]); }; });
      } catch (e) { if (id === sequence) table.innerHTML = emptyState("warn","读取键失败",e.message); }
    }
    async function removeKeys(ids) {
      var active = db;
      if (!ids.length || !(await confirmDlg("删除 DB" + active + " 中选中的 " + ids.length + " 个键？",{danger:true}))) return;
      try { await app.redisRequest("keys-delete",{db:active,ids:ids}); reload(); }
      catch (e) { toast(e.message,"error"); }
    }
    function createKey() {
      var active = db;
      var l = openLayer({
        title:"添加键 · DB" + active,width:560,
        body:'<div class="form-item"><label for="redis-new-key">键名</label><input class="input mono" id="redis-new-key"></div>' +
          '<div class="form-item"><label for="redis-key-type">类型</label><select class="select" id="redis-key-type"><option value="string">String</option><option value="hash">Hash</option><option value="list">List</option><option value="set">Set</option><option value="zset">Sorted Set</option></select></div>' +
          '<div class="form-item"><label for="redis-key-value">键值</label><textarea class="textarea mono" id="redis-key-value" rows="5"></textarea><div class="help" id="redis-value-format"></div></div>' +
          '<div class="form-item"><label for="redis-key-ttl">有效期（秒）</label><input class="input" type="number" min="0" id="redis-key-ttl" placeholder="留空为永久"></div>',
        footer:'<button class="btn btn-plain" data-act="close">取消</button><button class="btn btn-primary" data-act="save">添加</button>'
      });
      var kind = qs("#redis-key-type",l.el);
      var hints = {string:"输入文本",hash:'JSON 对象，例如 {"name":"Redis"}',list:'JSON 数组，例如 ["a","b"]',set:'JSON 数组，例如 ["a","b"]',zset:'JSON 数组，例如 [{"member":"a","score":1}]'};
      kind.onchange = function() { qs("#redis-value-format",l.el).textContent = hints[kind.value]; };
      kind.onchange();
      qs('[data-act="close"]',l.el).onclick = l.close;
      qs('[data-act="save"]',l.el).onclick = async function() {
        this.disabled = true;
        try {
          var value = qs("#redis-key-value",l.el).value, ttl = qs("#redis-key-ttl",l.el).value;
          if (kind.value !== "string") { try { value = JSON.parse(value); } catch (e) { throw new Error(hints[kind.value]); } }
          await app.redisRequest("key-write",{db:active,name:qs("#redis-new-key",l.el).value,type:kind.value,value:value,ttl_seconds:ttl === "" ? null : Number(ttl)});
          l.close(); reload();
        } catch (e) { toast(e.message,"error"); }
        finally { this.disabled = false; }
      };
    }
    async function detail(key) {
      var active = db;
      try {
        var data = await app.redisRequest("key",{db:active,id:key.id});
        if (!body.isConnected) return;
        var l = openLayer({
          title:"Redis 键 · DB" + active,width:640,
          body:'<p class="mono" style="overflow-wrap:anywhere">' + esc(data.name || "（空键名）") + '</p><p class="help">' + esc(data.type) +
            (data.preview ? " · 值预览" : "") + '</p><textarea class="textarea mono" aria-label="键值" rows="8" id="redis-detail-value"' + (data.editable ? '' : ' readonly') + '></textarea>' +
            '<div class="form-item"><label for="redis-detail-ttl">有效期（秒）</label><input class="input" type="number" min="0" id="redis-detail-ttl" placeholder="留空保留，填 0 设为永久"></div>',
          footer:'<button class="btn btn-plain" data-act="close">关闭</button><button class="btn btn-primary" data-act="save">' + (data.editable ? "保存" : "更新有效期") + '</button>'
        });
        var value = qs("#redis-detail-value",l.el);
        value.value = typeof data.value === "string" ? data.value : JSON.stringify(data.value,null,2);
        qs('[data-act="close"]',l.el).onclick = l.close;
        qs('[data-act="save"]',l.el).onclick = async function() {
          var ttl = qs("#redis-detail-ttl",l.el).value;
          if (!data.editable && ttl === "") { toast("请输入新的有效期"); return; }
          this.disabled = true;
          try {
            var req = {db:active,id:key.id,ttl_seconds:ttl === "" ? null : Number(ttl)};
            if (data.editable) req.value = value.value;
            await app.redisRequest(data.editable ? "key-write" : "key-ttl",req);
            l.close(); reload();
          } catch (e) { toast(e.message,"error"); }
          finally { this.disabled = false; }
        };
      } catch (e) { toast(e.message,"error"); }
    }
    await renderCatalog();
  },
  async render(el) {
    el.innerHTML = skeletonCards(2);
    let instances = [], appInstances = [];
    try { [instances, appInstances] = await Promise.all([api("/db/instances"), api("/apps/instances").catch(function() { return []; })]); }
    catch (e) { el.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    instances = instances || [];
    appInstances = appInstances || [];
    var running = instances.filter((i) => i.running);
    var typeNames = Object.fromEntries(instances.map(function(i) { return [i.key, i.native && i.type === "mysql" ? "原生 MySQL" : i.name]; }));

    var self = this;
    var redis = appInstances.find(function(i) { return PAGES.apps.isNativeRedis(i); });
    var choices = running.slice();
    if (redis) choices.push({key:redis.key,name:"原生 Redis"});
    if (!choices.some(function(i) { return i.key === self.tab.key; }) && choices.length) {
      this.tab = {key:choices[0].key,database:"",table:""};
    }
    var instBar = choices.length > 1 ? '<div class="db-chipbar">' + choices.map(function(i) {
      return '<button type="button" class="db-chip' + (self.tab.key === i.key ? ' active' : '') + '" data-inst="' +
        esc(i.key) + '"><span class="dot"></span>' + esc(typeNames[i.key] || i.name) + '</button>';
    }).join("") + '</div>' : "";
    if (redis && this.tab.key === redis.key) {
      await this.renderRedis(el,redis,instBar);
      return;
    }
    if (!running.length) {
      // 有安装记录但容器被删:给出重建指引,而不是笼统引导"去安装"(商店会显示已安装,无路可走)
      var missingDb = "";
      try {
        var appInsts0 = appInstances;
        var dbTypes = ["mysql", "mariadb", "postgresql"];
        var m = appInsts0.find(function(i) { return dbTypes.indexOf(i.key) >= 0 && i.status === "missing" && i.install_mode !== "native"; });
        if (m) missingDb = ({ mysql: "MySQL", mariadb: "MariaDB", postgresql: "PostgreSQL" })[m.key] || m.key;
      } catch (e) {}
      if (missingDb) {
        el.innerHTML = '<div class="card" style="max-width:680px;margin:40px auto;text-align:center;padding:48px 32px">' +
          '<div style="margin-bottom:16px">' + iconBox("warn", 64) + "</div>" +
          '<h3 style="font-size:18px;margin-bottom:8px">' + esc(missingDb) + ' 安装记录还在,但容器已不存在</h3>' +
          '<p style="color:var(--text-3);font-size:13.5px;margin-bottom:6px">容器可能被手动删除或异常丢失;数据目录仍保留在服务器上</p>' +
          '<p style="color:var(--text-3);font-size:13.5px;margin-bottom:20px">到 <b>应用商店 → 已安装</b> 列表点「重建」即可按原配置恢复,数据不丢</p>' +
          '<a class="btn btn-primary" href="#/apps?tab=installed">前往重建</a></div>';
        return;
      }
      el.innerHTML = '<div class="card" style="max-width:680px;margin:40px auto;text-align:center;padding:48px 32px">' +
        '<div style="margin-bottom:16px">' + iconBox("database", 64) + "</div>" +
        '<h3 style="font-size:18px;margin-bottom:8px">未检测到运行中的数据库</h3>' +
        '<p style="color:var(--text-3);font-size:13.5px;margin-bottom:20px">可在应用商店一键安装 MySQL 或 PostgreSQL</p>' +
        '<a class="btn btn-primary" href="#/apps">去应用商店安装</a></div>';
      return;
    }

    // 保留当前选中的实例(此前每次重置为第一个,多实例时无法切换)
    if (!this.tab.key || !running.some(function(i) { return i.key === self.tab.key; })) {
      this.tab = { key: running[0].key, database: "", table: "" };
    }
    // phpMyAdmin 快捷入口(应用商店已安装且运行时显示真实访问地址)
    var pma = null, nativePMA = false;
    try {
      const appInsts = appInstances;
      nativePMA = appInsts.some(function(i) { return PAGES.apps.isNativePMA(i) && i.status === "running"; });
      const pmaInst = appInsts.find(function(i) { return i.key === "phpmyadmin" && i.status === "running"; });
      if (pmaInst) pma = { url: "http://" + location.hostname + ":" + (pmaInst.params && pmaInst.params.Port || "8082") + "/", label: "phpMyAdmin" };
    } catch (e) {}

    var activeDB = running.find(function(i) { return i.key === self.tab.key; });
    var isMySQLLike = activeDB.type === "mysql";
    var adminRole = isMySQLLike ? "root" : "postgres";
    var head = '<div class="waf-hero db-hero">' +
      '<div class="waf-hero-left">' + iconBox("database", 46) +
      '<div class="stat-meta"><h3>' + esc(typeNames[this.tab.key] || this.tab.key) + " " + stateTag(true, "运行中", "已停止") + "</h3>" +
      '<div class="stat-line db-stat-line">业务库 <b id="db-stat-dbs">-</b> 个</div></div></div>' +
      '<div class="waf-hero-right">' +
      (isMySQLLike ? '<button class="btn btn-sm btn-plain" id="db-users">' + I("key") + " 用户管理</button>" : "") +
      (isMySQLLike && !activeDB.native ? '<button class="btn btn-sm btn-plain" id="db-repl">' + I("refresh") + " 主从同步</button>" : "") +
      (isMySQLLike || activeDB.native ? '<button class="btn btn-sm btn-plain" id="db-rootpwd">' + I("key") + " " + adminRole + " 密码</button>" : "") +
      (nativePMA && isMySQLLike ? '<button class="btn btn-sm btn-plain" id="db-pma">' + I("external") + ' phpMyAdmin</button>' :
        pma && !activeDB.native && isMySQLLike ? '<a class="btn btn-sm btn-plain" href="' + esc(pma.url) + '" target="_blank" rel="noopener">' + I("external") + " " + esc(pma.label) + "</a>" : "") +
      '<button class="btn btn-sm btn-plain" id="db-refresh" title="刷新">' + I("refresh") + "</button></div></div>";
    el.innerHTML = head + instBar +
      '<div class="card page-fade" style="margin-top:12px">' +
      '<div class="card-title"><span>数据库<span id="db-sys-slot" style="margin-left:8px"></span></span><span class="title-actions"><button class="btn btn-sm btn-primary" id="db-new">' + I("plus") + " 添加数据库</button></span></div>" +
      '<div id="db-table-wrap">' + skeletonTable(4, 3) + "</div></div>" +
      '<div id="db-mgr" style="margin-top:14px"></div>';

    qs("#db-refresh", el).onclick = function() { self.render(el); };
    var usersBtn = qs("#db-users", el);
    if (usersBtn) usersBtn.onclick = function() { self.userMgr(); };
    var replBtn = qs("#db-repl", el);
    if (replBtn) replBtn.onclick = function() { self.replMgr(); };
    var pmaBtn = qs("#db-pma", el);
    if (pmaBtn) pmaBtn.onclick = function() { PAGES.apps.openNativePMA(activeDB.key); };
    var pwdBtn = qs("#db-rootpwd", el);
    if (pwdBtn) pwdBtn.onclick = function() {
      var key = activeDB.key;
      var instName = typeNames[key] || key;
      var rootPasswordPath = "/db/" + encodeURIComponent(key) + "/root-password";
      var canViewPassword = key === "mysql" || key === "mysql-native";
      var hidePassword;
      var pm = modal({
        title: (canViewPassword ? "" : "修改 ") + adminRole + " 密码 · " + instName, width: 460,
        body: (canViewPassword ? currentPasswordField() : "") +
          '<div class="form-item required"><label>新密码</label><input class="input" type="password" id="db-pwd1" placeholder="至少 6 位"><div class="help">使用此账号连接数据库的应用需更新密码。</div></div>' +
          '<div class="form-item required"><label>确认新密码</label><input class="input" type="password" id="db-pwd2"></div>',
        footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">确认修改</button>',
        onClose: function() { if (hidePassword) hidePassword(); }
      });
      if (canViewPassword) {
        hidePassword = bindCurrentPassword(qs("[data-current-password]",pm.el),
          function() { return api(rootPasswordPath); }, "面板未保存此实例的 root 密码。");
      }
      qs('[data-act="no"]', pm.el).onclick = pm.close;
      qs('[data-act="yes"]', pm.el).onclick = async function() {
        var p1 = qs("#db-pwd1", pm.el).value, p2 = qs("#db-pwd2", pm.el).value;
        if (p1.length < 6) { toast("新密码至少 6 位", "error"); return; }
        if (p1 !== p2) { toast("两次输入的密码不一致", "error"); return; }
        try {
          if (hidePassword) hidePassword();
          await api(rootPasswordPath, { method: "POST", body: { new_password: p1 } });
          toast(adminRole + " 密码已修改");
          pm.close();
        } catch (e) { toast(e.message, "error", 6000); }
      };
    };
    qs("#db-new", el).onclick = function() { self.accountDialog(el, activeDB.key); };
    // 实例切换
    qsa("[data-inst]", el).forEach(function(c) {
      c.onclick = function() {
        self.tab = { key: c.getAttribute("data-inst"), database: "", table: "" };
        self.render(el);
      };
    });

    await this.loadDbList(el, nativePMA && isMySQLLike, pma && !activeDB.native && isMySQLLike ? pma.url : "");
  },
  accountDialog(el, key, database, rotate) {
    var self = this;
    var path = "/db/" + encodeURIComponent(key);
    var edit = !!database;
    var m = modal({
      title: rotate ? "修改数据库账号密码" : edit ? "为 " + database + " 创建账号" : "添加数据库",
      width: 540,
      body: (!edit ? '<div class="form-item required"><label for="dbc-name">数据库名</label><input class="input mono" id="dbc-name" maxlength="64" placeholder="小写字母、数字或下划线"></div>' +
        '<label class="radio-line"><input type="checkbox" id="dbc-create-account" checked> 同时创建应用账号</label>' : "") +
        '<div id="dbc-account-fields">' +
        (!rotate ? '<div class="form-item"><label for="dbc-user">应用用户名</label><input class="input mono" id="dbc-user" maxlength="32" placeholder="默认使用数据库名" autocomplete="off"></div>' : "") +
        '<div class="form-item"><label for="dbc-password">应用密码</label><div class="db-secret-field"><input class="input mono" id="dbc-password" type="password" maxlength="64" autocomplete="new-password" placeholder="至少 8 位，留空自动生成">' +
        '<button class="btn btn-plain" data-act="visible">显示</button><button class="btn btn-plain" data-act="random">随机生成</button></div></div>' +
        (rotate ? '<div class="help">已连接的应用需要更新配置里的密码。</div>' :
          '<div class="form-item"><label for="dbc-note">备注</label><input class="input" id="dbc-note" maxlength="120" placeholder="选填"></div>') + '</div>',
      footer: '<button class="btn btn-plain" data-act="cancel">取消</button><button class="btn btn-primary" data-act="submit">' + (rotate ? "保存新密码" : edit ? "创建账号" : "创建数据库和账号") + '</button>'
    });
    var password = qs("#dbc-password", m.el);
    var createAccount = qs("#dbc-create-account", m.el);
    var submit = qs('[data-act="submit"]', m.el);
    if (createAccount) createAccount.onchange = function() {
      qs("#dbc-account-fields", m.el).hidden = !this.checked;
      submit.textContent = this.checked ? "创建数据库和账号" : "仅创建数据库";
    };
    qs('[data-act="visible"]', m.el).onclick = function() {
      password.type = password.type === "password" ? "text" : "password";
      this.textContent = password.type === "password" ? "显示" : "隐藏";
    };
    var generatePassword = function() {
      var bytes = window.crypto.getRandomValues(new Uint8Array(16));
      password.value = Array.from(bytes, function(n) { return n.toString(16).padStart(2, "0"); }).join("") + "A1!";
    };
    qs('[data-act="random"]', m.el).onclick = generatePassword;
    if (!rotate) generatePassword();
    qs('[data-act="cancel"]', m.el).onclick = m.close;
    submit.onclick = async function() {
      var name = edit ? database : qs("#dbc-name", m.el).value.trim().toLowerCase();
      if (!name) { toast("请填写数据库名", "error"); return; }
      var account = {password: password.value};
      if (!rotate) {
        account.user = qs("#dbc-user", m.el).value.trim();
        account.note = qs("#dbc-note", m.el).value.trim();
      }
      this.disabled = true;
      try {
        var route = edit ? path + "/connections/" + encodeURIComponent(name) + (rotate ? "/password" : "") : path + "/create-db";
        var body = edit ? account : {name: name};
        if (!edit && createAccount.checked) body.account = account;
        var connection = await api(route, {method: "POST", timeout: 0, body: body});
        m.close();
        self.render(el);
        if (connection) self.connectionDialog(connection);
        else toast("数据库已创建");
      } catch (e) { toast(e.message || "数据库操作失败", "error", 6000); this.disabled = false; }
    };
  },
  connectionDialog(connection, layered) {
    var fields = [
      ["数据库", connection.database], ["主机", connection.host], ["端口", connection.port],
      ["用户名", connection.user], ["密码", connection.password]
    ];
    var m = (layered ? openLayer : modal)({
      title: "数据库连接信息", width: 540,
      body: fields.map(function(field, i) {
        return '<div class="form-item"><label for="dbconn-' + i + '">' + field[0] + '</label><div class="db-secret-field">' +
          '<input class="input mono" id="dbconn-' + i + '" type="' + (i === 4 ? "password" : "text") + '" readonly>' +
          (i === 4 ? '<button class="btn btn-plain" data-visible>显示</button>' : "") +
          '<button class="btn btn-plain" data-copy="' + i + '">复制</button></div></div>';
      }).join(""),
      footer: '<button class="btn btn-primary" data-act="close">完成</button>'
    });
    fields.forEach(function(field, i) { qs("#dbconn-" + i, m.el).value = field[1] == null ? "" : field[1]; });
    qs("[data-visible]", m.el).onclick = function() {
      var input = qs("#dbconn-4", m.el);
      input.type = input.type === "password" ? "text" : "password";
      this.textContent = input.type === "password" ? "显示" : "隐藏";
    };
    qsa("[data-copy]", m.el).forEach(function(button) {
      button.onclick = async function() {
        var input = qs("#dbconn-" + button.dataset.copy, m.el);
        try {
          await copyInputValue(input);
          toast("已复制");
        } catch (e) { toast("请选中文本后手动复制", "error"); }
      };
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
  },
  /* ---- 数据库账号管理 ---- */
  async userMgr() {
    var self = this, key = this.tab.key;
    var m = modal({ title: "数据库账号管理 · " + key, width: 760, body: '<div class="boot-loading" style="height:80px"><div class="spinner"></div></div>' });
    var draw = async function() {
      var users = [], mapRows = [];
      try {
        var rs = await Promise.all([
          api("/db/" + key + "/users"),
          api("/db/" + key + "/users/dbmap").catch(function() { return { rows: [] }; }),
        ]);
        users = rs[0] || [];
        mapRows = rs[1].rows || [];
      } catch (e) { qs(".modal-body", m.el).innerHTML = emptyState("warn", "加载失败", e.message); return; }
      // 账号 → 权限范围(全部库 / 各库 + 摘要)
      var byUser = {};
      mapRows.forEach(function(x) {
        var k = x.user + "@" + x.host;
        (byUser[k] = byUser[k] || []).push(x);
      });
      var scopeSummary = function(u, h) {
        var list = byUser[u + "@" + h] || [];
        if (!list.length) return '<span class="help" style="margin:0">未授权(仅可登录)</span>';
        return list.map(function(x) {
          var scope = x.scope === "*" ? "*.*" : x.scope + ".*";
          var pv = x.privs || "";
          var tag = pv.indexOf("SELECT") >= 0 && pv.indexOf("INSERT") >= 0 && pv.indexOf("UPDATE") >= 0 && pv.indexOf("DELETE") >= 0 && pv.split(",").length >= 15 ? "全部" : (pv === "SELECT" ? "只读" : (pv.split(",").length >= 4 && pv.indexOf("SELECT") >= 0 ? "读写" : pv.split(",").slice(0, 3).join(",") + (pv.split(",").length > 3 ? "…" : "")));
          return '<span class="mono" title="' + esc(pv || "USAGE") + '">' + esc(scope) + "(" + esc(tag) + ")</span>";
        }).join("<br>");
      };
      var rows = users.map(function(u) {
        return '<tr><td class="mono">' + esc(u.user) + '</td><td class="mono">' + esc(u.host) + '</td>' +
          '<td style="font-size:12px">' + scopeSummary(u.user, u.host) + '</td>' +
          '<td><div class="ops">' +
          '<button class="btn btn-xs btn-plain" data-grant="' + esc(u.user) + '" data-host="' + esc(u.host) + '">授权</button>' +
          '<button class="btn btn-xs btn-plain" data-grants="' + esc(u.user) + '" data-host="' + esc(u.host) + '">权限</button>' +
          '<button class="btn btn-xs btn-plain" data-pwd="' + esc(u.user) + '" data-host="' + esc(u.host) + '">改密</button>' +
          '<button class="btn btn-xs btn-danger-plain" data-del="' + esc(u.user) + '" data-host="' + esc(u.host) + '">删除</button></div></td></tr>';
      }).join("");
      qs(".modal-body", m.el).innerHTML =
        '<div class="form-item"><div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<input class="input" id="nu-name" placeholder="用户名" style="width:150px">' +
        '<input class="input" id="nu-host" placeholder="主机(留空=%)" style="width:160px">' +
        '<input class="input" id="nu-pwd" placeholder="密码(6-64 位)" style="width:170px">' +
        '<button class="btn btn-sm btn-primary" id="nu-add">创建账号</button></div>' +
        '<div class="help">主机:%(任意主机)/localhost/指定 IP;应用连接时按「用户名@主机」匹配;创建后用「授权」给账号分配库权限</div></div>' +
        (users.length ? '<table class="table"><thead><tr><th>用户名</th><th>主机</th><th>权限范围</th><th style="width:270px">操作</th></tr></thead><tbody>' + rows + '</tbody></table>' : emptyState("info", "暂无账号", "用上方表单创建第一个账号"));
      var nu = qs("#nu-add", m.el);
      if (nu) nu.onclick = async function() {
        var user = qs("#nu-name", m.el).value.trim(), host = qs("#nu-host", m.el).value.trim(), pwd = qs("#nu-pwd", m.el).value;
        if (!user || !pwd) { toast("请填写用户名和密码", "error"); return; }
        try { await api("/db/" + key + "/users/create", { method: "POST", body: { user: user, host: host, password: pwd } }); toast("账号已创建,别忘了授权"); draw(); }
        catch (e) { toast(e.message, "error", 6000); }
      };
      qsa("[data-del]", m.el).forEach(function(b) {
        b.onclick = async function() {
          if (!(await confirmDlg("确定删除账号 <b class=\"mono\">" + esc(b.getAttribute("data-del")) + "@" + esc(b.getAttribute("data-host")) + "</b>?", { danger: true }))) return;
          try { await api("/db/" + key + "/users/delete", { method: "POST", body: { user: b.getAttribute("data-del"), host: b.getAttribute("data-host") } }); toast("已删除"); draw(); }
          catch (e) { toast(e.message, "error", 6000); }
        };
      });
      qsa("[data-pwd]", m.el).forEach(function(b) {
        b.onclick = async function() {
          var r = await promptDlg("修改密码 · " + b.getAttribute("data-del") + "@" + b.getAttribute("data-host"), [{ key: "pwd", label: "新密码", required: true }]);
          if (!r) return;
          try { await api("/db/" + key + "/users/password", { method: "POST", body: { user: b.getAttribute("data-pwd"), host: b.getAttribute("data-host"), password: r.pwd } }); toast("密码已修改"); }
          catch (e) { toast(e.message, "error", 6000); }
        };
      });
      qsa("[data-grants]", m.el).forEach(function(b) {
        b.onclick = async function() {
          try {
            var d = await api("/db/" + key + "/users/grants?user=" + encodeURIComponent(b.getAttribute("data-grants")) + "&host=" + encodeURIComponent(b.getAttribute("data-host")));
            modal({ title: "权限明细 · " + b.getAttribute("data-grants") + "@" + b.getAttribute("data-host"), width: 660,
              body: '<pre class="mono" style="white-space:pre-wrap;background:var(--bg-2, #f6f7f9);padding:12px;border-radius:8px;max-height:50vh;overflow:auto">' + esc(d.grants || "(无)") + "</pre>" });
          } catch (e) { toast(e.message, "error", 6000); }
        };
      });
      qsa("[data-grant]", m.el).forEach(function(b) {
        b.onclick = function() { self.userGrant(key, b.getAttribute("data-grant"), b.getAttribute("data-host")); };
      });
    };
    draw();
  },
  async userGrant(key, user, host, database) {
    var self = this;
    var dbs = [];
    try { dbs = (await api("/db/" + key + "/databases")) || []; } catch (e) { /* 读不到也能授全部库 */ }
    var opts = database ? '<option value="' + esc(database) + '">' + esc(database) + '.*</option>' : ['<option value="*">全部库(*.*)</option>'].concat(dbs.filter(function(d) { return self.SYSTEM_DBS.indexOf(d) < 0; }).map(function(d) {
      return '<option value="' + esc(d) + '">' + esc(d) + ".*</option>";
    })).join("");
    var privList = ["SELECT", "INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "INDEX", "ALTER", "CREATE VIEW", "SHOW VIEW", "LOCK TABLES", "REFERENCES", "EXECUTE", "EVENT", "TRIGGER"];
    var m = modal({ title: "授权 · " + user + "@" + host, width: 540,
      body: '<div class="form-item"><label>数据库范围</label><select class="select" id="gr-db">' + opts + '</select><div class="help">范围为 库.*;跨库需求请按库分别授权</div></div>' +
        '<div class="form-item"><label>权限模板</label><select class="select" id="gr-mode"><option value="rw">读写(增删改查+建表改表索引)</option><option value="ro">只读(仅 SELECT)</option><option value="all">全部权限</option><option value="custom">自定义</option></select></div>' +
        '<div id="gr-custom" style="display:none"><div class="form-item"><label>自定义权限</label><div>' + privList.map(function(p) {
          return '<label class="radio-line" style="display:inline-block;margin:0 12px 4px 0"><input type="checkbox" value="' + p + '"> ' + p + "</label>";
        }).join("") + "</div></div></div>",
      footer: '<button class="btn btn-plain" data-act="revoke">收回该库权限</button><button class="btn btn-plain" data-act="no">关 闭</button><button class="btn btn-primary" data-act="yes">应 用</button>' });
    qs("#gr-mode", m.el).onchange = function() { qs("#gr-custom", m.el).style.display = this.value === "custom" ? "" : "none"; };
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="revoke"]', m.el).onclick = async function() {
      var db = qs("#gr-db", m.el).value;
      if (!(await confirmDlg("收回 <b class=\"mono\">" + esc(user) + "@" + esc(host) + "</b> 在 <b class=\"mono\">" + (db === "*" ? "*.*" : db + ".*") + "</b> 上的全部权限?", { danger: true }))) return;
      try { await api("/db/" + key + "/users/revoke", { method: "POST", body: { user: user, host: host, db: db } }); toast("已收回"); m.close(); }
      catch (e) { toast(e.message, "error", 6000); }
    };
    qs('[data-act="yes"]', m.el).onclick = async function() {
      var mode = qs("#gr-mode", m.el).value, db = qs("#gr-db", m.el).value;
      var privs = [];
      if (mode === "all") privs = ["ALL"];
      else if (mode === "rw") privs = ["SELECT", "INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "INDEX", "ALTER"];
      else if (mode === "ro") privs = ["SELECT"];
      else qsa("#gr-custom input:checked", m.el).forEach(function(x) { privs.push(x.value); });
      if (!privs.length) { toast("请至少选择一项权限", "error"); return; }
      try { await api("/db/" + key + "/users/grant", { method: "POST", body: { user: user, host: host, db: db, privs: privs } }); toast("授权成功"); m.close(); }
      catch (e) { toast(e.message, "error", 6000); }
    };
  },
  /* ---- 主从同步 ---- */
  async replMgr() {
    var self = this, key = this.tab.key;
    var m = modal({ title: "主从同步 · " + key, width: 640, body: '<div class="boot-loading" style="height:80px"><div class="spinner"></div></div>' });
    var st = null;
    try { st = await api("/db/replication"); }
    catch (e) { qs(".modal-body", m.el).innerHTML = emptyState("warn", "加载失败", e.message); return; }
    var body = qs(".modal-body", m.el);
    if (st && st.configured) {
      var ioTag = st.io_running === "Yes" ? stateTag(true, "IO 正常") : stateTag(false, "IO " + (st.io_running || "-"));
      var sqlTag = st.sql_running === "Yes" ? stateTag(true, "SQL 正常") : stateTag(false, "SQL " + (st.sql_running || "-"));
      var behind = st.seconds_behind === "0" ? "0 秒(实时)" : (st.seconds_behind || "NULL(复制中断)") + " 秒";
      body.innerHTML =
        '<div class="settings-grid">' +
        '<div><label>从库</label><div class="mono">' + esc(st.slave_host + ":" + st.slave_port) + "</div></div>" +
        '<div><label>复制账号</label><div class="mono">' + esc(st.repl_user) + "</div></div>" +
        '<div><label>IO / SQL 线程</label><div>' + ioTag + " " + sqlTag + "</div></div>" +
        '<div><label>同步延迟</label><div>' + esc(behind) + "</div></div>" +
        '<div><label>已初始化的库</label><div class="mono" style="font-size:12px">' + esc((st.db_list || []).join(" ") || "-") + "</div></div>" +
        '<div><label>建立时间</label><div>' + esc(st.created || "-") + "</div></div></div>" +
        (st.last_io_error ? '<div class="help" style="color:var(--danger);margin-top:8px">IO 错误: ' + esc(st.last_io_error) + "</div>" : "") +
        (st.last_sql_error ? '<div class="help" style="color:var(--danger);margin-top:8px">SQL 错误: ' + esc(st.last_sql_error) + "</div>" : "") +
        (st.healed ? '<div class="help" style="margin-top:8px">检测到主库 binlog 配置丢失(容器被重建),已自动补写并重启</div>' : "") +
        '<div class="help" style="margin-top:8px">从库数据由 binlog 实时回放;主库容器重建后 binlog 配置会自动补写</div>';
      m.el.querySelector(".modal-footer") && m.el.querySelector(".modal-footer").remove();
      var foot = document.createElement("div");
      foot.className = "modal-footer";
      foot.innerHTML = '<button class="btn btn-plain" data-act="refresh">刷 新</button>' +
        '<button class="btn btn-plain" data-act="stop">暂 停</button>' +
        '<button class="btn btn-plain" data-act="start">恢 复</button>' +
        '<button class="btn btn-danger-plain" data-act="reset">解除主从</button>' +
        '<button class="btn btn-primary" data-act="close">关 闭</button>';
      m.el.appendChild(foot);
      foot.querySelector('[data-act="close"]').onclick = m.close;
      foot.querySelector('[data-act="refresh"]').onclick = function() { self.replMgr(); m.close(); };
      foot.querySelector('[data-act="stop"]').onclick = async function() {
        try { await api("/db/replication/stop", { method: "POST", body: {} }); toast("复制已暂停"); self.replMgr(); m.close(); }
        catch (e) { toast(e.message, "error", 6000); }
      };
      foot.querySelector('[data-act="start"]').onclick = async function() {
        try { await api("/db/replication/start", { method: "POST", body: {} }); toast("复制已恢复"); self.replMgr(); m.close(); }
        catch (e) { toast(e.message, "error", 6000); }
      };
      foot.querySelector('[data-act="reset"]').onclick = async function() {
        if (!(await confirmDlg("解除主从同步?<br><span style='font-size:12px;color:var(--text-3)'>从库将停止并清除复制配置(已同步的数据保留);主库 binlog 与复制账号保留</span>", { danger: true }))) return;
        try { await api("/db/replication/reset", { method: "POST", body: {} }); toast("主从已解除"); m.close(); }
        catch (e) { toast(e.message, "error", 6000); }
      };
      return;
    }
    // 向导:主库=当前实例,从库=外部可达 MySQL/MariaDB
    var dbs = [];
    try { dbs = ((await api("/db/" + key + "/databases")) || []).filter(function(d) { return self.SYSTEM_DBS.indexOf(d) < 0; }); } catch (e) { /* 忽略 */ }
    body.innerHTML =
      '<div class="settings-hint" style="margin:0 0 10px">主库为当前实例(<b class="mono">' + esc(key) + '</b>),从库填一台<b>可从主库访问到的</b> MySQL/MariaDB(另一台服务器的库、本机另一个容器均可,需 root 密码)。未开启 binlog 时面板会写入配置并<b>重启数据库容器</b>(应用短暂断连)。</div>' +
      '<div class="settings-grid">' +
      '<div><label>从库地址(面板连从库用)</label><input class="input" id="rp-host" placeholder="如 192.168.1.10 或 db.example.com"></div>' +
      '<div><label>从库端口</label><input class="input" id="rp-port" value="3306"></div>' +
      '<div><label>从库 root 密码</label><input class="input" type="password" id="rp-spass"></div>' +
      '<div><label>主库地址(从库回连主库用)</label><input class="input" id="rp-mhost" placeholder="同 Docker 网络填容器名如 kun-mysql;跨机填可达 IP"></div>' +
      '<div><label>主库复制端口</label><input class="input" id="rp-mport" value="3306"></div>' +
      '<div><label>复制账号</label><input class="input" id="rp-user" value="repl"></div>' +
      '<div><label>复制账号密码</label><input class="input" id="rp-rpass" placeholder="6-64 位"></div></div>' +
      '<div class="form-item" style="margin-top:10px"><label class="radio-line"><input type="checkbox" id="rp-init" checked> 全量初始化:把主库业务库导出导入从库(从库同名业务库必须为空)</label>' +
      '<div id="rp-dbs" style="margin-top:6px;display:none">' + (dbs.length ? dbs.map(function(d) {
        return '<label class="radio-line" style="display:inline-block;margin:0 12px 4px 0"><input type="checkbox" value="' + esc(d) + '" checked> ' + esc(d) + "</label>";
      }).join("") : '<span class="help">主库暂无业务库</span>') + "</div></div>" +
      '<div class="help" style="margin-top:6px">从库需与主库同系列(MySQL↔MySQL / MariaDB↔MariaDB)且配置文件里已设置 server-id(MySQL 5.7 必须,仅运行时设置不生效);主库端口需对从库可达——若主库端口绑定在 127.0.0.1,请先改绑内网/公网地址并配好防火墙(建议只放行从库 IP)。</div>';
    qs("#rp-init", body).onchange = function() { qs("#rp-dbs", body).style.display = this.checked ? "" : "none"; };
    m.el.querySelector(".modal-footer") && m.el.querySelector(".modal-footer").remove();
    var foot = document.createElement("div");
    foot.className = "modal-footer";
    foot.innerHTML = '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">建立主从同步</button>';
    m.el.appendChild(foot);
    foot.querySelector('[data-act="no"]').onclick = m.close;
    foot.querySelector('[data-act="yes"]').onclick = async function() {
      var init = qs("#rp-init", body).checked;
      var bodyReq = {
        key: key,
        slave_host: qs("#rp-host", body).value.trim(),
        slave_port: qs("#rp-port", body).value.trim() || "3306",
        master_host: qs("#rp-mhost", body).value.trim(),
        master_port: qs("#rp-mport", body).value.trim() || "3306",
        repl_user: qs("#rp-user", body).value.trim() || "repl",
        repl_pass: qs("#rp-rpass", body).value,
        slave_pass: qs("#rp-spass", body).value,
        init_dump: init,
      };
      if (!bodyReq.master_host) { toast("请填写主库地址(从库回连主库用)", "error"); return; }
      if (init) bodyReq.dbs = qsa("#rp-dbs input:checked", body).map(function(x) { return x.value; });
      try {
        var d = await api("/db/replication/setup", { method: "POST", body: bodyReq });
        m.close();
        taskModal(d.task_id, function(status) {
          if (status === "success") { toast("主从同步已建立"); }
        });
      } catch (e) { toast(e.message, "error", 8000); }
    };
  },
  async loadDbList(el, nativePMA, legacyPMA) {
    var self = this, key = this.tab.key;
    var wrap = qs("#db-table-wrap", el);
    if (!wrap) return;
    var base = "/db/" + encodeURIComponent(key);
    var dbs, connections, failed = false;
    try {
      [dbs, connections] = await Promise.all([
        api(base + "/databases"),
        api(base + "/connections").catch(function() { failed = true; return []; })
      ]);
    } catch (e) { wrap.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (!wrap.isConnected) return;
    dbs = dbs || [];
    var credentials = new Map((connections || []).map(function(c) { return [c.database, c]; }));
    var databases = dbs.filter(function(d) { return !self.SYSTEM_DBS.includes(d); });
    var system = dbs.filter(function(d) { return self.SYSTEM_DBS.includes(d); });
    var count = qs("#db-stat-dbs", el);
    if (count) count.textContent = databases.length;
    var slot = qs("#db-sys-slot", el);
    slot.innerHTML = system.length ? '<button class="btn btn-xs btn-plain" id="db-showsys">' +
      (this._showSys ? "隐藏系统库" : "系统库 (" + system.length + ")") + '</button>' : "";
    if (system.length) qs("#db-showsys", slot).onclick = function() {
      self._showSys = !self._showSys;
      self.loadDbList(el, nativePMA, legacyPMA);
    };

    var shown = this._showSys ? databases.concat(system) : databases;
    if (!shown.length) {
      wrap.innerHTML = '<div class="db-empty">' + I("database") + '<p>还没有业务数据库</p><p class="help">添加数据库时会同时创建应用账号。</p></div>';
      return;
    }
    function button(action, label, danger) {
      return '<button class="btn btn-xs ' + (danger ? "btn-danger-plain" : "btn-plain") + '" data-db-action="' + action + '">' + label + '</button>';
    }
    var mysql = !key.startsWith("postgresql");
    wrap.innerHTML = '<div class="table-wrap"><table class="table db-list"><thead><tr><th>数据库</th><th>应用用户名</th><th>密码</th><th>备注</th><th>操作</th></tr></thead><tbody>' +
      shown.map(function(database) {
        var conn = credentials.get(database);
        var isSystem = self.SYSTEM_DBS.includes(database);
        var editable = /^[a-z0-9_]{1,64}$/.test(database);
        var actions = button("tools", "工具");
        if (!isSystem) {
          actions = button("backup", "备份") + button("import", "导入") + actions;
          if (nativePMA || legacyPMA) actions += button("pma", nativePMA ? "管理" : "phpMyAdmin");
          if (mysql || conn) actions += button("permissions", "权限");
          if (conn) actions += button("rotate", "改密");
          else if (!failed && editable) actions += button("account", "创建账号");
          if (editable) actions += button("delete", "删除", true);
        }
        return '<tr data-database="' + esc(database) + '"><td><b class="mono">' + esc(database) + '</b>' +
          (isSystem ? ' <span class="tag tag-info">系统</span>' : '') +
          '</td><td class="mono">' + (conn ? esc(conn.user) : isSystem ? '—' : failed ? '读取失败' : '未绑定') + '</td><td>' +
          (conn ? '<span aria-label="密码已隐藏">••••••••</span> ' + button("connection", "查看 / 复制") : '—') +
          '</td><td>' + esc(conn && conn.note || "—") + '</td><td><div class="ops">' + actions + '</div></td></tr>';
      }).join("") + '</tbody></table></div>';
    qsa("[data-db-action]", wrap).forEach(function(b) {
      b.onclick = async function() {
        var database = b.closest("[data-database]").dataset.database;
        var action = b.dataset.dbAction;
        var conn = credentials.get(database);
        if (action === "account" || action === "rotate") return self.accountDialog(el, key, database, action === "rotate");
        if (action === "pma") {
          if (nativePMA) return PAGES.apps.openNativePMA(key, database);
          window.open(legacyPMA + "index.php?db=" + encodeURIComponent(database), "_blank", "noopener");
          return;
        }
        if (action === "permissions") return self.permissionsDialog(key, database, conn);
        if (action === "import") return self.importDialog(key, database);
        if (action === "tools" || action === "backup") {
          self.tab.database = database;
          self.tab.view = action;
          return self.manager(qs("#db-mgr", el), action);
        }
        if (action === "connection") {
          b.disabled = true;
          try { self.connectionDialog(await api(base + "/connections/" + encodeURIComponent(database))); }
          catch (e) { toast(e.message, "error"); }
          finally { b.disabled = false; }
          return;
        }
        if (action === "delete") {
          const account = !key.startsWith("postgresql") && conn?.user;
          const dropAccount = await self.confirmDatabaseDrop(database, account);
          if (dropAccount === null) return;
          try {
            const result = await api(base + "/drop-db", {method: "POST", body: {name: database, drop_account: dropAccount}});
            toast(result?.warning || "数据库已删除", result?.warning ? "info" : "success", 8000);
            if (self.tab.database === database) {
              self.tab.database = self.tab.view = "";
              qs("#db-mgr", el).innerHTML = "";
            }
            self.loadDbList(el, nativePMA, legacyPMA);
          } catch (e) { toast(e.message, "error"); }
        }
      };
    });
    if (this.tab.view && shown.includes(this.tab.database)) await this.manager(qs("#db-mgr", el), this.tab.view);
  },
  confirmDatabaseDrop(database, account) {
    return new Promise(resolve => {
      const dialog = openLayer({
        title: "删除数据库 · " + database,
        body: '<p>删除后库内数据将丢失。</p>' + (account ?
          '<label class="radio-line"><input type="checkbox" id="db-drop-account"> 同时删除应用账号 ' + esc(account) + '</label>' :
          '<p class="help">数据库账号会保留。</p>'),
        footer: '<button class="btn btn-plain" data-act="cancel">取消</button><button class="btn btn-danger" data-act="delete">确认删除</button>',
        onClose: () => resolve(null),
      });
      qs('[data-act="cancel"]', dialog.el).onclick = dialog.close;
      qs('[data-act="delete"]', dialog.el).onclick = () => {
        resolve(!!qs("#db-drop-account", dialog.el)?.checked);
        dialog.close();
      };
    });
  },
  async permissionsDialog(key, database, conn) {
    if (conn && conn.account_host) return this.userGrant(key, conn.user, conn.account_host, database);
    if (key.startsWith("postgresql")) {
      modal({
        title: "权限 · " + database, width: 480,
        body: '<div class="help">应用角色 <b class="mono">' + esc(conn.user) + '</b> 可连接此库，在 public 架构中创建对象和读写已授权的数据。</div>'
      });
      return;
    }
    var self = this;
    try {
      var result = await api("/db/" + encodeURIComponent(key) + "/users/dbmap");
      var rows = (result.rows || []).filter(function(r) { return r.scope === database; });
      var m = modal({
        title: "库级权限 · " + database, width: 620,
        body: rows.length ? tableHTML([
          {title: "账号", render: function(r) { return esc(r.user + "@" + r.host); }},
          {title: "权限", render: function(r) { return esc(r.privs); }},
          {title: "操作", render: function(r) { return '<button class="btn btn-xs btn-plain" data-permission="' + rows.indexOf(r) + '">管理</button>'; }}
        ], rows) : '<div class="help">暂无库级授权。可在本库这一行创建专用账号。</div>'
      });
      qsa("[data-permission]", m.el).forEach(function(b) {
        b.onclick = function() {
          var r = rows[Number(b.dataset.permission)];
          m.close();
          self.userGrant(key, r.user, r.host, database);
        };
      });
    } catch (e) { toast(e.message, "error"); }
  },
  importDialog(key, db, layered = false) {
    var m = (layered ? openLayer : modal)({
      title: "导入 SQL · " + db, width: 520,
      body: '<div class="form-item"><label for="db-import-file">备份文件（.sql 或 .sql.gz）</label><input class="input" id="db-import-file" type="file" accept=".sql,.sql.gz,.gz"></div>' +
        '<div class="help">将对当前数据库执行备份中的 SQL，文件中的语句可能覆盖已有数据。</div>',
      footer: '<button class="btn btn-plain" data-act="cancel">取消</button><button class="btn btn-primary" data-act="import">导入</button>'
    });
    qs('[data-act="cancel"]', m.el).onclick = m.close;
    qs('[data-act="import"]', m.el).onclick = async function() {
      var file = qs("#db-import-file", m.el).files[0];
      if (!file) { toast("请选择 SQL 文件", "error"); return; }
      this.disabled = true;
      var form = new FormData();
      form.append("key", key);
      form.append("database", db);
      form.append("file", file);
      try {
        var response = await fetch("/api/v1/db/import", {method: "POST", headers: {"Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY)}, body: form});
        var result = await response.json();
        if (result.code !== 0) throw new Error(result.message || "导入失败");
        m.close();
        taskModal(result.data.id, function(status) { if (status === "success") toast("导入完成"); });
      } catch (e) { toast(e.message, "error", 6000); this.disabled = false; }
    };
  },
  async manager(el, view) {
    var key = this.tab.key;
    var db = this.tab.database;
    if (!el) return;
    if (!db) {
      el.innerHTML = "";
      return;
    }

    el.innerHTML = '<div class="card page-fade"><div class="card-title"><span>当前管理: <b class="mono">' + esc(db) + '</b><span class="tag tag-info" style="margin-left:8px">' + esc(key) + "</span></span></div>" + skeletonTable(3, 3, 140) + "</div>";

    if (view === "backup") {
      this.renderBackupPanel(el, key, db);
      el.scrollIntoView({block: "nearest"});
      return;
    }
    var tables = [];
    try { tables = (await api("/db/" + key + "/tables?db=" + encodeURIComponent(db))) || []; }
    catch (e) { tables = []; }
    if (!el.isConnected || this.tab.key !== key || this.tab.database !== db || this.tab.view !== view) return;

    var displayName = esc(db);
    el.innerHTML = `
      <div class="grid-2 db-mgr-grid">
        <div class="card page-fade db-tbl-panel" style="padding:14px">
          <div class="card-title" style="font-size:13px;margin-bottom:10px">表列表${tables.length ? ' (' + tables.length + ")" : ""}</div>
          ${tables.length ? '<div class="db-tbl-list">' + tables.map(function(t) { return '<div class="db-tbl-item" data-tbl="' + esc(t) + '" title="' + esc(t) + '">' + I("database", "db-tbl-ico") + '<span class="mono">' + esc(t) + "</span></div>"; }).join("") + "</div>" : '<div style="font-size:12px;color:var(--text-3)">无表</div>'}
        </div>
        <div>
          <div class="card page-fade">
            <div class="card-title">${displayName} · SQL 控制台</div>
            <textarea class="textarea mono" id="db-sql" rows="4" placeholder="SELECT * FROM table LIMIT 20;"></textarea>
            <div style="margin-top:10px;display:flex;gap:10px;align-items:center">
              <button class="btn btn-primary" id="db-run">${I("play")} 执行</button>
              <button class="btn btn-plain" id="db-sql-clear">${I("close")} 清空</button>
              <span class="help">以数据库管理员身份执行。点击表名可运行查询。</span>
            </div>
            <div id="db-result" style="margin-top:14px"></div>
          </div>
        </div>
      </div>`;
    el.scrollIntoView({block: "nearest"});

    // 点击表名自动 SELECT
    qsa("[data-tbl]", el).forEach(function(n) {
      n.onclick = function() {
        var tbl = n.dataset.tbl;
        var sqlBox = qs("#db-sql", el);
        sqlBox.value = key === "postgresql" || key === "postgresql-native"
          ? 'SELECT * FROM public."' + tbl.replace(/"/g, '""') + '" LIMIT 20'
          : "SELECT * FROM `" + tbl.replace(/`/g, "``") + "` LIMIT 20";
        qs("#db-run", el).click();
      };
    });

    var sqlClear = qs("#db-sql-clear", el);
    if (sqlClear) sqlClear.onclick = function() { qs("#db-sql", el).value = ""; qs("#db-result", el).innerHTML = ""; };

    // SQL 执行(表格化结果)
    var run = qs("#db-run", el);
    if (run) run.onclick = async function() {
      var sql = qs("#db-sql", el).value.trim();
      var box = qs("#db-result", el);
      if (!sql) { toast("请输入 SQL", "error"); return; }
      box.innerHTML = '<div class="boot-loading" style="height:50px"><div class="spinner"></div></div>';
      try {
        var r = await api("/db/select", { method: "POST", body: { key: key, database: db, sql: sql } });
        var cols = r.columns || [], rows = r.rows || [];
        if (!cols.length) { box.innerHTML = '<div class="help">执行成功(无返回数据)</div>'; return; }
        var html = '<div class="table-wrap" tabindex="0" role="region" aria-label="SQL 查询结果"><table class="table"><thead><tr>';
        cols.forEach(function(c) { html += "<th>" + esc(c) + "</th>"; });
        html += "</tr></thead><tbody>";
        rows.forEach(function(row) {
          html += "<tr>";
          row.forEach(function(v) { html += "<td>" + (v === null ? '<span style="color:var(--text-3)">NULL</span>' : esc(String(v))) + "</td>"; });
          html += "</tr>";
        });
        html += "</tbody></table></div>";
        box.innerHTML = html;
      } catch (e) {
        box.innerHTML = '<div class="alert alert-warning">' + esc(e.message) + "</div>";
      }
    };

  },
  backupDialog(key, db) {
    const m = openLayer({
      title: "数据库备份 · " + db, width: 760, body: '<div data-db-backup></div>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    this.renderBackupPanel(qs("[data-db-backup]", m.el), key, db, true);
  },
  renderBackupPanel(el, key, db, layered = false) {
    var self = this;
    var base = "/db/" + encodeURIComponent(key) + "/backups";
    el.innerHTML = `<div class="card page-fade" id="db-backup-panel">
      <div class="card-title"><span>${esc(db)} · 备份</span><span class="title-actions"><button class="btn btn-sm btn-primary" id="db-backup">${I("download")} 立即备份</button><button class="btn btn-sm btn-plain" id="db-import">${I("upload")} 导入 SQL</button></span></div>
      <div id="db-bak-list"></div>
    </div>`;
    var loadBackups = async function() {
      var listEl = qs("#db-bak-list", el);
      if (!listEl) return;
      try {
        var list = (await api(base + "?database=" + encodeURIComponent(db))) || [];
        listEl.innerHTML = tableHTML([
          { title: "文件", render: function(r) { return '<span class="mono">' + esc(r.file) + "</span>"; } },
          { title: "大小", width: "100px", render: function(r) { return fmtBytes(r.size); } },
          { title: "时间", width: "160px", render: function(r) { return esc(r.time); } },
          { title: "操作", width: "160px", render: function(r) {
            return '<div class="ops"><button class="btn btn-sm btn-plain" data-dl="' + esc(r.file) + '">下载</button>' +
              '<button class="btn btn-sm btn-plain" data-restore="' + esc(r.file) + '">恢复</button>' +
              '<button class="btn btn-sm btn-danger-plain" data-del="' + esc(r.file) + '">删除</button></div>'; } },
        ], list, "暂无备份", "archive");
        qsa("[data-dl]", listEl).forEach(function(b) {
          b.onclick = function() {
            window.open("/api/v1" + base + "/download?token=" + encodeURIComponent(localStorage.getItem(TOKEN_KEY)) + "&file=" + encodeURIComponent(b.dataset.dl), "_blank");
          };
        });
        qsa("[data-del]", listEl).forEach(function(b) {
          b.onclick = async function() {
            if (!(await confirmDlg("确定删除该备份吗?"))) return;
            try { await api(base + "/" + encodeURIComponent(b.dataset.del), { method: "DELETE" }); toast("已删除"); loadBackups(); }
            catch (e) { toast(e.message, "error"); }
          };
        });
        qsa("[data-restore]", listEl).forEach(function(b) {
          b.onclick = async function() {
            if (!(await confirmDlg("用备份 <b>" + esc(b.dataset.restore) + "</b> 恢复到当前库?<br><span style='font-size:12px;color:var(--text-3)'>将执行 SQL 导入,同名表数据会被覆盖</span>", { danger: true }))) return;
            try {
              var d = await api("/db/import-backup", { method: "POST", body: { key: key, database: db, file: b.dataset.restore } });
              taskModal(d.id, function(status) { if (status === "success") toast("恢复完成"); });
            } catch (e) { toast(e.message, "error", 6000); }
          };
        });
      } catch (e) { listEl.innerHTML = emptyState("warn", "加载失败", e.message); }
    };
    loadBackups();
    qs("#db-import", el).onclick = function() { self.importDialog(key, db, layered); };
    qs("#db-backup", el).onclick = async function() {
      this.disabled = true;
      toast("正在备份(大库可能需要数分钟)...", "info", 5000);
      try {
        await api("/db/backup", { method: "POST", body: { key: key, database: db }, timeout: 0 });
        toast("备份完成");
        loadBackups();
      } catch (e) { toast(e.message, "error", 5000); }
      finally { this.disabled = false; }
    };
  },
};

/* ================= 计划任务 ================= */
function bindCronDatabases(root, job) {
  const instance = qs("#cr-dbkey", root), database = qs("#cr-dbname", root);
  const refresh = qs("#cr-db-refresh", root), help = qs("#cr-db-help", root);
  let revision = 0;

  function reset(select, text) {
    select.disabled = true;
    select.replaceChildren(new Option(text, ""));
  }

  async function loadNames(preferred) {
    const key = instance.value, current = ++revision;
    help.textContent = "";
    reset(database, "正在读取数据库…");
    try {
      const list = await api("/db/" + encodeURIComponent(key) + "/databases");
      if (current !== revision || !database.isConnected) return;
      // 保留旧任务原先指定的库，新建时只列出业务库。
      const names = (list || []).filter(name => !PAGES.databases.SYSTEM_DBS.includes(name) ||
        (key === job.db_key && name === job.db_name));
      reset(database, names.length ? "请选择数据库" : "该实例暂无业务库");
      for (const name of names) database.add(new Option(name, name));
      database.disabled = !names.length;
      if (preferred && names.includes(preferred)) database.value = preferred;
      else if (preferred) help.textContent = "未找到原数据库「" + preferred + "」，请检查实例或重新选择。";
    } catch (e) {
      if (current !== revision || !database.isConnected) return;
      reset(database, "读取数据库失败，请刷新重试");
      help.textContent = e.message;
    }
  }

  async function loadInstances() {
    const current = ++revision;
    const key = instance.value || job.db_key;
    const name = database.value || (key === job.db_key ? job.db_name : "");
    refresh.disabled = true;
    help.textContent = "";
    reset(instance, "正在读取实例…");
    reset(database, "请先选择数据库实例");
    try {
      const list = await api("/db/instances");
      if (current !== revision || !instance.isConnected) return;
      const running = (list || []).filter(item => item.running);
      const missing = key && !running.some(item => item.key === key);
      instance.replaceChildren();
      if (!running.length || missing) {
        instance.add(new Option(running.length ? "请选择数据库实例" : "没有运行中的数据库实例", ""));
        instance.options[0].disabled = true;
      }
      for (const item of running) {
        const label = item.native && item.type === "mysql" ? "原生 MySQL" : item.name;
        instance.add(new Option(label || item.key, item.key));
      }
      instance.disabled = !running.length;
      instance.value = missing ? "" : key || running[0]?.key || "";
      if (missing) {
        help.textContent = "原实例「" + key + "」未运行或已移除" + (name ? "，原数据库为「" + name + "」" : "") + "。";
      } else if (instance.value) {
        return loadNames(name);
      }
    } catch (e) {
      if (current !== revision || !instance.isConnected) return;
      reset(instance, "读取实例失败，请刷新重试");
      help.textContent = e.message;
    } finally {
      refresh.disabled = false;
    }
  }

  instance.onchange = () => loadNames(instance.value === job.db_key ? job.db_name : "");
  refresh.onclick = loadInstances;
  return loadInstances();
}

PAGES.cron = {
  title: "计划任务",
  async render(el) {
    el.innerHTML = '<div class="card"><div class="card-title">计划任务<button class="btn btn-sm btn-primary" id="btn-add-cron">' + I("plus") + ' 创建任务</button></div>' +
      '<div id="cron-table">' + skeletonTable(6, 6) + "</div></div>";
    var self = this;
    var list;
    try { list = (await api("/crons")) || []; }
    catch (e) { qs("#cron-table", el).innerHTML = emptyState("warn", "加载失败", e.message); return; }
    window.__cronList = list;
    var typeTag = { shell: '<span class="tag tag-primary">脚本</span>', backup: '<span class="tag tag-warning">目录备份</span>', sitebackup: '<span class="tag tag-warning">网站备份</span>', logrotate: '<span class="tag tag-info">日志切割</span>', dbbackup: '<span class="tag tag-success">数据库备份</span>', trashclean: '<span class="tag tag-purple">回收站清理</span>', panelbackup: '<span class="tag tag-warning">面板备份</span>', containerlog: '<span class="tag tag-info">容器日志</span>', buildcache: '<span class="tag tag-info">构建缓存</span>' };
    var html;
    if (!list.length) {
      html = emptyState("clock", "暂无计划任务", "可添加网站备份、数据库备份、日志切割或脚本等任务");
    } else {
      html = '<div class="table-wrap"><table class="table"><thead><tr><th>任务名称</th><th style="width:90px">类型</th><th style="width:130px">执行周期</th><th style="width:170px">上次执行</th><th style="width:80px">结果</th><th style="width:130px">下次执行</th><th style="width:60px">启用</th><th style="width:280px">操作</th></tr></thead><tbody>' +
        list.map(function(r) {
          var stat = r.last_status === "success" ? '<span class="tag tag-success">成功</span>' : r.last_status === "failed" ? '<span class="tag tag-danger">失败</span>' : '<span class="help">未执行</span>';
          return '<tr><td><b>' + esc(r.name) + "</b></td>" +
            "<td>" + (typeTag[r.type] || esc(r.type)) + "</td>" +
            '<td class="mono">' + esc(r.spec) + "</td>" +
            '<td class="waf-nowrap">' + esc(r.last_run || "-") + "</td>" +
            "<td>" + stat + "</td>" +
            '<td class="waf-nowrap">' + esc(r.next_run || "-") + "</td>" +
            '<td><span class="switch ' + (r.enabled ? "on" : "") + '" data-id="' + r.id + '"></span></td>' +
            '<td><div class="ops"><button class="btn btn-sm btn-primary" data-cedit="' + r.id + '">编辑</button>' +
            '<button class="btn btn-sm btn-plain" data-run="' + r.id + '">执行</button>' +
            '<button class="btn btn-sm btn-plain" data-log="' + r.id + '">日志</button>' +
            '<button class="btn btn-sm btn-danger-plain" data-del="' + r.id + '">删除</button></div></td></tr>';
        }).join("") + "</tbody></table></div>";
    }
    qs("#cron-table", el).innerHTML = html;
    bindSwitch("#cron-table .switch", function(id, on) {
      return api("/crons/" + id + "/toggle", { method: "POST", body: { enabled: on } }).then(function() { toast(on ? "已启用" : "已停用"); });
    });
    qsa("[data-run]", el).forEach(function(b) {
      b.onclick = function() {
        api("/crons/" + b.dataset.run + "/run", { method: "POST", body: "{}" }).then(function() { toast("已触发执行"); setTimeout(function() { self.render(el); }, 2500); });
      };
    });
    qsa("[data-log]", el).forEach(function(b) {
      b.onclick = function() { self.logDialog(b.dataset.log); };
    });
    qsa("[data-del]", el).forEach(function(b) {
      b.onclick = function() {
        confirmDlg("确定删除该任务吗?执行日志将一并清除。").then(function(ok) {
          if (!ok) return;
          api("/crons/" + b.dataset.del, { method: "DELETE" }).then(function() { toast("已删除"); self.render(el); });
        });
      };
    });
    qs("#btn-add-cron", el).onclick = function() { self.jobDialog(null, el); };
    qsa("[data-cedit]", el).forEach(function(b) {
      b.onclick = function() {
        var job = null;
        try { job = (window.__cronList || []).find(function(x) { return x.id === b.getAttribute("data-cedit"); }); } catch (e) {}
        if (!job) { toast("任务数据未加载", "error"); return; }
        self.jobDialog(job, el);
      };
    });
  },
  /* 创建/编辑计划任务(job 为空 = 创建) */
  jobDialog(job, el, options = {}) {
    var self = this;
    var isEdit = !!job?.id;
    var website = options.site;
    job = job || (website ? { type: "sitebackup", site_id: website.id, name: "网站备份 · " + website.alias, spec: "0 3 * * *" } : {});
    var m = (website ? openLayer : modal)({
      title: (isEdit ? "编辑计划任务 · " : "创建计划任务") + (isEdit ? job.name : ""), width: 600,
      body:
        '<div class="form-item required"><label>任务名称</label><input class="input" id="cr-name" value="' + esc(job.name || "") + '" placeholder="如 每日凌晨备份网站"></div>' +
        '<div class="form-item required"><label>任务类型</label><select class="select" id="cr-type"' + (isEdit || website ? " disabled" : "") + '>' +
        '<option value="shell">Shell 脚本</option><option value="sitebackup">网站备份</option><option value="backup">目录备份</option><option value="dbbackup">数据库备份</option><option value="logrotate">网站日志切割</option><option value="trashclean">回收站清理</option><option value="panelbackup">面板备份</option><option value="containerlog">容器日志清理</option><option value="buildcache">构建缓存清理</option></select></div>' +
        (isEdit ? '<div class="help" style="margin:6px 0 12px">类型创建后不可修改,如需更换类型请新建任务</div>' : "") +
        '<div class="form-item required"><label>执行周期</label><select class="select" id="cr-cyc" style="max-width:240px">' +
        '<option value="day">每天</option><option value="week">每周</option><option value="month">每月</option>' +
        '<option value="hour">每小时</option><option value="minute">每 N 分钟</option><option value="custom">自定义(cron)</option></select></div>' +
        '<div id="cr-cyc-fields" style="margin-bottom:12px"></div>' +
        '<div id="cr-shell">' +
        '<div class="form-row2"><div class="form-item"><label for="cr-run-user">执行用户</label>' +
        '<select class="select" id="cr-run-user"><option value="">面板运行用户</option></select>' +
        '<div class="help" id="cr-run-user-help" role="status"></div></div>' +
        '<div class="form-item"><label for="cr-work-dir">工作目录</label><input class="input mono" id="cr-work-dir" value="' +
        esc(job.work_dir || "") + '" placeholder="留空使用面板工作目录"></div></div>' +
        '<div class="form-item required"><label>脚本命令</label><textarea class="textarea mono" id="cr-cmd" rows="4">' + esc(job.command || "") + "</textarea></div></div>" +
        '<div id="cr-backup" style="display:none">' +
        '<div class="form-item required"><label>备份源目录</label><input class="input mono" id="cr-src" value="' + esc(job.backup_src || "") + '"></div>' +
        '<div class="form-item required"><label>备份保存目录</label><input class="input mono" id="cr-dir" value="' + esc(job.backup_dir || "") + '"></div>' +
        '<div class="form-item"><label>保留份数</label><input class="input" id="cr-keep" type="number" value="' + (job.keep || 5) + '" style="max-width:140px"></div>' +
        '<div class="form-item"><label style="display:flex;gap:8px;align-items:center"><input type="checkbox" id="cr-remote" ' + (job.remote ? "checked" : "") + '> 同时上传到远程备份目标（在「备份与清理」中配置）</label></div></div>' +
        '<div id="cr-sitebackup" style="display:none">' +
        '<div class="form-item required"><label for="cr-website">备份网站</label><select class="select" id="cr-website" disabled><option value="">请选择网站</option></select></div>' +
        '<div class="form-item"><label for="cr-site-keep">保留份数</label><input class="input" id="cr-site-keep" type="number" min="1" value="' + (job.keep || 10) + '" style="max-width:140px"></div>' +
        '<div class="help">手动备份和定时备份会出现在该网站的备份列表中。</div></div>' +
        '<div id="cr-dbbackup" style="display:none">' +
        '<div class="form-item required"><label for="cr-dbkey">数据库实例</label>' +
        '<div style="display:flex;align-items:center;gap:8px"><select class="select" id="cr-dbkey" style="min-width:0" disabled></select>' +
        '<button type="button" class="btn btn-sm btn-plain" id="cr-db-refresh" title="刷新实例和数据库列表">' + I("refresh") + ' 刷新</button></div></div>' +
        '<div class="form-item required"><label for="cr-dbname">备份数据库</label><select class="select" id="cr-dbname" disabled></select>' +
        '<div class="help" id="cr-db-help" role="status"></div></div>' +
        '<div class="form-item"><label for="cr-db-keep">保留份数</label><input class="input" id="cr-db-keep" type="number" min="1" value="' + (job.keep || 7) + '" style="max-width:140px"></div>' +
        '<div class="form-item"><label style="display:flex;gap:8px;align-items:center"><input type="checkbox" id="cr-db-remote" ' + (job.remote ? "checked" : "") + '> 同时上传到远程备份目标</label>' +
        '<div class="help">本地和远程分别保留指定份数。上传成功后才清理远程旧备份，手动备份也计入份数。</div></div></div>' +
        '<div id="cr-logrotate" style="display:none">' +
        '<div class="help" style="line-height:1.7">轮转网关(Nginx/OpenResty)容器的站点访问/错误日志,自动压缩归档到面板日志目录,防止磁盘被日志撑满。无需额外参数。</div>' +
        '<div class="form-item" style="margin-top:10px"><label>归档保留份数</label><input class="input" id="cr-lr-keep" type="number" value="' + (job.keep || 10) + '" style="max-width:140px"></div></div>' +
        '<div id="cr-panelbackup" style="display:none">' +
        '<div class="help" style="line-height:1.7">定时打包面板配置（面板设置、SSL 证书、站点配置和应用 compose），可同时上传到远程备份目标。</div>' +
        '<div class="form-item" style="margin-top:10px"><label>保留份数</label><input class="input" id="cr-pb-keep" type="number" value="' + (job.keep || 10) + '" style="max-width:140px"></div>' +
        '<div class="form-item"><label style="display:flex;gap:8px;align-items:center"><input type="checkbox" id="cr-pb-remote" ' + (job.remote ? "checked" : "") + '> 同时上传到远程备份目标</label></div></div>' +
        '<div id="cr-containerlog" style="display:none">' +
        '<div class="help" style="line-height:1.7">清理所有运行中容器的 json-file 日志文件,并顺带清空网关(Nginx/OpenResty)容器的站点错误日志 /var/log/nginx/error.log,防止日志无限增长占满磁盘。不影响容器运行;站点访问日志请用「网站日志切割」归档。</div>' +
        '<div class="form-item" style="margin-top:10px"><label>执行频率说明</label><div class="help" style="margin:0">建议每周执行一次(0 3 * * 0)</div></div></div>' +
        '<div id="cr-trashclean" style="display:none">' +
        '<div class="help" style="line-height:1.7">自动清理回收站中删除超过指定天数的文件,释放磁盘空间。</div>' +
        '<div class="form-item" style="margin-top:10px"><label>保留天数</label><input class="input" id="cr-tc-keep" type="number" value="' + (job.keep || 30) + '" style="max-width:140px"></div></div>',
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">' + (isEdit ? "保存修改" : "创 建") + "</button>",
    });
    qs("#cr-type", m.el).value = job.type || "shell";
    const runUser = qs("#cr-run-user", m.el);
    if (!website && (!isEdit || job.type === "shell")) {
      const userHelp = qs("#cr-run-user-help", m.el);
      if (job.run_user) runUser.add(new Option(job.run_user, job.run_user, true, true));
      runUser.disabled = true;
      userHelp.textContent = "正在读取服务器本地账号…";
      api("/crons/users").then(users => {
        for (const user of users || []) {
          if (user !== job.run_user) runUser.add(new Option(user, user));
        }
        userHelp.textContent = "网站脚本请选择「网站目录」显示的运行用户。";
      }).catch(e => {
        userHelp.textContent = e.message || "无法读取服务器本地账号";
      }).finally(() => { runUser.disabled = false; });
    }
    const siteSelect = qs("#cr-website", m.el);
    if (website) siteSelect.replaceChildren(new Option(website.alias, website.id));
    else api("/websites").then(sites => {
      for (const site of sites || []) siteSelect.add(new Option(site.alias, site.id));
      if (job.site_id && !(sites || []).some(site => site.id === job.site_id)) {
        siteSelect.add(new Option("原网站已删除", ""));
      }
      siteSelect.value = job.site_id || "";
      siteSelect.disabled = false;
    }).catch(e => { siteSelect.options[0].text = e.message; });
    let dbBound = false;
    // ---- 执行周期可视化选择 ----
    var WD = [["1", "周一"], ["2", "周二"], ["3", "周三"], ["4", "周四"], ["5", "周五"], ["6", "周六"], ["0", "周日"]];
    function pad2(n) { return (n < 10 ? "0" : "") + n; }
    function parseSpecUI(spec) {
      // 常见表达式反解为可视化类型,解不出则走自定义
      var p = String(spec || "").trim().split(/\s+/);
      if (p.length !== 5) return { t: "custom", spec: spec };
      var m = p[0], h = p[1], dom = p[2], mon = p[3], dow = p[4];
      var mm = m.match(/^\*\/(\d+)$/);
      if (mm && h === "*" && dom === "*" && mon === "*" && dow === "*") return { t: "minute", n: mm[1] };
      if (/^\d+$/.test(m) && h === "*" && dom === "*" && mon === "*" && dow === "*") return { t: "hour", m: m };
      if (/^\d+$/.test(m) && /^\d+$/.test(h) && dom === "*" && mon === "*" && dow === "*") return { t: "day", time: pad2(+h) + ":" + pad2(+m) };
      if (/^\d+$/.test(m) && /^\d+$/.test(h) && dom === "*" && mon === "*" && /^\d+$/.test(dow)) return { t: "week", dow: dow, time: pad2(+h) + ":" + pad2(+m) };
      if (/^\d+$/.test(m) && /^\d+$/.test(h) && /^\d+$/.test(dom) && mon === "*" && dow === "*") return { t: "month", dom: dom, time: pad2(+h) + ":" + pad2(+m) };
      return { t: "custom", spec: spec };
    }
    function scheduleFieldsHTML(t, v) {
      v = v || {};
      var time = '<input class="input" type="time" id="cyc-time" value="' + (v.time || "03:00") + '" style="max-width:140px">';
      if (t === "day") return '<span>执行时间</span>' + time;
      if (t === "week") return '<select class="select" id="cyc-dow" style="max-width:140px">' + WD.map(function(w2) { return '<option value="' + w2[0] + '"' + (String(v.dow) === w2[0] ? " selected" : "") + ">" + w2[1] + "</option>"; }).join("") + '</select><span>执行时间</span>' + time;
      if (t === "month") return '每月 <input class="input" type="number" min="1" max="31" id="cyc-dom" value="' + (v.dom || 1) + '" style="max-width:90px"> 号 执行时间 ' + time;
      if (t === "hour") return '每小时的第 <input class="input" type="number" min="0" max="59" id="cyc-min" value="' + (v.m || 0) + '" style="max-width:90px"> 分钟执行';
      if (t === "minute") return '每 <input class="input" type="number" min="1" max="59" id="cyc-n" value="' + (v.n || 30) + '" style="max-width:90px"> 分钟执行一次';
      if (t === "custom") return '<input class="input mono" id="cyc-custom" value="' + esc(v.spec || "*/30 * * * *") + '" placeholder="分 时 日 月 周" style="max-width:260px"><div class="help">标准 5 位 cron 表达式,如 0 3 * * * = 每天 3 点</div>';
      return "";
    }
    function scheduleSync() {
      var t = qs("#cr-cyc", m.el).value;
      var box = qs("#cr-cyc-fields", m.el);
      box.innerHTML = '<div style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;font-size:13px;color:var(--text-2)">' + scheduleFieldsHTML(t, schedVal) + "</div>";
      if (schedVal && t === schedVal.t) { /* 编辑预填时恢复解析出的细节 */ }
      schedVal = null;
    }
    function scheduleBuild() {
      var t = qs("#cr-cyc", m.el).value;
      var gv = function(id) { var el2 = qs("#" + id, m.el); return el2 ? el2.value : ""; };
      if (t === "custom") return gv("cyc-custom").trim();
      if (t === "minute") { var n = parseInt(gv("cyc-n")) || 30; return "*/" + Math.min(Math.max(n, 1), 59) + " * * * *"; }
      if (t === "hour") return (parseInt(gv("cyc-min")) || 0) + " * * * *";
      var tm = (gv("cyc-time") || "03:00").split(":");
      var mi = parseInt(tm[1]) || 0, hi = parseInt(tm[0]) || 0;
      if (t === "day") return mi + " " + hi + " * * *";
      if (t === "week") return mi + " " + hi + " * * " + (gv("cyc-dow") || "1");
      if (t === "month") { var dd = parseInt(gv("cyc-dom")) || 1; return mi + " " + hi + " " + Math.min(Math.max(dd, 1), 31) + " * *"; }
      return "0 3 * * *";
    }
    var schedVal = parseSpecUI(job.spec || "0 3 * * *");
    qs("#cr-cyc", m.el).value = schedVal.t;
    scheduleSync();
    qs("#cr-cyc", m.el).onchange = scheduleSync;
    // ---- 执行周期结束 ----

    var toggle = function() {
      var t = qs("#cr-type", m.el).value;
      qs("#cr-shell", m.el).style.display = t === "shell" ? "" : "none";
      qs("#cr-backup", m.el).style.display = t === "backup" ? "" : "none";
      qs("#cr-sitebackup", m.el).style.display = t === "sitebackup" ? "" : "none";
      qs("#cr-logrotate", m.el).style.display = t === "logrotate" ? "" : "none";
      qs("#cr-dbbackup", m.el).style.display = t === "dbbackup" ? "" : "none";
      if (t === "dbbackup" && !dbBound) {
        dbBound = true;
        bindCronDatabases(m.el, job);
      }
      qs("#cr-trashclean", m.el).style.display = t === "trashclean" ? "" : "none";
      qs("#cr-panelbackup", m.el).style.display = t === "panelbackup" ? "" : "none";
      qs("#cr-containerlog", m.el).style.display = t === "containerlog" ? "" : "none";
    };
    qs("#cr-type", m.el).onchange = toggle;
    toggle();
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="yes"]', m.el).onclick = async function() {
      var t = qs("#cr-type", m.el).value;
      if (t === "shell" && runUser.disabled) {
        toast("正在读取服务器本地账号，请稍候", "info");
        return;
      }
      var body = {
        id: job.id || "",
        name: qs("#cr-name", m.el).value.trim(),
        type: t,
        spec: scheduleBuild(),
        command: qs("#cr-cmd", m.el) ? qs("#cr-cmd", m.el).value : "",
        run_user: t === "shell" ? runUser.value : "",
        work_dir: t === "shell" ? qs("#cr-work-dir", m.el).value.trim() : "",
        backup_src: qs("#cr-src", m.el) ? qs("#cr-src", m.el).value.trim() : "",
        backup_dir: qs("#cr-dir", m.el) ? qs("#cr-dir", m.el).value.trim() : "",
        site_id: t === "sitebackup" ? siteSelect.value : "",
        db_key: t === "dbbackup" ? qs("#cr-dbkey", m.el).value : "",
        db_name: t === "dbbackup" ? qs("#cr-dbname", m.el).value : "",
        keep: (t === "sitebackup" ? parseInt(qs("#cr-site-keep", m.el).value) || 10 :
               t === "logrotate" ? parseInt(qs("#cr-lr-keep", m.el).value) || 10 :
               t === "dbbackup" ? Number(qs("#cr-db-keep", m.el).value) :
               t === "trashclean" ? parseInt(qs("#cr-tc-keep", m.el).value) || 30 :
               t === "panelbackup" ? parseInt(qs("#cr-pb-keep", m.el).value) || 10 :
               parseInt(qs("#cr-keep", m.el).value) || 5),
        remote: t === "dbbackup" ? qs("#cr-db-remote", m.el).checked :
                t === "panelbackup" ? qs("#cr-pb-remote", m.el).checked :
                t === "backup" && qs("#cr-remote", m.el).checked,
        enabled: job.enabled !== undefined ? job.enabled : true,
      };
      if (!body.name) { toast("任务名称不能为空", "error"); return; }
      if (t === "shell" && !body.command.trim()) { toast("脚本命令不能为空", "error"); return; }
      if (t === "backup" && (!body.backup_src || !body.backup_dir)) { toast("请填写备份源与保存目录", "error"); return; }
      if (t === "sitebackup" && !body.site_id) { toast("请选择备份网站", "error"); return; }
      if (t === "dbbackup" && !body.db_key) { toast("请选择运行中的数据库实例", "error"); return; }
      if (t === "dbbackup" && !body.db_name.trim()) { toast("请选择要备份的数据库", "error"); return; }
      if (t === "dbbackup" && (!Number.isSafeInteger(body.keep) || body.keep < 1)) { toast("保留份数必须为正整数", "error"); return; }
      try {
        if (isEdit) await api("/crons", { method: "PUT", body: body });
        else await api("/crons", { method: "POST", body: body });
        toast(isEdit ? "任务已更新" : "任务已创建");
        m.close();
        if (options.onSave) options.onSave();
        else self.render(el);
      } catch (e) { toast(e.message, "error", 6000); }
    };
  },
  async logDialog(id) {
    var self = this;
    var m = modal({
      title: "任务执行日志", width: 720,
      body: '<pre class="am-raw" id="cr-log" style="max-height:420px">加载中...</pre>',
      footer: '<button class="btn btn-plain" data-act="clear">清空日志</button><button class="btn btn-plain" data-act="refresh">刷新</button><button class="btn btn-primary" data-act="close">关 闭</button>',
    });
    var load = async function() {
      try {
        var c = await api("/crons/" + id + "/log");
        var pre = qs("#cr-log", m.el);
        if (pre) { pre.textContent = c || "(暂无执行记录,点「执行」触发一次试试)"; pre.scrollTop = pre.scrollHeight; }
      } catch (e) { toast(e.message, "error"); }
    };
    load();
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="refresh"]', m.el).onclick = load;
    qs('[data-act="clear"]', m.el).onclick = async function() {
      await api("/crons/" + id + "/log/clear", { method: "POST", body: {} });
      toast("日志已清空");
      load();
    };
  },
};

/* ================= 终端 ================= */
PAGES.terminal = {
  title: "终端",
  ws: null,
  terminal: null,
  resizeObserver: null,
  renderer: null,
  _revision: 0,
  async loadRenderer() {
    if (!this.renderer) {
      const assets = [
        ["Terminal", "/static/xterm/xterm.js?v=6.0.0"],
        ["FitAddon", "/static/xterm/addon-fit.js?v=0.11.0"],
      ];
      this.renderer = Promise.all(assets.map(([name, url]) => {
        if (window[name]) return Promise.resolve();
        return new Promise((resolve, reject) => {
          const script = document.createElement("script");
          script.src = url;
          script.onload = resolve;
          script.onerror = () => { script.remove(); reject(new Error("终端资源加载失败")); };
          document.head.append(script);
        });
      })).catch(error => {
        this.renderer = null;
        throw error;
      });
    }
    await this.renderer;
  },
  async render(el) {
    el.innerHTML = "";
    const params = new URLSearchParams(location.hash.split("?")[1]);
    const site = params.get("site");
    const container = site ? "" : (params.get("container") || "").replace(/[^a-z0-9_-]/gi, "");
    const directory = site || container ? "" : params.get("path") || "";
    const endpoint = site ? "/websites/" + encodeURIComponent(site) + "/terminal" : "/terminal";
    const pageTitle = site ? "站点终端" : container ? "容器终端 · " + container : "服务器终端";
    var page = document.createElement("div");
    page.className = "term-page page-fade";
    page.innerHTML = '<div class="term-header"><div class="left">' + I("terminal") + ' <b id="t-title">' + esc(pageTitle) +
      '</b><span class="term-status off" id="t-status">正在加载终端…</span></div><div style="display:flex;gap:10px;align-items:center">' +
      '<button class="btn btn-sm btn-plain" id="t-reconnect">重连</button><button class="btn btn-sm btn-plain" id="t-clear">清屏</button>' +
      '</div></div><div class="term-body" id="t-body"></div><div class="term-input-hint" id="t-hint" hidden></div>';
    el.appendChild(page);
    const status = qs("#t-status", page), body = qs("#t-body", page), hint = qs("#t-hint", page);
    try {
      await this.loadRenderer();
    } catch (error) {
      status.textContent = error.message;
      qs("#t-reconnect", page).onclick = () => this.render(el);
      return;
    }
    if (!page.isConnected) return;
    const terminal = new window.Terminal({
      cursorBlink: true, fontSize: 14, scrollback: 5000,
      fontFamily: 'ui-monospace, "Cascadia Mono", Consolas, monospace',
      theme: { background: "#0d1117", foreground: "#d8e2ec", cursor: "#d8e2ec" },
    });
    const fit = new window.FitAddon.FitAddon();
    terminal.loadAddon(fit);
    terminal.open(body);
    this.terminal = terminal;
    const send = obj => { if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(obj)); };
    function sendText(value) {
      const bytes = new TextEncoder().encode(value);
      for (let i = 0; i < bytes.length; i += 8192) {
        send({ t: "i", d: btoa(String.fromCharCode(...bytes.subarray(i, i + 8192))) });
      }
    }
    const sendResize = () => send({ t: "resize", cols: terminal.cols, rows: terminal.rows });
    terminal.onData(sendText);
    terminal.onBinary(data => send({ t: "i", d: btoa(data) }));
    terminal.onResize(sendResize);
    const connect = async () => {
      const revision = ++this._revision;
      this.ws?.close();
      this.ws = null;
      status.textContent = "连接中..."; status.className = "term-status off";
      try {
        const pathQuery = directory ? "?path=" + encodeURIComponent(directory) : "";
        const d = await api(endpoint + "/ticket" + pathQuery, { method: "POST", body: {} });
        if (revision !== this._revision || !page.isConnected) return;
        if (site) qs("#t-title", page).textContent = "站点终端 · " + d.alias;
        const details = site ? [d.runtime.user, d.runtime.directory, d.runtime.php] :
          [container ? "" : d.user, d.directory];
        hint.textContent = details.filter(Boolean).join(" · ");
        hint.hidden = !hint.textContent;
        const protocol = location.protocol === "https:" ? "wss://" : "ws://";
        const query = new URLSearchParams({ ticket: d.ticket });
        if (container) query.set("container", container);
        if (directory) query.set("path", directory);
        const ws = new WebSocket(protocol + location.host + "/api/v1" + endpoint + "?" + query);
        this.ws = ws;
        ws.onopen = () => {
          if (this.ws !== ws) return;
          status.textContent = "已连接";
          status.className = "term-status on";
          terminal.reset();
          fit.fit();
          sendResize();
          terminal.focus();
        };
        ws.onmessage = ev => {
          if (this.ws !== ws) return;
          try {
            const msg = JSON.parse(ev.data);
            if (msg.t === "o") terminal.write(Uint8Array.from(atob(msg.d), ch => ch.charCodeAt(0)));
          } catch (e) {}
        };
        ws.onclose = () => {
          if (this.ws !== ws) return;
          status.textContent = "已断开";
          status.className = "term-status off";
        };
      } catch (e) {
        if (revision === this._revision) status.textContent = e.message;
      }
    };
    this.resizeObserver = new ResizeObserver(() => fit.fit());
    this.resizeObserver.observe(body);
    qs("#t-reconnect", page).onclick = connect;
    qs("#t-clear", page).onclick = () => { terminal.clear(); terminal.focus(); };
    connect();
  },
  cleanup: function() {
    this._revision++;
    try { if (this.ws) this.ws.close(); } catch (e) {}
    this.ws = null;
    this.resizeObserver?.disconnect();
    this.resizeObserver = null;
    this.terminal?.dispose();
    this.terminal = null;
  },
};

/* ================= WAF 防火墙 ================= */
PAGES.plugins = {
  title: "WAF 防火墙",
  tab: "overview",
  st: null,
  tabsDef: [
    { key: "overview", label: "总览" },
    { key: "global", label: "全局设置" },
    { key: "sites", label: "站点配置" },
    { key: "cc", label: "CC 防御" },
    { key: "lists", label: "黑白名单" },
    { key: "bans", label: "封禁管理" },
    { key: "logs", label: "防护日志" },
  ],
  RULE_LABELS: { sql: "SQL 注入", xss: "XSS 跨站", lfi: "文件包含", cmd: "命令执行", scan: "扫描器" },
  CC_MODE_LABELS: { rate: "限流拦截", jump: "5 秒跳转", js: "JS 无感验证", cf: "Cloudflare 风格", click: "点击验证", captcha: "算术验证码", slider: "滑块验证" },
  MODE_INFO: {
    block: { name: "拦截模式", desc: "命中规则直接返回 403,同时记录日志" },
    alert: { name: "告警模式", desc: "放行请求但记录,同一 IP 多次触发将按封禁策略临时封禁" },
    monitor: { name: "监控模式", desc: "仅记录不拦截,适合上线初期观察误报" },
  },
  async render(el) {
    clearPageTimers();
    var self = this;
    var info;
    try { info = await api("/waf"); }
    catch (e) { el.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (el.dataset.route !== "securityhub" && el.dataset.route !== "plugins") { /* 允许深链 */ }
    if (!info.installed) {
      el.innerHTML = '<div class="card" style="max-width:720px;margin:40px auto;text-align:center;padding:48px 32px">' +
        '<div style="margin-bottom:16px">' + iconBox("shield", 64) + "</div>" +
        '<h3 style="font-size:18px;margin-bottom:8px">WAF 防火墙</h3>' +
        '<p style="color:var(--text-3);font-size:13.5px;margin-bottom:6px">CC 攻击防护、IP/UA 黑白名单、URL 白名单、SQL 注入 / XSS / 文件包含 / 命令执行 / 扫描器拦截、IP 临时封禁、拦截日志</p>' +
        '<p style="color:var(--text-3);font-size:12.5px;margin-bottom:20px">' +
        (info.runtime === "native" ? "首次安装会编译当前原生 Nginx 版本的 Lua 模块。" : "支持原生 Nginx 和已有的 Nginx 或 OpenResty 容器。") + '</p>' +
        '<button class="btn btn-primary" id="waf-install">' + I("download") + ' 安装插件</button> ' +
        '<a class="btn btn-plain" href="#/apps">去安装 Nginx</a></div>';
      qs("#waf-install", el).onclick = function() {
        api("/plugins/waf/install", { method: "POST", body: {} }).then(function(d) {
          if (d && d.id) taskModal(d.id, function() { self.render(el); });
          else toast("安装任务创建失败", "error");
        }).catch(function(e) { toast(e.message, "error", 6000); });
      };
      return;
    }
    this.st = info.settings || {};
    var st = this.st;
    var modeName = (this.MODE_INFO[st.mode] || this.MODE_INFO.block).name;

    var stats = info.stats || {};
    var head = '<div class="waf-hero">' +
      '<div class="waf-hero-left">' + iconBox("shield", 46) +
      '<div class="stat-meta"><h3>WAF 防火墙 ' + stateTag(info.active, "防护中", "已停用") + "</h3>" +
      '<div class="stat-line"><span class="tag tag-primary">' + esc(modeName) + "</span> · " + (info.runtime === "native" ? "原生 Nginx" : "容器网关") + " · Lua 引擎</div></div></div>" +
      '<div class="waf-hero-mid">' +
      '<div class="wh-stat danger"><b>' + (stats.today || 0) + "</b><span>今日拦截</span></div>" +
      '<div class="wh-stat"><b>' + (stats.total || 0) + "</b><span>累计拦截</span></div>" +
      '<div class="wh-stat"><b>' + ((stats.hours || [])[23] || 0) + "</b><span>最近 1 小时</span></div>" +
      "</div>" +
      '<div class="waf-hero-right">' +
      '<div class="wh-toggle"><span class="switch' + (st.enabled ? " on" : "") + '" id="waf-hero-switch"></span><span>' + (st.enabled ? "防护开启" : "防护关闭") + "</span></div>" +
      '<button class="btn btn-sm btn-plain" id="waf-refresh" title="刷新">' + I("refresh") + "</button>" +
      '<button class="btn btn-sm btn-danger-plain" id="waf-uninstall">卸载</button></div></div>';
    var tabs = '<div class="hub-tabs">';
    this.tabsDef.forEach(function(t) {
      tabs += '<div class="hub-tab ' + (self.tab === t.key ? "active" : "") + '" data-tab="' + t.key + '">' + t.label + "</div>";
    });
    tabs += '</div><div id="waf-body">' + skeletonTable(5, 4) + "</div>";
    el.innerHTML = head + '<div class="card" style="margin-top:12px">' + tabs + "</div>";

    qs("#waf-hero-switch", el).onclick = function() {
      st.enabled = !st.enabled;
      this.classList.toggle("on", st.enabled);
      var label = this.nextElementSibling;
      if (label) label.textContent = st.enabled ? "防护开启" : "防护关闭";
      api("/waf/settings", { method: "POST", body: st }).then(function(result) {
        Object.assign(st, result.settings);
        toast(st.enabled ? "WAF 防护已开启" : "WAF 防护已关闭", st.enabled ? "success" : "warning");
        if (self.tab === "sites" && el.isConnected) self.tabSites(qs("#waf-body", el));
        if (self.tab === "bans" && el.isConnected) self.tabBans(qs("#waf-body", el));
      }).catch(function(e) {
        toast(e.message, "error");
        st.enabled = !st.enabled;
        self.render(el);
      });
    };
    qs("#waf-refresh", el).onclick = function() { self.render(el); };
    qs("#waf-uninstall", el).onclick = function() {
      confirmDlg(info.runtime === "native" ? "卸载 WAF 插件？站点将停止使用该防护，规则和日志会保留。" : "卸载 WAF 插件？站点将停止使用该防护，规则和日志会被删除。", { danger: true }).then(function(ok) {
        if (!ok) return;
        api("/plugins/waf/uninstall", { method: "POST", body: {} }).then(function(d) {
          if (d && d.id) taskModal(d.id, function() { self.render(el); });
        }).catch(function(e) { toast(e.message, "error", 6000); });
      });
    };
    qsa(".hub-tab", el).forEach(function(t) {
      t.onclick = function() {
        self.tab = t.getAttribute("data-tab");
        qsa(".hub-tab", el).forEach(function(x) { x.classList.remove("active"); });
        t.classList.add("active");
        self.renderTab(qs("#waf-body", el));
      };
    });
    this.renderTab(qs("#waf-body", el));
  },
  renderTab(body) {
    var map = { overview: "tabOverview", global: "tabGlobal", sites: "tabSites", cc: "tabCC", lists: "tabLists", bans: "tabBans", logs: "tabLogs" };
    if (this[map[this.tab]]) this[map[this.tab]](body);
  },
  async tabSites(body) {
    const panel = document.createElement("div");
    panel.innerHTML = skeletonTable(4, 3);
    body.replaceChildren(panel);
    let data;
    try { data = await api("/waf/sites"); }
    catch (e) { panel.innerHTML = emptyState("warn", "加载站点失败", e.message); return; }
    if (!panel.isConnected) return;

    const sites = data.sites || [];
    const siteName = site => site.name || (site.domains || [])[0] || site.id;
    function status(site) {
      if (!site.enabled) return stateTag(false, "", "已关闭");
      if (!site.site_enabled) return stateTag(false, "", "网站已停用");
      if (!data.global_enabled) return stateTag(false, "", "等待全局开启");
      if (site.legacy_exemptions) return stateTag(false, "", "有域名例外");
      return stateTag(true, "已开启");
    }
    panel.innerHTML = '<p class="help" style="margin:0 0 12px">' +
      (data.global_enabled ? "站点开关同时适用于该站点的绑定域名和子域名。" : "全局防护已关闭，站点设置会在全局防护开启后生效。") + '</p>' +
      tableHTML([
        { title: "站点", render: site => '<b>' + esc(siteName(site)) + '</b>' },
        { title: "域名", render: site => (site.domains || []).map(esc).join("<br>") },
        { title: "端口", width: "90px", render: site => esc(site.port || "—") },
        { title: "防护状态", width: "140px", render: site => '<span data-waf-status>' + status(site) + '</span>' },
        { title: "防护开关", width: "100px", render: site => '<button type="button" role="switch" class="switch waf-site-switch' +
          (site.enabled ? " on" : "") + '" aria-checked="' + site.enabled + '" aria-label="' + esc(siteName(site) + " 的 WAF 防护") +
          '" data-waf-site="' + esc(site.id) + '"></button>' },
        { title: "操作", width: "145px", render: site => '<button type="button" class="btn btn-sm btn-plain" data-waf-settings="' +
          esc(site.id) + '">设置</button> <button type="button" class="btn btn-sm btn-plain" data-waf-site-logs="' +
          esc(site.id) + '">日志</button>' },
      ], sites, "暂无站点", "globe");

    qsa("[data-waf-site]", panel).forEach(button => {
      button.onclick = async () => {
        const site = sites.find(row => row.id === button.dataset.wafSite);
        button.disabled = true;
        try {
          const result = await api("/waf/site-toggle", { method: "POST", body: { site_id: site.id, enabled: !site.enabled } });
          site.enabled = result.enabled;
          site.legacy_exemptions = false;
          button.classList.toggle("on", site.enabled);
          button.setAttribute("aria-checked", site.enabled);
          qs("[data-waf-status]", button.closest("tr")).innerHTML = status(site);
          toast(site.enabled ? "已开启站点 WAF" : "已关闭站点 WAF");
        } catch (e) { toast(e.message, "error"); }
        finally { button.disabled = false; }
      };
    });
    qsa("[data-waf-settings]", panel).forEach(button => {
      button.onclick = () => {
        const site = sites.find(row => row.id === button.dataset.wafSettings);
        this.sitePolicyDialog(site.id, siteName(site));
      };
    });
    qsa("[data-waf-site-logs]", panel).forEach(button => {
      button.onclick = () => {
        const site = sites.find(row => row.id === button.dataset.wafSiteLogs);
        const m = modal({
          title: "WAF 防护日志 · " + siteName(site), width: 1160,
          body: '<div data-site-waf-log></div>',
          footer: '<button type="button" class="btn btn-plain" data-act="close">关闭</button>',
        });
        qs('[data-act="close"]', m.el).onclick = m.close;
        this.tabLogs(qs("[data-site-waf-log]", m.el), site.id);
      };
    });
  },
  async sitePolicyDialog(id, name) {
    const m = modal({
      title: "站点 WAF · " + name, width: 700,
      body: '<div id="waf-site-policy">' + skeletonTable(3, 3) + '</div>',
      footer: '<button class="btn btn-plain" data-act="inherit" disabled>恢复全局继承</button>' +
        '<button class="btn btn-plain" data-act="cancel">取消</button>' +
        '<button class="btn btn-primary" data-act="save" disabled>保存</button>',
    });
    const apiPath = "/waf/sites/" + encodeURIComponent(id) + "/settings";
    const body = qs("#waf-site-policy", m.el);
    const reset = qs('[data-act="inherit"]', m.el), save = qs('[data-act="save"]', m.el);
    qs('[data-act="cancel"]', m.el).onclick = m.close;
    let data;
    try { data = await api(apiPath); }
    catch (e) { body.innerHTML = emptyState("warn", "读取站点设置失败", e.message); return; }
    if (!body.isConnected) return;

    const policy = data.policy || {}, defaults = data.defaults || {};
    const groupLabels = {
      ...this.RULE_LABELS, webshell: "Webshell 木马", sensitive: "敏感文件下载",
    };
    function select(key, label, options, selected, fallback) {
      return '<div class="form-item"><label for="waf-policy-' + key + '">' + label + '</label>' +
        '<select class="select" id="waf-policy-' + key + '" data-policy-field="' + key + '">' +
        '<option value="">沿用全局（' + esc(fallback) + '）</option>' +
        Object.entries(options).map(([value, text]) => '<option value="' + esc(value) + '"' +
          (String(selected) === value ? " selected" : "") + '>' + esc(text) + '</option>').join("") + '</select></div>';
    }
    function toggle(key, label, selected, fallback) {
      return select(key, label, { true: "开启", false: "关闭" }, selected, fallback ? "开启" : "关闭");
    }
    function number(key, label, min, max, fallback) {
      return '<div class="form-item"><label for="waf-policy-' + key + '">' + label + '</label>' +
        '<input class="input" type="number" id="waf-policy-' + key + '" data-policy-field="' + key +
        '" min="' + min + '" max="' + max + '" step="1" value="' + esc(policy[key] ?? "") +
        '" placeholder="全局 ' + esc(defaults[key] || fallback) + '"></div>';
    }
    body.innerHTML = '<p class="help">站点规则适用于同站的绑定域名和子域名。留空或选择「沿用全局」会跟随全局设置。</p>' +
      '<div class="waf-set-sec"><div class="waf-sec-head">' + I("shield") + '检测规则</div><div class="form-row2">' +
      Object.entries(groupLabels).map(([key, label]) => toggle("rule-" + key, label,
        policy.rule_groups?.[key], defaults.rule_groups?.[key] !== false)).join("") +
      toggle("upload_enabled", "危险文件上传", policy.upload_enabled, defaults.upload_enabled !== false) +
      '</div></div><div class="waf-set-sec"><div class="waf-sec-head">' + I("pulse") + 'CC 防御</div><div class="form-row2">' +
      toggle("cc_enable", "防御开关", policy.cc_enable, defaults.cc_enable) +
      select("cc_mode", "防御方式", this.CC_MODE_LABELS, policy.cc_mode,
        this.CC_MODE_LABELS[defaults.cc_mode] || this.CC_MODE_LABELS.rate) +
      number("cc_interval", "统计窗口（秒）", 1, 3600, 10) + number("cc_limit", "请求阈值（次）", 5, 100000, 120) +
      number("cc_clear_ttl", "验证有效期（秒）", 1, 86400, 3600) +
      '</div></div><div class="waf-set-sec"><div class="waf-sec-head">' + I("ban") + 'IP 临时封禁</div><div class="form-row2">' +
      toggle("ip_ban_enable", "封禁开关", policy.ip_ban_enable, defaults.ip_ban_enable) +
      number("ip_ban_threshold", "触发次数", 1, 100000, 10) +
      number("ip_ban_duration", "封禁时长（秒）", 1, 2147483647, 600) + '</div></div>';
    const fields = qsa("[data-policy-field]", body);
    reset.disabled = save.disabled = false;
    reset.onclick = () => fields.forEach(field => { field.value = ""; });
    save.onclick = async () => {
      const next = {}, ruleGroups = {};
      for (const field of fields) {
        if (!field.reportValidity()) return;
        if (field.value === "") continue;
        const key = field.dataset.policyField;
        if (key.startsWith("rule-")) ruleGroups[key.slice(5)] = field.value === "true";
        else if (field.type === "number") next[key] = field.valueAsNumber;
        else next[key] = key === "cc_mode" ? field.value : field.value === "true";
      }
      if (Object.keys(ruleGroups).length) next.rule_groups = ruleGroups;
      reset.disabled = save.disabled = true;
      try {
        await api(apiPath, { method: "PUT", body: next });
        m.close();
        toast("已保存站点 WAF 设置");
      } catch (e) { toast(e.message, "error"); }
      finally { reset.disabled = save.disabled = false; }
    };
  },
  /* ---- 总览 ---- */
  async tabOverview(body) {
    var self = this;
    var info;
    try { info = await api("/waf"); }
    catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (!body.isConnected) return;
    var stats = info.stats || {};
    var hours = stats.hours || [];
    var st = info.settings || {};
    var modeName = (this.MODE_INFO[st.mode] || this.MODE_INFO.block).name;

    var maxH = 1;
    hours.forEach(function(v) { if (v > maxH) maxH = v; });
    var bars = "";
    for (var i = 0; i < 24; i++) {
      var h = Math.round((hours[i] || 0) / maxH * 100);
      bars += '<div class="waf-hbar"' + ' title="' + (String(i).length < 2 ? "0" : "") + i + ":00 前  " + (hours[i] || 0) + ' 次"><i style="height:' + Math.max(hours[i] ? 8 : 3, h) + '%"></i></div>';
    }
    var totalRule = 0;
    (stats.by_rule || []).forEach(function(x) { totalRule += x.v; });
    var ruleRows = (stats.by_rule || []).map(function(x) {
      var label = self.RULE_LABELS[x.k] || x.k || "未知";
      var pct = totalRule ? Math.round(x.v * 100 / totalRule) : 0;
      return '<div class="waf-dist-row"><span class="waf-dist-name">' + esc(label) + '</span><div class="waf-dist-bar"><i style="width:' + pct + '%"></i></div><b>' + x.v + "</b></div>";
    }).join("") || '<div class="help">暂无拦截数据</div>';
    var ipRows = (stats.by_ip || []).map(function(x) {
      return '<div class="waf-dist-row"><span class="waf-dist-name mono">' + esc(x.k) + '</span><div class="waf-dist-bar"><i style="width:' + (stats.today ? Math.round(x.v * 100 / Math.max(totalRule, 1)) : 0) + '%"></i></div><b>' + x.v + "</b></div>";
    }).join("") || '<div class="help">暂无数据</div>';

    body.innerHTML =
      '<div class="kpi-strip" style="grid-template-columns:repeat(4,1fr)">' +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#f56c6c">' + I("shield2") + '</span><div class="kpi-num"><b>' + (stats.today || 0) + "</b><span>今日拦截</span></div></div>" +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#94a3b8">' + I("shield") + '</span><div class="kpi-num"><b>' + (stats.total || 0) + "</b><span>累计拦截</span></div></div>" +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#f59e0b">' + I("pulse") + '</span><div class="kpi-num"><b>' + (hours[23] || 0) + "</b><span>最近 1 小时</span></div></div>" +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#0ea5e9">' + I("bolt") + '</span><div class="kpi-num"><b style="font-size:16px">' + esc(modeName.replace("模式", "")) + "</b><span>当前模式</span></div></div>" +
      "</div>" +
      '<div class="card" style="margin-top:14px;padding:16px 18px"><div class="card-title" style="margin-bottom:10px">24 小时拦截趋势</div><div class="waf-hbars">' + bars + "</div>" +
      '<div style="display:flex;justify-content:space-between;font-size:11px;color:var(--text-3)"><span>24 小时前</span><span>现在</span></div></div>' +
      '<div class="grid-2" style="margin-top:14px">' +
      '<div class="card" style="margin:0;padding:16px 18px"><div class="card-title" style="margin-bottom:10px">攻击类型分布</div>' + ruleRows + "</div>" +
      '<div class="card" style="margin:0;padding:16px 18px"><div class="card-title" style="margin-bottom:10px">攻击来源 IP Top6</div>' + ipRows + "</div></div>";
    setPageTimer(function() { if (document.visibilityState === "visible" && body.isConnected && self.tab === "overview") self.tabOverview(body); }, 15000);
  },
  /* ---- 全局设置:左侧锚点导航 + 分组卡片 ---- */
  tabGlobal(body) {
    var self = this;
    var st = this.st;
    var grp = [["sql", "SQL 注入", "union select、sleep() 等注入特征"], ["xss", "XSS 跨站", "script 标签、事件注入等"], ["lfi", "文件包含", "目录穿越、/etc/passwd 等"], ["cmd", "命令执行", "cat /etc、system() 等"], ["scan", "扫描器", "常见扫描器 UA 与探测行为"], ["sensitive", "敏感文件", ".git/.env/.sql 备份泄露"], ["webshell", "Webshell 木马", "eval($_POST)、一句话木马、反序列化"]];
    var modeCards = ["block", "alert", "monitor"].map(function(m) {
      var on = st.mode === m;
      return '<div class="waf-mode-card ' + (on ? "active" : "") + '" data-mode="' + m + '"><b>' + self.MODE_INFO[m].name + "</b><div>" + self.MODE_INFO[m].desc + "</div></div>";
    }).join("");
    var ruleItems = grp.map(function(g) {
      var on = !st.rule_groups || st.rule_groups[g[0]] !== false;
      return '<div class="waf-rule-item"><label><b>' + g[1] + '</b><span class="settings-hint">' + g[2] + '</span></label><span class="switch' + (on ? " on" : "") + '" data-grp="' + g[0] + '"></span></div>';
    }).join("");
    var navDef = [["basic", "shield2", "基础防护"], ["rules", "search", "检测规则"], ["enhance", "bolt", "增强防护"], ["autoban", "ban", "自动封禁"], ["ratelimit", "pulse", "限速防护"], ["method", "tool", "方法管控"], ["spider", "globe", "蜘蛛白名单"]];
    var nav = navDef.map(function(n) { return '<a data-sec="' + n[0] + '">' + I(n[1]) + n[2] + "</a>"; }).join("");
    body.innerHTML =
      '<div class="waf-set-wrap"><div class="waf-set-nav">' + nav + '</div><div class="waf-set-body">' +
      '<div class="waf-set-sec" data-sec="basic"><div class="waf-sec-head">' + I("shield2") + "基础防护</div>" +
      '<div class="settings-row"><label style="min-width:170px">启用防火墙<div class="settings-hint" style="margin:0">关闭后所有站点不设防</div></label><label class="radio-line"><input type="checkbox" id="waf-enable" ' + (st.enabled ? "checked" : "") + "> 启用</label></div>" +
      '<div class="settings-row"><label for="waf-real-ip-header" style="min-width:170px">访客 IP 请求头</label>' +
      '<select class="select" id="waf-real-ip-header">' +
      [["", "使用连接 IP"], ["X-Forwarded-For", "X-Forwarded-For"], ["CF-Connecting-IP", "CF-Connecting-IP"], ["X-Real-IP", "X-Real-IP"]].map(function(option) {
        return '<option value="' + option[0] + '"' + ((st.real_ip_header || "") === option[0] ? " selected" : "") + ">" + option[1] + "</option>";
      }).join("") + '</select></div>' +
      '<div class="settings-row"><label for="waf-trusted-proxies" style="min-width:170px">可信代理<div class="settings-hint">填写会设置访客 IP 请求头的代理。每行一个 IP 或 CIDR 网段。</div></label>' +
      '<textarea class="textarea mono" id="waf-trusted-proxies" rows="3" style="flex:1;max-width:520px">' + esc((st.trusted_proxies || []).join("\n")) + '</textarea></div>' +
      '<div class="settings-section-title" style="margin:14px 0 10px">拦截模式</div><div class="waf-mode-grid">' + modeCards + "</div></div>" +
      '<div class="waf-set-sec" data-sec="rules"><div class="waf-sec-head">' + I("search") + '检测规则<span class="settings-hint" style="margin:0 0 0 4px">按类型启停内置规则组</span></div>' +
      '<div class="waf-rule-grid">' + ruleItems + "</div>" +
      '<div class="settings-row" style="margin-top:14px"><label style="align-items:flex-start;min-width:170px">自定义检测规则<div class="settings-hint" style="margin:0">扫描 URI、参数、UA、Referer 和请求体。每行一条正则，可用 | 添加标签，最多 100 条。</div></label>' +
      '<textarea class="textarea mono" id="waf-custom-rules" rows="5" style="flex:1;max-width:520px;font-size:12px">' +
      esc((st.custom_rules || []).map(function(c) { return c.pattern + " | " + (c.label || ""); }).join("\n")) + "</textarea></div>" +
      '<div class="waf-params-row" style="margin-top:14px"><label class="waf-param">请求体检测上限 <input type="number" class="input" id="waf-body-limit" min="1" max="16" value="' + (st.body_limit_mb || 1) + '"> MiB</label>' +
      '<label class="radio-line"><input type="checkbox" id="waf-block-over-limit" ' + (st.block_over_limit ? "checked" : "") + '> 拦截超限请求</label></div>' +
      '<div class="settings-hint" style="margin-top:8px">拦截模式下启用超限拦截会返回 413。关闭时扫描上限内的内容，超限会写入日志。</div></div>' +
      '<div class="waf-set-sec" data-sec="enhance"><div class="waf-sec-head">' + I("bolt") + "增强防护</div>" +
      '<div class="settings-row" style="margin-bottom:12px"><label style="align-items:flex-start;min-width:170px">Apache 防护(PHP 容器)<div class="settings-hint" style="margin:0">在 PHP 运行时容器内启用 ModSecurity:保护直连 Apache 的流量(IP/UA 黑白名单、CC、敏感文件、自定义规则)。面板站点流量默认先经 Nginx WAF(全量规则),此项为纵深防护,可选。</div></label>' +
      '<div style="display:flex;align-items:center;gap:10px"><span class="switch" id="sw-apache"></span><span class="settings-hint" id="apache-status" style="margin:0">检测中…</span></div></div>' +
      '<div class="waf-rule-grid">' +
      '<div class="waf-rule-item"><label><b>拦截空 UA 请求</b><span class="settings-hint">正规浏览器必有 User-Agent,空 UA 多为脚本工具</span></label><span class="switch' + (st.empty_ua_block ? " on" : "") + '" id="sw-emptyua"></span></div>' +
      '<div class="waf-rule-item"><label><b>拦截 HTTP/1.0 请求</b><span class="settings-hint">现代浏览器均用 HTTP/1.1+,1.0 多为攻击工具</span></label><span class="switch' + (st.http10_block ? " on" : "") + '" id="sw-http10"></span></div>' +
      "</div>" +
      '<div class="settings-row" style="margin-top:14px"><label style="align-items:flex-start;min-width:170px">蜜罐诱捕<div class="settings-hint" style="margin:0">访问伪装路径(假后台/备份文件)的 IP 立即封禁 24 小时并返回伪装 404<br>每行一条路径,须以 / 开头,最多 50 条,如 /admin.zip</div></label>' +
      '<div style="flex:1;max-width:520px"><label style="display:flex;align-items:center;gap:8px;margin-bottom:6px"><span class="switch' + (st.honeypot_enable ? " on" : "") + '" id="sw-honeypot"></span><span class="settings-hint" style="margin:0">启用蜜罐</span></label>' +
      '<textarea class="textarea mono" id="honeypot-paths" rows="3" style="width:100%;font-size:12px" placeholder="/admin.zip\n/.env_bak\n/backup.sql">' + esc((st.honeypot_paths || []).join("\n")) + "</textarea></div></div></div>" +
      '<div class="waf-set-sec" data-sec="autoban"><div class="waf-sec-head">' + I("ban") + '自动封禁<span class="settings-hint" style="margin:0 0 0 4px">每分钟巡检最近 24 小时的违规次数，全局最多封禁 500 个 IP</span></div>' +
      '<div class="waf-params-row"><label style="display:flex;align-items:center;gap:8px"><span class="switch' + (st.auto_ban_enable ? " on" : "") + '" id="sw-autoban"></span><span>启用</span></label>' +
      '<span class="waf-param">阈值 <input class="input" id="autoban-threshold" type="number" required min="1" max="100000" value="' + (st.auto_ban_threshold || 50) + '"> 次 / 24h</span>' +
      '<span class="waf-param">封禁 <input class="input" id="autoban-hours" type="number" min="1" max="8760" value="' + (st.auto_ban_hours || 24) + '"> 小时</span>' +
      '<button class="btn btn-sm btn-plain" id="autoban-run">立即巡检</button><button class="btn btn-sm btn-plain" id="autoban-clear">清空自动封禁</button></div>' +
      '<div class="settings-hint" style="margin-top:8px">巡检使用已保存的设置。关闭自动封禁会停止新增，已有封禁仍按原时间到期。监控模式暂停巡检，告警模式仅执行临时封禁。清空日志不影响独立计数。</div>' +
      '<div class="settings-hint" id="autoban-list" style="margin-top:10px">加载中…</div></div>' +
      '<div class="waf-set-sec" data-sec="ratelimit"><div class="waf-sec-head">' + I("pulse") + "限速防护</div>" +
      '<div class="settings-row"><label style="align-items:flex-start;min-width:170px">敏感路径限速<div class="settings-hint" style="margin:0">对指定 URL 前缀独立限频,防暴力破解登录/API<br>每行一条:路径 | 限制次数 | 窗口秒</div></label>' +
      '<textarea class="textarea mono" id="url-rules" rows="4" style="flex:1;max-width:520px;font-size:12px">' +
      esc((st.url_rate_rules || []).map(function(r) { return r.path + " | " + r.limit + " | " + (r.window || 60); }).join("\n")) + "</textarea></div>" +
      '<div class="waf-params-row" style="margin-top:14px"><label style="display:flex;align-items:center;gap:8px"><span class="switch' + (st.dirscan_enable ? " on" : "") + '" id="sw-dirscan"></span><span><b style="font-size:13px">目录扫描防御</b></span></label>' +
      '<span class="waf-param">窗口期访问 <input class="input" id="dirscan-threshold" type="number" value="' + (st.dirscan_threshold || 30) + '"> 个不同 URI</span>' +
      '<span class="waf-param">统计窗口 <input class="input" id="dirscan-window" type="number" value="' + (st.dirscan_window || 60) + '"> 秒</span></div>' +
      '<div class="settings-hint" style="margin-top:8px">拦截模式下，超过阈值会拒绝请求。启用 IP 临时封禁后，还会立即封禁该站点的访问 IP。</div></div>' +
      '<div class="waf-set-sec" data-sec="method"><div class="waf-sec-head">' + I("tool") + "方法管控</div>" +
      '<div class="settings-row"><label style="align-items:flex-start;min-width:170px">方法白名单<div class="settings-hint" style="margin:0">仅放行列表内方法,其余 405(比黑名单更安全);每行一个,大写</div></label>' +
      '<div style="flex:1;max-width:520px"><label style="display:flex;align-items:center;gap:8px;margin-bottom:6px"><span class="switch' + (st.method_whitelist_enable ? " on" : "") + '" id="sw-mwl"></span><span class="settings-hint" style="margin:0">启用白名单</span></label>' +
      '<textarea class="textarea mono" id="mwl-list" rows="3" style="width:100%;font-size:12px">' + esc((st.method_whitelist || ["GET","POST","HEAD","OPTIONS"]).join("\n")) + "</textarea></div></div>" +
      '<div class="settings-row" style="margin-top:14px"><label style="align-items:flex-start;min-width:170px">危险方法拦截<div class="settings-hint" style="margin:0">命中返回 405,防 TRACK/TRACE 探测;需要 PUT/DELETE 的 REST 接口自行增删</div></label>' +
      '<div style="flex:1;max-width:520px"><label style="display:flex;align-items:center;gap:8px;margin-bottom:6px"><span class="switch' + (st.method_block_enable ? " on" : "") + '" id="sw-method"></span><span class="settings-hint" style="margin:0">启用拦截</span></label>' +
      '<textarea class="textarea mono" id="method-list" rows="3" style="width:100%;font-size:12px">' + esc((st.method_block_list || []).join("\n")) + "</textarea></div></div></div>" +
      '<div class="waf-set-sec" data-sec="spider"><div class="waf-sec-head">' + I("globe") + '搜索引擎蜘蛛白名单<span class="settings-hint" style="margin:0 0 0 4px">符合条件的爬虫可跳过 CC 检查。</span></div>' +
      '<div class="settings-row"><label style="min-width:170px">启用蜘蛛白名单</label><label style="display:flex;align-items:center;gap:8px"><span class="switch' + (st.spider_white_enable ? " on" : "") + '" id="sw-spider"></span></label></div>' +
      '<div class="settings-row"><label style="align-items:flex-start;min-width:170px">UA 特征(正则)<div class="settings-hint" style="margin:0">每行一条，匹配 User-Agent。</div></label>' +
      '<textarea class="textarea mono" id="spider-list" rows="4" style="flex:1;max-width:520px;font-size:12px">' + esc((st.spider_white || []).join("\n")) + "</textarea></div>" +
      '<div class="settings-row"><label style="min-width:170px">严格反向 DNS 验证<div class="settings-hint" style="margin:0">通过域名及 IPv4/IPv6 双向 DNS 核验 Googlebot、Bingbot、Baiduspider 和 YandexBot。</div></label>' +
      '<label style="display:flex;align-items:center;gap:8px"><span class="switch' + (st.spider_verify_dns ? " on" : "") + '" id="sw-spiderdns"></span></label></div></div>' +
      '<div class="waf-save-bar"><div class="spacer"></div>' +
      '<button class="btn btn-primary btn-sm" id="waf-save-global">' + I("edit") + " 保存设置</button></div>" +
      "</div></div>";
    // 左侧导航:点击滚动定位 + 滚动高亮(元素移除后自清理)
    qsa(".waf-set-nav a", body).forEach(function(a) {
      a.onclick = function() {
        var t = qs('.waf-set-sec[data-sec="' + a.getAttribute("data-sec") + '"]', body);
        if (t) t.scrollIntoView({ behavior: "smooth", block: "start" });
      };
    });
    var secs = qsa(".waf-set-sec", body);
    var spy = function() {
      if (!body.isConnected) { window.removeEventListener("scroll", spy); return; }
      var cur = secs[0];
      secs.forEach(function(s) { if (s.getBoundingClientRect().top <= 130) cur = s; });
      qsa(".waf-set-nav a", body).forEach(function(a) {
        a.classList.toggle("active", !!cur && a.getAttribute("data-sec") === cur.getAttribute("data-sec"));
      });
    };
    window.addEventListener("scroll", spy, { passive: true });
    spy();
    // 通用开关:点击切换 on 类
    function bindSwitch(id, fn) {
      var el = qs(id, body);
      if (!el) return;
      el.onclick = function() { el.classList.toggle("on"); if (fn) fn(el.classList.contains("on")); };
    }
    bindSwitch("#sw-emptyua"); bindSwitch("#sw-http10"); bindSwitch("#sw-autoban");
    bindSwitch("#sw-dirscan"); bindSwitch("#sw-mwl"); bindSwitch("#sw-method");
    bindSwitch("#sw-spider"); bindSwitch("#sw-spiderdns");
    // Apache 防护(独立开关,立即生效,不随下方保存)
    (async function() {
      var sw = qs("#sw-apache", body), st = qs("#apache-status", body);
      if (!sw || !st) return;
      try {
        var d = await api("/waf/apache");
        if (!d.available) { sw.style.display = "none"; st.textContent = "未检测到 PHP 运行时容器"; return; }
        sw.classList.toggle("on", !!d.enabled);
        st.textContent = d.enabled ? "ModSecurity 已启用" : "未启用";
        sw.onclick = async function() {
          var on = !sw.classList.contains("on");
          sw.classList.toggle("on", on);
          st.textContent = on ? "启用中…" : "禁用中…";
          try {
            var r2 = await api("/waf/apache", { method: "POST", body: { enabled: on } });
            st.textContent = r2.enabled ? "ModSecurity 已启用" : "未启用";
            toast(on ? "Apache 防护已启用" : "Apache 防护已关闭", on ? "success" : "info");
          } catch (e2) {
            sw.classList.toggle("on", !on);
            st.textContent = on ? "未启用" : "ModSecurity 已启用";
            toast(e2.message, "error", 6000);
          }
        };
      } catch (e) { st.textContent = "状态获取失败"; }
    })();
    qsa("[data-mode]", body).forEach(function(c) {
      c.onclick = function() {
        qsa("[data-mode]", body).forEach(function(x) { x.classList.remove("active"); });
        c.classList.add("active");
        self.st.mode = c.getAttribute("data-mode");
      };
    });
    qsa("[data-grp]", body).forEach(function(sw) {
      sw.onclick = function() {
        sw.classList.toggle("on");
        self.st.rule_groups = self.st.rule_groups || {};
        self.st.rule_groups[sw.getAttribute("data-grp")] = sw.classList.contains("on");
      };
    });
    qs("#waf-enable", body).onchange = function() { self.st.enabled = this.checked; };
    function showAutoBanList(list) {
      var el = qs("#autoban-list", body);
      if (el) el.textContent = "当前自动封禁 " + (list || []).length + " / 500 个 IP" + ((list || []).length >= 500 ? "，清单已满，无法新增封禁" : "");
    }
    (async function() {
      try {
        var d = await api("/waf/auto-ban");
        showAutoBanList(d.list);
      } catch (e) { var el3 = qs("#autoban-list", body); if (el3) el3.textContent = "加载失败"; }
    })();
    var abRun = qs("#autoban-run", body);
    abRun.onclick = async function() {
      abRun.disabled = true;
      try {
        var result = await api("/waf/auto-ban/run", { method: "POST", body: {} });
        showAutoBanList(result.list);
        toast("巡检完成，新增 " + (result.added || []).length + " 个封禁 IP");
      } catch (e) { toast(e.message, "error"); }
      finally { abRun.disabled = false; }
    };
    var abClear = qs("#autoban-clear", body);
    if (abClear) abClear.onclick = async function() {
      if (!(await confirmDlg("确定清空自动封禁清单吗?", { danger: true }))) return;
      try { await api("/waf/auto-ban/clear", { method: "POST", body: {} }); toast("已清空"); showAutoBanList([]); }
      catch (e) { toast(e.message, "error"); }
    };
    qs("#waf-save-global", body).onclick = function() {
      for (const input of qsa("#autoban-threshold, #autoban-hours", body)) {
        if (!input.value || !input.checkValidity()) return toast("自动封禁阈值应为 1–100000 次，时长应为 1–8760 小时，均需填写整数", "error");
      }
      self.st.real_ip_header = qs("#waf-real-ip-header", body).value;
      self.st.trusted_proxies = qs("#waf-trusted-proxies", body).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean);
      self.st.body_limit_mb = Number(qs("#waf-body-limit", body).value) || 1;
      self.st.block_over_limit = qs("#waf-block-over-limit", body).checked;
      self.st.rule_groups = self.st.rule_groups || {};
      qsa("[data-grp]", body).forEach(function(sw) {
        self.st.rule_groups[sw.getAttribute("data-grp")] = sw.classList.contains("on");
      });
      self.st.honeypot_enable = qs("#sw-honeypot", body).classList.contains("on");
      self.st.honeypot_paths = qs("#honeypot-paths", body).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean);
      self.st.spider_white_enable = qs("#sw-spider", body).classList.contains("on");
      self.st.spider_verify_dns = qs("#sw-spiderdns", body).classList.contains("on");
      self.st.spider_white = qs("#spider-list", body).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean);
      self.st.custom_rules = (qs("#waf-custom-rules", body).value || "").split("\n").map(function(line) {
        var seg = line.split("|");
        var pat = (seg[0] || "").trim();
        if (!pat) return null;
        return { pattern: pat, label: (seg[1] || "").trim() };
      }).filter(Boolean);
      self.st.empty_ua_block = qs("#sw-emptyua", body).classList.contains("on");
      self.st.http10_block = qs("#sw-http10", body).classList.contains("on");
      self.st.auto_ban_enable = qs("#sw-autoban", body).classList.contains("on");
      self.st.auto_ban_threshold = Number(qs("#autoban-threshold", body).value) || 50;
      self.st.auto_ban_hours = Number(qs("#autoban-hours", body).value) || 24;
      self.st.url_rate_rules = (qs("#url-rules", body).value || "").split("\n").map(function(line) {
        var parts = line.split("|").map(function(x) { return x.trim(); });
        if (!parts[0]) return null;
        return { path: parts[0], limit: Number(parts[1]) || 10, window: Number(parts[2]) || 60 };
      }).filter(Boolean);
      self.st.dirscan_enable = qs("#sw-dirscan", body).classList.contains("on");
      self.st.dirscan_threshold = Number(qs("#dirscan-threshold", body).value) || 30;
      self.st.dirscan_window = Number(qs("#dirscan-window", body).value) || 60;
      self.st.method_whitelist_enable = qs("#sw-mwl", body).classList.contains("on");
      self.st.method_whitelist = (qs("#mwl-list", body).value || "").split("\n").map(function(x) { return x.trim().toUpperCase(); }).filter(Boolean);
      self.st.method_block_enable = qs("#sw-method", body).classList.contains("on");
      self.st.method_block_list = qs("#method-list", body).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean);
      self.save(body);
    };
  },
  /* ---- CC 防御 ---- */
  tabCC(body) {
    var self = this;
    var st = this.st;
    var ccModes = [
      { k: "rate", name: "限流拦截", desc: "不做人机验证;同一 IP 超过阈值直接返回 403,最简单直接" },
      { k: "jump", name: "5 秒跳转", desc: "首次访问展示 5 秒等待页,通过后免验放行;真人友好,机器无法通过" },
      { k: "js", name: "JS 无感验证", desc: "首次访问浏览器自动完成验证,真人无感知,脚本工具无法通过" },
      { k: "cf", name: "Cloudflare 风格", desc: "首次访问全屏 Verifying 动画页后无感放行,观感最接近 CDN 厂商,对脚本工具极不友好" },
      { k: "click", name: "点击验证", desc: "首次访问需点击确认按钮后继续访问" },
      { k: "captcha", name: "算术验证码", desc: "首次访问需输入算式答案,防护强度最高" },
      { k: "slider", name: "滑块验证", desc: "首次访问按住滑块拖到最右侧完成验证,真人体验好,脚本难以模拟拖动轨迹" },
    ];
    var modeCards = ccModes.map(function(mo) {
      var on = (st.cc_mode || "rate") === mo.k;
      return '<div class="waf-mode-card ' + (on ? "active" : "") + '" data-ccmode="' + mo.k + '"><b>' + mo.name + (mo.k === "rate" ? "(默认)" : "") + "</b><div>" + mo.desc + "</div></div>";
    }).join("");
    body.innerHTML =
      '<div class="waf-set-body">' +
      '<div class="waf-set-sec"><div class="waf-sec-head">' + I("pulse") + 'CC 攻击防御<span class="settings-hint" style="margin:0 0 0 4px">限流模式超阈值即拒绝;人机验证模式选完即全站启用,首次访问先验证</span></div>' +
      '<div class="waf-params-row">' +
      '<label style="display:flex;align-items:center;gap:8px"><span class="switch' + (st.cc_enable ? " on" : "") + '" id="sw-cc"></span><span>启用</span></label>' +
      '<span class="waf-param">统计窗口 <input class="input" id="cc-interval" type="number" min="1" max="3600" required value="' + (st.cc_interval || 10) + '"> 秒</span>' +
      '<span class="waf-param">请求阈值 <input class="input" id="cc-limit" type="number" min="5" max="100000" required value="' + (st.cc_limit || 120) + '"> 次<span class="settings-hint" style="margin:0">验证通过后仍受此频率限制</span></span>' +
      "</div></div>" +
      '<div class="waf-set-sec"><div class="waf-sec-head">' + I("shield2") + '触发后的验证方式<span class="settings-hint" style="margin:0 0 0 4px">选择人机验证模式后立即生效:首次访问先验证,通过后免验;真人可完成、脚本工具被拦</span></div>' +
      '<div class="waf-mode-grid cc-grid">' + modeCards + "</div>" +
      '<div class="waf-params-row" style="margin-top:14px"><span class="waf-param"><b>验证有效期</b> <input class="input" id="cc-ttl" type="number" value="' + Math.round((st.cc_clear_ttl || 3600) / 60) + '"> 分钟<span class="settings-hint" style="margin:0">(通过验证后该 IP 在此期限内免验证)</span></span></div></div>' +
      '<div class="waf-set-sec"><div class="waf-sec-head">' + I("ban") + 'IP 临时封禁<span class="settings-hint" style="margin:0 0 0 4px">同一站点内，从首次违规起 1 小时内累计 CC 超限和检测规则命中次数。每个请求只计一次。关闭后不再新增，已有封禁可在「封禁管理」解除。</span></div>' +
      '<div class="waf-params-row">' +
      '<label style="display:flex;align-items:center;gap:8px"><span class="switch' + (st.ip_ban_enable ? " on" : "") + '" id="sw-ban"></span><span>启用</span></label>' +
      '<span class="waf-param">触发 <input class="input" id="ban-thres" type="number" min="1" max="100000" required value="' + (st.ip_ban_threshold || 10) + '"> 次</span>' +
      '<span class="waf-param">封禁 <input class="input" id="ban-dur" type="number" min="1" max="35791394" required value="' + Math.ceil((st.ip_ban_duration || 600) / 60) + '"> 分钟</span>' +
      "</div></div>" +
      '<div class="waf-save-bar"><span class="settings-hint" style="margin:0">保存后约 5 秒内生效</span><div class="spacer"></div>' +
      '<button class="btn btn-primary btn-sm" id="waf-save-cc">' + I("edit") + " 保存设置</button></div></div>";
    qsa("#sw-cc, #sw-ban", body).forEach(function(sw) {
      sw.onclick = function() { sw.classList.toggle("on"); };
    });
    qsa("[data-ccmode]", body).forEach(function(c) {
      c.onclick = function() {
        qsa("[data-ccmode]", body).forEach(function(x) { x.classList.remove("active"); });
        c.classList.add("active");
        self.st.cc_mode = c.getAttribute("data-ccmode");
      };
    });
    qs("#waf-save-cc", body).onclick = function() {
      for (const input of qsa("#cc-interval, #cc-limit, #ban-thres, #ban-dur", body)) {
        if (!input.reportValidity()) return;
      }
      self.st.cc_enable = qs("#sw-cc", body).classList.contains("on");
      self.st.cc_interval = Number(qs("#cc-interval", body).value);
      self.st.cc_limit = Number(qs("#cc-limit", body).value);
      self.st.cc_mode = self.st.cc_mode || "rate";
      self.st.cc_clear_ttl = (parseInt(qs("#cc-ttl", body).value) || 60) * 60;
      self.st.ip_ban_enable = qs("#sw-ban", body).classList.contains("on");
      self.st.ip_ban_threshold = Number(qs("#ban-thres", body).value);
      const duration = Number(qs("#ban-dur", body).value);
      if (duration !== Math.ceil(st.ip_ban_duration / 60)) self.st.ip_ban_duration = duration * 60;
      self.save(body);
    };
  },
  /* ---- 黑白名单 ---- */
  tabLists(body) {
    var self = this;
    var st = this.st;
    function card(id, icon, tone, title, hint, ph, val) {
      var n = (val || []).length;
      return '<div class="waf-list-card ' + tone + '"><div class="waf-lc-head">' + I(icon) + "<b>" + title + '</b><span class="waf-lc-badge">' + n + " 条</span></div>" +
        '<div class="settings-hint">' + hint + "</div>" +
        '<textarea class="textarea mono" id="' + id + '" rows="7" placeholder="' + ph + '">' + esc((val || []).join("\n")) + "</textarea></div>";
    }
    body.innerHTML = '<div class="waf-set-body"><div class="waf-lists-grid" style="gap:14px">' +
      card("waf-ipw", "shield", "safe", "IP 白名单", "这些 IP 完全跳过检测;每行一条,支持单 IP、正则、CIDR 网段", "每行一条,支持正则,如 10\\.0\\.0\\.1", st.ip_white) +
      card("waf-iph", "ban", "danger", "IP 黑名单", "命中直接 403;支持单 IP、正则、CIDR 网段(如 103.0.0.0/8)", "每行一条:支持单 IP、正则、CIDR 网段(如 103.0.0.0/8)", st.ip_black) +
      card("waf-urlw", "globe", "safe", "URL 白名单", "这些 URI 跳过检测(如支付回调地址);每行一条正则", "每行一条正则,如 ^/api/pay/notify", st.url_white) +
      card("waf-uab", "eye", "danger", "UA 黑名单", "命中 User-Agent 直接 403;每行一条正则", "每行一条正则,如 (curl|python-requests|sqlmap)", st.ua_black) +
      "</div>" +
      '<div class="waf-save-bar"><span class="settings-hint" style="margin:0">每行一条,支持正则;保存前自动校验合法性,保存后自动重载 Nginx 生效</span><div class="spacer"></div>' +
      '<button class="btn btn-primary btn-sm" id="waf-save-lists">' + I("edit") + " 保存名单</button></div></div>";
    qs("#waf-save-lists", body).onclick = function() {
      var split = function(id) { return qs(id, body).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean); };
      self.st.ip_white = split("#waf-ipw");
      self.st.ip_black = split("#waf-iph");
      self.st.url_white = split("#waf-urlw");
      self.st.ua_black = split("#waf-uab");
      self.save(body);
    };
  },
  tabBans(body) {
    const panel = document.createElement("div");
    panel.innerHTML = '<div class="waf-params-row" style="margin-bottom:12px">' +
      '<select class="select" aria-label="封禁来源" style="width:auto"><option value="">全部来源</option>' +
      '<option value="temporary">临时封禁</option><option value="auto">自动封禁</option><option value="manual">手动黑名单</option></select>' +
      '<input class="input" type="search" aria-label="搜索 IP 或站点" placeholder="搜索 IP 或站点" style="max-width:220px">' +
      '<span class="settings-hint" role="status" style="flex:1;margin:0"></span>' +
      '<button class="btn btn-sm btn-plain" data-refresh>' + I("refresh") + ' 刷新</button></div>' +
      '<div class="help" data-note style="margin-bottom:12px"></div><div data-list></div>' +
      '<div class="waf-params-row" data-pages style="justify-content:flex-end;margin-top:12px">' +
      '<button class="btn btn-sm btn-plain" data-prev>上一页</button><span></span>' +
      '<button class="btn btn-sm btn-plain" data-next>下一页</button></div>';
    body.replaceChildren(panel);
    const kind = qs("select", panel), query = qs("input", panel), box = qs("[data-list]", panel);
    const prev = qs("[data-prev]", panel), next = qs("[data-next]", panel), refresh = qs("[data-refresh]", panel);
    const source = { manual: "手动黑名单", auto: "自动封禁", temporary: "临时封禁" };
    const reasons = { ...this.RULE_LABELS, cc: "CC 超限", dirscan: "目录扫描", honeypot: "蜜罐诱捕", sensitive: "敏感文件", custom: "自定义规则", upload_block: "文件上传" };
    const stamp = value => value ? new Date(value * 1000).toLocaleString("zh-CN", { hour12: false }) : "时间未知";
    const site = row => row.kind === "temporary" ? (row.host || row.scope) + (row.port ? ":" + row.port : "") : "全局";
    let items = [], page = 1, seq = 0, receivedAt = 0, serverTime = 0;
    const draw = () => {
      const now = serverTime + (Date.now() - receivedAt) / 1000;
      const text = query.value.trim().toLowerCase();
      const rows = items.filter(row => (!row.expires || row.expires > now) && (!kind.value || kind.value === row.kind) &&
        (!text || (row.ip + " " + site(row) + " " + (row.scope || "")).toLowerCase().includes(text)));
      const pages = Math.max(1, Math.ceil(rows.length / 50));
      page = Math.min(pages, Math.max(1, page));
      qs('[role="status"]', panel).textContent = "共 " + rows.length + " 条";
      qs("[data-pages]", panel).style.display = pages > 1 ? "flex" : "none";
      qs("[data-pages] span", panel).textContent = page + " / " + pages;
      prev.disabled = page === 1;
      next.disabled = page === pages;
      const visible = rows.slice((page - 1) * 50, page * 50);
      box.innerHTML = tableHTML([
        { title: "IP / 规则", render: r => '<span class="mono" style="overflow-wrap:anywhere">' + esc(r.ip) + '</span>' },
        { title: "封禁来源", render: r => esc(source[r.kind]) + (r.reason ? ' · ' + esc(reasons[r.reason] || r.reason) : "") },
        { title: "生效范围", render: r => esc(site(r)) },
        { title: "封禁时间", render: r => stamp(r.start) },
        { title: "解除时间", render: r => r.expires ? stamp(r.expires) : "手动解除" },
        { title: "操作", render: () => '<button class="btn btn-xs btn-plain" data-release>解除</button>' }
      ], visible, "没有符合条件的封禁记录");
      qsa("[data-release]", box).forEach((button, index) => {
        const row = visible[index];
        button.onclick = async () => {
          const msg = "确认解除 <b>" + esc(row.ip) + "</b> 的" + source[row.kind] + "？<br>" +
            (row.kind === "manual" ? "将从全局黑名单移除整条 IP、网段或正则规则。" :
             row.kind === "auto" ? "该 IP 的自动封禁次数将重新累计。" : "仅解除 " + esc(site(row)) + " 所属站点的临时封禁。") +
            "其他封禁仍然生效。";
          if (!await confirmDlg(msg, { danger: true })) return;
          button.disabled = true;
          try {
            const result = await api("/waf/bans/release", { method: "POST", body: row });
            if (result?.settings) Object.assign(this.st, result.settings);
            toast(row.kind === "temporary" ? "临时封禁已解除" : "已解除，网关将在约 5 秒内生效");
          } catch (e) { toast(e.message, "error"); }
          if (panel.isConnected) load();
        };
      });
    };
    const load = async () => {
      const request = ++seq;
      refresh.disabled = true;
      try {
        const data = await api("/waf/bans");
        if (!panel.isConnected || request !== seq) return;
        items = data.items || [];
        receivedAt = Date.now();
        serverTime = data.now;
        const notes = [];
        if (!data.enabled) notes.push("全局防护已关闭，清单仅供查看。");
        else if (data.mode === "monitor") notes.push("监控模式下，封禁只记录不拦截。");
        else if (data.mode === "alert") notes.push("告警模式下，仅临时封禁执行拦截。");
        if (data.runtime_error) notes.push(data.runtime_error + "，列表可能不完整。");
        if (data.last_run) notes.push("上次自动巡检 " + new Date(data.last_run).toLocaleString("zh-CN", { hour12: false }) + "。");
        notes.push("同一 IP 可有多条封禁，需分别解除。");
        qs("[data-note]", panel).textContent = notes.join(" ");
        draw();
      } catch (e) { toast(e.message, "error"); }
      finally { if (request === seq) refresh.disabled = false; }
    };
    kind.onchange = query.oninput = () => { page = 1; draw(); };
    prev.onclick = () => { page--; draw(); };
    next.onclick = () => { page++; draw(); };
    refresh.onclick = load;
    load();
    const tick = () => {
      if (!panel.isConnected) return;
      const now = serverTime + (Date.now() - receivedAt) / 1000;
      if (items.some(r => r.expires && r.expires <= now)) {
        items = items.filter(r => !r.expires || r.expires > now);
        draw();
      }
      setTimeout(tick, 1000);
    };
    setTimeout(tick, 1000);
  },
  /* ---- 防护日志 ---- */
  TAG_CLASS: { sql: "tag-sql", xss: "tag-xss", lfi: "tag-lfi", cmd: "tag-cmd", scan: "tag-scan", sensitive: "tag-sensitive", webshell: "tag-webshell", custom: "tag-custom", cc: "tag-cc", dirscan: "tag-dirscan", empty_ua: "tag-empty_ua", http10: "tag-http10", method: "tag-method", method_wl: "tag-method", upload_block: "tag-upload", url_rate: "tag-upload", ip_ban: "tag-dirscan", smuggle: "tag-cmd", honeypot: "tag-webshell", encoding: "tag-lfi", slider: "tag-custom" },
  tabLogs(body, siteID = "") {
    const self = this;
    const panel = document.createElement("div");
    let page = 1, before = 0, lastPage = 1, request = 0, timer;
    panel.innerHTML = (siteID ? "" : '<div class="card-title" style="padding:0;margin-bottom:10px">防护日志</div>') +
      '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:12px">' +
      '<select class="select" id="waf-log-type" aria-label="防护日志类型" style="max-width:150px"><option value="">全部类型</option></select>' +
      '<input class="input" id="waf-log-ip" aria-label="按 IP 搜索" placeholder="按 IP 搜索" style="max-width:170px">' +
      '<div class="spacer" style="flex:1"></div>' +
      '<button class="btn btn-sm btn-plain" id="waf-log-refresh">' + I("refresh") + ' 刷新</button>' +
      (siteID ? "" : '<button class="btn btn-sm btn-danger-plain" id="waf-log-clear">' + I("trash") + ' 清空日志</button>') + '</div>' +
      '<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:12px">' +
      '<span class="settings-hint" id="waf-log-count" role="status" style="margin:0"></span><div style="flex:1"></div>' +
      '<select class="select" id="waf-log-size" aria-label="每页条数" style="width:auto"><option value="50">50 条/页</option>' +
      '<option value="100" selected>100 条/页</option><option value="200">200 条/页</option></select>' +
      '<button type="button" class="btn btn-sm btn-plain" id="waf-log-prev" disabled>上一页</button>' +
      '<input class="input" id="waf-log-page" type="number" aria-label="页码" min="1" max="1" value="1" style="width:70px" disabled>' +
      '<span class="settings-hint" id="waf-log-last" style="margin:0">/ 1</span>' +
      '<button type="button" class="btn btn-sm btn-plain" id="waf-log-next" disabled>下一页</button></div>' +
      '<div id="waf-log-table">' + skeletonTable(8, 5) + '</div>';
    body.replaceChildren(panel);
    const box = qs("#waf-log-table", panel), count = qs("#waf-log-count", panel);
    const typeSel = qs("#waf-log-type", panel), ipInput = qs("#waf-log-ip", panel), sizeSel = qs("#waf-log-size", panel);
    const previous = qs("#waf-log-prev", panel), next = qs("#waf-log-next", panel);
    const pageInput = qs("#waf-log-page", panel), pageLast = qs("#waf-log-last", panel);
    const draw = function(list, filtered) {
      if (!list.length) {
        box.innerHTML = filtered
          ? emptyState("search", "无匹配记录", "调整类型或 IP 关键字试试")
          : emptyState("shield", "暂无防护记录");
        return;
      }
      box.innerHTML = '<div class="table-wrap"><table class="table waf-log-table"><thead><tr><th style="width:170px">时间</th><th style="width:150px">IP</th><th style="width:140px">域名</th><th style="width:150px">类型</th><th>处理</th><th>路径</th><th>详情</th><th style="width:90px">操作</th></tr></thead><tbody>' +
        list.map(function(e) {
          var tc = self.TAG_CLASS[e.rule] || "tag-danger";
          var time = e.time && e.time.includes("T") ? new Date(e.time).toLocaleString() : e.time;
          var action = { block: "拦截", alert: "告警放行", monitor: "仅记录", notice: "提示", challenge: "人机验证" }[e.action] || "拦截";
          if (e.rule === "rule_error") action = "规则异常";
          if (e.status) action += " · " + e.status;
          return '<tr><td class="waf-nowrap">' + esc(time) + '</td><td class="mono waf-nowrap">' + esc(e.ip) + '</td>' +
            '<td class="fm-ellipsis" style="max-width:140px" title="' + esc(e.host || "") + '">' + esc(e.host || "—") + '</td>' +
            '<td><span class="tag ' + tc + '">' + esc(e.label || e.rule) + "</span></td><td>" + esc(action) + "</td>" +
            '<td class="mono fm-ellipsis" style="max-width:260px" title="' + esc(e.method + " " + e.uri) + '">' + esc(e.method + " " + e.uri) + '</td>' +
            '<td class="fm-ellipsis" style="max-width:200px" title="' + esc(e.detail || "") + '">' + esc(e.detail || "-") + '</td>' +
            '<td style="width:90px"><button class="btn btn-xs btn-danger-plain" data-waf-ban="' + esc(e.ip) + '">封禁</button></td></tr>';
        }).join("") + "</tbody></table></div>";
      qsa("[data-waf-ban]", box).forEach(function(b) {
        b.onclick = async function() {
          var ip = b.getAttribute("data-waf-ban");
          if (!(await confirmDlg("将 IP <b class=mono>" + esc(ip) + "</b> 加入全局 WAF IP 黑名单？", { danger: true }))) return;
          try {
            var st2 = (await api("/waf")).settings;
            var bl = st2.ip_black || [];
            if (bl.indexOf(ip) >= 0) { toast("该 IP 已在黑名单中"); return; }
            bl.push(ip);
            st2.ip_black = bl;
            const result = await api("/waf/settings", { method: "POST", body: st2 });
            Object.assign(self.st, result.settings);
            toast("IP " + ip + " 已加入黑名单");
          } catch (e) { toast(e.message, "error"); }
        };
      });
    };
    const load = async function() {
      if (!panel.isConnected) return;
      const current = ++request;
      const rule = typeSel.value, ip = ipInput.value.trim();
      const params = new URLSearchParams({ page, page_size: sizeSel.value });
      if (ip) params.set("ip", ip);
      if (rule) params.set("rule", rule);
      if (siteID) params.set("site_id", siteID);
      if (before) params.set("before", before);
      previous.disabled = next.disabled = pageInput.disabled = true;
      box.setAttribute("aria-busy", "true");
      let result;
      try { result = await api("/waf/logs?" + params); }
      catch (e) {
        if (current === request && panel.isConnected) {
          count.textContent = "";
          box.removeAttribute("aria-busy");
          box.innerHTML = emptyState("warn", "加载失败", e.message);
        }
        return;
      }
      if (current !== request || !panel.isConnected) return;
      before = result.before;
      lastPage = Math.max(1, Math.ceil(result.total / result.page_size));
      if (page > lastPage) {
        page = lastPage;
        return load();
      }
      const oldLabel = typeSel.selectedOptions[0]?.textContent;
      typeSel.replaceChildren(new Option("全部类型", ""));
      for (const type of result.types) {
        typeSel.add(new Option(type.label, type.rule));
      }
      if (rule && !result.types.some(type => type.rule === rule)) typeSel.add(new Option(oldLabel || rule, rule));
      typeSel.value = rule;
      count.textContent = "共 " + result.total + " 条";
      pageInput.value = page;
      pageInput.max = lastPage;
      pageLast.textContent = "/ " + lastPage;
      pageInput.disabled = lastPage <= 1;
      previous.disabled = page <= 1;
      next.disabled = page >= lastPage;
      box.removeAttribute("aria-busy");
      draw(result.items, Boolean(ip || rule));
    };
    const reset = function() {
      clearTimeout(timer);
      page = 1;
      before = 0;
      load();
    };
    typeSel.onchange = reset;
    sizeSel.onchange = reset;
    ipInput.oninput = function() {
      request++;
      previous.disabled = next.disabled = pageInput.disabled = true;
      clearTimeout(timer);
      timer = setTimeout(reset, 250);
    };
    previous.onclick = function() { if (page > 1) { page--; load(); } };
    next.onclick = function() { if (page < lastPage) { page++; load(); } };
    pageInput.onchange = function() {
      page = Math.min(lastPage, Math.max(1, Math.trunc(Number(pageInput.value)) || 1));
      load();
    };
    pageInput.onkeydown = function(e) { if (e.key === "Enter") pageInput.blur(); };
    qs("#waf-log-refresh", panel).onclick = reset;
    const clear = qs("#waf-log-clear", panel);
    if (clear) clear.onclick = async function() {
      if (!(await confirmDlg("清空全部防护日志后将无法查看这些记录，已有封禁和独立计数会保留。确定清空吗？", { danger: true }))) return;
      try { await api("/waf/logs/clear", { method: "POST", body: {} }); toast("日志已清空"); reset(); }
      catch (e) { toast(e.message, "error"); }
    };
    load();
  },
  async save(body) {
    try {
      const result = await api("/waf/settings", { method: "POST", body: this.st });
      Object.assign(this.st, result.settings);
      toast("WAF 设置已保存，网关将在约 5 秒内生效");
    } catch (e) { toast(e.message, "error", 5000); }
  },
};


/* ================= 系统服务 ================= */

/* ================= 系统服务 ================= */
PAGES.services = {
  title: "系统服务",
  keyword: "",
  async render(el) {
    el.innerHTML = '<div class="card"><div class="alert alert-warning page-fade"><span class="alert-ico">' + I("warn") + '</span>服务操作会直接影响系统运行,请谨慎操作。</div><div id="svc-body">' + skeletonTable(6, 4) + "</div></div>";
    var body = qs("#svc-body", el);
    var self = this;
    var data = {};
    try { data = await api("/services"); }
    catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }

    if (!data.available) {
      body.innerHTML = emptyState("info", "当前系统不支持 systemd 服务管理");
      return;
    }
    var list = data.services || [];

    var draw = function() {
      var rows = list;
      var kw = (self.keyword || "").toLowerCase();
      if (kw) {
        rows = list.filter(function(s) { return s.name.toLowerCase().indexOf(kw) >= 0 || (s.desc || "").toLowerCase().indexOf(kw) >= 0; });
      }
      var html = '<div class="svc-toolbar"><div class="svc-search">' + I("search") +
        '<input id="svc-search" placeholder="搜索服务..." value="' + esc(self.keyword || "") + '"></div>' +
        '<span class="tag tag-info">共 ' + rows.length + ' 个</span></div>';
      if (!rows.length) {
        html += '<div class="help" style="padding:20px;text-align:center">未找到匹配的服务</div>';
      } else {
        html += '<div class="table-wrap"><table class="table svc-table"><thead><tr>' +
          '<th>服务名</th><th>状态</th><th>自启</th><th>描述</th><th>操作</th></tr></thead><tbody>';
        rows.forEach(function(r) {
          var statusTag2 = r.active === "active"
            ? '<span class="tag tag-success"><span class="dot on"></span>运行中</span>'
            : r.active === "failed"
            ? '<span class="tag tag-danger">失败</span>'
            : '<span class="tag tag-info">已停止</span>';
          var autoTag = r.enabled === "enabled"
            ? '<span class="tag tag-success">自启</span>'
            : '<span class="tag tag-info">手动</span>';
          html += '<tr><td><b>' + esc(r.name) + '</b></td><td>' + statusTag2 + '</td><td>' + autoTag + '</td><td class="svc-desc">' + esc(r.desc || "-") + '</td><td><div class="svc-ops">' +
            '<button class="btn btn-xs btn-plain" data-sact="start" data-s="' + esc(r.name) + '">启动</button>' +
            '<button class="btn btn-xs btn-plain" data-sact="stop" data-s="' + esc(r.name) + '">停止</button>' +
            '<button class="btn btn-xs btn-plain" data-sact="restart" data-s="' + esc(r.name) + '">重启</button>' +
            (r.enabled === "enabled"
              ? '<button class="btn btn-xs btn-plain" data-sact="disable" data-s="' + esc(r.name) + '">禁自启</button>'
              : '<button class="btn btn-xs btn-plain" data-sact="enable" data-s="' + esc(r.name) + '">设自启</button>') +
            '</div></td></tr>';
        });
        html += '</tbody></table></div>';
      }
      body.innerHTML = html;
      var searchInput = document.getElementById("svc-search");
      if (searchInput) {
        searchInput.oninput = function(e) { self.keyword = e.target.value; draw(); };
        if (self.keyword) searchInput.value = self.keyword;
      }
      body.querySelectorAll("[data-sact]").forEach(function(b) {
        b.onclick = function() {
          var name = b.getAttribute("data-s"), act = b.getAttribute("data-sact");
          var cn = {start:"启动",stop:"停止",restart:"重启",enable:"设为开机自启",disable:"禁用开机自启"}[act];
          confirmDlg("确定" + cn + "服务 <b>" + esc(name) + "</b> 吗?", {danger: act === "stop"}).then(function(ok) {
            if (!ok) return;
            fetch("/api/v1/services/" + encodeURIComponent(name) + "/" + act, {method:"POST", headers:{"Authorization":"Bearer "+localStorage.getItem(TOKEN_KEY),"Content-Type":"application/json"}, body:"{}"})
              .then(function(r){return r.json()})
              .then(function(d) {
                if (d.code === 0) { toast(cn + "成功"); setTimeout(function(){ self.render(el); }, 500); }
                else toast(d.message || "操作失败", "error");
              });
          });
        };
      });
    };
    draw();
  },
};



/* ================= 日志 ================= */
PAGES.logs = {
  title: "日志",
  tab: "login",
  async render(el) {
    var self = this;
    el.innerHTML = '<div class="card"><div class="card-title"><span>日志</span><span class="title-actions"><button class="btn btn-sm btn-plain" id="log-export">' + I("download") + ' 导出 CSV</button><button class="btn btn-sm btn-danger-plain" id="log-clear">' + I("trash") + ' 清空当前日志</button></span></div>' +
      '<div class="tabs"><div class="tab ' + (this.tab === "login" ? "active" : "") + '" data-tab="login">登录日志</div><div class="tab ' + (this.tab === "operation" ? "active" : "") + '" data-tab="operation">操作日志</div></div><div id="log-table">' + skeletonTable(5, 4) + "</div></div>";
    qsa(".tab", el).forEach((t) => (t.onclick = () => { this.tab = t.dataset.tab; this.render(el); }));
    qs("#log-export", el).onclick = function() {
      fetch("/api/v1/logs/" + self.tab + "/export", { headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY) } })
        .then(function(r) { return r.blob().then(function(b) { return { ok: r.ok, blob: b }; }); })
        .then(function(d) {
          if (!d.ok) { toast("导出失败", "error"); return; }
          var a = document.createElement("a");
          a.href = URL.createObjectURL(d.blob);
          a.download = self.tab + "_log.csv";
          a.click();
          setTimeout(function() { URL.revokeObjectURL(a.href); }, 5000);
        });
    };
    qs("#log-clear", el).onclick = async function() {
      var kind = self.tab === "operation" ? "operation" : "login";
      var name = kind === "login" ? "登录日志" : "操作日志";
      if (!(await confirmDlg("确定清空全部" + name + "吗?清空后不可恢复。"))) return;
      try {
        await api("/logs/" + kind + "/clear", { method: "POST", body: {} });
        toast("日志已清空");
        var tbl = qs("#log-table", el);
        if (tbl) tbl.innerHTML = emptyState("logs", "暂无日志");
      } catch (e) { toast("清空失败: " + e.message, "error"); }
    };
    let list = [];
    try { list = (await api("/logs/" + this.tab)) || []; }
    catch (e) { qs("#log-table", el).innerHTML = emptyState("warn", "加载失败", e.message); return; }
    qs("#log-table", el).innerHTML = tableHTML([
      { title: "时间", width: "170px", render: (r) => esc(r.time) },
      { title: "IP", width: "150px", render: (r) => '<span class="mono">' + esc(r.ip) + "</span>" },
      { title: this.tab === "login" ? "动作" : "操作", render: (r) => esc(r.action) },
      { title: "详情", render: (r) => esc(r.detail || "-") },
      { title: "结果", width: "90px", render: (r) => r.ok ? '<span class="tag tag-success">成功</span>' : '<span class="tag tag-danger">失败</span>' },
    ], list, "暂无日志", "logs");
  },
};

/* ================= 设置 ================= */

/* ================= SSH 安全(独立页,由安全中心承载) ================= */
PAGES.ssh = {
  title: "SSH 安全",
  render(el) {
    var self = this;
    el.innerHTML = '<div class="settings-section"><div class="sk" style="height:120px"></div></div>';
    api("/ssh").then(function(st) {
      var rootOpt = function(v, label) {
        return '<option value="' + v + '"' + (st.permit_root === v ? " selected" : "") + ">" + label + "</option>";
      };
      var html = '<div class="settings-section">' +
        '<div class="settings-section-title">SSH 服务状态</div>' +
        '<div class="settings-row"><label>服务</label><span>' + esc(st.service) + '</span><span class="tag tag-success"><span class="dot on"></span>运行中</span></div>' +
        '<div class="settings-row"><label>当前端口</label><b>' + st.port + '</b><span class="settings-hint">公钥数量: ' + (st.keys || []).length + ' 条</span></div>' +
        '</div>' +
        '<div class="settings-section"><div class="settings-section-title">修改 SSH 端口</div>' +
        '<div class="settings-row"><label>新端口</label><input class="input" id="ssh-port" type="number" value="' + st.port + '" style="max-width:160px">' +
        '<button class="btn btn-primary btn-sm" id="ssh-port-btn">修改端口</button></div>' +
        '<div class="settings-hint">自动放行新端口(如防火墙已启用);修改后请用新端口重连。修改前请记牢当前端口。<b>云主机(甲骨文/AWS 等)还需在云控制台安全列表放行新端口</b>,否则新连接会连不上(当前已连接会话不受影响,可随时回来改回)。</div></div>' +
        '<div class="settings-section"><div class="settings-section-title">登录加固</div>' +
        '<div class="settings-row"><label>Root 登录</label><select class="select" id="ssh-root" style="max-width:260px">' +
        rootOpt("yes", "允许 Root 直接登录(不安全)") +
        rootOpt("prohibit-password", "仅允许密钥登录 Root(推荐)") +
        rootOpt("no", "禁止 Root 登录") +
        '</select></div>' +
        '<div class="settings-row"><label>密码登录</label><select class="select" id="ssh-pwdauth" style="max-width:260px">' +
        '<option value="yes"' + (st.password_auth !== "no" ? " selected" : "") + ">允许密码登录</option>" +
        '<option value="no"' + (st.password_auth === "no" ? " selected" : "") + ">仅允许密钥登录(最安全)</option>" +
        '</select></div>' +
        '<div class="settings-row"><label></label><button class="btn btn-primary btn-sm" id="ssh-harden-btn">应用加固</button></div>' +
        '<div class="settings-hint">关闭密码登录前请先确认下方已添加公钥并能用密钥登录,否则会把自己锁在服务器外。</div></div>' +
        '<div class="settings-section"><div class="settings-section-title">公钥管理(/root/.ssh/authorized_keys)</div>' +
        '<div class="settings-row"><label>添加公钥</label><textarea class="textarea" id="ssh-key-input" rows="2" placeholder="ssh-ed25519 AAAA... user@host" style="flex:1"></textarea></div>' +
        '<div class="settings-row"><label></label><button class="btn btn-primary btn-sm" id="ssh-key-add">添加公钥</button></div>' +
        '<div id="ssh-keys">' + self.keyTable(st.keys || []) + "</div></div>" +
        '<div class="settings-section"><div class="settings-section-title">SSH 防爆破(失败次数过多自动封禁)</div>' +
        '<div id="f2b-box">' + skeletonTable(2, 2, 90) + "</div></div>";
      el.innerHTML = html;

      qs("#ssh-port-btn", el).onclick = async function() {
        var port = Number(qs("#ssh-port", el).value);
        if (!(await confirmDlg("确定把 SSH 端口改为 <b>" + port + "</b> 吗?<br><span style='font-size:12px;color:var(--text-3)'>防火墙将自动放行新端口;请确保新端口未被占用,改完用新端口重连。</span>", { danger: true }))) return;
        try {
          await api("/ssh/port", { method: "POST", body: { port: port } });
          toast("SSH 端口已改为 " + port + ",现有连接不受影响,新连接请用新端口");
          self.render(el);
        } catch (e) { toast(e.message, "error", 5000); }
      };
      qs("#ssh-harden-btn", el).onclick = async function() {
        var rootV = qs("#ssh-root", el).value, pwdV = qs("#ssh-pwdauth", el).value;
        if (!(await confirmDlg("确定应用登录加固设置吗?<br>Root: <b>" + esc(rootV) + "</b> · 密码登录: <b>" + (pwdV === "no" ? "关闭" : "开启") + "</b>", { danger: pwdV === "no" }))) return;
        try {
          await api("/ssh/hardening", { method: "POST", body: { permit_root: rootV, password_auth: pwdV } });
          toast("加固设置已生效");
          self.render(el);
        } catch (e) { toast(e.message, "error", 5000); }
      };
      qs("#ssh-key-add", el).onclick = async function() {
        var key = qs("#ssh-key-input", el).value.trim();
        if (!key) { toast("请粘贴公钥内容", "error"); return; }
        try {
          await api("/ssh/keys", { method: "POST", body: { key: key } });
          toast("公钥已添加");
          qs("#ssh-key-input", el).value = "";
          self.render(el);
        } catch (e) { toast(e.message, "error"); }
      };
      qsa("[data-key-del]", el).forEach(function(b) {
        b.onclick = async function() {
          if (!(await confirmDlg("确定删除第 <b>" + b.getAttribute("data-key-del") + "</b> 条公钥吗?", { danger: true }))) return;
          try {
            await api("/ssh/keys/" + b.getAttribute("data-key-del"), { method: "DELETE" });
            toast("公钥已删除");
            self.render(el);
          } catch (e) { toast(e.message, "error"); }
        };
      });
      // SSH 防爆破(fail2ban)状态与操作
      (async function() {
        var fbox = el.querySelector("#f2b-box");
        if (!fbox) return;
        var d;
        try { d = await api("/ssh/fail2ban"); }
        catch (e) { fbox.innerHTML = emptyState("warn", "加载失败", e.message); return; }
        var enableBtn = function(label) {
          return '<button class="btn btn-primary btn-sm" id="f2b-enable">' + label + "</button>" +
            '<div class="settings-hint">安装 fail2ban 并按当前 SSH 端口(' + (d.port || st.port) + ")启用防爆破:同一 IP 登录失败次数过多自动封禁。需服务器可访问发行版软件源。部署在后台任务中执行。</div>";
        };
        if (!d.installed) {
          fbox.innerHTML = '<div class="settings-row"><label>状态</label><span class="tag">未安装</span></div>' + enableBtn("一键安装并启用");
        } else if (!d.jail_active) {
          fbox.innerHTML = '<div class="settings-row"><label>状态</label><span class="tag tag-info">fail2ban 已安装,SSH 防爆破未启用</span></div>' + enableBtn("一键启用");
        } else {
          var chips = (d.banned || []).map(function(ip) {
            return '<span class="mono" style="display:inline-flex;align-items:center;gap:4px;background:var(--bg-2);border-radius:6px;padding:2px 8px">' + esc(ip) +
              ' <i data-unban="' + esc(ip) + '" style="cursor:pointer;color:var(--danger);font-style:normal;font-weight:bold" title="解封该 IP">×</i></span>';
          }).join(" ");
          fbox.innerHTML = '<div class="settings-row"><label>状态</label><span class="tag tag-success">防护中</span>' +
            '<span class="help" style="margin:0 0 0 12px">失败 ' + d.max_retry + " 次 / " + d.findtime + " 分钟内 → 封禁 " + d.bantime + " 分钟 · 监控端口 " + (d.port || st.port) + "</span></div>" +
            '<div class="settings-row"><label>当前封禁</label><div style="display:flex;gap:6px;flex-wrap:wrap">' + (chips || '<span class="help" style="margin:0">暂无封禁 IP</span>') + "</div></div>" +
            '<div class="settings-row"><label>调整参数</label><div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">' +
            '<input class="input" id="f2b-retry" type="number" value="' + d.max_retry + '" style="width:120px" title="最大失败次数"><span class="help" style="margin:0">次失败</span>' +
            '<input class="input" id="f2b-find" type="number" value="' + d.findtime + '" style="width:110px" title="统计窗口(分钟)"><span class="help" style="margin:0">分钟内</span>' +
            '<input class="input" id="f2b-ban" type="number" value="' + d.bantime + '" style="width:110px" title="封禁时长(分钟)"><span class="help" style="margin:0">封禁分钟</span>' +
            '<button class="btn btn-sm btn-primary" id="f2b-save">保存参数</button></div>' +
            '<div class="help">已用 <b>' + (d.banned || []).length + "</b> 个 IP 被封禁;点击 IP 旁的 × 可手动解封</div></div>";
        }
        var en = el.querySelector("#f2b-enable");
        if (en) en.onclick = async function() {
          if (!(await confirmDlg("安装并启用 SSH 防爆破(fail2ban)?<br><span style='font-size:12px;color:var(--text-3)'>同一 IP 登录失败次数过多将自动封禁;需服务器能访问发行版软件源;部署在后台任务中执行</span>"))) return;
          en.disabled = true; en.textContent = "部署中...";
          try {
            await api("/ssh/fail2ban/enable", { method: "POST", body: { max_retry: 5, findtime_min: 10, bantime_min: 120 } });
            toast("SSH 防爆破已启用");
            self.render(el);
          } catch (e) { toast(e.message, "error", 8000); en.disabled = false; en.textContent = "一键安装并启用"; }
        };
        var sv = el.querySelector("#f2b-save");
        if (sv) sv.onclick = async function() {
          var bodyReq = {
            max_retry: Number(el.querySelector("#f2b-retry").value) || 5,
            findtime_min: Number(el.querySelector("#f2b-find").value) || 10,
            bantime_min: Number(el.querySelector("#f2b-ban").value) || 120,
          };
          try { await api("/ssh/fail2ban/params", { method: "POST", body: bodyReq }); toast("参数已更新"); self.render(el); }
          catch (e) { toast(e.message, "error", 6000); }
        };
        qsa("[data-unban]", el).forEach(function(x) {
          x.onclick = async function() {
            var ip = x.getAttribute("data-unban");
            if (!(await confirmDlg("解封 <b class='mono'>" + esc(ip) + "</b>?", { danger: true }))) return;
            try { await api("/ssh/fail2ban/unban", { method: "POST", body: { ip: ip } }); toast("已解封 " + ip); self.render(el); }
            catch (e) { toast(e.message, "error", 6000); }
          };
        });
      })();
    }).catch(function(e) {
      el.innerHTML = emptyState("warn", "无法读取 SSH 配置", e.message);
    });
  },
  keyTable(keys) {
    if (!keys.length) return '<div class="help" style="padding:10px 0">还没有公钥。关闭密码登录前必须先添加。</div>';
    return '<div class="table-wrap"><table class="table"><thead><tr><th style="width:50px">#</th><th>公钥</th><th style="width:80px">操作</th></tr></thead><tbody>' +
      keys.map(function(k, i) {
        var parts = k.split(" ");
        var brief = esc(parts[0] || "") + " " + (parts[1] ? esc(parts[1].slice(0, 24)) + "..." : "") + (parts[2] ? " (" + esc(parts[2]) + ")" : "");
        return '<tr><td>' + (i + 1) + '</td><td class="mono fm-ellipsis" title="' + esc(k) + '">' + brief + '</td>' +
          '<td><button class="btn btn-xs btn-danger-plain" data-key-del="' + (i + 1) + '">删除</button></td></tr>';
      }).join("") + "</tbody></table></div>";
  },
};

PAGES.settings = {
  title: "面板设置",
  tab: "general",
  async render(el) {
    el.innerHTML = '<div class="card"><div class="card-title">面板设置</div>' + skeletonTable(4, 3, 200) + '</div>';
    var self = this;
    var s = {};
    var alertCfg = { enabled: false, webhook: "", cpu_thres: 90, mem_thres: 90, duration: 120 };
    try {
      var results = await Promise.all([api("/settings"), api("/alert").catch(function(){ return {enabled:false, webhook:"", cpu_thres:90, mem_thres:90, duration:120} })]);
      s = results[0];
      alertCfg = Object.assign(alertCfg, results[1]);
    } catch (e) { el.innerHTML = emptyState("warn", "加载失败", e.message); return; }

    var tabs = [
      { key: "general", label: "常规设置", icon: "gear" },
      { key: "security", label: "安全", icon: "shield" },
      { key: "alert", label: "告警通知", icon: "bolt" },
      { key: "backup", label: "备份与清理", icon: "archive" },
      { key: "about", label: "关于", icon: "info" }
    ];

    var navHTML = '<div class="set-layout">' +
      '<div class="card set-nav">' +
      tabs.map(function(t) {
        return '<div class="set-nav-item' + (self.tab === t.key ? " active" : "") + '" data-tab="' + t.key + '">' + I(t.icon) + "<span>" + t.label + "</span></div>";
      }).join("") +
      "</div>" +
      '<div class="set-content" id="settings-body">' + skeletonTable(4, 3, 200) + "</div></div>";
    el.innerHTML = navHTML;

    var body = qs("#settings-body", el);

    qsa(".set-nav-item", el).forEach(function(n) {
      n.onclick = function() {
        qsa(".set-nav-item", el).forEach(function(x) { x.classList.toggle("active", x === n); });
        self.tab = n.getAttribute("data-tab");
        var fns = { general: renderGeneral, security: renderSecurity, alert: renderAlert, backup: renderBackup, about: renderAbout };
        (fns[self.tab] || renderGeneral)();
      };
    });

    function renderGeneral() {
      var isDark = document.documentElement.getAttribute("data-theme") === "dark";
      body.innerHTML =
        '<div class="settings-section">' +
        '<div class="settings-section-title">基础设置</div>' +
        '<div class="settings-row"><label>面板名称</label><input class="input" id="s-name" value="' + esc(s.panel_name) + '"></div>' +
        '<div class="settings-row"><label>监听端口</label><input class="input" id="s-port" type="number" value="' + s.port + '"><span class="settings-hint">修改后需重启面板生效</span></div>' +
        '<div class="settings-row"><label>登录用户名</label><input class="input" id="s-user" value="' + esc(s.username) + '"></div>' +
        '<div class="settings-row"><label>安全入口</label><div style="display:flex;gap:8px;flex:1;max-width:520px">' +
        '<input class="input" id="s-entrance" style="flex:1" value="' + (s.entrance && s.entrance !== "-" ? esc(s.entrance) : "") + '" placeholder="' + (s.entrance === "-" ? "已关闭" : "") + '">' +
        '<button class="btn btn-plain btn-sm" id="s-entrance-rand">随机</button></div>' +
        '<div class="settings-hint">当前后台: http://IP:' + s.port + '/' + (s.entrance && s.entrance !== "-" ? esc(s.entrance) : "(未设置)") + ' · 清空=关闭</div></div>' +
        '<div class="settings-row"><label>网站默认根目录</label><input class="input" id="s-webroot" style="max-width:520px" value="' + esc(s.web_root || "") + '" placeholder="默认: /opt/kunpanel/data/websites/roots">' +
        '<div class="settings-hint">新建站点的根目录所在位置(留空 = 面板默认);已有站点不受影响,站点创建时网关容器会自动挂载该目录</div></div>' +
        '</div>' +
        '<div class="settings-section"><div class="settings-section-title">外观</div>' +
        '<div class="settings-row"><label>主题</label><div class="set-theme-cards">' +
        '<div class="set-theme-card' + (!isDark ? " on" : "") + '" data-set-theme="light">' +
        '<div class="th-prev"><i class="tp-bar"></i><i class="tp-side"></i><i class="tp-block"></i></div><span>浅色</span></div>' +
        '<div class="set-theme-card' + (isDark ? " on" : "") + '" data-set-theme="dark">' +
        '<div class="th-prev dark"><i class="tp-bar"></i><i class="tp-side"></i><i class="tp-block"></i></div><span>深色</span></div>' +
        "</div></div></div>" +
        '<div class="settings-section"><div class="settings-section-title">应用更改</div>' +
        '<div style="display:flex;gap:12px;align-items:center;flex-wrap:wrap">' +
        '<button class="btn btn-primary" id="s-save">保存设置</button>' +
        '<span class="settings-hint" style="margin:0">监听端口修改后需重启面板生效,其余即时生效</span></div></div>';

      body.querySelector("#s-entrance-rand").onclick = function() {
        var cs = "abcdefghjkmnpqrstuvwxyz23456789";
        var arr = new Uint8Array(10); crypto.getRandomValues(arr);
        var str = ""; for (var i = 0; i < 10; i++) str += cs[arr[i] % cs.length];
        body.querySelector("#s-entrance").value = str;
      };
      body.querySelectorAll("[data-set-theme]").forEach(function(b) {
        b.onclick = function() {
          document.documentElement.setAttribute("data-theme", b.getAttribute("data-set-theme"));
          localStorage.setItem("kp_theme", b.getAttribute("data-set-theme"));
          body.querySelectorAll(".set-theme-card").forEach(function(x) { x.classList.remove("on"); });
          b.classList.add("on");
        };
      });
      body.querySelector("#s-save").onclick = async function() {
        try {
          var r = await api("/settings", { method: "POST", body: {
            panel_name: body.querySelector("#s-name").value.trim(),
            port: parseInt(body.querySelector("#s-port").value) || 0,
            username: body.querySelector("#s-user").value.trim(),
            entrance: body.querySelector("#s-entrance").value.trim(),
            web_root: body.querySelector("#s-webroot").value.trim()
          }});
          toast(r.message || "保存成功");
        } catch (e) { toast(e.message, "error"); }
      };
    }

    function renderSecurity() {
      var totpOn = s.totp_enabled;
      var sslState = { enabled: !!s.ssl, hasCert: !!s.ssl_has_cert };
      if (!s.ssl_has_cert) {
        sslState.enabled = false;
      }
      window.__psSSL = sslState;
      body.innerHTML =
        '<div class="settings-section"><div class="settings-section-title">安全自检</div>' +
        '<div style="display:flex;gap:12px;align-items:center;flex-wrap:wrap">' +
        '<button class="btn btn-primary btn-sm" id="sec-checkup">' + I("pulse") + ' 一键安全自检</button>' +
        '<span class="help">检查磁盘 / 内存 / 负载 / 证书 / 应用 / 安全配置 / 计划任务,生成体检报告</span></div></div>' +
        '<div class="settings-section">' +
        '<div class="settings-section-title">两步验证 (2FA)</div>' +
        '<div class="settings-row"><label>状态</label><span class="tag ' + (totpOn ? 'tag-success">已启用' : 'tag-info">未启用') + '</span></div>' +
        '<div id="totp-setup-box" style="display:' + (totpOn ? 'none' : 'block') + '">' +
        '<button class="btn btn-primary btn-sm" id="totp-gen">生成密钥</button>' +
        '<div id="totp-secret-box" style="display:none;margin-top:12px">' +
        '<div class="settings-row"><label>密钥(base32)</label><input class="input mono" id="totp-secret" readonly style="font-family:monospace"></div>' +
        '<div class="settings-row"><label>动态码确认</label><input class="input" id="totp-code" placeholder="6 位动态码" maxlength="6" style="width:160px"></div>' +
        '<button class="btn btn-primary btn-sm" id="totp-enable">确认启用</button></div></div>' +
        '<div id="totp-on-box" style="display:' + (totpOn ? 'block' : 'none') + '">' +
        '<button class="btn btn-danger-plain btn-sm" id="totp-disable">关闭两步验证</button>' +
        '<div class="settings-hint">关闭需要验证登录密码</div></div>' +
        '<div class="settings-hint" style="margin-top:10px">启用后登录需要 密码 + 验证器动态码(Google Authenticator 等兼容)</div>' +
        '</div>' +
        '<div class="settings-section"><div class="settings-section-title">面板 HTTPS(面板 SSL)</div>' +
        '<div id="ps-ssl-status" class="help" style="margin:0 0 10px">读取证书信息 ...</div>' +
        '<div style="margin:-4px 0 10px"><button class="btn btn-primary btn-sm" id="ps-ssl-le">' + I("bolt") + ' 申请 Let\'s Encrypt 证书(自动部署与续期)</button></div>' +
        '<div class="form-item"><label style="display:flex;gap:10px;align-items:center;flex-wrap:wrap">' +
        '<input type="checkbox" id="ps-ssl-on" ' + (sslState.enabled ? "checked" : "") + '> 启用面板 HTTPS 访问</label>' +
        (!sslState.enabled && !sslState.hasCert ? '<span class="help" style="margin:0 0 0 10px">生成/上传证书后勾选此项启用;未勾选时保存仅保存证书</span>' : "") + '</div>' +
        '<div class="form-item"><label>上传证书(PEM)</label>' +
        '<textarea class="textarea mono" id="ps-cert" rows="3" placeholder="证书内容(BEGIN CERTIFICATE ...),留空沿用已存证书"></textarea>' +
        '<textarea class="textarea mono" id="ps-key" rows="3" placeholder="私钥内容(BEGIN PRIVATE KEY ...)" style="margin-top:6px"></textarea></div>' +
        '<div class="settings-row" style="margin-top:10px"><label>从服务器文件导入(与粘贴内容二选一)</label></div>' +
        '<div class="settings-row" style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
        '<span class="help" style="margin:0;width:64px">证书文件</span>' +
        '<input class="input mono" id="ps-cert-path" placeholder="如 /etc/ssl/private/fullchain.pem" style="flex:1;min-width:200px">' +
        '<button class="btn btn-plain btn-sm" id="ps-cert-browse">浏览</button></div>' +
        '<div class="settings-row" style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
        '<span class="help" style="margin:0;width:64px">私钥文件</span>' +
        '<input class="input mono" id="ps-key-path" placeholder="如 /etc/ssl/private/privkey.pem" style="flex:1;min-width:200px">' +
        '<button class="btn btn-plain btn-sm" id="ps-key-browse">浏览</button></div>' +
        '<div class="settings-row"><label>从已有站点证书导入</label><select class="select" id="ps-site-cert" style="max-width:100%"><option value="">选择站点证书…</option></select>' +
        '<div class="help">列出「网站」页已申请/上传的证书,选择后自动填入上方文件路径;导入为复制语义,之后源文件变动不影响面板</div></div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">' +
        '<button class="btn btn-primary btn-sm" id="ps-ssl-save">保存并重启面板</button>' +
        '<button class="btn btn-plain btn-sm" id="ps-selfsign">一键生成自签证书</button></div>' +
        '<div class="settings-hint">自签证书浏览器会提示不受信任,点击「继续访问」即可;保存后面板自动重启,请改用 https:// 协议访问;证书加载失败时面板会自动回退 HTTP,不会失联</div></div>' +
        '<div class="settings-section">' +
        '<div class="settings-section-title">修改密码</div>' +
        '<div class="settings-row"><label>原密码</label><input class="input" id="s-old-pass" type="password"></div>' +
        '<div class="settings-row"><label>新密码</label><input class="input" id="s-new-pass" type="password"><span class="settings-hint">至少 6 位</span></div>' +
        '<button class="btn btn-primary btn-sm" id="s-pass">修改密码</button></div>';

      body.querySelector("#totp-gen").onclick = function() {
        fetch("/api/v1/auth/totp/setup", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" }, body: "{}" })
          .then(function(r) { return r.json() }).then(function(d) {
            body.querySelector("#totp-secret").value = d.data.secret;
            body.querySelector("#totp-secret-box").style.display = "block";
          });
      };
      body.querySelector("#totp-enable").onclick = function() {
        fetch("/api/v1/auth/totp/enable", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" }, body: JSON.stringify({ code: body.querySelector("#totp-code").value.trim() }) })
          .then(function(r) { return r.json() }).then(function(d) {
            if (d.code === 0) { toast("两步验证已启用"); self.render(el); }
            else toast(d.message || "动态码错误", "error");
          });
      };
      body.querySelector("#totp-disable").onclick = function() {
        confirmDlg("确定关闭两步验证吗?").then(function(ok) {
          if (!ok) return;
          fetch("/api/v1/auth/totp/disable", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" }, body: "{}" })
            .then(function(r) { return r.json() }).then(function(d) {
              if (d.code === 0) { toast("已关闭"); self.render(el); }
              else toast(d.message || "关闭失败", "error");
            });
        });
      };
      body.querySelector("#s-pass").onclick = function() {
        fetch("/api/v1/settings/password", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" },
          body: JSON.stringify({ old_password: body.querySelector("#s-old-pass").value, new_password: body.querySelector("#s-new-pass").value })
        }).then(function(r) { return r.json() }).then(function(d) {
          if (d.code === 0) toast("密码修改成功");
          else toast(d.message || "修改失败", "error");
        });
      };
      // 面板 HTTPS
      var st = window.__psSSL || {};
      function reopenPanelSSL(enabled, domain) {
        const target = new URL(location.href);
        const currentDefaultPort = target.protocol === "https:" ? 443 : 80;
        const port = target.port || (Number(s.port) === currentDefaultPort ? String(s.port) : "");
        target.protocol = enabled ? "https:" : "http:";
        target.port = port;
        if (domain && domain !== target.hostname) {
          target.hostname = domain;
          target.pathname = s.entrance && s.entrance !== "-" ? "/" + s.entrance : "/";
        }
        setTimeout(function() {
          if (target.href === location.href) location.reload();
          else location.assign(target.href);
        }, 2500);
      }
      // 已启用且有证书时锁死复选框(防止误触关闭把自己锁在外面),改用显式关闭按钮;
      // 已启用但证书缺失(异常态)时不禁用——允许取消勾选并保存以清除启用状态
      var sslCheckbox = body.querySelector("#ps-ssl-on");
      var sslSave = qs("#ps-ssl-save", body);
      function updateSSLSaveLabel() {
        sslSave.textContent = sslCheckbox.checked || st.enabled ? "保存并重启面板" : "保存证书";
      }
      sslCheckbox.onchange = updateSSLSaveLabel;
      updateSSLSaveLabel();
      if (st.enabled && st.hasCert && sslCheckbox) {
        sslCheckbox.disabled = true;
        var closeSslBtn = document.createElement("button");
        closeSslBtn.className = "btn btn-danger-plain btn-sm";
        closeSslBtn.textContent = "关闭 HTTPS";
        closeSslBtn.onclick = async function() {
          if (!(await confirmDlg("确定关闭面板 HTTPS 吗?面板重启后将回退 <b>HTTP</b>,请改用 <b>http://服务器IP:端口</b> 访问面板", { danger: true }))) return;
          try {
            await api("/panel/ssl", { method: "POST", body: { enabled: false, cert: "", key: "" } });
            toast("已关闭,面板正在重启,稍后请用 http:// 访问...", "info", 6000);
            reopenPanelSSL(false);
          } catch (e) { toast(e.message, "error", 8000); }
        };
        sslCheckbox.parentNode.appendChild(closeSslBtn);
      }
      // 从服务器文件导入:浏览按钮(目录+文件逐级选择)
      var wireBrowse = function(btnId, inputId) {
        var btn = body.querySelector(btnId);
        if (!btn) return;
        btn.onclick = function() {
          serverFilePicker(function(p) { body.querySelector(inputId).value = p; });
        };
      };
      wireBrowse("#ps-cert-path", "#ps-cert-browse");
      wireBrowse("#ps-key-path", "#ps-key-browse");
      // 从已有站点证书导入:下拉选择后自动填入文件路径
      (async function() {
        var sel = body.querySelector("#ps-site-cert");
        if (!sel) return;
        try {
          var list = (await api("/panel/ssl/site-certs")) || [];
          if (list.length) {
            sel.innerHTML = '<option value="">选择站点证书…</option>' + list.map(function(c) {
              return '<option value="' + esc(c.id) + '" data-cert="' + esc(c.cert_path) + '" data-key="' + esc(c.key_path) + '">' +
                esc(c.domains || c.id) + "(剩 " + (c.expire || "-") + ")</option>";
            }).join("");
          }
        } catch (e) { /* 下拉不可用不影响手填 */ }
        sel.onchange = function() {
          var o = sel.options[sel.selectedIndex];
          if (o && o.value) {
            body.querySelector("#ps-cert-path").value = o.getAttribute("data-cert") || "";
            body.querySelector("#ps-key-path").value = o.getAttribute("data-key") || "";
          }
        };
      })();
      // 当前证书状态卡:类别/域名/有效期(自签、上传、LE 申请的都显示)
      (async function() {
        var box = body.querySelector("#ps-ssl-status");
        if (!box) return;
        try {
          var d = await api("/panel/ssl");
          if (!d.has_cert) {
            box.innerHTML = "尚未配置证书:可上传 PEM 或一键生成自签;也可以先在「网站」页为站点申请 Let's Encrypt 证书(下载后在此上传启用)";
            return;
          }
          var due = d.days < 0 ? '<span class="tag tag-danger">已过期</span>'
            : d.days <= 15 ? '<span class="tag tag-warning">剩 ' + d.days + " 天</span>"
            : '<span class="tag tag-success">剩 ' + d.days + " 天</span>";
          var doms = (d.domains || []).slice(0, 3).map(esc).join(" / ");
          box.innerHTML = '面板证书 <span class="tag tag-info">' + esc(d.category || "证书") + "</span> " +
            '<span class="mono">' + doms + "</span> · 到期 " + esc(d.expire || "-") + " " + due +
            (d.enabled ? ' · <b>HTTPS 已启用</b>' : ' · <span class="help" style="margin:0">已保存。勾选「启用面板 HTTPS 访问」后保存即可启用。</span>');
        } catch (e) {
          box.textContent = "证书信息读取失败: " + e.message;
        }
      })();
      qs("#ps-ssl-le", body).onclick = async function() {
        window.__dnsMeta = window.__dnsMeta || {};
        let acc = {};
        try { acc = await api("/ssl/acme/config").then(function(x) { return x.data || x; }) || {}; } catch (e) {}
        window.__acmeProvider = acc.provider || "letsencrypt";
        const m = modal({
          title: "面板申请 Let's Encrypt 证书", width: 520,
          body: '<div class="form-item"><label>面板访问域名</label>' +
            '<input class="input mono" id="ple-domain" placeholder="如 panel.example.com(需解析到本服务器)"></div>' +
            '<div class="form-item"><label>申请邮箱</label>' +
            '<input class="input" id="ple-email" value="' + esc(acc.email || "") + '" placeholder="用于到期提醒,如 me@example.com"></div>' +
            '<div class="form-item"><label>验证方式</label>' +
            '<div class="help" style="margin:0">DNS API 自动验证(自动添加 TXT 记录;无需网关/建站/开放 80 端口)。需在下方配置 DNS 服务商 API 凭据,保存后网站通配符证书也可使用</div></div>' +
            '<div id="ple-dnsapi"><div class="help">DNS 服务商凭据加载中 ...</div></div>',
          footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">申请并部署 HTTPS</button>',
        });
        qs('[data-act="no"]', m.el).onclick = m.close;
        // 加载 DNS 服务商与凭据(复用站点弹窗的同一套存储)
        api("/ssl/dnsapi").then(function(d) {
          const prov = qs("#acme-dnsapi-provider", m.el);
          if (!prov) return;
          (d.providers || []).forEach(function(p2) { window.__dnsMeta[p2.key] = p2; });
          prov.innerHTML = (d.providers || []).map(function(p2) {
            return '<option value="' + esc(p2.key) + '">' + esc(p2.name) + "</option>";
          }).join("");
          if (d.provider) prov.value = d.provider;
          const sync = function() {
            const def = window.__dnsMeta[prov.value];
            const box = qs("#acme-dnsapi-fields", m.el);
            if (!def) { box.innerHTML = ""; return; }
            box.innerHTML = def.fields.map(function(f) {
              const v = d.provider === prov.value && d.creds && d.creds[f.key] ? esc(d.creds[f.key]) : "";
              return '<div class="form-item"><label>' + esc(f.name) + (f.required ? ' <span style="color:var(--danger)">*</span>' : "") + '</label>' +
                '<input class="input mono" data-cred="' + esc(f.key) + '" value="' + v + '"' + (f.secret ? ' type="password"' : "") + ' style="max-width:320px"></div>';
            }).join("");
          };
          prov.onchange = sync;
          sync();
        }).catch(function(e) {
          const box = qs("#ple-dnsapi", m.el);
          if (box) box.innerHTML = '<div class="help">加载失败: ' + esc(e.message) + "</div>";
        });
        qs('[data-act="yes"]', m.el).onclick = async function() {
          const domain = qs("#ple-domain", m.el).value.trim().toLowerCase();
          const email = qs("#ple-email", m.el).value.trim();
          const dp = qs("#acme-dnsapi-provider", m.el).value;
          const creds = {};
          qsa("#acme-dnsapi-fields [data-cred]", m.el).forEach(function(inp) { creds[inp.getAttribute("data-cred")] = inp.value.trim(); });
          if (!domain || domain.indexOf(".") < 0) { toast("请填写面板访问域名", "error"); return; }
          if (!dp) { toast("请选择 DNS 服务商", "error"); return; }
          try { await api("/ssl/acme/config", { method: "POST", body: { email: email || acc.email || "", provider: window.__acmeProvider || "letsencrypt" } }); }
          catch (e) { toast(e.message, "error", 6000); return; }
          try { await api("/ssl/dnsapi", { method: "POST", body: { provider: dp, creds: creds } }); }
          catch (e) { toast(e.message, "error", 6000); return; }
          try {
            const r = await api("/panel/ssl/le", { method: "POST", body: { domain: domain } });
            m.close();
            taskModal(r.task_id, function(status) {
              if (status === "success") {
                toast("证书已签发并部署,正在以 HTTPS 重启...", "success", 6000);
                reopenPanelSSL(true, domain);
              }
            });
          } catch (e) { toast(e.message, "error", 8000); }
        };
      };
      qs("#ps-selfsign", body).onclick = async function() {
        this.disabled = true; this.textContent = "生成中...";
        try {
          await api("/panel/ssl/selfsign", { method: "POST", body: {} });
          // 同步前端状态:证书已存在,保存守卫与复选框都要更新
          sslState.hasCert = true;
          window.__psSSL.hasCert = true;
          var cb = body.querySelector("#ps-ssl-on");
          if (cb && !sslState.enabled) cb.checked = true;
          updateSSLSaveLabel();
          this.textContent = "重新生成自签证书";
          this.disabled = false;
          var box = body.querySelector("#ps-ssl-status");
          if (box) box.innerHTML = "自签证书已生成(KunPanel / 本机 IP,10 年):点击「立即启用 HTTPS 并重启」一键启用,或勾选「启用面板 HTTPS 访问」后保存";
          // 一键启用:复用已生成的证书文件(后端留空即沿用),重启后面板自动跳转 https
          var enableBtn = body.querySelector("#ps-ssl-enable-now");
          if (!enableBtn) {
            var eb = document.createElement("button");
            eb.className = "btn btn-primary btn-sm";
            eb.id = "ps-ssl-enable-now";
            eb.textContent = "立即启用 HTTPS 并重启";
            eb.onclick = async function() {
              if (!(await confirmDlg("面板将以 <b>HTTPS</b> 模式重启,重启后浏览器会自动跳转到 <b>https://</b> 访问面板<br><span style='font-size:12px;color:var(--text-3)'>自签证书浏览器会提示不受信任;若证书异常,面板会自动回退 HTTP,不会失联</span>"))) return;
              try {
                await api("/panel/ssl", { method: "POST", body: { enabled: true, cert: "", key: "" } });
                toast("保存成功,面板正在重启,即将跳转 https ...", "info", 5000);
                reopenPanelSSL(true);
              } catch (e) { toast(e.message, "error", 8000); }
            };
            this.parentNode.appendChild(eb);
          }
          toast("自签证书已生成");
        } catch (e) { toast(e.message, "error", 6000); this.disabled = false; }
      };
      sslSave.onclick = async function() {
        const on = sslCheckbox ? sslCheckbox.checked : qs("#ps-ssl-on", body).checked;
        const cert = qs("#ps-cert", body).value.trim();
        const key = qs("#ps-key", body).value.trim();
        const certPath = qs("#ps-cert-path", body).value.trim();
        const keyPath = qs("#ps-key-path", body).value.trim();
        if ((certPath !== "") !== (keyPath !== "")) { toast("证书文件与私钥文件需同时填写", "error"); return; }
        if (on && !st.hasCert && !cert && certPath === "") { toast("请先上传证书或生成自签证书", "error"); return; }
        // 跳转协议必须跟随开关方向:关 HTTPS 后仍跳 https 会把自己失联
        if (on) {
          if (!(await confirmDlg("面板将以 <b>HTTPS</b> 模式重启,重启后请使用 <b>https://</b> 访问面板<br><span style='font-size:12px;color:var(--text-3)'>自签证书浏览器会提示不受信任;若证书异常,面板会自动回退 HTTP,不会失联</span>", { danger: false }))) return;
        } else if (st.enabled) {
          if (!(await confirmDlg("确定关闭面板 HTTPS 吗?面板重启后将回退 <b>HTTP</b>,请改用 <b>http://</b> 访问面板", { danger: true }))) return;
        }
        sslSave.disabled = true;
        try {
          const result = await api("/panel/ssl", { method: "POST", body: { enabled: on, cert: cert, key: key, cert_path: certPath, key_path: keyPath } });
          if (result.need_restart) {
            toast("设置已保存，面板正在重启", "info", 5000);
            reopenPanelSSL(result.enabled);
          } else {
            toast("证书已保存");
            self.render(el);
          }
        } catch (e) {
          toast(e.message, "error", 8000);
          sslSave.disabled = false;
        }
      };
      qs("#sec-checkup", body).onclick = function() { self.checkupDialog(); };
    }

    function renderAlert() {
      body.innerHTML =
        '<div class="settings-section">' +
        '<div class="settings-section-title">监控告警</div>' +
        '<div class="settings-row"><label style="display:flex;gap:6px;align-items:center"><input type="checkbox" id="al-enable" ' + (alertCfg.enabled ? "checked" : "") + '> 启用监控告警</label></div>' +
        '<div class="settings-row"><label>Webhook 地址</label><input class="input" id="al-webhook" value="' + esc(alertCfg.webhook || "") + '" placeholder="https://your-webhook/path"></div>' +
        '<div class="settings-row"><label>推送格式</label><select class="select" id="al-channel" style="max-width:240px">' +
        '<option value="generic"' + (alertCfg.channel !== "dingtalk" && alertCfg.channel !== "feishu" ? " selected" : "") + '>通用 JSON</option>' +
        '<option value="dingtalk"' + (alertCfg.channel === "dingtalk" ? " selected" : "") + '>钉钉机器人</option>' +
        '<option value="feishu"' + (alertCfg.channel === "feishu" ? " selected" : "") + '>飞书机器人</option></select>' +
        '<span class="settings-hint">钉钉/飞书群机器人地址粘贴到上方即可,面板会自动适配推送格式</span></div>' +
        '<div class="settings-grid"><div><label>CPU 阈值(%)</label><input class="input" id="al-cpu" type="number" value="' + alertCfg.cpu_thres + '"></div>' +
        '<div><label>内存阈值(%)</label><input class="input" id="al-mem" type="number" value="' + alertCfg.mem_thres + '"></div></div>' +
        '<div class="settings-row"><label>持续时间(秒)</label><input class="input" id="al-duration" type="number" value="' + alertCfg.duration + '"></div>' +
        '<div style="display:flex;gap:8px"><button class="btn btn-primary btn-sm" id="al-save">保存</button><button class="btn btn-plain btn-sm" id="al-test">发送测试</button></div>' +
        '<div class="settings-hint">CPU / 内存超过阈值并持续一段时间时,向 Webhook 推送 JSON 通知(恢复时也会推送)</div></div>' +
        '<div class="settings-section"><div class="settings-section-title">邮件告警(SMTP)</div>' +
        '<div class="settings-grid"><div><label>SMTP 服务器</label><input class="input" id="al-smtp-host" value="' + esc(alertCfg.smtp_host || "") + '" placeholder="如 smtp.qq.com(留空关闭邮件渠道)"></div>' +
        '<div><label>端口</label><select class="select" id="al-smtp-port">' +
        '<option value="465"' + (alertCfg.smtp_port === 465 ? " selected" : "") + '>465 (SSL)</option>' +
        '<option value="587"' + (alertCfg.smtp_port === 587 ? " selected" : "") + '>587 (STARTTLS)</option>' +
        '<option value="25"' + (alertCfg.smtp_port === 25 ? " selected" : "") + '>25 (明文)</option></select></div></div>' +
        '<div class="settings-grid"><div><label>账号</label><input class="input" id="al-smtp-user" value="' + esc(alertCfg.smtp_user || "") + '"></div>' +
        '<div><label>密码/授权码</label><input class="input" id="al-smtp-pass" type="password" value="' + esc(alertCfg.smtp_pass || "") + '"></div></div>' +
        '<div class="settings-grid"><div><label>发件人</label><input class="input" id="al-smtp-from" value="' + esc(alertCfg.mail_from || "") + '"></div>' +
        '<div><label>收件人(逗号分隔)</label><input class="input" id="al-smtp-to" value="' + esc(alertCfg.mail_to || "") + '"></div></div>' +
        '<div style="display:flex;gap:8px"><button class="btn btn-primary btn-sm" id="al-smtp-save">保存邮件配置</button><button class="btn btn-plain btn-sm" id="al-smtp-test">发送测试邮件</button></div>' +
        '<div class="settings-hint">宕机告警、证书到期、CPU/内存告警都会同时发送邮件。QQ/163 邮箱需使用授权码而非登录密码。</div></div>';

      body.querySelector("#al-save").onclick = function() {
        fetch("/api/v1/alert/settings", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" },
          body: JSON.stringify({
            enabled: body.querySelector("#al-enable").checked,
            webhook: body.querySelector("#al-webhook").value.trim(),
            channel: body.querySelector("#al-channel").value,
            cpu_thres: parseInt(body.querySelector("#al-cpu").value) || 90,
            mem_thres: parseInt(body.querySelector("#al-mem").value) || 90,
            duration: parseInt(body.querySelector("#al-duration").value) || 120,
            smtp_host: body.querySelector("#al-smtp-host").value.trim(),
            smtp_port: parseInt(body.querySelector("#al-smtp-port").value) || 465,
            smtp_user: body.querySelector("#al-smtp-user").value.trim(),
            smtp_pass: body.querySelector("#al-smtp-pass").value,
            mail_from: body.querySelector("#al-smtp-from").value.trim(),
            mail_to: body.querySelector("#al-smtp-to").value.trim()
          })
        }).then(function(r) { return r.json() }).then(function(d) {
          if (d.code === 0) toast("告警设置已保存"); else toast(d.message || "保存失败", "error");
        });
      };
      body.querySelector("#al-smtp-save").onclick = function() {
        body.querySelector("#al-save").click();
      };
      body.querySelector("#al-smtp-test").onclick = function() {
        fetch("/api/v1/alert/test", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" },
          body: JSON.stringify({ channel: "mail" })
        }).then(function(r) { return r.json() }).then(function(d) {
          if (d.code === 0) toast("测试邮件已发送,请查收"); else toast(d.message || "发送失败", "error", 5000);
        });
      };
      body.querySelector("#al-test").onclick = function() {
        fetch("/api/v1/alert/test", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" },
          body: JSON.stringify({ webhook: body.querySelector("#al-webhook").value.trim() })
        }).then(function(r) { return r.json() }).then(function(d) {
          if (d.code === 0) toast("测试通知已发送"); else toast(d.message || "发送失败", "error");
        });
      };
    }

    function renderBackup() {
      body.innerHTML =
        '<div class="settings-section">' +
        '<div class="settings-section-title">面板备份 / 恢复</div>' +
        '<div class="settings-hint" style="margin-bottom:12px">备份包含: 面板配置、SSL 证书、网站 Nginx 配置、应用 compose 文件<br>恢复后需重启面板生效</div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<button class="btn btn-primary btn-sm" id="bk-download">' + I("download") + ' 下载备份</button>' +
        '<button class="btn btn-plain btn-sm" id="bk-remote">' + I("upload") + ' 备份并上传到远程</button>' +
        '<button class="btn btn-plain btn-sm" id="bk-restore">上传恢复</button>' +
        '<input type="file" id="bk-file" accept=".tar.gz,.tgz" style="display:none"></div></div>' +
        '<div class="settings-section">' +
        '<div class="settings-section-title">远程备份目标</div>' +
        '<form id="rb-form"><label style="display:flex;align-items:center;gap:8px;margin-bottom:12px">' +
        '<button type="button" class="switch on" id="rb-sftp" role="switch" aria-checked="true" aria-label="使用 SFTP 进行数据传输" style="border:0;padding:0"></button>使用 SFTP 进行数据传输</label>' +
        '<div class="form-item" id="rb-ftp-mode" hidden><label for="rb-ftp">传输方式</label>' +
        '<select class="select" id="rb-ftp"><option value="ftps">显式 FTPS</option><option value="ftp">FTP（明文）</option></select></div>' +
        '<p class="help" id="rb-plain-hint" hidden>FTP 会以明文传输密码和备份文件。</p>' +
        '<div class="settings-grid"><div><label for="rb-host">主机地址</label><input class="input" id="rb-host" placeholder="如 192.168.1.10 或 backup.example.com"></div>' +
        '<div><label for="rb-port">端口</label><input class="input" id="rb-port" type="number" min="1" max="65535" value="22" style="max-width:140px"></div></div>' +
        '<div class="settings-grid"><div><label for="rb-user">用户名</label><input class="input" id="rb-user"></div>' +
        '<div><label for="rb-pass">密码</label><input class="input" id="rb-pass" type="password" autocomplete="new-password"></div></div>' +
        '<div class="form-item" id="rb-ssh-block"><label for="rb-ssh-pin">SSH 主机指纹</label><input class="input mono" id="rb-ssh-pin" placeholder="SHA256:…">' +
        '<div class="help">首次连接可用「测试连接」获取主机指纹，核对后填入。</div></div>' +
        '<div class="form-item" id="rb-tls-block" hidden><label for="rb-tls-pin">FTPS 公钥指纹（可选）</label>' +
        '<input class="input mono" id="rb-tls-pin" placeholder="sha256//…"><div class="help">留空使用系统证书校验。连接使用自签证书的 Pure-FTPd 时，可从远程面板的「连接信息」复制公钥指纹。</div></div>' +
        '<div class="settings-row"><label for="rb-dir">远程目录</label><input class="input" id="rb-dir" placeholder="如 /backups/kunpanel" style="max-width:420px"></div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:6px">' +
        '<button class="btn btn-primary btn-sm" id="rb-save" type="submit" disabled>保存远程配置</button>' +
        '<button class="btn btn-plain btn-sm" id="rb-test" type="button" disabled>测试连接</button></div></form>' +
        '<div class="settings-hint">手动备份和启用远程上传的计划任务共用这个目标。</div></div>' +
        '<div class="settings-section">' +
        '<div class="settings-section-title">系统清理</div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<button class="btn btn-plain btn-sm" data-clean="apt">APT 缓存</button>' +
        '<button class="btn btn-plain btn-sm" data-clean="journal">Journal 日志</button>' +
        '<button class="btn btn-plain btn-sm" data-clean="docker">Docker 悬空镜像</button>' +
        '<button class="btn btn-plain btn-sm" data-clean="tmp">临时文件</button></div>' +
        '<div id="clean-result" class="settings-hint" style="margin-top:8px"></div></div>' +
        '<div class="settings-section" id="log-cleanup">' +
        '<div class="settings-section-title">日志清理工具</div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<button type="button" class="btn btn-primary btn-sm" id="lc-scan">' + I("refresh") + ' 扫描日志</button>' +
        '<button type="button" class="btn btn-danger-plain btn-sm" id="lc-apply" disabled>' + I("trash") + ' 清理所选</button></div>' +
        '<details style="margin-top:12px"><summary>自定义日志目录</summary>' +
        '<div class="settings-grid" style="margin-top:8px"><div><label for="lc-dir">额外扫描目录</label>' +
        '<input class="input mono" id="lc-dir" placeholder="例如 /srv/app/logs"></div>' +
        '<div><label for="lc-keyword">文件名关键词</label><input class="input" id="lc-keyword" placeholder="留空匹配该目录中的日志"></div></div>' +
        '<label style="display:flex;gap:8px;align-items:center"><input type="checkbox" id="lc-recursive">包含子目录</label></details>' +
        '<p class="settings-hint" id="lc-status" role="status">先扫描查看各项占用，再选择要清理的日志。</p>' +
        '<div id="lc-results" hidden><div style="display:flex;justify-content:space-between;gap:12px;flex-wrap:wrap;margin:10px 0">' +
        '<select class="select" id="lc-group" aria-label="日志类型" style="width:auto"></select>' +
        '<span id="lc-selected" class="help" aria-live="polite"></span></div>' +
        '<div class="table-wrap" id="lc-table" style="max-height:360px;overflow:auto"></div></div>' +
        '<div id="lc-report" class="settings-hint" role="status"></div></div>';

      var form = qs("#rb-form", body), sftp = qs("#rb-sftp", form), ftp = qs("#rb-ftp", form);
      var port = qs("#rb-port", form), password = qs("#rb-pass", form);
      var saved = {}, previousProtocol = "sftp";
      function usesSFTP() { return sftp.getAttribute("aria-checked") === "true"; }
      function protocol() { return usesSFTP() ? "sftp" : ftp.value; }
      function defaultPort(mode) { return mode === "sftp" ? 22 : 21; }
      function updatePasswordHint() {
        var c = rbCfg();
        var same = c.protocol === saved.protocol && c.host.toLowerCase() === (saved.host || "").toLowerCase() &&
          c.user === saved.user && c.port === saved.port && c.tls_public_key_pin === (saved.tls_public_key_pin || "") &&
          (!c.host_key_fingerprint || !saved.host_key_fingerprint || c.host_key_fingerprint === saved.host_key_fingerprint);
        password.placeholder = saved.password_set ? (same ? "已保存，留空沿用" : "更换连接目标时请重新输入") : "";
      }
      function updateMode(changePort) {
        var use = protocol();
        if (changePort && (!port.value || Number(port.value) === defaultPort(previousProtocol))) {
          port.value = defaultPort(use);
        }
        previousProtocol = use;
        sftp.classList.toggle("on", use === "sftp");
        qs("#rb-ftp-mode", form).hidden = use === "sftp";
        qs("#rb-ssh-block", form).hidden = use !== "sftp";
        qs("#rb-tls-block", form).hidden = use !== "ftps";
        qs("#rb-plain-hint", form).hidden = use !== "ftp";
        updatePasswordHint();
      }
      function rbCfg() {
        var mode = protocol();
        return {
          protocol: mode, host: qs("#rb-host", form).value.trim(),
          port: Number(port.value) || defaultPort(mode),
          user: qs("#rb-user", form).value.trim(), password: password.value,
          dir: qs("#rb-dir", form).value.trim() || ".",
          host_key_fingerprint: mode === "sftp" ? qs("#rb-ssh-pin", form).value.trim() : "",
          tls_public_key_pin: mode === "ftps" ? qs("#rb-tls-pin", form).value.trim() : ""
        };
      }
      var save = qs("#rb-save", form), test = qs("#rb-test", form);
      api("/remote-backup/settings").then(function(c) {
        if (!form.isConnected) return;
        saved = c;
        sftp.setAttribute("aria-checked", c.protocol !== "ftp" && c.protocol !== "ftps");
        if (!usesSFTP()) ftp.value = c.protocol;
        qs("#rb-host", form).value = c.host || "";
        port.value = c.port || defaultPort(protocol());
        qs("#rb-user", form).value = c.user || "";
        qs("#rb-dir", form).value = c.dir || "";
        qs("#rb-ssh-pin", form).value = c.host_key_fingerprint || "";
        qs("#rb-tls-pin", form).value = c.tls_public_key_pin || "";
        updateMode(false);
      }).catch(function(e) { if (form.isConnected) toast(e.message, "error"); })
        .finally(function() { save.disabled = test.disabled = false; });
      sftp.onclick = function() {
        sftp.setAttribute("aria-checked", !usesSFTP());
        updateMode(true);
      };
      ftp.onchange = function() { updateMode(true); };
      form.oninput = updatePasswordHint;
      form.onsubmit = async function(e) {
        e.preventDefault();
        if (save.disabled) return;
        var c = rbCfg();
        save.disabled = true;
        try {
          saved = await api("/remote-backup/settings", {method:"POST", body:c});
          if (password.value === c.password) password.value = "";
          updatePasswordHint();
          toast("远程备份配置已保存");
        } catch (err) { toast(err.message, "error"); }
        finally { save.disabled = false; }
      };
      test.onclick = async function() {
        if (!form.reportValidity()) return;
        var b = this;
        b.disabled = true; b.textContent = "测试中...";
        try { var msg = await api("/remote-backup/test", { method: "POST", body: rbCfg() }); toast(msg || "连接成功"); }
        catch (e) { toast(e.message, "error", 6000); }
        b.disabled = false; b.textContent = "测试连接";
      };
      qs("#bk-remote", body).onclick = function() {
        api("/panel/backup/remote", { method: "POST", body: {} }).then(function(d) {
          if (d && d.id) taskModal(d.id, function() { toast("远程备份完成"); });
          else toast("任务创建失败", "error");
        }).catch(function(e) { toast(e.message, "error", 6000); });
      };

      body.querySelector("#bk-download").onclick = function() {
        window.open("/api/v1/panel/backup?token=" + encodeURIComponent(localStorage.getItem(TOKEN_KEY)), "_blank");
      };
      body.querySelector("#bk-restore").onclick = function() { body.querySelector("#bk-file").click(); };
      body.querySelector("#bk-file").onchange = function(ev) {
        var f = ev.target.files[0]; if (!f) return;
        confirmDlg("恢复备份将覆盖当前面板配置,确定继续吗?").then(function(ok) {
          if (!ok) { ev.target.value = ""; return; }
          var fd = new FormData(); fd.append("backup", f);
          fetch("/api/v1/panel/restore", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY) }, body: fd })
            .then(function(r) { return r.json() }).then(function(d) {
              if (d.code === 0) toast(d.data.message || "恢复完成", "info", 5000);
              else toast(d.message || "恢复失败", "error");
            });
          ev.target.value = "";
        });
      };
      body.querySelectorAll("[data-clean]").forEach(function(b) {
        b.onclick = function() {
          b.disabled = true;
          b.textContent = b.textContent + "…";
          fetch("/api/v1/system/cleanup", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" },
            body: JSON.stringify({ [b.getAttribute("data-clean")]: true })
          }).then(function(r) { return r.json() }).then(function(d) {
            if (d.code === 0) { body.querySelector("#clean-result").textContent = (d.data.results || []).join(" · "); toast("清理完成"); }
            else toast(d.message || "清理失败", "error");
          }).catch(function(e) { toast(e.message || "请求失败", "error"); })
            .finally(function() { b.disabled = false; b.textContent = b.getAttribute("data-label"); });
        };
        b.setAttribute("data-label", b.textContent);
      });
      bindLogCleanup(qs("#log-cleanup", body));
    }

    function bindLogCleanup(section) {
      var scan = qs("#lc-scan", section), apply = qs("#lc-apply", section);
      var directory = qs("#lc-dir", section), keyword = qs("#lc-keyword", section), recursive = qs("#lc-recursive", section);
      var status = qs("#lc-status", section), table = qs("#lc-table", section), report = qs("#lc-report", section);
      var filter = qs("#lc-group", section), results = qs("#lc-results", section);
      var items = [], selected = new Set(), options, busy = false, stale = true;
      function updateSelection() {
        var bytes = items.reduce(function(sum, item) { return sum + (selected.has(item.id) ? item.bytes : 0); }, 0);
        qs("#lc-selected", section).textContent = "已选 " + selected.size + " 项 · " + fmtBytes(bytes);
        apply.disabled = busy || stale || selected.size === 0;
      }
      function setBusy(value) {
        busy = value;
        scan.disabled = directory.disabled = keyword.disabled = recursive.disabled = value;
        updateSelection();
      }
      function drawTable() {
        var visible = items.filter(function(item) { return !filter.value || item.group === filter.value; });
        table.innerHTML = '<table class="table"><thead><tr><th><input type="checkbox" id="lc-all" aria-label="全选当前类型"></th>' +
          '<th>日志文件</th><th>占用</th><th>处理方式</th></tr></thead><tbody>' + visible.map(function(item) {
            return '<tr><td><input type="checkbox" data-log-id="' + esc(item.id) + '" aria-label="' + esc(item.path) + '"' +
              (selected.has(item.id) ? " checked" : "") + (busy ? " disabled" : "") + '></td><td>' +
              '<div class="mono" style="overflow-wrap:anywhere">' + esc(item.path) + '</div><small class="help">' + esc(item.group) +
              '</small></td><td style="white-space:nowrap">' + fmtBytes(item.bytes) +
              '</td><td style="white-space:nowrap">' + (item.archived ? "删除归档" : "清空内容") + '</td></tr>';
          }).join("") + '</tbody></table>';
        var all = qs("#lc-all", table), checks = qsa("[data-log-id]", table);
        function refreshAll() {
          var count = visible.filter(function(it) { return selected.has(it.id); }).length;
          all.checked = visible.length > 0 && count === visible.length;
          all.indeterminate = count > 0 && count < visible.length;
          all.disabled = busy || visible.length === 0;
          updateSelection();
        }
        all.onchange = function() {
          checks.forEach(function(box) {
            box.checked = all.checked;
            if (all.checked) selected.add(box.dataset.logId);
            else selected.delete(box.dataset.logId);
          });
          refreshAll();
        };
        checks.forEach(function(box) {
          box.onchange = function() {
            if (box.checked) selected.add(box.dataset.logId);
            else selected.delete(box.dataset.logId);
            refreshAll();
          };
        });
        refreshAll();
      }
      async function scanLogs() {
        if (busy) return;
        setBusy(true);
        selected.clear();
        stale = true;
        results.hidden = true;
        status.textContent = "正在扫描日志…";
        options = {directory:directory.value.trim(), keyword:keyword.value.trim(), recursive:recursive.checked};
        try {
          items = await api("/system/log-cleanup/scan", {method:"POST", body:options, timeout:0});
          if (!section.isConnected) return;
          filter.replaceChildren(new Option("所有类型", ""));
          new Set(items.map(function(item) { return item.group; })).forEach(function(group) {
            filter.add(new Option(group, group));
          });
          var bytes = items.reduce(function(sum, item) { return sum + item.bytes; }, 0);
          status.textContent = items.length ? "找到 " + items.length + " 项日志 · " + fmtBytes(bytes) : "没有找到可清理的日志";
          results.hidden = !items.length;
          stale = false;
        } catch (e) {
          status.textContent = e.message;
        } finally {
          setBusy(false);
          if (!stale && section.isConnected) drawTable();
        }
      }
      filter.onchange = drawTable;
      scan.onclick = function() {
        report.textContent = "";
        scanLogs();
      };
      function invalidate() {
        stale = true;
        selected.clear();
        results.hidden = true;
        status.textContent = "扫描设置已变更，请重新扫描。";
        updateSelection();
      }
      directory.oninput = keyword.oninput = recursive.onchange = invalidate;
      apply.onclick = async function() {
        if (busy || stale || !selected.size) return;
        var ids = Array.from(selected);
        setBusy(true);
        drawTable();
        try {
          if (!(await confirmDlg("确定清理选中的 " + ids.length + " 项日志？已清理的内容无法恢复。", {danger:true})) || !section.isConnected) return;
          var result = await api("/system/log-cleanup/apply", {method:"POST", timeout:0, body:Object.assign({ids:ids}, options)});
          report.textContent = "已清理 " + result.cleared + " 项 · " + fmtBytes(result.bytes) +
            (result.skipped ? " · " + result.skipped + " 项已变化或不存在" : "");
          if (result.errors && result.errors.length) {
            var details = document.createElement("details"), title = document.createElement("summary");
            title.textContent = result.errors.length + " 项清理失败";
            details.append(title);
            var errors = document.createElement("pre");
            errors.className = "am-raw";
            errors.textContent = result.errors.join("\n");
            details.append(errors);
            report.append(details);
          }
          setBusy(false);
          await scanLogs();
        } catch (e) {
          report.textContent = e.message;
        } finally {
          setBusy(false);
          if (section.isConnected && !results.hidden) drawTable();
        }
      };
    }

    function renderAbout() {
      body.innerHTML =
        '<div class="settings-section">' +
        '<div class="settings-section-title">面板更新</div>' +
        '<div class="settings-hint" style="margin-bottom:10px">对接 GitHub Releases,自动检查新版本;一键更新会下载安装包并自动重启面板(旧版备份为 .bak)</div>' +
        '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
        '<span class="help" style="margin:0" id="upd-state">当前版本 ' + esc(s.version) + '</span>' +
        '<button class="btn btn-sm btn-plain" id="s-upd-check">' + I("refresh") + ' 检查更新</button>' +
        '<button class="btn btn-sm btn-primary" id="s-upd-apply" style="display:none">' + I("download") + ' 一键更新</button>' +
        '</div>' +
        '<pre class="am-raw" id="upd-notes" style="display:none;max-height:200px;overflow:auto;white-space:pre-wrap;word-break:break-word;margin-top:10px"></pre></div>' +
        '<div class="settings-section">' +
        '<div class="settings-section-title">关于面板</div>' +
        '<div class="desc-grid">' +
        '<div class="desc-item"><span class="k">面板名称</span><span class="v">' + esc(s.panel_name) + '</span></div>' +
        '<div class="desc-item"><span class="k">当前版本</span><span class="v">' + esc(s.version) + '</span></div>' +
        '<div class="desc-item"><span class="k">运行环境</span><span class="v">' + esc(s.os) + ' / ' + esc(s.arch) + '</span></div>' +
        '<div class="desc-item"><span class="k">数据目录</span><span class="v">' + esc(s.data_dir) + '</span></div>' +
        '<div class="desc-item"><span class="k">安装时间</span><span class="v">' + esc(s.created_at) + '</span></div>' +
        '<div class="desc-item"><span class="k">后台地址</span><span class="v">http://IP:' + s.port + '/' + (s.entrance && s.entrance !== "-" ? esc(s.entrance) : "(未设置)") + '</span></div>' +
        '</div></div>' +
        '<div class="settings-section">' +
        '<div class="settings-section-title">重启面板</div>' +
        '<div class="settings-hint" style="margin-bottom:8px">重启期间面板将短暂不可访问</div>' +
        '<button class="btn btn-danger-plain btn-sm" id="s-restart">' + I("restart") + ' 重启面板</button></div>';

      var updTarget = "";
      qs("#s-upd-check", body).onclick = async function() {
        var btn = this;
        btn.disabled = true;
        btn.innerHTML = '<span class="spinner" style="width:12px;height:12px;border-width:2px;display:inline-block;vertical-align:middle;margin-right:4px"></span> 检查中…';
        qs("#upd-state", body).textContent = "正在连接 GitHub 检查 ...";
        try {
          var d = await api("/panel/update?force=1");
          if (d.has_update) {
            updTarget = d.latest;
            qs("#upd-state", body).innerHTML = '发现新版本 <b class="mono">' + esc(d.latest) + '</b>(当前 ' + esc(d.current) + ',发布于 ' + esc((d.published_at || "").slice(0, 10)) + ')';
            qs("#s-upd-apply", body).style.display = "";
            var notes = qs("#upd-notes", body);
            notes.style.display = "";
            notes.textContent = (d.name ? d.name + "\n\n" : "") + (d.notes || "(无更新说明)");
          } else {
            qs("#upd-state", body).textContent = "当前已是最新版本 " + d.latest + "(检查于 " + (d.checked_at || "") + ")";
            qs("#s-upd-apply", body).style.display = "none";
            qs("#upd-notes", body).style.display = "none";
          }
        } catch (e) {
          qs("#upd-state", body).textContent = "检查失败: " + e.message;
          toast("检查更新失败: " + e.message, "error");
        }
        var sv = qs("#s-upd-check", body);
        if (sv) { sv.disabled = false; sv.innerHTML = I("refresh") + " 检查更新"; }
        btn.disabled = false;
      };
      qs("#s-upd-apply", body).onclick = async function() {
        if (!updTarget) return;
        if (!(await confirmDlg("确定更新到 " + updTarget + " 吗?更新过程中面板会自动重启,期间短暂不可访问。"))) return;
        try {
          var d = await api("/panel/update/apply", { method: "POST", body: { tag: updTarget } });
          taskModal(d.id, function(status) {
            if (status === "success") {
              toast("更新完成,页面即将刷新 ...", "success", 6000);
              setTimeout(function() { location.reload(); }, 4000);
            }
          });
        } catch (e) { toast(e.message, "error"); }
      };

      body.querySelector("#s-restart").onclick = function() {
        confirmDlg("确定重启面板服务吗?").then(function(ok) {
          if (!ok) return;
          fetch("/api/v1/panel/restart", { method: "POST", headers: { "Authorization": "Bearer " + localStorage.getItem(TOKEN_KEY), "Content-Type": "application/json" }, body: "{}" })
            .then(function(r) { return r.json() }).then(function(d) {
              toast(d.message || "重启中", "info", 5000);
              setTimeout(function() { location.reload(); }, 4000);
            });
        });
      };
    }

    var renderFns = { general: renderGeneral, security: renderSecurity, alert: renderAlert, backup: renderBackup, about: renderAbout };
    if (renderFns[this.tab]) renderFns[this.tab](); else renderFns.general();
  },
  async checkupDialog() {
    var m = modal({
      title: "面板安全自检", width: 660,
      body: '<div style="text-align:center;padding:10px 0 16px">' +
        '<div style="position:relative;display:inline-block"><div id="cu-ring"></div>' +
        '<div style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;font-size:26px;font-weight:700" id="cu-score">--</div></div>' +
        '<div class="help" id="cu-summary">检查中...</div></div>' +
        '<div id="cu-items">' + skeletonTable(5, 3) + "</div>",
      footer: '<button class="btn btn-plain" data-act="rerun">重新检查</button><button class="btn btn-primary" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="rerun"]', m.el).onclick = function() { run(); };
    function ring(pct) {
      const size = 108, sw = 9, r = (size - sw) / 2 - 1, c = 2 * Math.PI * r;
      const color = pct >= 90 ? "#4ade80" : pct >= 70 ? "#e6a23c" : "#f56c6c";
      return '<svg class="ring" width="' + size + '" height="' + size + '" viewBox="0 0 ' + size + " " + size + '">' +
        '<circle cx="' + size/2 + '" cy="' + size/2 + '" r="' + r + '" stroke="#e8eef5" stroke-width="' + sw + '" fill="none"/>' +
        '<circle cx="' + size/2 + '" cy="' + size/2 + '" r="' + r + '" stroke="' + color + '" stroke-width="' + sw + '" fill="none" stroke-linecap="round" ' +
        'stroke-dasharray="' + c + '" stroke-dashoffset="' + (c * (100 - pct) / 100).toFixed(1) + '" transform="rotate(-90 ' + size/2 + ' ' + size/2 + ')"/></svg>';
    }
    async function run() {
      const itemsBox = qs("#cu-items", m.el);
      const scoreBox = qs("#cu-score", m.el);
      const ringBox = qs("#cu-ring", m.el);
      const sumBox = qs("#cu-summary", m.el);
      if (itemsBox) itemsBox.innerHTML = skeletonTable(5, 3);
      if (scoreBox) scoreBox.textContent = "--";
      if (sumBox) sumBox.textContent = "检查中...";
      try {
        const d = await api("/panel/checkup");
        const score = d.score || 0;
        if (scoreBox) scoreBox.textContent = score;
        if (ringBox) ringBox.innerHTML = ring(score);
        if (sumBox) sumBox.textContent = score >= 95 ? "状态极佳" : score >= 80 ? "状态良好,有优化空间" : score >= 60 ? "存在问题,建议尽快处理" : "存在严重问题,请立即处理!";
        const ic = { ok: ["✓", "#4ade80"], warn: ["!", "#e6a23c"], fail: ["✗", "#f56c6c"] };
        if (itemsBox) itemsBox.innerHTML = (d.items || []).map(function(it) {
          const i2 = ic[it.status] || ic.system;
          return '<div class="cu-item"><span class="cu-badge" style="color:' + i2[1] + ';border-color:' + i2[1] + '">' + i2[0] + "</span>" +
            '<div class="cu-item-body"><b>' + esc(it.name) + "</b>" + (it.detail ? '<div class="help" style="margin:2px 0 0">' + esc(it.detail) + "</div>" : "") + "</div></div>";
        }).join("");
      } catch (e) {
        if (itemsBox) itemsBox.innerHTML = emptyState("warn", "检查失败", e.message);
      }
    }
    run();
  },
};

/* ================= 文件管理 ================= */
function fmUploadItem(path, file) {
  const parts = path.split("/");
  if (parts.some(name => !name || name === "." || name === ".." || /[\\\0]/.test(name)) ||
      (file && parts[parts.length - 1] !== file.name)) {
    throw new Error("上传路径无效：" + path);
  }
  // 只有拖入的空目录没有文件，非空目录随第一个文件一起创建。
  if (file) parts.pop();
  return {path, file, parent: parts.join("/"), size: file ? file.size : 0};
}

async function fmReadDrop(data, closed = () => false) {
  // drop 事件结束后就不能再读 DataTransfer，先同步获取所有顶层句柄。
  const items = Array.from(data.items || []).filter(item => item.kind === "file");
  const roots = items.map(item => item.getAsEntry?.() || item.webkitGetAsEntry?.() || item.getAsFile());
  if (!roots.length) return Array.from(data.files, file => fmUploadItem(file.webkitRelativePath || file.name, file));
  const files = [];
  async function visit(entry, prefix) {
    if (closed()) return;
    if (!entry) throw new Error("无法读取拖入的内容，请使用上方按钮选择文件或文件夹");
    const path = prefix + entry.name;
    if (!entry.isDirectory) {
      const file = entry.isFile ? await new Promise((resolve, reject) => entry.file(resolve, reject)) : entry;
      files.push(fmUploadItem(!prefix && file.webkitRelativePath || path, file));
      return;
    }
    const reader = entry.createReader();
    let empty = true;
    while (!closed()) {
      // Chromium 每次可能只返回 100 项，读到空批次才是结束。
      const batch = await new Promise((resolve, reject) => reader.readEntries(resolve, reject));
      if (!batch.length) break;
      empty = false;
      for (const child of batch) {
        if (closed()) return;
        await visit(child, path + "/");
      }
    }
    if (empty) files.push(fmUploadItem(path, null));
  }
  for (const entry of roots) await visit(entry, "");
  return files;
}

function fmIcon(e) {
  if (e.is_dir) return I("folderOpen", "fm-ico fm-dir-ico");
  var n = (e.name || "").toLowerCase();
  if (/\.(zip|tar|gz|tgz|bz2|xz|7z|rar)$/.test(n)) return I("archive", "fm-ico arc");
  if (/\.(png|jpg|jpeg|gif|webp|svg|ico|bmp)$/.test(n)) return I("eye", "fm-ico img");
  return I("file", "fm-ico fil");
}
function fmTimeShort(t) {
  var full = fmTime(t);
  return full.slice(0, 5) === String(new Date().getFullYear()) + "-" ? full.slice(5) : full;
}
function fmTime(t) {
  if (!t) return "-";
  var d = new Date(t);
  if (isNaN(d.getTime())) return esc(t);
  var p = function(x) { return (x < 10 ? "0" : "") + x; };
  return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes());
}
PAGES.files = {
  title: "文件",
  cwd: "",
  sel: {},
  searchMode: "",
  searchQ: "",
  siteProject: null,
  loadVersion: 0,
  projectForPath(path) {
    const project = this.siteProject;
    if (!project) return null;
    const root = project.root.replace(/\/+$/, "");
    return path === root || path.startsWith(root + "/") ? project : null;
  },
  fileMutation(path, action) {
    const project = this.projectForPath(path);
    return (project ? "/websites/" + encodeURIComponent(project.id) : "") + "/files/" + action;
  },
  syncFileLocation(path) {
    this.siteProject = this.projectForPath(path);
    const query = new URLSearchParams({ path });
    if (this.siteProject) query.set("site", this.siteProject.id);
    history.replaceState(null, "", "#/files?" + query);
  },
  openDirectory(el, path) {
    this.cwd = path;
    this.searchMode = "";
    this.searchQ = "";
    this.sel = {};
    this.syncFileLocation(path);
    return this.load(el);
  },
  navigation() {
    return '<button class="btn btn-sm btn-plain" id="fm-home" aria-label="根目录" title="回到根目录">' + I("home") + '</button>' +
      '<input class="fm-path-input mono" id="fm-path-input" aria-label="目录路径" value="' + esc(this.cwd || "/") + '" spellcheck="false" title="编辑路径后按回车跳转">' +
      '<button class="btn btn-sm btn-plain" id="fm-up" aria-label="上级目录" title="上级目录">' + I("chevronLeft") + '</button>' +
      '<button class="btn btn-sm btn-plain" id="fm-refresh" aria-label="刷新" title="刷新">' + I("refresh") + '</button>';
  },
  bindNavigation(el, parent, retry) {
    const go = path => this.openDirectory(el, path);
    qs("#fm-home", el).onclick = () => go("/");
    qs("#fm-path-input", el).onkeydown = function(event) {
      if (event.key === "Enter") go(this.value.trim() || "/");
    };
    qs("#fm-up", el).onclick = () => {
      const path = this.cwd || "/";
      const windows = /^[a-z]:[\\/]/i.test(path);
      const fallback = windows ? path.replace(/[\\/]+$/, "").replace(/[\\/][^\\/]*$/, "") : path.replace(/\/+$/, "").replace(/\/[^/]*$/, "");
      const target = parent || (windows && /^[a-z]:$/i.test(fallback) ? fallback + "\\" : fallback) || "/";
      go(target);
    };
    qs("#fm-refresh", el).onclick = retry;
  },
  directoryError(el, root, title, error, retry) {
    root.innerHTML = '<div class="fm-toolbar">' + this.navigation() + '</div>' + emptyState("warn", title, error.message) +
      '<div style="text-align:center;padding-bottom:16px"><button class="btn btn-sm btn-plain" id="fm-retry">' + I("refresh") + ' 重试</button></div>';
    this.bindNavigation(el, null, retry);
    qs("#fm-retry", root).onclick = retry;
  },
  async render(el) {
    const version = ++this.loadVersion;
    const route = location.hash;
    const params = new URLSearchParams(route.split("?")[1]);
    const path = params.get("path"), id = params.get("site");
    this.siteProject = null;
    if (path || id) { this.cwd = path || ""; this.searchMode = ""; this.searchQ = ""; this.sel = {}; }
    el.innerHTML = '<div class="card fm-card"><div id="fm-root">' + skeletonTable(9, 5) + "</div>" +
      '<div class="fm-dropzone" id="fm-dropzone"><div class="fm-dropzone-inner">' + I("upload") +
      '<div>松开鼠标，将文件或文件夹加入上传列表</div></div></div></div>';
    const root = qs("#fm-root", el);
    if (id) {
      try {
        const context = await api("/websites/" + encodeURIComponent(id) + "/project");
        if (version !== this.loadVersion || !root.isConnected || location.hash !== route) return;
        this.siteProject = { id, ...context };
        if (!path || !this.projectForPath(path)) this.cwd = context.root;
      } catch (e) {
        if (version === this.loadVersion && root.isConnected && location.hash === route) {
          this.directoryError(el, root, "读取站点文件权限失败", e, () => this.render(el));
        }
        return;
      }
    }
    await this.load(el);
  },
  async load(el) {
    var root = qs("#fm-root", el);
    if (!root) return;
    const version = ++this.loadVersion;
    var data;
    try {
      if (this.searchMode === "name") {
        var rs = await api("/files/search?path=" + encodeURIComponent(this.cwd) + "&q=" + encodeURIComponent(this.searchQ));
        data = { results: rs || [], grep: false };
      } else if (this.searchMode === "code") {
        var rg = await api("/files/grep?path=" + encodeURIComponent(this.cwd) + "&q=" + encodeURIComponent(this.searchQ));
        data = { results: rg || [], grep: true };
      } else {
        data = await api("/files?path=" + encodeURIComponent(this.cwd));
      }
    } catch (e) {
      if (version === this.loadVersion && root.isConnected) {
        this.directoryError(el, root, "加载失败", e, () => this.load(el));
      }
      return;
    }
    if (version !== this.loadVersion || !root.isConnected) return;
    if (data && data.path) this.cwd = data.path;
    if (!this.searchMode) this.siteProject = data.project || null;
    const project = this.projectForPath(this.cwd);

    /* ----- 工具栏 ----- */
    var inSearch = this.searchMode !== "";
    var html = (project ? '<p class="help" style="margin-bottom:10px">' + esc(project.alias) + ' · 新建、上传和解压使用 <code>' + esc(project.user) + '</code></p>' : '') + '<div class="fm-toolbar">' +
      this.navigation() +
      '<span class="fm-sep"></span>' +
      (inSearch
        ? '<button class="btn btn-sm btn-plain" id="fm-exit-search">' + I("close") + " 退出搜索</button>"
        : '<button class="btn btn-sm btn-plain" id="fm-newfile">' + I("file") + " 新建文件</button>" +
          '<button class="btn btn-sm btn-plain" id="fm-newdir">' + I("folder") + " 新建目录</button>" +
          '<button class="btn btn-sm btn-plain" id="fm-upload" title="也可将文件或文件夹拖入下方列表">' + I("upload") + " 上传</button>" +
          '<button class="btn btn-sm btn-plain" id="fm-dir-permissions">' + I("key") + " 当前目录权限</button>" +
          '<a class="btn btn-sm btn-plain" href="#/terminal?path=' + encodeURIComponent(this.cwd) + '" target="_blank" rel="noopener" title="在当前目录打开服务器终端">' + I("terminal") + " 终端</a>" +
          '<button class="btn btn-sm btn-plain" id="fm-remote">' + I("download") + " 远程下载</button>" +
          '<button class="btn btn-sm btn-plain" id="fm-trash">' + I("trash") + " 回收站</button>") +
      '<span class="fm-sep"></span>' +
      '<div class="fm-quick">' +
      [['网站目录', '/opt/kunpanel/data/websites/roots'], ['数据库备份', '/opt/kunpanel/data/backups/db'], ['站点日志', '/opt/kunpanel/data/websites/logs'], ['面板备份', '/opt/kunpanel/data/backups/panel']].map(function(q2) {
        return '<span class="fm-quick-item" data-q="' + esc(q2[1]) + '">' + q2[0] + "</span>";
      }).join("") + "</div>" +
      '<span class="fm-sep"></span>' +
      '<div class="fm-search">' + I("search") +
      '<input id="fm-search-input" placeholder="搜索当前目录…" value="' + esc(inSearch ? this.searchQ : "") + '">' +
      '<div class="fm-search-mode"><button data-m="name" class="' + (this.searchMode !== "code" ? "on" : "") + '">文件名</button>' +
      '<button data-m="code" class="' + (this.searchMode === "code" ? "on" : "") + '" title="搜索文件内容">内容</button></div>' +
      "</div></div>";

    /* ----- 列表 ----- */
    if (inSearch) {
      var rows = data.results || [];
      if (!rows.length) {
        html += emptyState("search", "未找到匹配结果", this.searchMode === "code" ? "内容搜索基于 grep,最多返回 200 条" : "换个关键词试试");
      } else if (data.grep) {
        html += '<div class="table-wrap"><table class="table"><thead><tr><th style="width:34%">文件</th><th style="width:56px">行号</th><th>内容</th><th style="width:70px">操作</th></tr></thead><tbody>';
        rows.forEach(function(r, i) {
          html += '<tr><td class="mono fm-ellipsis" title="' + esc(r.file) + '">' + esc(r.file) + '</td><td class="mono">' + esc(r.line) +
            '</td><td class="mono fm-ellipsis" title="' + esc(r.text) + '">' + esc(r.text) +
            '</td><td><button class="btn btn-xs btn-plain" data-fm-edit="' + esc(r.file) + '">编辑</button></td></tr>';
        });
        html += "</tbody></table></div>";
      } else {
        html += '<div class="table-wrap"><table class="table"><thead><tr><th>文件</th><th style="width:110px">大小</th><th style="width:150px">修改时间</th><th style="width:150px">操作</th></tr></thead><tbody>';
        rows.forEach(function(r) {
          html += '<tr><td>' + fmIcon(r) + ' <a href="javascript:void(0)" class="fm-name" data-fm-open="' + esc(r.path) + '" data-dir="0">' + esc(r.name) + "</a></td>" +
            "<td>" + fmtBytes(r.size) + "</td><td>" + esc(r.mod_time || "-") + "</td>" +
            '<td><button class="btn btn-xs btn-plain" data-fm-edit="' + esc(r.path) + '">编辑</button>' +
            '<button class="btn btn-xs btn-plain" data-fm-loc="' + esc(r.path) + '">定位</button></td></tr>';
        });
        html += "</tbody></table></div>";
      }
    } else {
      var entries = data.entries || [];
      var selCount = Object.keys(this.sel).length;
      if (selCount) {
        html += '<div class="fm-selbar page-fade"><span>已选 <b>' + selCount + "</b> 项</span>" +
          '<div class="fm-selbar-ops">' +
          '<button class="btn btn-xs btn-plain" data-fmb="compress">' + I("archive") + " 压缩</button>" +
          '<button class="btn btn-xs btn-plain" data-fmb="copy">' + I("copy") + " 复制</button>" +
          '<button class="btn btn-xs btn-plain" data-fmb="move">' + I("shuffle") + " 移动</button>" +
          '<button class="btn btn-xs btn-plain" data-fmb="chmod">' + I("key") + " 权限</button>" +
          '<button class="btn btn-xs btn-danger-plain" data-fmb="delete">' + I("trash") + " 删除</button>" +
          '<button class="btn btn-xs btn-plain" data-fmb="cancel">取消选择</button></div></div>';
      }
      var cols = '<tr><th style="width:36px"><input type="checkbox" id="fm-selall"></th><th>名称</th><th style="width:100px">大小</th><th style="width:170px">权限 / 所有者</th><th style="width:150px">修改时间</th><th style="width:280px">操作</th></tr>';
      html += '<div class="table-wrap"><table class="table fm-table"><thead>' + cols + "</thead><tbody>";
      if (data.parent && data.parent !== this.cwd) {
        html += '<tr class="fm-parent"><td></td><td colspan="5">' + I("chevronLeft", "fm-ico") +
          ' <a href="javascript:void(0)" class="fm-name" data-fm-open="' + esc(data.parent) + '" data-dir="1">.. (上级目录)</a></td></tr>';
      }
      if (!entries.length) {
        html += '<tr><td colspan="6" style="text-align:center;padding:28px;color:var(--text-3)">空目录</td></tr>';
      }
      var self2 = this;
      entries.forEach(function(e) {
        var isSel = !!self2.sel[e.path];
        var isOpen = '<button class="btn btn-xs btn-plain" data-fm-open="' + esc(e.path) + '" data-dir="' + (e.is_dir ? 1 : 0) + '">' + (e.is_dir ? "打开" : "编辑") + "</button>";
        var more = '<button class="btn btn-xs btn-plain" data-fm-more="' + esc(e.path) + '" data-name="' + esc(e.name) + '" data-dir="' + (e.is_dir ? 1 : 0) + '">更多</button>';
        var ops;
        if (e.is_dir) {
          ops = isOpen + '<button class="btn btn-xs btn-plain" data-fm-zipdir="' + esc(e.path) + '">压缩</button>' + more;
        } else {
          var n = e.name.toLowerCase();
          var isArc = /\.(zip|tar|gz|tgz|bz2|xz)$/.test(n);
          ops = isOpen +
            (isArc ? '<button class="btn btn-xs btn-plain" data-fm-extract="' + esc(e.path) + '">解压</button>' : "") +
            '<button class="btn btn-xs btn-plain" data-fm-dl="' + esc(e.path) + '">下载</button>' + more;
        }
        html += '<tr' + (isSel ? ' class="fm-selected"' : "") + "><td><input type=\"checkbox\" class=\"fm-check\" data-path=\"" + esc(e.path) + "\"" + (isSel ? " checked" : "") + "></td>" +
          "<td>" + fmIcon(e) + ' <a href="javascript:void(0)" class="fm-name" data-fm-open="' + esc(e.path) + '" data-dir="' + (e.is_dir ? 1 : 0) + '" data-name="' + esc(e.name) + '">' + esc(e.name) + "</a>" +
          (e.symlink ? ' <span class="fm-symlink" title="' + esc(e.symlink) + '">→ ' + esc(e.symlink) + "</span>" : "") + "</td>" +
          '<td class="fm-size">' + (e.is_dir ? "—" : fmtBytes(e.size)) + "</td>" +
          '<td class="mono fm-perm"><button type="button" class="btn btn-xs btn-plain mono" data-fm-permissions="' + esc(e.path) + '" title="' +
          esc(e.group ? "用户组 " + e.group : "查看或设置权限") + '">' + esc(e.permissions || e.mode || "—") +
          (e.owner ? ' / ' + esc(e.owner) : '') + '</button></td>' +
          '<td class="fm-size">' + fmTimeShort(e.mod_time) + "</td>" +
          "<td><div class=\"fm-ops\">" + ops + "</div></td></tr>";
      });
      html += "</tbody></table></div>";
    }
    root.innerHTML = html;
    this.bind(el, data);
  },
  bind(el, data) {
    var self = this;
    var inSearch = this.searchMode !== "";
    var refresh = function() { self.load(el); };
    var go = function(path, isDir) {
      if (isDir) {
        self.openDirectory(el, path);
      } else {
        // 图片直接预览,其余走编辑器
        if (/\.(png|jpe?g|gif|webp|svg|ico|bmp)$/i.test(path)) { self.imagePreview(path); return; }
        self.editFile(path, this);
      }
    };
    qsa("[data-fm-open]", el).forEach(function(a) {
      a.onclick = function() { go(a.getAttribute("data-fm-open"), a.getAttribute("data-dir") === "1"); };
    });
    this.bindNavigation(el, data.parent, refresh);
    const directoryPermissions = qs("#fm-dir-permissions", el);
    if (directoryPermissions) directoryPermissions.onclick = () => self.permissionsDialog([self.cwd], el);
    qsa("[data-fm-permissions]", el).forEach(button => {
      button.onclick = () => self.permissionsDialog([button.dataset.fmPermissions], el);
    });
    qsa(".fm-quick-item", el).forEach(function(q2) {
      q2.onclick = function() {
        go(q2.getAttribute("data-q"), true);
      };
    });
    // 新建
    var nf = qs("#fm-newfile", el);
    if (nf) nf.onclick = async function() {
      var r = await promptDlg("新建文件", [{ key: "name", label: "文件名", required: true, placeholder: "如 index.html" }]);
      if (!r) return;
      var target = self.cwd + "/" + r.name;
      try { await api(self.fileMutation(target, "save"), { method: "POST", body: { path: target, content: "" } }); toast("文件已创建"); refresh(); }
      catch (e) { toast(e.message, "error"); }
    };
    var nd = qs("#fm-newdir", el);
    if (nd) nd.onclick = async function() {
      var r = await promptDlg("新建目录", [{ key: "name", label: "目录名", required: true }]);
      if (!r) return;
      var target = self.cwd + "/" + r.name;
      try { await api(self.fileMutation(target, "mkdir"), { method: "POST", body: { path: target } }); toast("目录已创建"); refresh(); }
      catch (e) { toast(e.message, "error"); }
    };
    var upBtn = qs("#fm-upload", el);
    if (upBtn) upBtn.onclick = function() { self.uploadFiles(el); };
    var rm = qs("#fm-remote", el);
    if (rm) rm.onclick = function() {
      var mm = modal({
        title: "远程下载", width: 560,
        body: '<div class="form-item required"><label>文件 URL</label><input class="input mono" id="rd-url" placeholder="https://example.com/file.zip"></div>' +
          '<div class="form-item"><label>保存文件名(留空自动取 URL 末段)</label><input class="input" id="rd-name" placeholder="可选"></div>' +
          '<div class="help">下载到当前目录:' + esc(self.cwd) + ',最大 2GB</div>',
        footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">开始下载</button>',
      });
      qs('[data-act="no"]', mm.el).onclick = mm.close;
      qs('[data-act="yes"]', mm.el).onclick = async function() {
        var u = qs("#rd-url", mm.el).value.trim();
        if (!u) { toast("请输入 URL", "error"); return; }
        try {
          var d = await api("/files/remote-download", { method: "POST", body: { url: u, dir: self.cwd, name: qs("#rd-name", mm.el).value.trim() } });
          mm.close();
          taskModal(d.id, function() { self.load(el); });
        } catch (e) { toast(e.message, "error", 6000); }
      };
    };
    var card = qs(".fm-card", el), dz = qs("#fm-dropzone", el);
    if (card && dz && !card.dataset.dropBound) {
      card.dataset.dropBound = "1"; // bind 每次 load 都会执行,防止拖拽监听重复叠加导致重复上传
      var dragDepth = 0;
      card.addEventListener("dragenter", function(e) {
        e.preventDefault();
        if (self.searchMode) return;
        dragDepth++;
        dz.classList.add("show");
      });
      card.addEventListener("dragover", function(e) { e.preventDefault(); });
      card.addEventListener("dragleave", function() {
        dragDepth--;
        if (dragDepth <= 0) { dragDepth = 0; dz.classList.remove("show"); }
      });
      card.addEventListener("drop", function(e) {
        e.preventDefault();
        dragDepth = 0;
        dz.classList.remove("show");
        if (self.searchMode) { toast("请先退出搜索,再上传到目录", "error"); return; }
        if (e.dataTransfer && e.dataTransfer.files.length) self.uploadFiles(el, e.dataTransfer);
      });
    }
    // 回收站
    var trashBtn = qs("#fm-trash", el);
    if (trashBtn) trashBtn.onclick = function() { self.trashDialog(el); };
    // 搜索
    var searchInput = qs("#fm-search-input", el);
    var doSearch = function(mode) {
      var qv = (searchInput.value || "").trim();
      if (!qv) { toast("请输入搜索关键词", "error"); return; }
      self.searchMode = mode; self.searchQ = qv; self.sel = {};
      refresh();
    };
    qsa(".fm-search-mode button", el).forEach(function(mb) {
      mb.onclick = function() {
        qsa(".fm-search-mode button", el).forEach(function(x) { x.classList.toggle("on", x === mb); });
        self.searchMode = mb.getAttribute("data-m");
        if ((searchInput.value || "").trim()) doSearch(self.searchMode);
      };
    });
    if (searchInput) searchInput.onkeydown = function(e) { if (e.key === "Enter") doSearch(self.searchMode || "name"); };
    var es = qs("#fm-exit-search", el);
    if (es) es.onclick = function() { self.searchMode = ""; self.searchQ = ""; refresh(); };
    // 搜索结果操作
    qsa("[data-fm-edit]", el).forEach(function(b) {
      b.onclick = function() { self.editFile(b.getAttribute("data-fm-edit"), b); };
    });
    qsa("[data-fm-loc]", el).forEach(function(b) {
      b.onclick = function() {
        var p = b.getAttribute("data-fm-loc");
        self.cwd = p.substring(0, p.lastIndexOf("/")) || "/";
        self.searchMode = ""; self.searchQ = "";
        self.syncFileLocation(self.cwd);
        refresh();
      };
    });
    if (!inSearch) {
      // 全选
      var selAll = qs("#fm-selall", el);
      if (selAll) selAll.onchange = function() {
        self.sel = {};
        if (selAll.checked) {
          (data.entries || []).forEach(function(e) { self.sel[e.path] = true; });
        }
        refresh();
      };
      qsa(".fm-check", el).forEach(function(c) {
        c.onchange = function() {
          if (c.checked) self.sel[c.getAttribute("data-path")] = true;
          else delete self.sel[c.getAttribute("data-path")];
          refresh();
        };
      });
      // 批量
      qsa("[data-fmb]", el).forEach(function(b) {
        b.onclick = function() { self.batchOp(b.getAttribute("data-fmb"), el); };
      });
      // ---- 单文件/目录操作(行内按钮 + 更多菜单共用) ----
      var doRename = async function(p, name) {
        var r = await promptDlg("重命名", [{ key: "name", label: "新名称", required: true, value: name }]);
        if (!r || r.name === name) return;
        try { await api("/files/rename", { method: "POST", body: { old_path: p, new_path: self.cwd + "/" + r.name } }); toast("已重命名"); refresh(); }
        catch (e) { toast(e.message, "error"); }
      };
      var doDel = async function(p, name) {
        if (!(await confirmDlg("删除 <b>" + esc(name) + "</b>?<br><span style='font-size:12px;color:var(--text-3)'>将移入回收站,可随时恢复</span>", { danger: true }))) return;
        try {
          var r = await api("/files/delete", { method: "POST", body: { path: p } });
          toast(r.mode === "permanent" ? "已删除" : "已移入回收站");
          refresh();
        }
        catch (e) { toast(e.message, "error"); }
      };
      var doDl = function(p) {
        var token = encodeURIComponent(localStorage.getItem(TOKEN_KEY) || "");
        location.href = "/api/v1/files/download?path=" + encodeURIComponent(p) + "&token=" + token;
      };
      var doExtract = async function(p) {
        toast("解压中...", "info");
        try {
          var r = await api(self.fileMutation(p, "extract"), { method: "POST", timeout: 0, body: { src: p } });
          toast("已解压到 " + (r.dest || "目标目录"));
          refresh();
        } catch (e) { toast(e.message, "error"); }
      };
      var doZip = async function(p) {
        var def = (p.split("/").filter(Boolean).pop() || "archive") + ".zip";
        var r = await promptDlg("压缩", [{ key: "name", label: "压缩包名", required: true, value: def }]);
        if (!r) return;
        toast("压缩中...", "info");
        try { await api("/files/compress", { method: "POST", body: { dst: self.cwd + "/" + r.name, sources: [p] } }); toast("压缩完成"); refresh(); }
        catch (e) { toast(e.message, "error"); }
      };
      // 更多菜单(固定定位,避免被表格滚动裁剪)
      var closeMoreMenu = function() {
        var m = qs("#fm-more-menu");
        if (m) m.remove();
        document.removeEventListener("click", onDocClickMore);
      };
      var onDocClickMore = function(ev) {
        var m = qs("#fm-more-menu");
        if (m && !m.contains(ev.target)) closeMoreMenu();
      };
      var openMoreMenu = function(btn) {
        closeMoreMenu();
        var p = btn.getAttribute("data-fm-more"), name = btn.getAttribute("data-name"), isDir = btn.getAttribute("data-dir") === "1";
        var menu = document.createElement("div");
        menu.id = "fm-more-menu";
        menu.className = "fm-more-menu";
        menu.innerHTML =
          '<button data-act="rename">' + I("edit") + " 重命名</button>" +
          '<button data-act="chmod">' + I("key") + " 权限</button>" +
          '<button data-act="zip">' + I("archive") + " 压缩" + (isDir ? "" : " (单文件)") + "</button>" +
          "<hr>" +
          '<button data-act="del" class="danger">' + I("trash") + " 删除</button>";
        document.body.appendChild(menu);
        var rc = btn.getBoundingClientRect();
        var mw = menu.offsetWidth, mh = menu.offsetHeight;
        var left = Math.min(rc.left, window.innerWidth - mw - 8);
        var top = rc.bottom + 6;
        if (top + mh > window.innerHeight - 8) top = Math.max(8, rc.top - mh - 6);
        menu.style.left = left + "px";
        menu.style.top = top + "px";
        menu.classList.add("show");
        menu.querySelector('[data-act="rename"]').onclick = function() { closeMoreMenu(); doRename(p, name); };
        menu.querySelector('[data-act="chmod"]').onclick = function() { closeMoreMenu(); self.permissionsDialog([p], el); };
        menu.querySelector('[data-act="zip"]').onclick = function() { closeMoreMenu(); doZip(p); };
        menu.querySelector('[data-act="del"]').onclick = function() { closeMoreMenu(); doDel(p, name); };
        setTimeout(function() { document.addEventListener("click", onDocClickMore); }, 0);
      };
      qsa("[data-fm-more]", el).forEach(function(b) {
        b.onclick = function(ev) { ev.stopPropagation(); openMoreMenu(b); };
      });
      // 行内按钮
      qsa("[data-fm-dl]", el).forEach(function(b) {
        b.onclick = function() { doDl(b.getAttribute("data-fm-dl")); };
      });
      qsa("[data-fm-extract]", el).forEach(function(b) {
        b.onclick = function() { doExtract(b.getAttribute("data-fm-extract")); };
      });
      qsa("[data-fm-zipdir]", el).forEach(function(b) {
        b.onclick = function() { doZip(b.getAttribute("data-fm-zipdir")); };
      });
    }
  },
  /* 选择文件与拖拽共用上传队列。 */
  uploadFiles(el, initialDrop) {
    if (this.uploadDialogOpen) { toast("请先完成当前上传", "info"); return; }
    const dir = this.cwd;
    const uploadEndpoint = this.fileMutation(dir, "upload");
    const mkdirEndpoint = this.fileMutation(dir, "mkdir");
    const queue = new Map();
    let reading = false, started = false, closed = false;
    const m = modal({
      title: "上传文件", width: 820,
      body: '<div class="fm-upload-target">上传到 <span class="mono">' + esc(dir) + '</span></div>' +
        '<div class="fm-upload-picker"><div class="fm-toolbar">' +
        '<input type="file" multiple hidden data-upload-files><input type="file" multiple webkitdirectory hidden data-upload-folder>' +
        '<button type="button" class="btn btn-sm btn-plain" data-pick-files>' + I("file") + ' 添加文件</button>' +
        '<button type="button" class="btn btn-sm btn-plain" data-pick-folder>' + I("folderOpen") + ' 添加文件夹</button>' +
        '<button type="button" class="btn btn-sm btn-plain" data-upload-clear disabled>清空列表</button></div>' +
        '<button type="button" class="fm-upload-drop">' + I("upload") +
        '<span>将需要上传的文件或文件夹拖到此处</span></button>' +
        '<div class="help fm-upload-tip">保留文件夹结构，服务器上相同路径的文件会被覆盖。需要保留空目录时，请直接拖入文件夹。</div></div>' +
        '<div class="fm-upload-summary" hidden><div class="fm-upload-stats">' +
        '<div><span>总进度</span><strong data-upload-total></strong></div>' +
        '<div><span>成功 / 总数</span><strong data-upload-count></strong></div>' +
        '<div><span>上传速度</span><strong data-upload-speed></strong></div>' +
        '<div><span>预计剩余</span><strong data-upload-eta></strong></div></div>' +
        '<progress class="fm-upload-bar" aria-label="总传输进度" max="1" value="0"></progress></div>' +
        '<div class="table-wrap fm-upload-list" hidden><table class="table fm-upload-table"><thead><tr>' +
        '<th scope="col">文件名</th><th scope="col">大小</th><th scope="col">上传状态</th><th scope="col">操作</th>' +
        '</tr></thead><tbody></tbody></table></div>',
      footer: '<span class="fm-upload-result" role="status"></span>' +
        '<button type="button" class="btn btn-plain" data-upload-finish>取消</button>' +
        '<button type="button" class="btn btn-primary" data-upload-start disabled>开始上传</button>',
      onClose: () => { closed = true; this.uploadDialogOpen = false; },
    });
    this.uploadDialogOpen = true;
    const picker = qs(".fm-upload-picker", m.el), drop = qs(".fm-upload-drop", m.el);
    const files = qs("[data-upload-files]", picker), folder = qs("[data-upload-folder]", picker);
    const pickFiles = qs("[data-pick-files]", picker), pickFolder = qs("[data-pick-folder]", picker);
    const clear = qs("[data-upload-clear]", picker), start = qs("[data-upload-start]", m.el);
    const result = qs(".fm-upload-result", m.el), list = qs(".fm-upload-list", m.el);
    const tbody = qs("tbody", list);
    function update() {
      clear.disabled = start.disabled = reading || !queue.size;
      pickFiles.disabled = pickFolder.disabled = drop.disabled = reading;
      list.hidden = !queue.size;
      drop.classList.toggle("compact", !!queue.size);
      const bytes = Array.from(queue.values()).reduce((sum, entry) => sum + entry.size, 0);
      result.textContent = reading ? "正在读取文件夹…" : queue.size ? "已选 " + queue.size + " 项 · " + fmtBytes(bytes) : "";
    }
    async function add(input, data) {
      if (reading || started || closed) return;
      reading = true;
      update();
      try {
        const entries = data ? await fmReadDrop(data, () => closed) : Array.from(input.files, file =>
          fmUploadItem(input === folder ? file.webkitRelativePath : file.name, file));
        if (closed) return;
        if (!entries.length) { toast("未读取到文件，请尝试直接拖入文件夹", "info"); return; }
        const rows = [];
        for (const entry of entries) {
          if (queue.has(entry.path)) continue;
          queue.set(entry.path, entry);
          rows.push('<tr><td>' + fmIcon(entry.file || {is_dir: true}) + esc(entry.path) + '</td><td>' +
            (entry.file ? fmtBytes(entry.size) : '空目录') +
            '</td><td><span class="fm-upload-state">等待上传</span><div class="help fm-upload-error"></div></td>' +
            '<td><button type="button" class="btn btn-xs btn-plain" data-remove="' + esc(entry.path) + '">移除</button></td></tr>');
        }
        tbody.insertAdjacentHTML("beforeend", rows.join(""));
        if (rows.length < entries.length) toast("已跳过 " + (entries.length - rows.length) + " 个重复路径", "info");
      } catch (err) {
        if (!closed) toast("读取失败：" + err.message, "error");
      } finally {
        if (input) input.value = "";
        reading = false;
        if (!closed) update();
      }
    }
    pickFiles.onclick = drop.onclick = () => files.click();
    pickFolder.onclick = () => {
      if (!("webkitdirectory" in folder)) { toast("当前浏览器不支持选择文件夹，请尝试拖入文件夹", "info"); return; }
      folder.click();
    };
    files.onchange = folder.onchange = e => add(e.target);
    clear.onclick = () => {
      clearBusyBtns();
      queue.clear();
      tbody.replaceChildren();
      update();
    };
    tbody.onclick = e => {
      const button = e.target.closest("[data-remove]");
      if (!button) return;
      queue.delete(button.dataset.remove);
      button.closest("tr").remove();
      update();
    };
    const body = qs(".modal-body", m.el);
    body.ondragover = e => {
      e.preventDefault();
      if (!started && !reading && e.dataTransfer.types.includes("Files")) drop.classList.add("dragging");
    };
    body.ondragleave = e => {
      if (!body.contains(e.relatedTarget)) drop.classList.remove("dragging");
    };
    body.ondrop = e => {
      e.preventDefault();
      drop.classList.remove("dragging");
      if (e.dataTransfer.files.length) add(null, e.dataTransfer);
    };
    qs("[data-upload-finish]", m.el).onclick = m.close;
    start.onclick = () => {
      if (reading || started || !queue.size) return;
      started = true;
      tbody.onclick = null;
      picker.hidden = start.hidden = true;
      qs(".fm-upload-summary", m.el).hidden = false;
      this.runUpload(el, m, Array.from(queue.values()), dir, uploadEndpoint, mkdirEndpoint);
    };
    if (initialDrop) add(null, initialDrop);
  },

  async runUpload(el, m, entries, dir, uploadEndpoint, mkdirEndpoint) {
    const totalBytes = entries.reduce((sum, entry) => sum + entry.size, 0);
    const labels = {
      queued: "等待上传", uploading: "正在上传", saving: "服务器正在保存",
      done: "上传成功", failed: "上传失败", canceled: "已取消",
    };
    let active = null, request = null, finished = false, confirming = false;
    let speed = 0, lastBytes = 0, lastSample = performance.now();
    const total = qs("[data-upload-total]", m.el), count = qs("[data-upload-count]", m.el);
    const speedText = qs("[data-upload-speed]", m.el), eta = qs("[data-upload-eta]", m.el);
    const progress = qs(".fm-upload-bar", m.el), result = qs(".fm-upload-result", m.el);
    const finish = qs("[data-upload-finish]", m.el);
    const percent = fraction => Math.floor(fraction * 1000) / 10 + "%";
    function setState(entry, state, error = "") {
      entry.state = state;
      entry.row.dataset.state = state;
      entry.status.textContent = labels[state];
      entry.error.textContent = error;
      entry.cancel.hidden = state !== "queued" && state !== "uploading";
    }
    function renderSummary(sampleSpeed = false) {
      let sent = 0, remaining = 0, successful = 0, failed = 0, canceled = 0, canCancel = false;
      for (const entry of entries) {
        const bytes = entry.size * entry.fraction;
        sent += bytes;
        if (entry.state === "queued" || entry.state === "uploading") {
          remaining += entry.size - bytes;
          canCancel = true;
        }
        if (entry.state === "done") successful++;
        else if (entry.state === "failed") failed++;
        else if (entry.state === "canceled") canceled++;
      }
      if (sampleSpeed) {
        const now = performance.now();
        speed = (sent - lastBytes) * 1000 / (now - lastSample);
        lastBytes = sent;
        lastSample = now;
      }
      const transmitting = active && active.state === "uploading";
      const seconds = transmitting && speed > 0 ? Math.ceil(remaining / speed) : 0;
      const fraction = totalBytes ? sent / totalBytes : successful / entries.length;
      progress.value = fraction;
      total.textContent = percent(fraction);
      count.textContent = successful + " / " + entries.length;
      speedText.textContent = transmitting && speed > 0 ? fmtSpeed(speed) : "—";
      eta.textContent = seconds > 0 ? (seconds >= 60 ? fmtUptime(seconds) + " " : "") + seconds % 60 + " 秒" : "—";
      const summary = [];
      if (successful) summary.push("成功 " + successful + " 个");
      if (failed) summary.push("失败 " + failed + " 个");
      if (canceled) summary.push("取消 " + canceled + " 个");
      const text = summary.join(" · ");
      if (result.textContent !== text) result.textContent = text;
      finish.disabled = !finished && !canCancel;
    }
    function cancelRemaining() {
      entries.forEach(entry => {
        if (entry.state === "queued") setState(entry, "canceled");
      });
      if (active && active.state === "uploading") request.abort();
      renderSummary();
    }
    qsa("tbody tr", m.el).forEach((row, i) => {
      const entry = entries[i];
      entry.row = row;
      entry.status = qs(".fm-upload-state", row);
      entry.error = qs(".fm-upload-error", row);
      entry.cancel = qs("button", row);
      entry.fraction = 0;
      entry.cancel.textContent = "取消";
      entry.cancel.setAttribute("aria-label", "取消上传 " + entry.path);
      entry.cancel.onclick = () => {
        if (entry === active && entry.state === "uploading") request.abort();
        else if (entry.state === "queued") setState(entry, "canceled");
        renderSummary();
      };
      setState(entry, "queued");
    });
    finish.textContent = "取消上传";
    finish.onclick = () => finished ? m.close() : cancelRemaining();
    m.setVeto(() => {
      if (finished) return false;
      if (finish.disabled) toast("正在等待服务器保存文件", "info");
      else if (!confirming) {
        confirming = true;
        confirmDlg("取消剩余的上传？").then(confirmed => {
          confirming = false;
          if (confirmed && !finished) cancelRemaining();
        });
      }
      return true;
    });

    const directories = new Set([dir]);
    renderSummary();
    const timer = setInterval(() => renderSummary(true), 500);
    try {
      for (const entry of entries) {
        if (entry.state === "canceled") continue;
        const target = entry.parent ? dir.replace(/\/+$/, "") + "/" + entry.parent : dir;
        try {
          if (!directories.has(target)) {
            entry.status.textContent = "正在创建目录";
            await api(mkdirEndpoint, {method: "POST", body: {path: target}});
            directories.add(target);
            if (entry.state === "canceled") continue;
          }
          if (entry.file) {
            const form = new FormData();
            form.append("path", target);
            form.append("file", entry.file, entry.file.name);
            active = entry;
            setState(entry, "uploading");
            request = uploadForm(uploadEndpoint, form, fraction => {
              entry.fraction = fraction;
              if (fraction === 1) setState(entry, "saving");
              else entry.status.textContent = labels.uploading + " " + percent(fraction);
            });
            await request.done;
          }
          entry.fraction = 1;
          setState(entry, "done");
        } catch (e) {
          if (e.name === "AbortError" || entry.state === "canceled") setState(entry, "canceled");
          else setState(entry, "failed", e.message);
        }
        active = request = null;
      }
    } finally {
      clearInterval(timer);
      finished = true;
      finish.textContent = "关闭";
      renderSummary();
      if (this.cwd === dir && el.isConnected && qs("#fm-root", el)) this.load(el);
    }
  },
  async batchOp(op, el) {
    var paths = Object.keys(this.sel);
    var self = this;
    var refresh = function() { self.load(el); };
    if (op === "cancel") { this.sel = {}; refresh(); return; }
    if (!paths.length) return;
    if (op === "delete") {
      if (!(await confirmDlg("删除选中的 <b>" + paths.length + "</b> 项?<br><span style='font-size:12px;color:var(--text-3)'>将移入回收站,可随时恢复</span>", { danger: true }))) return;
      for (var i = 0; i < paths.length; i++) {
        try { await api("/files/delete", { method: "POST", body: { path: paths[i] } }); }
        catch (e) { toast(paths[i] + ": " + e.message, "error"); }
      }
      toast("批量删除完成(已移入回收站)");
      this.sel = {}; refresh();
    } else if (op === "compress") {
      var def = "batch_" + Date.now() % 100000 + ".zip";
      var r = await promptDlg("压缩选中项(" + paths.length + " 个)", [{ key: "name", label: "压缩包名", required: true, value: def }]);
      if (!r) return;
      toast("压缩中...", "info");
      try { await api("/files/compress", { method: "POST", body: { dst: this.cwd + "/" + r.name, sources: paths } }); toast("压缩完成"); this.sel = {}; refresh(); }
      catch (e) { toast(e.message, "error"); }
    } else if (op === "copy" || op === "move") {
      var r2 = await promptDlg(op === "copy" ? "复制到" : "移动到", [{ key: "dst", label: "目标目录(绝对路径)", required: true, value: this.cwd }]);
      if (!r2) return;
      for (var j = 0; j < paths.length; j++) {
        try {
          await api("/files/" + op, { method: "POST", body: { src: paths[j], dst: r2.dst + "/" + basename(paths[j]) } });
        } catch (e) { toast(paths[j] + ": " + e.message, "error"); }
      }
      toast(op === "copy" ? "批量复制完成" : "批量移动完成");
      this.sel = {}; refresh();
    } else if (op === "chmod") {
      this.permissionsDialog(paths, el);
    }
  },
  async permissionsDialog(paths, el) {
    const single = paths.length === 1;
    const m = modal({
      title: single ? "权限与所有者 · " + (basename(paths[0]) || paths[0]) : "批量设置权限与所有者",
      width: 640,
      body: '<div id="fm-access-content" aria-live="polite">正在读取文件属性…</div>',
      footer: '<button class="btn btn-plain" data-act="close">关闭</button><button class="btn btn-primary" data-act="apply" disabled>应用</button>',
    });
    const content = qs("#fm-access-content", m.el), apply = qs('[data-act="apply"]', m.el);
    qs('[data-act="close"]', m.el).onclick = m.close;
    let options;
    try {
      options = await api("/files/permissions" + (single ? "?path=" + encodeURIComponent(paths[0]) : ""));
    } catch (e) {
      if (content.isConnected) content.innerHTML = emptyState("warn", "读取文件属性失败", e.message);
      return;
    }
    if (!content.isConnected) return;
    const current = options.current || {};
    const title = single ? '<p class="mono" style="overflow-wrap:anywhere">' + esc(paths[0]) + '</p>' +
      '<p class="help">当前权限 ' + esc(current.permissions || "—") + (options.ownership_supported ?
        ' · 所有者 ' + esc(current.owner || "—") + ' · 用户组 ' + esc(current.group || "—") : '') + '</p>' : '<p>已选择 ' + paths.length + ' 项</p>';
    if (options.is_link) {
      content.innerHTML = title + '<p class="help">如需修改链接目标，请在文件管理器中选择目标文件。</p>';
      return;
    }
    const project = this.projectForPath(paths[0]);
    const siteAccount = options.ownership_supported && project?.user && paths.every(path => this.projectForPath(path)?.id === project.id) ? project : null;
    const choices = (names, currentName, siteName) => '<option value="">保持当前</option>' +
      Array.from(new Set([...(names || []), currentName, siteName].filter(Boolean))).map(name => '<option value="' + esc(name) + '">' + esc(name) + '</option>').join("");
    const bits = [["所有者", 6], ["用户组", 3], ["其他用户", 0]].map(([label, shift]) =>
      '<tr><th scope="row">' + label + '</th>' + [["读取", 4], ["写入", 2], ["执行", 1]].map(([kind, bit]) =>
        '<td><input type="checkbox" data-perm-bit="' + (bit << shift) + '" aria-label="' + label + kind + '"></td>').join("") + '</tr>').join("");
    content.innerHTML = title + '<div class="table-wrap"><table class="table"><thead><tr><th scope="col">权限</th><th scope="col">读取</th><th scope="col">写入</th><th scope="col">执行</th></tr></thead><tbody>' + bits + '</tbody></table></div>' +
      '<div class="form-item"><label for="fm-access-mode">权限</label><input class="input mono" id="fm-access-mode" maxlength="128" placeholder="' +
      (options.ownership_supported ? '留空保留，可填 755 或 g+w' : '如 755') + '"></div>' +
      (options.ownership_supported ? '<div class="form-row2"><div class="form-item"><label for="fm-access-owner">所有者</label><select class="select" id="fm-access-owner">' + choices(options.users, current.owner, siteAccount?.user) + '</select></div>' +
        '<div class="form-item"><label for="fm-access-group">用户组</label><select class="select" id="fm-access-group">' + choices(options.groups, current.group, siteAccount?.group) + '</select></div></div>' : '') +
      (siteAccount ? '<button type="button" class="btn btn-xs btn-plain" id="fm-access-site-user">使用网站运行账号</button>' : '') +
      (options.ownership_supported && (!single || options.is_dir) ? '<label class="radio-line" style="margin-top:10px"><input type="checkbox" id="fm-access-recursive"> 应用到子目录和文件</label>' : '') +
      '<div id="fm-access-result" class="help" aria-live="polite" style="margin-top:10px"></div>';
    const mode = qs("#fm-access-mode", content), checks = qsa("[data-perm-bit]", content);
    const owner = qs("#fm-access-owner", content), group = qs("#fm-access-group", content);
    if (siteAccount) qs("#fm-access-site-user", content).onclick = () => {
      owner.value = siteAccount.user;
      if (siteAccount.group) group.value = siteAccount.group;
    };
    const recursive = qs("#fm-access-recursive", content), result = qs("#fm-access-result", content);
    const modePattern = /^[0-7]{1,4}$/;
    const syncChecks = () => {
      const value = mode.value.trim();
      const symbolic = value && !modePattern.test(value);
      const mask = parseInt(value || current.permissions || "0", 8) || 0;
      for (const checkbox of checks) {
        checkbox.disabled = !!symbolic;
        checkbox.checked = !symbolic && !!(mask & Number(checkbox.dataset.permBit));
      }
    };
    mode.oninput = syncChecks;
    for (const checkbox of checks) checkbox.onchange = () => {
      const original = parseInt(mode.value || current.permissions || "0", 8) || 0;
      let mask = original & 0o7000;
      for (const input of checks) if (input.checked) mask |= Number(input.dataset.permBit);
      mode.value = mask.toString(8).padStart(3, "0");
    };
    syncChecks();
    apply.disabled = false;
    apply.onclick = async () => {
      const body = { paths, mode: mode.value.trim(), owner: owner?.value || "", group: group?.value || "", recursive: !!recursive?.checked };
      if (!body.mode && !body.owner && !body.group) { toast("请选择要修改的权限、所有者或用户组", "info"); return; }
      apply.disabled = true;
      try {
        if (body.recursive && !(await confirmDlg("将设置应用到所选目录及其中的文件。递归处理会跳过链接和下级挂载点。", { danger: true }))) return;
        result.textContent = "正在应用设置…";
        const data = await api("/files/permissions", { method: "POST", body, timeout: 0 });
        if (el.isConnected) this.load(el);
        const summary = "已修改 " + data.updated + " 项" + (data.skipped ? "，跳过 " + data.skipped + " 项" : "") + (data.failed ? "，失败 " + data.failed + " 项" : "");
        if (data.skipped || data.failed) {
          result.textContent = [summary, ...(data.problems || [])].join("\n");
          result.style.whiteSpace = "pre-wrap";
        } else {
          m.close();
          toast(data.updated ? summary : "所选项目已符合设置");
        }
      } catch (e) { result.textContent = e.message; }
      finally { apply.disabled = false; }
    };
    mode.onkeydown = event => { if (event.key === "Enter") apply.click(); };
  },
  /* 图片预览(lightbox) */
  async imagePreview(path) {
    var m = modal({
      title: "图片预览 · " + basename(path), width: 720,
      body: '<div style="text-align:center;background:repeating-conic-gradient(#f0f2f5 0 25%,#fff 0 50%) 0 0/16px 16px;border-radius:10px;padding:10px">' +
        '<div id="fp-preview-box"><div class="boot-loading" style="height:80px"><div class="spinner"></div></div></div></div>' +
        '<div class="help mono" style="margin-top:8px">' + esc(path) + "</div>",
      footer: '<button class="btn btn-plain" data-act="dl">' + I("download") + ' 下载</button><button class="btn btn-primary" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    qs('[data-act="dl"]', m.el).onclick = function() {
      var token = encodeURIComponent(localStorage.getItem(TOKEN_KEY) || "");
      location.href = "/api/v1/files/download?path=" + encodeURIComponent(path) + "&token=" + token;
    };
    try {
      const d = await api("/files/image-preview?path=" + encodeURIComponent(path));
      const box = qs("#fp-preview-box", m.el);
      if (box) box.innerHTML = '<img src="' + d.data + '" style="max-width:100%;max-height:64vh;border-radius:6px">';
    } catch (e) {
      const box = qs("#fp-preview-box", m.el);
      if (box) box.innerHTML = '<div class="help" style="padding:30px">加载失败: ' + esc(e.message) + "</div>";
    }
  },
  async editFile(path, btn) {
    var self = this;
    const saveEndpoint = this.fileMutation(path, "save");
    const restoreEndpoint = this.fileMutation(path, "history/restore");
    // 防重复点击:大文件拉取+渲染需要数秒,期间重复点击只会叠加弹窗
    if (self._fmEditing) { toast("文件正在打开中,请稍候...", "info"); return; }
    self._fmEditing = true;
    if (btn) {
      btn.disabled = true;
      btn.dataset.orig = btn.innerHTML;
      btn.innerHTML = '<span class="spinner" style="width:11px;height:11px;border-width:2px;margin:0;border-color:rgba(0,0,0,.12);border-top-color:var(--text-3)"></span> 打开中';
    }
    // 先弹加载态弹窗,内容到位后再填充编辑器
    var m = modal({
      title: "编辑: " + basename(path),
      width: 1080,
      body: '<div class="boot-loading" style="height:320px"><div class="spinner" style="width:34px;height:34px;border-width:3px;border-color:rgba(0,0,0,.1);border-top-color:var(--primary)"></div><div style="margin-top:14px;color:var(--text-3);font-size:13px">正在加载文件内容,大文件可能需要几秒...</div></div>',
      footer: '<span class="fm-editor-path mono" style="margin-right:auto;font-size:11px;color:var(--text-3)">' + esc(path) + "</span>" +
        '<button class="btn btn-plain" data-act="no">取 消</button>',
    });
    qs('[data-act="no"]', m.el).onclick = function() { m.close(); };
    var restoreBtn = function() {
      if (btn) { btn.disabled = false; btn.innerHTML = btn.dataset.orig; }
    };
    var content = "";
    try {
      var d = await api("/files/content?path=" + encodeURIComponent(path), { timeout: 0 });
      content = d.content || "";
    } catch (e) {
      m.close();
      self._fmEditing = false;
      restoreBtn();
      toast(e.message, "error", 6000);
      return;
    }
    var useCM = typeof CodeMirror !== "undefined" && content.length < 2 * 1024 * 1024;
    // 内容到位:替换弹窗主体为编辑器(cm-body = flex 布局,编辑器填满剩余高度)
    var mbody = qs(".modal-body", m.el);
    mbody.classList.add("cm-body");
    mbody.innerHTML =
      '<div class="cm-toolbar">' +
      (useCM
        ? '<button class="btn btn-sm btn-plain" id="cme-save">' + I("edit") + " 保存 <span class=help style=margin:0>Ctrl+S</span></button>" +
          '<button class="btn btn-sm btn-plain" id="cme-history">' + I("clock") + " 历史版本</button>" +
          '<button class="btn btn-sm btn-plain" id="cme-find">查找 <span class=help style=margin:0>Ctrl+F</span></button>' +
          '<button class="btn btn-sm btn-plain" id="cme-fullscreen">全屏</button>' +
          '<span class="cm-fontsize"><button class="btn btn-sm btn-plain" id="cme-fs-dec" title="减小字号">A-</button>' +
          '<button class="btn btn-sm btn-plain" id="cme-fs-inc" title="增大字号">A+</button></span>'
        : "") +
      '<span class="help mono" id="cme-status" style="margin:0 0 0 auto"></span></div>' +
      '<div id="cme-host"><textarea class="textarea mono" id="fm-editor" rows="22" spellcheck="false" style="font-size:12.5px;line-height:1.55">' + esc(content) + "</textarea></div>";
    qs(".modal-footer", m.el).innerHTML =
      '<span class="fm-editor-path mono" style="margin-right:auto;font-size:11px;color:var(--text-3)">' + esc(path) + "</span>" +
      '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="save">' + I("edit") + " 保存</button>";
    var getValue = function() {
      return (useCM && window.__cme) ? window.__cme.getValue() : qs("#fm-editor", m.el).value;
    };
    var doSave = async function() {
      var sb = qs('[data-act="save"]', m.el);
      if (sb) { sb.disabled = true; sb.innerHTML = "保存中..."; }
      try {
        await api(saveEndpoint, { method: "POST", body: { path: path, content: getValue() }, timeout: 0 });
        toast("已保存(旧版本已存入历史)");
        if (useCM && window.__cme) window.__cme.markClean();
      } catch (e) { toast(e.message, "error", 6000); }
      if (sb) { sb.disabled = false; sb.innerHTML = I("edit") + " 保存"; }
    };
    if (useCM) {
      var dark = document.documentElement.getAttribute("data-theme") === "dark";
      var cm = CodeMirror(qs("#cme-host", m.el), {
        value: content,
        mode: cmModeOf(path),
        theme: dark ? "material-darker" : "default",
        lineNumbers: true,
        styleActiveLine: true,
        autoCloseBrackets: true,
        matchBrackets: true,
        indentUnit: 4,
        tabSize: 4,
        lineWrapping: false,
        extraKeys: {
          "Ctrl-S": function() { doSave(); },
          "Cmd-S": function() { doSave(); },
          "Ctrl-F": "findPersistent",
          "Cmd-F": "findPersistent",
          "Ctrl-/": "toggleComment",
          "Cmd-/": "toggleComment",
          "F11": function() { m.el.classList.toggle("modal-max"); setTimeout(function() { cm.refresh(); }, 50); },
          "Esc": function() { if (m.el.classList.contains("modal-max")) { m.el.classList.remove("modal-max"); setTimeout(function() { cm.refresh(); }, 50); } },
        },
      });
      window.__cme = cm;
      qs("#fm-editor", m.el).style.display = "none"; // CM 已替代原生 textarea
      // 字号调节(持久化,A- / A+)
      var cmFs = parseInt(localStorage.getItem("kp_cm_fs") || "13", 10);
      var applyFs = function() {
        cmFs = Math.max(11, Math.min(20, cmFs));
        cm.getWrapperElement().style.fontSize = cmFs + "px";
        cm.refresh();
        localStorage.setItem("kp_cm_fs", String(cmFs));
      };
      applyFs();
      var dec = qs("#cme-fs-dec", m.el), inc = qs("#cme-fs-inc", m.el);
      if (dec) dec.onclick = function() { cmFs -= 1; applyFs(); };
      if (inc) inc.onclick = function() { cmFs += 1; applyFs(); };
      // 未保存改动保护:尝试关闭时若编辑器是脏的,弹确认
      m.setVeto(function() {
        if (cm.isClean()) return false;
        confirmDlg("编辑器有<b>未保存的修改</b>,确定放弃并关闭吗?", { danger: true }).then(function(ok) {
          if (ok) { cm.markClean(); m.doClose(); }
        });
        return true;
      });
      var updStatus = function() {
        var c = cm.getCursor();
        var st = qs("#cme-status", m.el);
        if (st) st.textContent = "行 " + (c.line + 1) + ", 列 " + (c.ch + 1) + " · " + cm.getValue().length + " 字符 · " + (cmModeOf(path) === "nginx" ? "nginx" : String(cm.getOption("mode") || ""));
      };
      updStatus();
      cm.on("cursorActivity", updStatus);
      var sv = qs("#cme-save", m.el);
      if (sv) sv.onclick = function() { doSave(); };
      var fs2 = qs("#cme-fullscreen", m.el);
      if (fs2) fs2.onclick = function() {
        // 复用弹窗最大化(保留工具栏);CM 原生 fixed 全屏会被遮罩 backdrop-filter 破坏,弃用
        m.el.classList.toggle("modal-max");
        setTimeout(function() { cm.refresh(); }, 50);
      };
      var fd2 = qs("#cme-find", m.el);
      if (fd2) fd2.onclick = function() { cm.execCommand("findPersistent"); };
      var histBtn = qs("#cme-history", m.el);
      if (histBtn) histBtn.onclick = function() { self.historyDialog(path, cm, restoreEndpoint); };
    }
    var saveBtn = qs('[data-act="save"]', m.el);
    if (saveBtn) saveBtn.onclick = doSave;
    qs('[data-act="no"]', m.el).onclick = function() { m.close(); };
    self._fmEditing = false;
    restoreBtn();
  },
  /* 历史版本列表 / 查看 / 恢复 */
  async historyDialog(path, cm, restoreEndpoint = this.fileMutation(path, "history/restore")) {
    var items = [];
    try { items = (await api("/files/history?path=" + encodeURIComponent(path))) || []; }
    catch (e) { toast(e.message, "error"); return; }
    var m = modal({
      title: "历史版本 · " + basename(path),
      width: 640,
      body: items.length
        ? '<div class="table-wrap"><table class="table"><thead><tr><th>保存时间</th><th style="width:110px">大小</th><th style="width:170px">操作</th></tr></thead><tbody>' +
          items.map(function(it) {
            return '<tr><td>' + esc(it.time) + '</td><td>' + fmtBytes(it.size) + "</td>" +
              '<td><button class="btn btn-xs btn-plain" data-hview="' + esc(it.ts) + '">查看</button>' +
              '<button class="btn btn-xs btn-warning" data-hrestore="' + esc(it.ts) + '">恢复此版本</button></td></tr>';
          }).join("") + "</tbody></table></div>" +
          '<div class="help" style="margin-top:8px">恢复前会自动把当前内容存入历史,不会丢失改动。</div>'
        : emptyState("clock", "暂无历史版本", "每次保存都会自动留存上一版"),
      footer: '<button class="btn btn-plain" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    qsa("[data-hview]", m.el).forEach(function(b) {
      b.onclick = async function() {
        try {
          var d = await api("/files/history/content?path=" + encodeURIComponent(path) + "&ts=" + encodeURIComponent(b.getAttribute("data-hview")));
          window.open("", "_blank").document.write("<pre style=\"white-space:pre-wrap;font-size:12px\">" + d.content.replace(/&/g, "&amp;").replace(/</g, "&lt;") + "</pre>");
        } catch (e) { toast(e.message, "error"); }
      };
    });
    qsa("[data-hrestore]", m.el).forEach(function(b) {
      b.onclick = async function() {
        var ts = b.getAttribute("data-hrestore");
        if (!(await confirmDlg("确定恢复到该版本吗?当前内容会先自动存入历史。"))) return;
        try {
          await api(restoreEndpoint, { method: "POST", body: { path: path, ts: ts } });
          toast("已恢复");
          m.close();
          if (cm) {
            var d = await api("/files/content?path=" + encodeURIComponent(path));
            cm.setValue(d.content || "");
          }
        } catch (e) { toast(e.message, "error"); }
      };
    });
  },
  /* 回收站弹窗 */
  async trashDialog(el) {
    var m = modal({
      title: "回收站", width: 720,
      body: '<div id="trash-body">' + skeletonTable(4, 4) + "</div>",
      footer: '<button class="btn btn-danger-plain btn-sm" data-act="clear">' + I("trash") + ' 清空回收站</button><button class="btn btn-plain" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    var self = this;
    var load = async function() {
      var box = qs("#trash-body", m.el);
      var items = [];
      try { items = (await api("/files/trash")) || []; }
      catch (e) { box.innerHTML = emptyState("warn", "加载失败", e.message); return; }
      if (!items.length) {
        box.innerHTML = emptyState("trash", "回收站是空的", "删除的文件会先移入这里,可随时恢复");
        return;
      }
      box.innerHTML = '<div class="table-wrap"><table class="table trash-table"><thead><tr><th>名称</th><th>原位置</th><th style="width:90px">大小</th><th style="width:150px">删除时间</th><th style="width:130px">操作</th></tr></thead><tbody>' +
        items.map(function(it) {
          return '<tr><td>' + (it.is_dir ? I("folder", "fm-ico") : I("file", "fm-ico")) + " <b>" + esc(it.name) + "</b></td>" +
            '<td class="mono fm-ellipsis" title="' + esc(it.orig_path) + '">' + esc(it.orig_path) + "</td>" +
            "<td>" + (it.is_dir ? "-" : fmtBytes(it.size)) + "</td>" +
            "<td>" + fmTime(it.deleted_at) + "</td>" +
            '<td><button class="btn btn-xs btn-plain" data-trash-restore="' + esc(it.id) + '">恢复</button>' +
            '<button class="btn btn-xs btn-danger-plain" data-trash-del="' + esc(it.id) + '" data-name="' + esc(it.name) + '">彻底删除</button></td></tr>';
        }).join("") + "</tbody></table></div>";
      qsa("[data-trash-restore]", box).forEach(function(b) {
        b.onclick = async function() {
          try {
            await api("/files/trash/restore", { method: "POST", body: { id: b.getAttribute("data-trash-restore") } });
            toast("已恢复到原位置");
            load();
          } catch (e) { toast(e.message, "error"); }
        };
      });
      qsa("[data-trash-del]", box).forEach(function(b) {
        b.onclick = async function() {
          if (!(await confirmDlg("彻底删除 <b>" + esc(b.getAttribute("data-name")) + "</b>?此操作不可恢复!", { danger: true }))) return;
          try {
            await api("/files/trash/delete", { method: "POST", body: { id: b.getAttribute("data-trash-del") } });
            toast("已彻底删除");
            load();
          } catch (e) { toast(e.message, "error"); }
        };
      });
    };
    load();
    qs('[data-act="clear"]', m.el).onclick = async function() {
      if (!(await confirmDlg("确定<b>清空回收站</b>吗?所有文件将被彻底删除,不可恢复!", { danger: true }))) return;
      try {
        await api("/files/trash/clear", { method: "POST", body: {} });
        toast("回收站已清空");
        load();
      } catch (e) { toast(e.message, "error"); }
    };
  },
};

/* ================= 网络工具箱 ================= */
PAGES.nettools = {
  title: "网络工具",
  tab: "ping",
  busy: false,
  async render(el) {
    var self = this;
    var tabs = [["ping", "Ping"], ["trace", "路由追踪"], ["dns", "DNS 解析"], ["portscan", "端口扫描"], ["http", "HTTP 检测"]];
    el.innerHTML = '<div class="card"><div class="card-title">网络工具箱</div>' +
      '<div class="tabs">' + tabs.map(function(t) {
        return '<div class="tab ' + (self.tab === t[0] ? "active" : "") + '" data-tab="' + t[0] + '">' + t[1] + "</div>";
      }).join("") + "</div>" +
      '<div id="nt-body"></div></div>';
    qsa(".tab", el).forEach(function(t) {
      t.onclick = function() { self.tab = t.getAttribute("data-tab"); self.render(el); };
    });
    this.renderTab(qs("#nt-body", el));
  },
  renderTab(box) {
    var self = this;
    var hostPh = { ping: "如 1.1.1.1 或 example.com", trace: "如 example.com", dns: "如 example.com", portscan: "如 127.0.0.1", http: "如 http://example.com" }[this.tab] || "";
    var btnText = { ping: "开始 Ping", trace: "开始追踪", dns: "开始解析", portscan: "开始扫描", http: "发起请求" }[this.tab] || "执行";
    box.innerHTML = '<div class="nt-form">' +
      '<input class="input mono" id="nt-host" placeholder="' + esc(hostPh) + '" style="flex:1;min-width:220px">' +
      '<button class="btn btn-primary" id="nt-run">' + I("bolt") + " " + btnText + "</button></div>" +
      '<div id="nt-result" class="nt-result">' + emptyState("netUp", "输入目标后点击执行", "Ping / 追踪最多 30 秒") + "</div>";
    var input = qs("#nt-host", box);
    input.focus();
    var run = async function() {
      if (self.busy) { toast("正在执行中,请稍候", "info"); return; }
      var target = (input.value || "").trim();
      if (!target) { toast("请输入目标地址", "error"); return; }
      var res = qs("#nt-result", box);
      self.busy = true;
      var btn = qs("#nt-run", box);
      btn.disabled = true;
      res.innerHTML = '<div class="nt-loading">' + skeletonBlock(14, "70%") + skeletonBlock(14, "50%") + skeletonBlock(14, "60%") + "</div>";
      var ep = { ping: "/nettools/ping", trace: "/nettools/trace", dns: "/nettools/dns", portscan: "/nettools/portscan", http: "/nettools/http" }[self.tab];
      try {
        var d = await api(ep, { method: "POST", body: { host: target, url: target }, timeout: self.tab === "trace" ? 60000 : 30000 });
        self.renderResult(res, d);
      } catch (e) {
        res.innerHTML = emptyState("warn", "执行失败", e.message);
      }
      self.busy = false;
      btn.disabled = false;
    };
    qs("#nt-run", box).onclick = run;
    input.onkeydown = function(e) { if (e.key === "Enter") run(); };
  },
  renderResult(res, d) {
    if (this.tab === "ping" || this.tab === "trace") {
      var okTag = d.success === false
        ? '<span class="tag tag-danger">不通</span>'
        : d.success === true ? '<span class="tag tag-success">连通</span>' : "";
      res.innerHTML = '<div class="nt-head"><b class="mono">' + esc(d.target) + "</b>" + okTag + "</div>" +
        '<pre class="log-view mono" style="max-height:420px">' + esc(d.output || "(无输出)") + "</pre>";
    } else if (this.tab === "dns") {
      var recs = d.records || [];
      res.innerHTML = '<div class="nt-head"><b class="mono">' + esc(d.target) + "</b>" +
        '<span class="tag tag-info">' + recs.length + " 条记录</span></div>" +
        (recs.length
          ? '<div class="table-wrap"><table class="table"><thead><tr><th style="width:80px">#</th><th>解析结果</th></tr></thead><tbody>' +
            recs.map(function(r, i) { return '<tr><td>' + (i + 1) + '</td><td class="mono">' + esc(r) + "</td></tr>"; }).join("") +
            "</tbody></table></div>"
          : emptyState("info", "没有解析记录"));
    } else if (this.tab === "portscan") {
      var ports = d.ports || [];
      res.innerHTML = '<div class="nt-head"><b class="mono">' + esc(d.target) + "</b>" +
        '<span class="tag ' + (ports.length ? "tag-warning" : "tag-info") + '">开放 ' + ports.length + " 个端口</span></div>" +
        (ports.length
          ? '<div class="table-wrap"><table class="table"><thead><tr><th style="width:100px">端口</th><th style="width:100px">状态</th><th>服务</th></tr></thead><tbody>' +
            ports.map(function(p) {
              return '<tr><td class="mono"><b>' + p.port + "</b></td>" +
                '<td><span class="tag tag-success">开放</span></td><td>' + esc(p.name || "Unknown") + "</td></tr>";
            }).join("") + "</tbody></table></div>"
          : emptyState("shield", "未发现开放端口", "仅扫描 23 个常用端口"));
    } else if (this.tab === "http") {
      var sc = d.status_code || 0;
      var scCls = sc >= 200 && sc < 400 ? "tag-success" : "tag-danger";
      var hdrs = d.headers || {};
      var hdrRows = Object.keys(hdrs).map(function(k) {
        return '<tr><td class="mono" style="width:180px">' + esc(k) + '</td><td class="mono">' + esc(hdrs[k]) + "</td></tr>";
      }).join("");
      res.innerHTML = '<div class="nt-head"><b class="mono">' + esc(d.url) + "</b>" +
        '<span class="tag ' + scCls + '">HTTP ' + sc + "</span>" +
        '<span class="tag tag-info">' + (d.time_ms || 0) + " ms</span></div>" +
        (d.redirect_url ? '<div class="nt-note">重定向至: <span class="mono">' + esc(d.redirect_url) + "</span></div>" : "") +
        (hdrRows
          ? '<div class="table-wrap"><table class="table"><thead><tr><th>响应头</th><th>值</th></tr></thead><tbody>' + hdrRows + "</tbody></table></div>"
          : "");
    }
  },
};

/* ================= 进程管理 ================= */
PAGES.processes = {
  title: "进程管理",
  sort: "cpu",
  kw: "",
  auto: true,
  async render(el) {
    var self = this;
    el.innerHTML = '<div class="card"><div class="card-title">进程管理' +
      '<div style="display:flex;gap:8px;align-items:center">' +
      '<label class="fm-switch-label"><input type="checkbox" id="pm-auto" checked> 自动刷新</label>' +
      '<button class="btn btn-sm btn-plain" id="pm-refresh">' + I("refresh") + " 刷新</button></div></div>" +
      '<div class="svc-toolbar"><div class="svc-search">' + I("search") +
      '<input id="pm-search" placeholder="搜索进程名 / 命令行..." value="' + esc(this.kw || "") + '"></div>' +
      '<div class="pm-sort">' +
      '<button class="btn btn-sm ' + (this.sort === "cpu" ? "btn-primary" : "btn-plain") + '" data-sort="cpu">按 CPU</button>' +
      '<button class="btn btn-sm ' + (this.sort === "mem" ? "btn-primary" : "btn-plain") + '" data-sort="mem">按内存</button>' +
      '<button class="btn btn-sm ' + (this.sort === "pid" ? "btn-primary" : "btn-plain") + '" data-sort="pid">按 PID</button>' +
      "</div></div>" +
      '<div id="pm-body">' + skeletonTable(12, 6) + "</div></div>";
    qs("#pm-refresh", el).onclick = function() { self.fetch(el); };
    qs("#pm-auto", el).onchange = function() { self.auto = this.checked; };
    qs("#pm-search", el).oninput = debounce(function(e) {
      self.kw = e.target.value.trim().toLowerCase();
      self.draw(qs("#pm-body", el));
    }, 300);
    qsa("[data-sort]", el).forEach(function(b) {
      b.onclick = function() {
        self.sort = b.getAttribute("data-sort");
        qsa("[data-sort]", el).forEach(function(x) { x.className = "btn btn-sm " + (x.getAttribute("data-sort") === self.sort ? "btn-primary" : "btn-plain"); });
        self.fetch(el);
      };
    });
    setPageTimer(function() { if (self.auto && document.visibilityState === "visible") self.fetch(el, true); }, 5000);
    await this.fetch(el);
  },
  async fetch(el, silent) {
    var body = qs("#pm-body", el);
    if (!body) return;
    var self = this;
    var list;
    try { list = await api("/processes?sort=" + this.sort + "&limit=300"); }
    catch (e) {
      if (!silent) body.innerHTML = emptyState("warn", "加载失败", e.message);
      return;
    }
    if (!qs("#pm-body", el)) return; // 页面已切换
    this.all = list || [];
    this.draw(body);
  },
  draw(body) {
    var rows = this.all || [];
    if (rows.length && typeof rows[0] === "object" && !Array.isArray(rows[0])) { /* ok */ }
    if (Array.isArray(rows)) { /* api returns array directly */ }
    else rows = [];
    var kw = this.kw || "";
    if (kw) {
      rows = rows.filter(function(p) {
        return (p.name || "").toLowerCase().indexOf(kw) >= 0 || (p.cmdline || "").toLowerCase().indexOf(kw) >= 0 || String(p.pid).indexOf(kw) >= 0;
      });
    }
    if (!rows.length) {
      body.innerHTML = emptyState("search", kw ? "未找到匹配进程" : "没有进程数据");
      return;
    }
    var html = '<div class="pm-meta"><span class="tag tag-info">共 ' + rows.length + " 个进程</span></div>";
    html += '<div class="table-wrap"><table class="table"><thead><tr>' +
      "<th>PID</th><th>名称</th><th>用户</th><th style=\"width:120px\">CPU</th><th style=\"width:150px\">内存</th><th style=\"width:90px\">线程</th><th style=\"width:160px\">操作</th></tr></thead><tbody>";
    var self2 = this;
    rows.forEach(function(p) {
      var cpuCls = p.cpu_percent >= 50 ? "pm-val hot" : p.cpu_percent >= 15 ? "pm-val warm" : "pm-val";
      html += '<tr><td class="mono">' + p.pid + "</td>" +
        '<td class="pm-name" title="' + esc(p.cmdline || p.name) + '"><b>' + esc(p.name || "-") + "</b></td>" +
        "<td>" + esc(p.user || "-") + "</td>" +
        '<td><div class="pm-bar"><div class="pm-bar-in" style="width:' + Math.min(100, p.cpu_percent || 0) + '%"></div></div><span class="' + cpuCls + '">' + (p.cpu_percent || 0).toFixed(1) + "%</span></td>" +
        '<td><div class="pm-bar"><div class="pm-bar-in mem" style="width:' + Math.min(100, p.mem_percent || 0) + '%"></div></div><span class="pm-val">' + fmtBytes(p.mem_rss || 0) + "</span></td>" +
        "<td>" + (p.threads || 0) + "</td>" +
        '<td><button class="btn btn-xs btn-danger-plain" data-pm-kill="' + p.pid + '" data-name="' + esc(p.name || "") + '">结束</button>' +
        '<button class="btn btn-xs btn-plain" data-pm-kill9="' + p.pid + '" data-name="' + esc(p.name || "") + '">强制</button></td></tr>';
    });
    html += "</tbody></table></div>";
    body.innerHTML = html;
    qsa("[data-pm-kill], [data-pm-kill9]", body).forEach(function(b) {
      b.onclick = async function() {
        var force = b.hasAttribute("data-pm-kill9");
        var pid = parseInt(b.getAttribute(force ? "data-pm-kill9" : "data-pm-kill"), 10);
        var name = b.getAttribute("data-name");
        if (!(await confirmDlg("确定结束进程 <b>" + esc(name) + "</b> (PID " + pid + ")" + (force ? "(SIGKILL 强制)" : "(SIGTERM)") + " 吗?", { danger: true }))) return;
        try {
          await api("/processes/kill", { method: "POST", body: { pid: pid, force: force } });
          toast("进程 " + pid + " 已终止");
          self2.fetch(qs("#content"), true);
        } catch (e) { toast(e.message, "error"); }
      };
    });
  },
};

/* ================= 系统防火墙 ================= */
PAGES.firewall = {
  title: "系统防火墙",
  async render(el) {
    el.innerHTML = '<div class="card"><div class="card-title">系统防火墙' +
      '<button class="btn btn-sm btn-plain" id="fw-refresh">' + I("refresh") + " 刷新</button></div>" +
      '<div class="help" style="margin:-6px 0 12px;padding:8px 12px;background:var(--warning-light,#fff7e6);border:1px solid var(--warning,#fbbf24);border-radius:8px">⚠ Docker 发布的端口(应用商店应用、容器 -p 映射)不经过本页规则,直接在 iptables DOCKER 链放行——如需限制外部访问,请在应用的 compose 中改绑 127.0.0.1 或使用宿主防火墙工具直接操作 DOCKER 链</div>' +
      '<div id="fw-body">' + skeletonTable(6, 4) + "</div></div>";
    var self = this;
    qs("#fw-refresh", el).onclick = function() { self.fetch(el); };
    await this.fetch(el);
  },
  async fetch(el) {
    var body = qs("#fw-body", el);
    if (!body) return;
    var self = this;
    var st;
    try { st = await api("/firewall"); }
    catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    var kindName = { ufw: "UFW", firewalld: "Firewalld", none: "未检测到" }[st.kind] || st.kind;
    var html = '<div class="fw-status">' +
      '<div class="fw-status-item"><span class="fw-label">防火墙类型</span><b>' + esc(kindName) + "</b></div>" +
      '<div class="fw-status-item"><span class="fw-label">状态</span>' + stateTag(st.active, "已启用", "未启用") + "</div>" +
      (st.kind !== "none"
        ? '<div class="fw-status-item"><button class="btn btn-sm ' + (st.active ? "btn-danger-plain" : "btn-primary") + '" id="fw-toggle">' +
          (st.active ? "关闭防火墙" : "启用防火墙") + "</button></div>"
        : '<div class="fw-status-item"><span class="help">未检测到防火墙,一键安装:</span>' +
          '<button class="btn btn-sm btn-primary" id="fw-install-ufw">安装 UFW</button>' +
          '<button class="btn btn-sm btn-plain" id="fw-install-fwd">安装 Firewalld</button></div>') +
      "</div>";
    if (st.kind === "none") {
      html += '<div class="help" style="margin:-6px 0 14px">UFW 适合 Debian/Ubuntu;Firewalld 适合 CentOS/RHEL/Rocky。安装完成后刷新本页即可管理端口。</div>';
    }
    if (st.kind !== "none") {
      html += '<div class="fw-add"><input class="input mono" id="fw-port" placeholder="端口,如 80 / 443 / 4000:4010 / 53/udp" style="width:280px">' +
        '<input class="input" id="fw-comment" placeholder="备注(可选)" style="width:200px">' +
        '<button class="btn btn-primary" id="fw-allow">' + I("plus") + " 放行端口</button></div>" +
        '<div class="fw-add" style="margin-top:-8px"><span class="help" style="margin:0">常用:</span>' +
        [["80/tcp", "HTTP"], ["443/tcp", "HTTPS"], ["22/tcp", "SSH"], ["3306/tcp", "MySQL"], ["6379/tcp", "Redis"], ["8080/tcp", "8080"]].map(function(q) {
          return '<span class="tag tag-info" style="cursor:pointer" data-fw-quick="' + q[0] + '">' + q[1] + " " + q[0] + "</span>";
        }).join("") + "</div>";
      html += '<div class="table-wrap"><table class="table"><thead><tr>' +
        "<th>端口 / 规则</th><th style=\"width:90px\">协议</th><th style=\"width:100px\">动作</th><th style=\"width:150px\">来源</th><th style=\"width:100px\">操作</th></tr></thead><tbody>";
      var rules = st.rules || [];
      if (!rules.length) {
        html += '<tr><td colspan="5" style="text-align:center;padding:26px;color:var(--text-3)">暂无自定义规则</td></tr>';
      }
      rules.forEach(function(r) {
        var isSvc = String(r.port || "").indexOf("svc:") === 0;
        var actionTag = r.action === "deny"
          ? '<span class="tag tag-danger">拒绝</span>'
          : '<span class="tag tag-success">放行</span>';
        html += "<tr><td><b>" + esc(r.port) + "</b>" + (r.comment ? ' <span class="help">' + esc(r.comment) + "</span>" : "") + "</td>" +
          "<td>" + esc(r.proto ? r.proto.toUpperCase() : "ANY") + "</td>" +
          "<td>" + actionTag + "</td><td>" + esc(r.from || "Anywhere") + "</td>" +
          "<td>" + (isSvc
            ? '<span class="help">系统服务</span>'
            : '<button class="btn btn-xs btn-danger-plain" data-fw-del="' + esc(r.port) + '">移除</button>') + "</td></tr>";
      });
      html += "</tbody></table></div>";
    }

    // ping(ICMP)开关
    html += '<div class="fw-add" style="margin-top:4px;align-items:center">' +
      '<span class="help" style="margin:0">ICMP Ping 响应:</span><span id="fw-ping-state" class="help" style="margin:0">检测中…</span>' +
      '<button class="btn btn-sm btn-plain" id="fw-ping-toggle">切换</button>' +
      '<span class="help" style="margin:0">禁止 ping 可降低被扫描发现的概率(不影响正常服务;部分机房边缘设备会代答 ICMP,表现为外部仍可 ping 但内核已不响应)</span></div>';

    // 容器端口管控(DOCKER-USER)
    html += '<div id="fw-docker-section"></div>';
    body.innerHTML = html;

    // ping 状态加载与切换
    (async function() {
      try {
        var d = await api("/firewall/ping");
        var el2 = qs("#fw-ping-state", body);
        if (el2) el2.innerHTML = d.ping ? '<b style="color:var(--success,#16a34a)">允许</b>' : '<b style="color:var(--danger)">已禁止</b>';
        var btn = qs("#fw-ping-toggle", body);
        if (btn) btn.onclick = async function() {
          try {
            var cur = (await api("/firewall/ping")).ping;
            var nd = await api("/firewall/ping", { method: "POST", body: { on: !cur } });
            toast(nd.ping ? "已允许 ping" : "已禁止 ping");
            btn.previousElementSibling && (btn.previousElementSibling.innerHTML = nd.ping ? '<b style="color:var(--success,#16a34a)">允许</b>' : '<b style="color:var(--danger)">已禁止</b>');
          } catch (e) { toast(e.message, "error"); }
        };
      } catch (e) {}
    })();

    // 容器端口管控(DOCKER-USER)
    (async function() {
      var sec = qs("#fw-docker-section", body);
      if (!sec) return;
      var dp;
      try { dp = await api("/firewall/docker-ports"); } catch (e) { sec.innerHTML = ""; return; }
      if (!dp.available) { sec.innerHTML = ""; return; }
      var h = '<div class="card" style="margin-top:14px"><div class="card-title"><span>容器端口管控</span><span class="help" style="margin:0">Docker 端口绕过系统防火墙,此处经 DOCKER-USER 链真正拦截外部访问;本机/内网访问不受影响;规则在面板重启后自动重放</span></div>';
      h += '<div class="table-wrap"><table class="table"><thead><tr><th>容器</th><th>宿主机端口</th><th>协议</th><th style="width:110px">公网访问</th><th style="width:100px">操作</th></tr></thead><tbody>';
      if (!dp.ports || !dp.ports.length) {
        h += '<tr><td colspan="5" style="text-align:center;padding:26px;color:var(--text-3)">暂无映射到宿主机的容器端口</td></tr>';
      }
      (dp.ports || []).forEach(function(x) {
        h += "<tr><td><b>" + esc(x.container) + "</b></td><td class=\"mono\">" + esc(x.host_port) + "</td><td>" + esc(x.proto.toUpperCase()) + "</td>" +
          '<td>' + (x.blocked
            ? '<span class="tag tag-danger">已封禁</span>'
            : '<span class="tag tag-success">开放</span>') + "</td>" +
          '<td><button class="btn btn-xs ' + (x.blocked ? "btn-plain" : "btn-danger-plain") + '" data-dfw="' + esc(x.host_port) + '" data-proto="' + esc(x.proto) + '" data-block="' + (!x.blocked) + '">' +
          (x.blocked ? "解封" : "封禁公网") + "</button></td></tr>";
      });
      h += "</tbody></table></div></div>";
      sec.innerHTML = h;
      qsa("[data-dfw]", sec).forEach(function(b) {
        b.onclick = async function() {
          var port = b.getAttribute("data-dfw"), proto = b.getAttribute("data-proto");
          var block = b.getAttribute("data-block") === "true";
          if (block && !(await confirmDlg("确定<b>封禁</b>端口 " + esc(port) + " 的公网访问吗?<br><span style='font-size:12px;color:var(--text-3)'>本机与内网访问不受影响;规则持久化,面板重启自动重放。</span>", { danger: true }))) return;
          try {
            await api("/firewall/docker-block", { method: "POST", body: { port: port, proto: proto, block: block } });
            toast(block ? "端口 " + port + " 已封禁公网访问" : "端口 " + port + " 已解封");
            self.fetch(el);
          } catch (e) { toast(e.message, "error"); }
        };
      });
    })();
    var doAllow = async function(port, comment) {
      if (!port) { toast("请输入端口", "error"); return; }
      try {
        await api("/firewall/allow", { method: "POST", body: { port: port, comment: comment } });
        toast("端口 " + port + " 已放行");
        self.fetch(el);
      } catch (e) { toast(e.message, "error"); }
    };
    var allowBtn = qs("#fw-allow", body);
    if (allowBtn) allowBtn.onclick = async function() {
      await doAllow((qs("#fw-port", body).value || "").trim(), (qs("#fw-comment", body).value || "").trim());
    };
    qsa("[data-fw-quick]", body).forEach(function(q) {
      q.onclick = function() { doAllow(q.getAttribute("data-fw-quick"), "常用端口"); };
    });
    qsa("[data-fw-del]", body).forEach(function(b) {
      b.onclick = async function() {
        var port = b.getAttribute("data-fw-del");
        if (!(await confirmDlg("确定移除端口 <b>" + esc(port) + "</b> 的放行规则吗?", { danger: true }))) return;
        try {
          await api("/firewall/deny", { method: "POST", body: { port: port } });
          toast("规则已移除");
          self.fetch(el);
        } catch (e) { toast(e.message, "error"); }
      };
    });
    var tg = qs("#fw-toggle", body);
    if (tg) tg.onclick = async function() {
      var on = !st.active;
      if (!(await confirmDlg(on
        ? "确定<b>启用</b>防火墙吗?<br><span style='font-size:12px;color:var(--text-3)'>将自动放行:SSH 端口、面板端口、Web(80/443)。其余端口默认拒绝,更安全。</span>"
        : "确定<b>关闭</b>防火墙吗?服务器所有端口将直接暴露,存在安全风险!", { danger: !on }))) return;
      try {
        await api("/firewall/toggle", { method: "POST", body: { on: on } });
        toast(on ? "防火墙已启用" : "防火墙已关闭");
        self.fetch(el);
      } catch (e) { toast(e.message, "error"); }
    };
    // 一键安装(UFW / Firewalld)
    var instU = qs("#fw-install-ufw", body), instF = qs("#fw-install-fwd", body);
    var doInstall = function(kind, btn) {
      btn.disabled = true;
      api("/firewall/install", { method: "POST", body: { kind: kind } }).then(function(d) {
        taskModal(d.task_id, function(status) {
          if (status === "success") toast("防火墙安装完成");
          self.fetch(el);
        });
      }).catch(function(e) { toast(e.message, "error"); btn.disabled = false; });
    };
    if (instU) instU.onclick = function() { doInstall("ufw", instU); };
    if (instF) instF.onclick = function() { doInstall("firewalld", instF); };
  },
};

/* ================= 拨测监控 ================= */
PAGES.upmon = {
  title: "拨测监控",
  timer: null,
  async render(el) {
    var self = this;
    el.innerHTML = '<div class="card"><div class="card-title">网站拨测' +
      '<button class="btn btn-sm btn-primary" id="up-add">' + I("plus") + ' 添加监控</button></div>' +
      '<div class="help" style="margin-bottom:14px">每分钟探测一次,连续失败 2 次判定宕机,恢复或宕机时通过告警渠道(Webhook/邮件)通知;保留 24 小时历史。</div>' +
      '<div id="up-body">' + skeletonTable(3, 4) + "</div></div>";
    qs("#up-add", el).onclick = function() { self.addDialog(el); };
    var draw = async function() {
      var body = qs("#up-body", el);
      if (!body) return;
      var list;
      try { list = (await api("/uptime/monitors")) || []; }
      catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
      if (!qs("#up-body", el)) return;
      if (!list.length) {
        body.innerHTML = emptyState("pulse", "还没有监控目标", "添加网站 URL 或服务端口,掌握可用性状态");
        return;
      }
      var html = '<div class="up-grid">';
      list.forEach(function(m) {
        var upTag = !m.enabled
          ? '<span class="tag tag-info">已停用</span>'
          : m.up ? '<span class="tag tag-success"><span class="dot on"></span>正常</span>'
                 : '<span class="tag tag-danger"><span class="dot"></span>宕机</span>';
        var bars = "";
        var hist = m.history || [];
        var step = Math.max(1, Math.floor(hist.length / 60));
        var shown = [];
        for (var i = hist.length - 1; i >= 0; i -= step) { shown.unshift(hist[i]); if (shown.length >= 60) break; }
        shown.forEach(function(s) {
          bars += '<div class="up-bar ' + (s.up ? "ok" : "fail") + '" title="' + fmTime(new Date(s.ts * 1000)) + (s.err ? " · " + esc(s.err) : "") + '"></div>';
        });
        if (!bars) bars = '<div class="help">等待首次探测...</div>';
        html += '<div class="card up-card" style="margin:0">' +
          '<div class="up-head"><b>' + esc(m.name) + '</b>' + upTag + '</div>' +
          '<div class="mono up-target" title="' + esc(m.target) + '">' + esc(m.target) + "</div>" +
          '<div class="up-stats"><span>可用率 <b>' + (m.enabled ? (m.uptime_pct || 0).toFixed(1) : "-") + '%</b></span>' +
          "<span>平均延迟 <b>" + (m.avg_ms || 0) + ' ms</b></span>' +
          "<span>最近 <b>" + (m.last_check || "-") + "</b></span></div>" +
          '<div class="up-bars">' + bars + "</div>" +
          '<div class="up-ops"><button class="btn btn-xs btn-plain" data-up-toggle="' + esc(m.id) + '">' + (m.enabled ? "停用" : "启用") + "</button>" +
          '<button class="btn btn-xs btn-danger-plain" data-up-del="' + esc(m.id) + '" data-name="' + esc(m.name) + '">删除</button></div>' +
          "</div>";
      });
      html += "</div>";
      body.innerHTML = html;
      qsa("[data-up-toggle]", body).forEach(function(b) {
        b.onclick = async function() {
          var id = b.getAttribute("data-up-toggle");
          var cur = list.find(function(x) { return x.id === id; });
          try {
            await api("/uptime/monitors/" + id + "/toggle", { method: "POST", body: { enabled: !(cur && cur.enabled) } });
            toast("已更新");
            draw();
          } catch (e) { toast(e.message, "error"); }
        };
      });
      qsa("[data-up-del]", body).forEach(function(b) {
        b.onclick = async function() {
          if (!(await confirmDlg("删除监控 <b>" + esc(b.getAttribute("data-name")) + "</b>?", { danger: true }))) return;
          try { await api("/uptime/monitors/" + b.getAttribute("data-up-del"), { method: "DELETE" }); toast("已删除"); draw(); }
          catch (e) { toast(e.message, "error"); }
        };
      });
    };
    await draw();
    setPageTimer(function() { if (document.visibilityState === "visible") draw(); }, 60000);
  },
  addDialog(el) {
    var m = modal({
      title: "添加拨测监控", width: 520,
      body: '<div class="form-item required"><label>名称</label><input class="input" id="up-name" placeholder="如 官网首页"></div>' +
        '<div class="form-item"><label>类型</label>' +
        '<label class="radio-line"><input type="radio" name="up-kind" value="http" checked> HTTP(S) 网址</label>' +
        '<label class="radio-line"><input type="radio" name="up-kind" value="tcp"> TCP 端口</label></div>' +
        '<div class="form-item required"><label>目标</label><input class="input" id="up-target" placeholder="http://example.com 或 TCP: 1.2.3.4:3306">' +
        '<div class="help">HTTP 状态码低于 500 即视为存活(含 401/403);TCP 探测端口连通性</div></div>',
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">添 加</button>',
    });
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="yes"]', m.el).onclick = async function() {
      var kind = (qsa('input[name="up-kind"]', m.el).find(function(r) { return r.checked; }) || {}).value || "http";
      try {
        await api("/uptime/monitors", { method: "POST", body: {
          name: qs("#up-name", m.el).value.trim(),
          kind: kind,
          target: qs("#up-target", m.el).value.trim(),
        }});
        toast("已添加,正在首次探测");
        m.close();
        PAGES.upmon.render(el);
      } catch (e) { toast(e.message, "error"); }
    };
  },
};

/* ================= 安全中心(WAF / 系统防火墙 / SSH / 日志) ================= */
PAGES.securityhub = {
  title: "安全",
  tab: "waf",
  tabsDef: [
    { key: "waf", label: "WAF 防火墙", page: "plugins" },
    { key: "firewall", label: "系统防火墙", page: "firewall" },
    { key: "ssh", label: "SSH 安全", page: "ssh" },
    { key: "logs", label: "日志", page: "logs" },
  ],
  async render(el) {
    clearPageTimers();
    var self = this;
    // 旧深链兼容:#/firewall、#/logs、#/plugins 直接落到对应页签
    var cur = (location.hash || "").split("?")[0].replace(/^#\//, "");
    for (var i = 0; i < this.tabsDef.length; i++) {
      if (this.tabsDef[i].page === cur) this.tab = this.tabsDef[i].key;
    }
    var html = '<div class="card"><div class="card-title">安全中心</div>' +
      '<div class="help" style="margin:-4px 0 10px">这里是面板的安全防线:WAF 拦截黑客攻击,防火墙管理端口开关,SSH 安全防暴力破解,日志可查登录与操作记录。建议新手至少开启「系统防火墙」。</div>' +
      '<div class="hub-tabs">';
    this.tabsDef.forEach(function(t) {
      html += '<div class="hub-tab ' + (self.tab === t.key ? "active" : "") + '" data-tab="' + t.key + '">' + t.label + "</div>";
    });
    html += '</div><div id="hub-body">' + skeletonTable(5, 4) + "</div></div>";
    el.innerHTML = html;
    var body = qs("#hub-body", el);
    qsa(".hub-tab", el).forEach(function(t) {
      t.onclick = function() {
        self.tab = t.getAttribute("data-tab");
        qsa(".hub-tab", el).forEach(function(x) { x.classList.remove("active"); });
        t.classList.add("active");
        clearPageTimers();
        self.renderTab(qs("#hub-body", el));
      };
    });
    this.renderTab(body);
  },
  renderTab(body) {
    var def = this.tabsDef.find(function(t) { return t.key === this.tab; }, this) || this.tabsDef[0];
    var page = PAGES[def.page];
    if (page && page.render) page.render(body);
    else body.innerHTML = emptyState("warn", "页面缺失");
  },
};

/* ================= 监控中心(拨测 / 进程 / 服务 / 网络工具) ================= */
PAGES.monitorhub = {
  title: "监控",
  tab: "upmon",
  tabsDef: [
    { key: "upmon", label: "拨测监控", page: "upmon" },
    { key: "processes", label: "进程管理", page: "processes" },
    { key: "services", label: "系统服务", page: "services" },
    { key: "nettools", label: "网络工具", page: "nettools" },
  ],
  async render(el) {
    clearPageTimers();
    var self = this;
    var cur = (location.hash || "").split("?")[0].replace(/^#\//, "");
    for (var i = 0; i < this.tabsDef.length; i++) {
      if (this.tabsDef[i].page === cur) this.tab = this.tabsDef[i].key;
    }
    var html = '<div class="card"><div class="card-title">监控中心</div>' +
      '<div class="help" style="margin:-4px 0 10px">网站打不开?在这里添加拨测监控,网站宕机自动发告警;还能管理进程、系统服务和排查网络问题。</div>' +
      '<div class="hub-tabs">';
    this.tabsDef.forEach(function(t) {
      html += '<div class="hub-tab ' + (self.tab === t.key ? "active" : "") + '" data-tab="' + t.key + '">' + t.label + "</div>";
    });
    html += '</div><div id="hub-body">' + skeletonTable(5, 4) + "</div></div>";
    el.innerHTML = html;
    qsa(".hub-tab", el).forEach(function(t) {
      t.onclick = function() {
        self.tab = t.getAttribute("data-tab");
        qsa(".hub-tab", el).forEach(function(x) { x.classList.remove("active"); });
        t.classList.add("active");
        clearPageTimers();
        self.renderTab(qs("#hub-body", el));
      };
    });
    this.renderTab(qs("#hub-body", el));
  },
  renderTab(body) {
    var self = this;
    var def = this.tabsDef.find(function(t) { return t.key === self.tab; }) || this.tabsDef[0];
    var page = PAGES[def.page];
    if (page && page.render) page.render(body);
    else body.innerHTML = emptyState("warn", "页面缺失");
  },
};

/* ================= 容器(Docker) ================= */
PAGES.docker = {
  title: "容器",
  tab: "containers",
  async render(el) {
    el.innerHTML = '<div class="card"><div class="card-title">Docker 环境</div>' + skeletonTable(4, 4) + "</div>";
    var self = this;
    var info;
    try { info = await api("/docker/status"); }
    catch (e) { el.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (el.dataset.route !== "docker") return;

    if (!info.installed) {
      el.innerHTML = '<div class="card" style="max-width:520px;margin:48px auto;text-align:center;padding:48px 36px">' +
        '<div style="margin-bottom:18px">' + iconBox("cube", 68) + "</div>" +
        '<h3 style="font-size:18px;margin-bottom:8px">Docker 容器环境</h3>' +
        '<p style="color:var(--text-3);font-size:13.5px;margin-bottom:24px">安装后可管理容器、镜像、网络与数据卷；当前数据库等容器应用需要 Docker，原生 Nginx 和 PHP 无需 Docker</p>' +
        '<div style="display:flex;flex-direction:column;gap:12px;align-items:center">' +
        '<select class="select" id="dk-mirror" style="width:100%;max-width:320px;padding:10px 12px;border-radius:10px;font-size:13px">' +
        '<option value="auto">自动选择镜像源</option>' +
        '<option value="">国际官方源</option>' +
        '<option value="aliyun">阿里云镜像</option>' +
        '<option value="ustc">中科大镜像</option></select>' +
        '<button class="btn btn-primary" id="dk-install" style="width:100%;max-width:320px;padding:12px;font-size:14px">' + I("download") + " 一键安装 Docker</button>" +
        '</div></div>';
      qs("#dk-install", el).onclick = function() {
        var btn = this;
        btn.disabled = true;
        btn.innerHTML = '<span class="spinner" style="width:14px;height:14px;border-width:2px;display:inline-block;vertical-align:middle;margin-right:6px"></span> 正在安装…';
        api("/docker/install", { method: "POST", body: { mirror: qs("#dk-mirror", el).value } }).then(function(d) {
          taskModal(d.id, function(st) { if (st === "success") self.render(el); });
        }).catch(function(e) {
          btn.disabled = false;
          btn.innerHTML = I("download") + " 一键安装 Docker";
          toast(e.message, "error", 8000);
        });
      };
      return;
    }

    var head = '<div class="card"><div class="card-title">Docker ' + esc(info.version || "") +
      '<div style="display:flex;gap:8px"><button class="btn btn-sm btn-plain" id="dk-refresh">' + I("refresh") + " 刷新</button>" +
      '<button class="btn btn-sm btn-plain" id="dk-logrotate">' + I("gear") + ' 日志轮转</button>' +
      '<button class="btn btn-sm btn-plain" id="dk-prune">' + I("trash") + ' 清理悬空镜像</button>' +
      '<button class="btn btn-sm btn-plain" id="dk-buildcache">' + I("trash") + ' 清理构建缓存</button></div></div>' +
      '<div class="kpi-strip" style="grid-template-columns:repeat(4,1fr)">' +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#0ea5e9">' + I("play") + '</span><div class="kpi-num"><b>' + (info.runningCount || 0) + "</b><span>运行中容器</span></div></div>" +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#94a3b8">' + I("cube") + '</span><div class="kpi-num"><b>' + (info.containers || 0) + "</b><span>全部容器</span></div></div>" +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:#a78bfa">' + I("stack") + '</span><div class="kpi-num"><b>' + (info.images || 0) + "</b><span>镜像</span></div></div>" +
      '<div class="card kpi-card" style="cursor:default"><span class="kpi-ico" style="color:' + (info.running ? "#4ade80" : "#f56c6c") + '">' + I("bolt") + '</span><div class="kpi-num"><b>' + (info.running ? "正常" : "停止") + "</b><span>引擎状态</span></div></div>" +
      '</div><div class="hub-tabs" style="margin-top:14px">';
    var tabsDef = [["containers", "容器"], ["images", "镜像"], ["networks", "网络"], ["volumes", "数据卷"]];
    tabsDef.forEach(function(t) {
      head += '<div class="hub-tab ' + (self.tab === t[0] ? "active" : "") + '" data-tab="' + t[0] + '">' + t[1] + "</div>";
    });
    head += '</div><div id="dk-body">' + skeletonTable(5, 5) + "</div></div>";
    el.innerHTML = head;
    qs("#dk-refresh", el).onclick = function() { self.render(el); };
    qs("#dk-logrotate", el).onclick = async function() {
        var st = {};
        try { st = await api("/docker/log-rotate"); } catch (e) {}
        var mm = modal({
          title: "容器日志轮转", width: 560,
          body: '<div class="alert alert-warning page-fade"><span class="alert-ico">' + I("warn") + "</span>" +
            "容器日志默认不轮转,单个容器输出大量日志会<b>无限增长撑爆磁盘</b>。配置后对所有<b>新启动</b>的容器生效(已有容器需重建一次才生效)。</div>" +
            '<div class="settings-section"><div class="settings-section-title">当前状态</div>' +
            '<div class="help" style="margin:0">' + (st.configured ? "已配置:单容器 " + esc(st.max_size) + " × " + esc(String(st.max_file)) + " 个文件" : "未配置(日志无限增长)") + "</div></div>" +
            '<div class="settings-section"><div class="settings-section-title">轮转参数</div>' +
            '<div style="display:flex;gap:10px;align-items:end;flex-wrap:wrap">' +
            '<div><label>单文件上限</label><input class="input" id="lr-size" value="' + esc(st.max_size || "50m") + '" style="width:110px" placeholder="50m"></div>' +
            '<div><label>保留文件数</label><input class="input" id="lr-files" type="number" value="' + (Number(st.max_file) || 3) + '" style="width:90px"></div></div>' +
            '<div class="help" style="margin-top:6px">写入 /etc/docker/daemon.json</div></div>',
          footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">保存并重启 Docker</button>',
        });
        qs('[data-act="no"]', mm.el).onclick = mm.close;
        qs('[data-act="yes"]', mm.el).onclick = async function() {
          var files = Number(qs("#lr-files", mm.el).value) || 3;
          if (!(await confirmDlg("保存配置并<b>重启 Docker</b>?<br><span style='font-size:12px;color:var(--danger)'>所有容器将重启几秒钟,网站短暂中断。</span>", { danger: true }))) return;
          this.disabled = true; this.textContent = "执行中...";
          try {
            await api("/docker/log-rotate", { method: "POST", body: {
              max_size: qs("#lr-size", mm.el).value.trim(), max_file: files, restart: true }, timeout: 60000 });
            toast("日志轮转已配置,Docker 已重启");
            mm.close(); self.render(el);
          } catch (e) { toast(e.message, "error", 6000); this.disabled = false; this.textContent = "保存并重启 Docker"; }
        };
      };
      qs("#dk-prune", el).onclick = async function() {
        if (!(await confirmDlg("清理全部悬空镜像?不影响在用镜像。"))) return;
        try {
          var r = await api("/docker/prune", { method: "POST", body: {} });
          toast("已清理,释放 " + (r.reclaimed || "0"), "success", 4000);
          self.render(el);
        } catch (e) { toast(e.message, "error"); }
      };
      qs("#dk-buildcache", el).onclick = async function() {
        var btn = this;
        btn.disabled = true;
        var st;
        try { st = await api("/docker/buildcache"); }
        catch (e) { btn.disabled = false; toast(e.message, "error"); return; }
        btn.disabled = false;
        var tip = "当前构建缓存占用 " + (st && st.size || "-") + "(预计可回收 " + (st && st.reclaimable || "-") + ")。";
        if (!(await confirmDlg(tip + "清理后不影响已构建镜像与运行容器,继续?"))) return;
        try {
          await api("/docker/buildcache/clean", { method: "POST", body: {} });
          toast("构建缓存已清理", "success", 4000);
          self.render(el);
        } catch (e) { toast(e.message, "error"); }
      };
    qsa(".hub-tab", el).forEach(function(t) {
      t.onclick = function() {
        self.tab = t.getAttribute("data-tab");
        qsa(".hub-tab", el).forEach(function(x) { x.classList.remove("active"); });
        t.classList.add("active");
        self.renderTab(qs("#dk-body", el));
      };
    });
    this.renderTab(qs("#dk-body", el));
  },
  async renderTab(body) {
    var self = this;
    if (this.tab === "containers") return this.tabContainers(body);
    if (this.tab === "images") return this.tabImages(body);
    var ep = this.tab === "networks" ? "/docker/networks" : "/docker/volumes";
    var list;
    try { list = (await api(ep)) || []; }
    catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (!body.isConnected) return;
    if (!list.length) { body.innerHTML = emptyState("cube", "暂无数据"); return; }
    var isVol = this.tab === "volumes";
    body.innerHTML = '<div class="table-wrap"><table class="table"><thead><tr><th>名称</th><th>驱动</th><th>范围</th><th>详情</th>' + (isVol ? '<th style="width:90px">操作</th>' : "") + '</tr></thead><tbody>' +
      list.map(function(n) {
        return "<tr><td><b>" + esc(n.name) + "</b></td><td>" + esc(n.driver || "-") + "</td><td>" + esc(n.scope || "-") + '</td><td class="mono fm-ellipsis" title="' + esc(n.detail || "") + '">' + esc(n.detail || "-") + "</td>" +
          (isVol ? '<td><button class="btn btn-xs btn-danger-plain" data-vol-rm="' + esc(n.name) + '">删除</button></td>' : "") + "</tr>";
      }).join("") + "</tbody></table></div>";
    if (isVol) {
      qsa("[data-vol-rm]", body).forEach(function(b) {
        b.onclick = async function() {
          var name = b.getAttribute("data-vol-rm");
          if (!(await confirmDlg("删除数据卷 <b class=mono>" + esc(name) + "</b>?<br><span style='font-size:12px;color:var(--text-3)'>卷内数据将<b>永久删除且不可恢复</b>;若卷仍被容器使用,删除会失败。</span>", { danger: true }))) return;
          b.disabled = true;
          try {
            await api("/docker/volumes/remove", { method: "POST", body: { name: name } });
            toast("数据卷已删除");
            self.renderTab(body);
          } catch (e) {
            toast(e.message, "error", 8000);
            b.disabled = false;
          }
        };
      });
    }
  },
  async tabContainers(body) {
    var self = this;
    var rs = await Promise.all([
      api("/docker/containers").catch(function() { return []; }),
      api("/docker/stats").catch(function() { return []; }),
    ]);
    var list = rs[0] || [], stats = rs[1] || [];
    if (!body.isConnected) return;
    var statMap = {};
    stats.forEach(function(st) { statMap[st.name] = st; });
    var html = '<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;gap:10px;flex-wrap:wrap">' +
      '<span class="tag tag-info">共 ' + list.length + " 个容器</span>" +
      '<button class="btn btn-sm btn-primary" id="dk-create">' + I("plus") + " 创建容器</button></div>";
    if (!list.length) {
      html += emptyState("cube", "还没有容器", "去应用商店一键部署,或点击创建容器", '<a class="btn btn-sm btn-primary" href="#/apps">去应用商店部署</a>');
    } else {
      html += '<div class="table-wrap"><table class="table"><thead><tr><th>名称</th><th>镜像</th><th style="width:110px">状态</th><th style="width:150px">CPU / 内存</th><th>端口</th><th style="width:250px">操作</th></tr></thead><tbody>';
      list.forEach(function(c) {
        var running = c.state === "running";
        var st = statMap[c.names] || {};
        html += "<tr><td><b>" + esc(c.names) + "</b><div class='help'>" + esc(c.id) + "</div></td>" +
          '<td class="mono fm-ellipsis" style="max-width:170px" title="' + esc(c.image) + '">' + esc(c.image) + "</td>" +
          "<td>" + (running
            ? '<span class="tag tag-success"><span class="dot on"></span>运行中</span>'
            : '<span class="tag tag-info">' + esc(c.status || "已停止") + "</span>") + "</td>" +
          '<td class="mono">' + esc(st.cpu || "-") + " / " + esc(st.mem || "-") + "</td>" +
          '<td class="mono fm-ellipsis" style="max-width:170px" title="' + esc(c.ports) + '">' + esc(c.ports || "-") + "</td>" +
          "<td><div class='fm-ops'>" +
          (running
            ? '<button class="btn btn-xs btn-plain" data-dk-act="stop" data-id="' + esc(c.id) + '" data-name="' + esc(c.names) + '">停止</button>' +
              '<button class="btn btn-xs btn-plain" data-dk-act="restart" data-id="' + esc(c.id) + '" data-name="' + esc(c.names) + '">重启</button>'
            : '<button class="btn btn-xs btn-plain" data-dk-act="start" data-id="' + esc(c.id) + '" data-name="' + esc(c.names) + '">启动</button>') +
          '<button class="btn btn-xs btn-plain" data-dk-edit="' + esc(c.id) + '" data-name="' + esc(c.names) + '">编辑</button>' +
          '<button class="btn btn-xs btn-plain" data-dk-logs="' + esc(c.id) + '" data-name="' + esc(c.names) + '">日志</button>' +
          '<button class="btn btn-xs btn-plain" data-dk-logclr="' + esc(c.id) + '" data-name="' + esc(c.names) + '">清日志</button>' +
          '<button class="btn btn-xs btn-danger-plain" data-dk-rm="' + esc(c.id) + '" data-name="' + esc(c.names) + '">删除</button>' +
          "</div></td></tr>";
      });
      html += "</tbody></table></div>";
    }
    body.innerHTML = html;
    qsa("[data-dk-act]", body).forEach(function(b) {
      b.onclick = async function() {
        var act = b.getAttribute("data-dk-act"), id = b.getAttribute("data-id"), name = b.getAttribute("data-name");
        var cn = { start: "启动", stop: "停止", restart: "重启" }[act];
        if (!(await confirmDlg("确定" + cn + "容器 <b>" + esc(name) + "</b> 吗?", { danger: act === "stop" }))) return;
        try {
          await api("/docker/containers/" + encodeURIComponent(id) + "/" + act, { method: "POST", body: {} });
          toast(cn + "成功");
          self.tabContainers(body);
        } catch (e) { toast(e.message, "error"); }
      };
    });
    qsa("[data-dk-edit]", body).forEach(function(b) {
      b.onclick = function() { self.containerEditDialog(b.getAttribute("data-dk-edit"), b.getAttribute("data-name")); };
    });
    qsa("[data-dk-logclr]", body).forEach(function(b) {
      b.onclick = async function() {
        var id = b.getAttribute("data-dk-logclr"), name = b.getAttribute("data-name");
        if (!(await confirmDlg("清空容器 <b>" + esc(name) + "</b> 的日志文件?不影响运行。", { danger: true }))) return;
        try {
          await api("/docker/containers/" + encodeURIComponent(id) + "/logs/clear", { method: "POST", body: {} });
          toast("日志已清理");
        } catch (e) { toast(e.message, "error", 6000); }
      };
    });
    qsa("[data-dk-rm]", body).forEach(function(b) {
      b.onclick = async function() {
        var id = b.getAttribute("data-dk-rm"), name = b.getAttribute("data-name");
        if (!(await confirmDlg("删除容器 <b>" + esc(name) + "</b>?容器数据卷不会删除。", { danger: true }))) return;
        try {
          await api("/docker/containers/" + encodeURIComponent(id), { method: "DELETE" });
          toast("已删除");
          self.tabContainers(body);
        } catch (e) { toast(e.message, "error"); }
      };
    });
    qsa("[data-dk-logs]", body).forEach(function(b) {
      b.onclick = function() { self.logsDialog(b.getAttribute("data-dk-logs"), b.getAttribute("data-name")); };
    });
    var createBtn = qs("#dk-create", body);
    if (createBtn) createBtn.onclick = function() { self.createDialog(body); };
  },
  logsDialog(id, name) {
    var m = modal({
      title: "容器日志 · " + name, width: 860,
      body: '<div class="log-view mono" id="dk-log-view" style="max-height:56vh">加载中...</div>',
      footer: '<button class="btn btn-sm btn-plain" data-act="refresh">刷新</button><button class="btn btn-primary" data-act="close">关 闭</button>',
    });
    qs('[data-act="close"]', m.el).onclick = m.close;
    var load = function() {
      api("/docker/containers/" + encodeURIComponent(id) + "/logs?tail=300").then(function(content) {
        var v = qs("#dk-log-view", m.el);
        if (!v) return;
        v.textContent = content || "(空)";
        v.scrollTop = v.scrollHeight;
      }).catch(function(e) { var v = qs("#dk-log-view", m.el); if (v) v.textContent = "加载失败: " + e.message; });
    };
    load();
    qs('[data-act="refresh"]', m.el).onclick = load;
  },
  createDialog(body) {
    var m = modal({
      title: "创建容器", width: 560,
      body: '<div class="form-item required"><label>镜像</label><input class="input mono" id="dkc-image" placeholder="如 nginx:latest"></div>' +
        '<div class="form-item required"><label>容器名</label><input class="input mono" id="dkc-name" placeholder="如 my-nginx"></div>' +
        '<div class="form-item"><label>端口映射(每行一条 host:container)</label><textarea class="textarea mono" id="dkc-ports" rows="2" placeholder="8080:80"></textarea></div>' +
        '<div class="form-item"><label>目录挂载(每行一条 /host:/container)</label><textarea class="textarea mono" id="dkc-vols" rows="2" placeholder="/opt/data:/usr/share/nginx/html"></textarea></div>' +
        '<div class="form-item"><label>重启策略</label><select class="select" id="dkc-restart">' +
        '<option value="unless-stopped">unless-stopped(推荐)</option><option value="always">always</option><option value="no">不自动重启</option></select></div>',
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">创建并启动</button>',
    });
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="yes"]', m.el).onclick = async function() {
      var image = qs("#dkc-image", m.el).value.trim(), name = qs("#dkc-name", m.el).value.trim();
      if (!image || !name) { toast("镜像与容器名必填", "error"); return; }
      var ports = qs("#dkc-ports", m.el).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean);
      var vols = qs("#dkc-vols", m.el).value.split("\n").map(function(x) { return x.trim(); }).filter(Boolean);
      try {
        var d = await api("/docker/create", { method: "POST", body: {
          image: image, name: name, ports: ports, volumes: vols, env: {}, restart: qs("#dkc-restart", m.el).value,
        }});
        m.close();
        taskModal(d.id, function(st) { if (st === "success") toast("容器已创建并启动"); PAGES.docker.renderTab(body); });
      } catch (e) { toast(e.message, "error"); }
    };
  },
  /* 容器编辑:资源限制 / 重启策略 */
  async containerEditDialog(id, name) {
    let d;
    try { d = await api("/docker/containers/" + encodeURIComponent(id) + "/info"); }
    catch (e) { toast(e.message, "error"); return; }

    const cpuCur = d.cpu_limit > 0 ? d.cpu_limit.toFixed(1) : "";
    const memCur = d.mem_limit > 0 ? Math.round(d.mem_limit / 1048576) : "";
    const rp = d.restart_policy || "no";
    const rpNames = { no: "不重启", always: "总是重启", "unless-stopped": "除非手动停止", "on-failure": "异常退出时重启" };

    const m = modal({
      title: "编辑容器 · " + (name || id), width: 560,
      body:
        '<div class="settings-section"><div class="settings-section-title">资源限制<span class="help" style="margin:0">填 0 或留空 = 不限制;修改立即生效无需重启容器</span></div>' +
        '<div class="settings-grid">' +
        '<div><label>CPU 核数上限</label><input class="input" id="ce-cpu" type="number" min="0" step="0.1" value="' + (cpuCur || "") + '" placeholder="如 1.5"></div>' +
        '<div><label>内存上限 (MB)</label><input class="input" id="ce-mem" type="number" min="0" value="' + (memCur || "") + '" placeholder="如 512"></div></div>' +
        '<div class="help">当前值:' + (cpuCur ? "CPU " + cpuCur + " 核" : "CPU 不限") + ' · ' + (memCur ? "内存 " + memCur + " MB" : "内存不限") + '</div></div>' +
        '<div class="settings-section"><div class="settings-section-title">重启策略</div>' +
        '<select class="select" id="ce-rp" style="max-width:280px">' +
        ["no","always","unless-stopped","on-failure"].map(function(v) { return '<option value="' + v + '"' + (rp === v ? " selected" : "") + ">" + (rpNames[v] || v) + " (" + v + ")</option>"; }).join("") +
        '</select><div class="help">always = 容器退出后总是自动重启(生产推荐)</div></div>' +
        '<div class="settings-hint" style="margin-top:12px">修改通过 docker update 热生效,无需重启容器;端口/挂载等结构性变更请通过应用商店的 compose 编辑完成</div>',
      footer: '<button class="btn btn-plain" data-act="no">取 消</button><button class="btn btn-primary" data-act="yes">保存修改</button>',
    });
    qs("#ce-rp", m.el).value = rp;
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="yes"]', m.el).onclick = async function() {
      const cpus = parseFloat(qs("#ce-cpu", m.el).value) || 0;
      const memMB = parseInt(qs("#ce-mem", m.el).value) || 0;
      const rp = qs("#ce-rp", m.el).value;
      try {
        await api("/docker/containers/" + encodeURIComponent(id) + "/update", { method: "POST", body: {
          cpus: cpus, memory_mb: memMB, restart_policy: rp,
        }});
        toast("容器配置已更新");
        m.close();
      } catch (e) { toast(e.message, "error", 8000); }
    };
  },
  async tabImages(body) {
    var self = this;
    var list;
    try { list = (await api("/docker/images")) || []; }
    catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (!body.isConnected) return;
    var html = '<div style="display:flex;gap:10px;margin-bottom:12px;flex-wrap:wrap">' +
      '<input class="input mono" id="dk-pull-image" placeholder="拉取镜像,如 redis:7" style="flex:1;min-width:200px">' +
      '<button class="btn btn-primary btn-sm" id="dk-pull">' + I("download") + " 拉取</button></div>";
    if (!list.length) {
      html += emptyState("stack", "还没有镜像");
    } else {
      html += '<div class="table-wrap"><table class="table"><thead><tr><th>仓库</th><th>标签</th><th style="width:110px">大小</th><th style="width:150px">创建时间</th><th style="width:90px">操作</th></tr></thead><tbody>';
      list.forEach(function(img) {
        html += "<tr><td class='mono fm-ellipsis' style='max-width:220px' title=\"" + esc(img.repository) + '"><b>' + esc(img.repository) + "</b></td>" +
          "<td class='mono'>" + esc(img.tag) + "</td><td>" + esc(img.size) + "</td><td>" + esc(img.created_at) + "</td>" +
          '<td><button class="btn btn-xs btn-danger-plain" data-dk-rmi="' + esc(img.id) + '" data-name="' + esc(img.repository + ":" + img.tag) + '">删除</button></td></tr>';
      });
      html += "</tbody></table></div>";
    }
    body.innerHTML = html;
    var pullBtn = qs("#dk-pull", body);
    pullBtn.onclick = function() {
      var image = qs("#dk-pull-image", body).value.trim();
      if (!image) { toast("请输入镜像名", "error"); return; }
      api("/docker/pull", { method: "POST", body: { image: image } }).then(function(d) {
        taskModal(d.data.id, function(st) { if (st === "success") self.tabImages(body); });
      }).catch(function(e) { toast(e.message, "error"); });
    };
    qsa("[data-dk-rmi]", body).forEach(function(b) {
      b.onclick = async function() {
        if (!(await confirmDlg("删除镜像 <b>" + esc(b.getAttribute("data-name")) + "</b>?", { danger: true }))) return;
        try {
          await api("/docker/images/" + encodeURIComponent(b.getAttribute("data-dk-rmi")), { method: "DELETE" });
          toast("已删除");
          self.tabImages(body);
        } catch (e) { toast(e.message, "error"); }
      };
    });
  },
};


/* 把已有 textarea 升级为 CodeMirror(隐藏原节点并双向同步,现有保存逻辑无需改动) */
function cmUpgrade(ta, mode, extra) {
  if (typeof CodeMirror === "undefined" || !ta || ta._cm) return null;
  var dark = document.documentElement.getAttribute("data-theme") === "dark";
  var cm = CodeMirror(function(node) { ta.parentNode.insertBefore(node, ta); }, {
    value: ta.value,
    mode: mode,
    theme: dark ? "material-darker" : "default",
    lineNumbers: true,
    styleActiveLine: true,
    matchBrackets: true,
    autoCloseBrackets: true,
    indentUnit: 4,
    extraKeys: extra || {},
  });
  ta.style.display = "none";
  cm.on("change", function() { ta.value = cm.getValue(); });
  ta._cm = cm;
  return cm;
}
/* 按扩展名映射 CodeMirror 模式 */
function cmModeOf(path) {
  var ext = (path.split(".").pop() || "").toLowerCase();
  var map = {
    html: "htmlmixed", htm: "htmlmixed",
    js: "javascript", mjs: "javascript",
    json: { name: "javascript", json: true },
    css: "css",
    php: "application/x-httpd-php",
    sql: "sql",
    sh: "shell", bash: "shell",
    md: "markdown", markdown: "markdown",
    yml: "yaml", yaml: "yaml",
    ini: "properties", conf: "nginx", env: "properties", cfg: "properties", htaccess: "properties",
    py: "python",
    xml: "xml", svg: "xml",
  };
  return map[ext] || (ext === "txt" ? "" : "text/plain");
}

/* ================= 节点管理(多机监控,UI 对标 1Panel 节点管理:工具栏+表格+分区表单+检查清单) ================= */
PAGES.nodes = {
  title: "节点管理",
  timer: null,
  group: "",
  kw: "",
  _kwTimer: null,
  async render(el) {
    var self = this;
    el.innerHTML =
      '<div class="page-head"><div class="tabs"><span class="tab on">' + I("server") + ' 节点管理</span></div>' +
      '<div class="tabs-actions"><button class="btn btn-sm btn-plain" id="nd-refresh">' + I("refresh") + ' 刷新</button></div></div>' +
      '<div class="card">' +
      '<div class="nd-toolbar"><div class="nd-toolbar-left">' +
      '<button class="btn btn-sm btn-primary" id="nd-add">' + I("plus") + ' 添加节点</button>' +
      '<span id="nd-batch" style="display:none;align-items:center;gap:10px"><span class="help" id="nd-sel-n"></span>' +
      '<button class="btn btn-sm btn-danger-plain" id="nd-batch-del">批量删除</button></span></div>' +
      '<div class="nd-toolbar-right"><select class="select" id="nd-group-sel"><option value="">全部分组</option></select>' +
      '<input class="input" id="nd-kw" placeholder="搜索名称 / 地址 / 备注" style="width:190px"></div></div>' +
      '<div class="help" style="margin-bottom:10px">统一纳管多台服务器:SSH 免 Agent 采集 CPU/内存/磁盘/网络,识别对端坤面板并可直达、重启或一键安装。凭据仅保存在本机数据目录。</div>' +
      '<div id="nd-body">' + skeletonTable(3, 6) + "</div></div>";
    qs("#nd-add", el).onclick = function() { self.nodeDialog(el, null); };
    qs("#nd-refresh", el).onclick = function() { var b = qs("#nd-refresh", el); b.disabled = true; self.draw(el, true).then(function() { if (b && b.isConnected) b.disabled = false; }); };
    qs("#nd-group-sel", el).onchange = function() { self.group = qs("#nd-group-sel", el).value; self.draw(el); };
    qs("#nd-kw", el).oninput = function() {
      clearTimeout(self._kwTimer);
      self._kwTimer = setTimeout(function() { self.kw = qs("#nd-kw", el) ? qs("#nd-kw", el).value.trim() : ""; self.draw(el); }, 250);
    };
    await this.draw(el);
    setPageTimer(function() { if (document.visibilityState === "visible") self.draw(el); }, 15000);
  },

  async draw(el, force) {
    var self = this;
    var body = qs("#nd-body", el);
    if (!body) return;
    var data;
    try { data = await api("/nodes" + (force ? "?refresh=1" : "")); }
    catch (e) { body.innerHTML = emptyState("warn", "加载失败", e.message); return; }
    if (!qs("#nd-body", el)) return;
    var list = (data && data.nodes) || [];
    // 分组筛选下拉(1Panel 工具栏右侧过滤)
    var sel = qs("#nd-group-sel", el);
    if (sel) {
      var groups = [];
      list.forEach(function(n) { if (n.group && groups.indexOf(n.group) < 0) groups.push(n.group); });
      groups.sort();
      sel.innerHTML = '<option value="">全部分组</option>' + groups.map(function(g) {
        return '<option value="' + esc(g) + '"' + (g === self.group ? " selected" : "") + ">" + esc(g) + "</option>";
      }).join("");
    }
    var total = list.length;
    if (self.kw) {
      var k = self.kw.toLowerCase();
      list = list.filter(function(n) { return (n.name + " " + n.host + " " + (n.desc || "") + " " + (n.group || "")).toLowerCase().indexOf(k) >= 0; });
    }
    if (self.group) list = list.filter(function(n) { return n.group === self.group; });
    if (!list.length) {
      body.innerHTML = emptyState("server", self.kw || self.group ? "没有匹配的节点" : "还没有节点", "添加服务器 IP 与 SSH 凭据,即可统一监控与快捷操作",
        self.kw || self.group ? "" : '<button class="btn btn-sm btn-primary" id="nd-empty-add">' + I("plus") + " 添加第一个节点</button>");
      var ndEmptyAdd = qs("#nd-empty-add", body);
      if (ndEmptyAdd) ndEmptyAdd.onclick = function() { self.nodeDialog(el, null); };
      return;
    }
    var rows = "";
    list.forEach(function(n) {
      var s = n.snap || {};
      var statusCell = s.online
        ? '<span class="tag tag-success"><span class="dot on"></span>在线</span>'
        : '<span class="tag tag-danger" title="' + esc(s.error || "连接失败") + '"><span class="dot"></span>离线</span>';
      var resCell;
      if (s.online) {
        resCell = self.resLine("CPU", s.cpu_percent, (s.cpu_percent || 0).toFixed(1) + "%") +
          self.resLine("内存", s.mem_total ? s.mem_used / s.mem_total * 100 : 0, fmtBytes(s.mem_used || 0) + (s.mem_total ? " · " + (s.mem_used / s.mem_total * 100).toFixed(0) + "%" : "")) +
          self.resLine("磁盘", s.disk_total ? s.disk_used / s.disk_total * 100 : 0, (s.disk_total ? (s.disk_used / s.disk_total * 100).toFixed(0) : 0) + "%");
      } else resCell = '<span class="help">-</span>';
      var runCell = s.online
        ? fmtUptime(s.uptime_sec || 0) + '<div class="help">负载 ' + (s.load1 != null ? s.load1.toFixed(2) : "-") + (s.cores ? " · " + s.cores + " 核" : "") + "</div>"
        : '<span class="help">-</span>';
      var panelCell = s.online
        ? (s.panel_installed
          ? '<span class="tag tag-success">坤面板' + (s.panel_port ? " :" + s.panel_port : "") + "</span>"
          : '<span class="tag">未安装</span>')
        : '<span class="help">-</span>';
      var ops = '<button class="btn btn-xs btn-plain" data-nd-edit="' + esc(n.id) + '">' + I("edit") + " 编辑</button>";
      if (s.panel_installed && n.panel_url) ops += '<button class="btn btn-xs btn-plain" data-nd-open="' + esc(n.id) + '">' + I("external") + " 打开面板</button>";
      if (s.panel_installed) ops += '<button class="btn btn-xs btn-plain" data-nd-rp="' + esc(n.id) + '">' + I("restart") + " 重启面板</button>";
      else if (s.online) ops += '<button class="btn btn-xs btn-plain" data-nd-inst="' + esc(n.id) + '">' + I("download") + " 安装面板</button>";
      ops += '<button class="btn btn-xs btn-danger-plain" data-nd-reboot="' + esc(n.id) + '">重启服务器</button>';
      ops += '<button class="btn btn-xs btn-danger-plain" data-nd-del="' + esc(n.id) + '">' + I("trash") + " 删除</button>";
      rows += "<tr>" +
        '<td><input type="checkbox" class="nd-sel" data-id="' + esc(n.id) + '"></td>' +
        '<td><b>' + esc(n.name) + '</b><div class="mono nd-host-sub">' + esc(n.host) + ":" + n.port + "</div></td>" +
        "<td>" + statusCell + "</td>" +
        "<td>" + (n.group ? esc(n.group) : '<span class="help">-</span>') + "</td>" +
        '<td class="nd-res">' + resCell + "</td>" +
        "<td>" + runCell + "</td>" +
        "<td>" + panelCell + "</td>" +
        '<td><span class="ellipsis" style="max-width:150px" title="' + esc(n.desc || "") + '">' + (n.desc ? esc(n.desc) : '<span class="help">-</span>') + "</span></td>" +
        '<td><div class="ops" style="max-width:220px">' + ops + "</div></td></tr>";
    });
    body.innerHTML = '<div class="table-wrap"><table class="table"><thead><tr>' +
      '<th style="width:36px"><input type="checkbox" id="nd-sel-all" title="全选"></th>' +
      "<th>节点名称</th><th style=\"width:84px\">状态</th><th style=\"width:84px\">分组</th>" +
      '<th style="width:200px">资源</th><th style="width:150px">运行</th><th style="width:104px">面板</th>' +
      "<th>描述</th><th style=\"width:200px\">操作</th></tr></thead><tbody>" + rows + "</tbody></table></div>";
    // 勾选与批量删除
    var syncBatch = function() {
      var boxes = qsa(".nd-sel", body);
      var picked = boxes.filter(function(c) { return c.checked; });
      var bar = qs("#nd-batch", el);
      if (bar) {
        bar.style.display = picked.length ? "inline-flex" : "none";
        var cnt = qs("#nd-sel-n", el);
        if (cnt) cnt.textContent = "已选 " + picked.length + " / " + boxes.length + " 台";
      }
      var all = qs("#nd-sel-all", body);
      if (all) all.checked = boxes.length > 0 && picked.length === boxes.length;
    };
    var allBox = qs("#nd-sel-all", body);
    if (allBox) allBox.onchange = function() {
      qsa(".nd-sel", body).forEach(function(c) { c.checked = allBox.checked; });
      syncBatch();
    };
    qsa(".nd-sel", body).forEach(function(c) { c.onchange = syncBatch; });
    var batchBtn = qs("#nd-batch-del", el);
    if (batchBtn) batchBtn.onclick = async function() {
      var ids = qsa(".nd-sel", body).filter(function(c) { return c.checked; }).map(function(c) { return c.getAttribute("data-id"); });
      if (!ids.length) return;
      if (!(await confirmDlg("删除选中的 <b>" + ids.length + "</b> 个节点?仅移除纳管记录,不影响服务器本身。", { danger: true }))) return;
      var fail = 0;
      for (var i = 0; i < ids.length; i++) {
        try { await api("/nodes/" + ids[i], { method: "DELETE" }); } catch (e) { fail++; }
      }
      toast(fail ? "已删除," + fail + " 个失败" : "已删除 " + (ids.length - fail) + " 个节点", fail ? "error" : "success");
      self.draw(el);
    };
    var find = function(id) { return list.find(function(x) { return x.id === id; }); };
    qsa("[data-nd-open]", body).forEach(function(b) {
      b.onclick = function() {
        var n = find(b.getAttribute("data-nd-open"));
        if (n && n.panel_url) window.open(n.panel_url, "_blank");
      };
    });
    qsa("[data-nd-rp]", body).forEach(function(b) {
      b.onclick = async function() {
        if (!(await confirmDlg("重启该节点上的坤面板服务?面板将短暂不可访问。", { danger: true }))) return;
        try { await api("/nodes/" + b.getAttribute("data-nd-rp") + "/restart-panel", { method: "POST" }); toast("面板已重启"); self.draw(el, true); }
        catch (e) { toast(e.message, "error"); }
      };
    });
    qsa("[data-nd-inst]", body).forEach(function(b) {
      b.onclick = async function() {
        if (!(await confirmDlg("在该节点上安装坤面板?将执行官方一键安装脚本(需要外网),完成后自动识别。"))) return;
        try {
          await api("/nodes/" + b.getAttribute("data-nd-inst") + "/install-panel", { method: "POST" });
          toast("安装任务已开始", "success", 4000, function() { taskCenter(); });
        } catch (e) { toast(e.message, "error"); }
      };
    });
    qsa("[data-nd-reboot]", body).forEach(function(b) {
      b.onclick = async function() {
        var n = find(b.getAttribute("data-nd-reboot"));
        if (!(await confirmDlg("重启服务器 <b>" + esc(n ? n.name : "") + "</b>?整个服务器将重启,耗时 1-2 分钟。", { danger: true }))) return;
        try { await api("/nodes/" + b.getAttribute("data-nd-reboot") + "/reboot", { method: "POST" }); toast("重启指令已下发,节点将短暂离线"); }
        catch (e) { toast(e.message, "error"); }
      };
    });
    qsa("[data-nd-edit]", body).forEach(function(b) {
      b.onclick = function() { self.nodeDialog(el, find(b.getAttribute("data-nd-edit"))); };
    });
    qsa("[data-nd-del]", body).forEach(function(b) {
      b.onclick = async function() {
        var n = find(b.getAttribute("data-nd-del"));
        if (!(await confirmDlg("删除节点 <b>" + esc(n ? n.name : "") + "</b>?仅移除纳管记录,不影响服务器本身。", { danger: true }))) return;
        try { await api("/nodes/" + b.getAttribute("data-nd-del"), { method: "DELETE" }); toast("已删除"); self.draw(el); }
        catch (e) { toast(e.message, "error"); }
      };
    });
  },

  // 资源迷你条(1Panel 资源列:标签+细条+数值)
  resLine(label, pct, text) {
    var p = Math.max(0, Math.min(100, pct || 0));
    var cls = p >= 90 ? "bad" : p >= 70 ? "warn" : "ok";
    return '<div class="nd-res-line"><span class="nd-res-label">' + label + '</span><span class="nd-res-track"><span class="nd-res-fill ' + cls + '" style="width:' + p.toFixed(1) + '%"></span></span><span class="nd-res-pct mono">' + esc(text) + "</span></div>";
  },

  // 添加/编辑弹窗(1Panel 式分区:连接信息 / 节点信息)
  nodeDialog(el, node) {
    var self = this;
    var isEdit = !!node;
    var m = modal({
      title: isEdit ? "编辑节点 - " + esc(node.name) : "添加节点", width: 560,
      body:
        '<div class="nd-sec-title">连接信息</div>' +
        '<div class="form-row2">' +
        '<div class="form-item required"><label>主机地址</label><input class="input mono" id="nd-host" placeholder="IP 或域名" value="' + (isEdit ? esc(node.host) : "") + '"></div>' +
        '<div class="form-item required"><label>SSH 端口</label><input class="input" id="nd-port" type="number" value="' + (isEdit ? node.port : 22) + '"></div></div>' +
        '<div class="form-row2">' +
        '<div class="form-item required"><label>用户名</label><input class="input" id="nd-user" placeholder="root" value="' + (isEdit ? esc(node.user) : "") + '"></div>' +
        '<div class="form-item required"><label>密码</label><input class="input" id="nd-pass" type="password" placeholder="' + (isEdit ? "留空沿用已存密码" : "SSH 登录密码") + '"></div></div>' +
        '<div class="nd-sec-title">节点信息</div>' +
        '<div class="form-row2">' +
        '<div class="form-item required"><label>名称</label><input class="input" id="nd-name" placeholder="如 生产-香港01" value="' + (isEdit ? esc(node.name) : "") + '"></div>' +
        '<div class="form-item"><label>分组</label><input class="input" id="nd-group" placeholder="如 生产环境" value="' + (isEdit ? esc(node.group || "") : "") + '"></div></div>' +
        '<div class="form-item"><label>备注</label><input class="input" id="nd-desc" value="' + (isEdit ? esc(node.desc || "") : "") + '"></div>' +
        '<div class="form-item"><label>主机指纹(可选,TOFU)</label><input class="input mono" id="nd-fp" placeholder="可用性检查后自动回填" value="' + (isEdit ? esc(node.fingerprint || "") : "") + '">' +
        '<div class="help">首次检查会回显服务器实际指纹,确认无误保存即可;入库后指纹漂移将拒绝连接(防劫持)。</div></div>',
      footer: '<button class="btn btn-plain" data-act="no">取 消</button>' +
        '<button class="btn btn-plain" data-act="check" id="nd-check-btn">' + I("pulse") + ' 可用性检查</button>' +
        '<button class="btn btn-primary" data-act="yes">' + (isEdit ? "保 存" : "添 加") + "</button>",
    });
    var collect = function(withPass) {
      return {
        id: isEdit ? node.id : "",
        name: qs("#nd-name", m.el).value.trim(),
        group: qs("#nd-group", m.el).value.trim(),
        host: qs("#nd-host", m.el).value.trim(),
        port: parseInt(qs("#nd-port", m.el).value, 10) || 22,
        user: qs("#nd-user", m.el).value.trim(),
        password: withPass ? qs("#nd-pass", m.el).value : "",
        fingerprint: qs("#nd-fp", m.el).value.trim(),
        desc: qs("#nd-desc", m.el).value.trim(),
      };
    };
    qs('[data-act="no"]', m.el).onclick = m.close;
    qs('[data-act="check"]', m.el).onclick = function() {
      var f = collect(true);
      if (!f.host || !f.user) { toast("请先填写主机与用户名", "error"); return; }
      self.checkDialog(f, function(res, fp) {
        // 检查完成回写指纹
        var fpInput = qs("#nd-fp", m.el);
        if (fpInput && fp) fpInput.value = fp;
        return fp;
      });
    };
    qs('[data-act="yes"]', m.el).onclick = async function() {
      var f = collect(true);
      if (!f.name || !f.host || !f.user) { toast("名称、主机、用户名不能为空", "error"); return; }
      if (!isEdit && !f.password) { toast("请填写 SSH 密码", "error"); return; }
      try {
        if (isEdit) {
          await api("/nodes/" + node.id, { method: "PUT", body: f });
          toast("已保存");
        } else {
          await api("/nodes", { method: "POST", body: f });
          toast("已添加,正在采集节点状态");
        }
        m.close();
        self.draw(el, true);
      } catch (e) { toast(e.message, "error"); }
    };
  },

  // 可用性检查小弹窗(1Panel 式:逐项打勾清单;openLayer 叠加在添加弹窗之上,不丢表单)
  checkDialog(f, onDone) {
    var m = openLayer({
      title: "可用性检查", width: 400,
      body:
        '<div class="nd-ck-list">' +
        '<div class="nd-ck" id="ck1"><span class="spinner spin-sm"></span> SSH 端口连通</div>' +
        '<div class="nd-ck" id="ck2"><span class="spinner spin-sm"></span> 登录认证</div>' +
        '<div class="nd-ck" id="ck3"><span class="spinner spin-sm"></span> 系统信息采集</div>' +
        '<div class="nd-ck" id="ck4"><span class="spinner spin-sm"></span> 坤面板识别</div>' +
        "</div>" +
        '<div class="nd-ck" id="ck-fp" style="display:none"></div>',
      footer: '<button class="btn btn-plain" data-act="no">关 闭</button>',
    });
    qs('[data-act="no"]', m.el).onclick = m.close;
    var mark = function(id, ok, text) {
      var el = qs("#" + id, m.el);
      if (!el) return;
      var label = el.textContent.replace(/^[\s\S]*?(\S.*)$/, "$1");
      el.className = "nd-ck " + (ok === false ? "bad" : ok === "warn" ? "" : "ok");
      el.innerHTML = (ok === false ? I("warn") : ok === "warn" ? I("info") : I("shield")) + " " + esc(label) + (text ? '<span class="nd-ck-note"> · ' + esc(text) + "</span>" : "");
    };
    api("/nodes/check", { method: "POST", body: f }).then(function(res) {
      var s = (res && res.snap) || {};
      var fp = (res && res.fingerprint) || "";
      if (s.online) {
        mark("ck1", true);
        setTimeout(function() { mark("ck2", true); }, 260);
        setTimeout(function() { mark("ck3", s.os ? true : "warn", s.os ? (s.hostname || "") + " · " + s.os + " · " + (s.cores || "?") + " 核" : "未取到系统信息"); }, 520);
        setTimeout(function() {
          mark("ck4", s.panel_installed ? true : "warn", s.panel_installed ? "已识别,端口 " + (s.panel_port || "?") : "未检测到(保存后可一键安装)");
        }, 780);
      } else {
        var err = s.error || "连接失败";
        var authFail = /auth|密码|password/i.test(err);
        mark("ck1", authFail ? true : false, authFail ? "" : err.slice(0, 60));
        setTimeout(function() { mark("ck2", false, authFail ? err.slice(0, 60) : ""); }, 260);
        setTimeout(function() { mark("ck3", "warn", "已跳过"); }, 520);
        setTimeout(function() { mark("ck4", "warn", "已跳过"); }, 780);
      }
      if (fp) {
        var fpEl = qs("#ck-fp", m.el);
        if (fpEl) {
          fpEl.style.display = "block";
          fpEl.className = "nd-ck";
          fpEl.innerHTML = I("key") + ' 主机指纹:<span class="mono">' + esc(fp) + '</span><span class="nd-ck-note"> · 已回填表单</span>';
        }
      }
      if (onDone) onDone(res, fp);
    }).catch(function(e) {
      ["ck1", "ck2", "ck3", "ck4"].forEach(function(id, i) {
        setTimeout(function() { mark(id, i === 0 ? false : "warn", i === 0 ? e.message.slice(0, 60) : "已跳过"); }, i * 260);
      });
    });
  },
};

