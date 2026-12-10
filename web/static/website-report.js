"use strict";

const WebsiteReport = (() => {
  const tabs = [
    ["overview", "概览"], ["sites", "网站列表"], ["ip", "IP / 地区"],
    ["clients", "客户端统计"], ["traffic", "URI / 来源"],
    ["error", "错误日志"], ["access", "网站日志"],
  ];
  const periods = [["today", "今日"], ["yesterday", "昨日"], ["7d", "近 7 天"], ["30d", "近 30 天"], ["custom", "自定义"]];
  const openGeoIPRelease = "https://github.com/opengeoip/databases/releases/latest";
  const number = new Intl.NumberFormat("zh-CN");
  const fmt = n => number.format(n || 0);
  const dateTime = t => t ? t.slice(0, 19).replace("T", " ") : "—";
  const textCell = value => '<span class="wr-cell" title="' + esc(value || "") + '">' + esc(value || "—") + '</span>';

  function rankTable(title, rank, header) {
    return '<section class="wr-card"><h4>' + esc(title) + '</h4>' +
      tableHTML([
        {title: header, render: r => textCell(r.key)},
        {title: "请求", width: "95px", render: r => fmt(r.count)},
        {title: "发送流量", width: "110px", render: r => fmtBytes(r.bytes)},
      ], rank, "暂无数据") + '</section>';
  }

  function chart(canvas, points, metric, indicator) {
    const ctx = canvas.getContext("2d");
    if (!ctx || !points.length) return () => {};
    const count = points.length, w = () => canvas.clientWidth || 450;
    const fmtValue = metric === "bytes" ? fmtBytes : fmt;
    const colors = getComputedStyle(canvas);
    const valueAt = p => metric === "errors" ? p.errors_4xx + p.errors_5xx : p[metric];
    const values = points.map(valueAt);
    const ceiling = Math.max(1, ...values);
    const pad = {left: 70, right: 18, top: 15, bottom: 34};
    const h = 220, plotHeight = h - pad.top - pad.bottom;
    const x = i => pad.left + (w() - pad.left - pad.right) * (count === 1 ? .5 : i / (count - 1));
    const y = n => pad.top + plotHeight * (1 - n / ceiling);
    const label = point => point.time.slice(5, 10) + " " + point.time.slice(11, 16);
    function draw(active = -1) {
      const width = w(), ratio = window.devicePixelRatio || 1;
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(h * ratio);
      ctx.scale(ratio, ratio);
      ctx.font = "12px sans-serif";
      ctx.fillStyle = colors.getPropertyValue("--text-2");
      ctx.strokeStyle = colors.getPropertyValue("--border");
      ctx.textAlign = "right";
      for (let i = 0; i <= 4; i++) {
        const value = Math.round(ceiling * i / 4);
        const row = pad.top + plotHeight * (1 - i / 4);
        ctx.beginPath();
        ctx.moveTo(pad.left, row);
        ctx.lineTo(width - pad.right, row);
        ctx.stroke();
        ctx.fillText(fmtValue(value), pad.left - 8, row + 4);
      }
      const step = Math.max(1, Math.ceil(count / (width < 550 ? 3 : 7)));
      ctx.textAlign = "center";
      for (let i = 0; i < count; i += step) {
        const stamp = points[i].time;
        ctx.fillText(count <= 48 ? stamp.slice(11, 16) : stamp.slice(5, 10), x(i), h - 13);
      }
      ctx.strokeStyle = colors.getPropertyValue("--primary");
      ctx.lineWidth = 2.5;
      ctx.beginPath();
      values.forEach((value, i) => i ? ctx.lineTo(x(i), y(value)) : ctx.moveTo(x(i), y(value)));
      ctx.stroke();
      if (active >= 0 || count === 1) {
        const i = Math.max(0, active);
        ctx.fillStyle = ctx.strokeStyle;
        ctx.beginPath();
        ctx.arc(x(i), y(values[i]), 4, 0, Math.PI * 2);
        ctx.fill();
      }
      indicator.textContent = active >= 0 ? label(points[active]) + " · " + fmtValue(values[active]) : "";
    }
    canvas.onpointermove = event => {
      const fraction = (event.offsetX - pad.left) / Math.max(1, w() - pad.left - pad.right);
      draw(Math.max(0, Math.min(count - 1, Math.round(fraction * (count - 1)))));
    };
    canvas.onpointerleave = () => draw();
    draw();
    const observer = new ResizeObserver(() => draw());
    observer.observe(canvas);
    return () => observer.disconnect();
  }

  function open(initialSite = "") {
    const m = modal({
      title: "网站监控报表", width: 1300,
      body: '<div class="website-report"><div class="wr-toolbar">' +
        '<label>站点<select class="select" data-wr-site><option value="">全部站点</option></select></label>' +
        '<label>时间<select class="select" data-wr-period>' +
        periods.map(([key, label]) => '<option value="' + key + '">' + label + '</option>').join("") +
        '</select></label><div class="wr-dates" data-wr-dates hidden>' +
        '<label>开始<input class="input" type="date" data-wr-from></label><label>结束<input class="input" type="date" data-wr-to></label>' +
        '<button type="button" class="btn btn-sm btn-primary" data-wr-apply>查询</button></div></div>' +
        '<div class="hub-tabs wr-tabs" role="tablist" aria-label="网站监控报表">' +
        tabs.map(([key, label]) => '<button type="button" class="hub-tab" role="tab" data-wr-tab="' + key + '">' + label + '</button>').join("") +
        '</div><div data-wr-view role="tabpanel" class="wr-view"></div></div>',
      footer: '<button type="button" class="btn btn-plain" data-wr-refresh>' + I("refresh") + ' 刷新</button>' +
        '<button type="button" class="btn btn-primary" data-wr-close>关闭</button>',
      onClose: () => { sequence++; activeCall?.abort(); stopChart(); },
    });
    const panel = qs(".website-report", m.el);
    const view = qs("[data-wr-view]", panel), sitesSelect = qs("[data-wr-site]", panel);
    const periodSelect = qs("[data-wr-period]", panel), custom = qs("[data-wr-dates]", panel);
    const from = qs("[data-wr-from]", panel), to = qs("[data-wr-to]", panel);
    let tab = "overview", site = initialSite, period = "today", range = {};
    let sites = [], sequence = 0, stopChart = () => {}, activeCall;
    const cached = new Map();
    let filters = {search: "", status: ""}, cursors = [""];
    const siteTitle = row => (row.name || row.domain || row.id) + (row.port ? " · " + row.port : "");
    const siteName = id => {
      const target = sites.find(row => row.id === id);
      return target ? siteTitle(target) : id;
    };

    function parameters(scope) {
      const p = new URLSearchParams({period});
      if (scope) p.set("site_id", scope);
      if (period === "custom") {
        p.set("from", range.from);
        p.set("to", range.to);
      }
      return p;
    }
    function resetLogs() {
      filters = {search: "", status: ""};
      cursors = [""];
    }
    function updateSites(list) {
      sites = list;
      sitesSelect.replaceChildren(new Option("全部站点", ""));
      for (const row of list) sitesSelect.add(new Option(siteTitle(row), row.id));
      sitesSelect.value = site;
    }
    function detail(row) {
      const d = openLayer({
        title: "日志详情 · " + siteName(row.site_id), width: 800,
        body: '<pre class="log-pre wr-log-detail"></pre>',
        footer: '<button type="button" class="btn btn-plain" data-wr-detail-close>关闭</button>',
      });
      qs("pre", d.el).textContent = [dateTime(row.time), row.level || ((row.method || "—") + " " + (row.uri || "—")),
        row.message || "", row.ip ? "IP " + row.ip : "", row.status ? "HTTP " + row.status + " · " + fmtBytes(row.bytes) : "",
        row.referer && row.referer !== "-" ? "来源 " + row.referer : "", row.agent && row.agent !== "-" ? "User-Agent " + row.agent : ""].filter(Boolean).join("\n");
      qs("[data-wr-detail-close]", d.el).onclick = d.close;
    }
    function drawLogs(data) {
      const access = tab === "access";
      const cols = [{title: "时间", width: "165px", render: r => dateTime(r.time)}];
      if (!site) cols.push({title: "站点", width: "145px", render: r => textCell(siteName(r.site_id))});
      if (access) {
        cols.push({title: "IP", width: "145px", render: r => textCell(r.ip)},
          {title: "请求", render: r => textCell(((r.method || "") + " " + (r.uri || "")).trim())},
          {title: "状态码", width: "85px", render: r => r.status},
          {title: "发送流量", width: "100px", render: r => fmtBytes(r.bytes)});
      } else {
        cols.push({title: "级别", width: "95px", render: r => esc(r.level)}, {title: "错误", render: r => textCell(r.message)});
      }
      cols.push({title: "操作", width: "80px", render: r => '<button type="button" class="btn btn-xs btn-plain" data-wr-detail="' + data.items.indexOf(r) + '">详情</button>'});
      view.innerHTML = '<form class="wr-log-tools" data-wr-log-search>' +
        '<input class="input" aria-label="搜索日志" name="search" maxlength="256" placeholder="' + (access ? "搜索 IP、请求或来源" : "搜索错误日志") + '" value="' + esc(filters.search) + '">' +
        (access ? '<select class="select" name="status" aria-label="HTTP 状态码"><option value="">全部状态码</option>' +
          ["2xx", "3xx", "4xx", "5xx", "403", "404", "429", "500", "502", "503", "504"].map(code => '<option value="' + code + '"' +
            (filters.status === code ? " selected" : "") + '>' + code + '</option>').join("") + '</select>' : "") +
        '<button type="submit" class="btn btn-sm btn-primary">搜索</button></form>' +
        tableHTML(cols, data.items, "暂无匹配日志", "logs") +
        '<div class="wr-pager"><span>共 ' + fmt(data.total) + ' 条 · 第 ' + cursors.length + ' 页</span>' +
        '<button type="button" class="btn btn-sm btn-plain" data-wr-prev' + (cursors.length === 1 ? " disabled" : "") + '>上一页</button>' +
        '<button type="button" class="btn btn-sm btn-plain" data-wr-next' + (data.next ? "" : " disabled") + '>下一页</button></div>';
      const form = qs("[data-wr-log-search]", view);
      form.onsubmit = event => {
        event.preventDefault();
        filters = {search: form.elements.search.value.trim(), status: form.elements.status?.value || ""};
        cursors = [""];
        load();
      };
      if (form.elements.status) form.elements.status.onchange = () => form.requestSubmit();
      qs("[data-wr-prev]", view).onclick = () => { if (cursors.length > 1) { cursors.pop(); load(); } };
      qs("[data-wr-next]", view).onclick = () => { if (data.next) { cursors.push(data.next); load(); } };
      qsa("[data-wr-detail]", view).forEach(btn => btn.onclick = () => detail(data.items[Number(btn.dataset.wrDetail)]));
    }

    function overview(report) {
      const s = report.total;
      view.innerHTML = '<div class="wr-metrics">' + [
        ["请求", fmt(s.requests)], ["独立 IP", fmt(s.unique_ips)], ["发送流量", fmtBytes(s.bytes)],
        ["4xx", fmt(s.errors_4xx)], ["5xx", fmt(s.errors_5xx)],
      ].map(([label, value]) => '<div><span>' + label + '</span><strong>' + value + '</strong></div>').join("") + '</div>' +
        '<section class="wr-card"><div class="wr-section-head"><h4>访问趋势</h4>' +
        '<span data-wr-indicator class="help"></span><select class="select" data-wr-metric aria-label="趋势指标">' +
        '<option value="requests">请求</option><option value="bytes">发送流量</option><option value="errors">4xx / 5xx</option></select></div>' +
        '<canvas class="wr-chart" role="img" aria-label="访问趋势图"></canvas>' +
        (report.first_record ? '<p class="help">记录时间 ' + dateTime(report.first_record) + ' 至 ' + dateTime(report.last_record) + '</p>' : '') +
        '</section>' +
        rankTable("HTTP 状态码", report.status, "状态码");
      const select = qs("[data-wr-metric]", view);
      const redraw = () => {
        stopChart();
        stopChart = chart(qs("canvas", view), report.trend, select.value, qs("[data-wr-indicator]", view));
      };
      select.onchange = redraw;
      redraw();
    }

    function drawReport(data) {
      const report = data.report;
      switch (tab) {
        case "overview":
          overview(report);
          break;
        case "sites": {
          const byID = new Map(report.sites.map(row => [row.site_id, row]));
          const list = sites.map(row => ({...row, ...(byID.get(row.id) || {})}));
          list.sort((a, b) => (b.requests || 0) - (a.requests || 0));
          view.innerHTML = tableHTML([
            {title: "网站", render: r => textCell(r.name || r.domain || r.id)},
            {title: "绑定域名", render: r => textCell(r.domain)},
            {title: "端口", render: r => r.port || "—"},
            {title: "请求", render: r => fmt(r.requests)},
            {title: "独立 IP", render: r => fmt(r.unique_ips)},
            {title: "发送流量", render: r => fmtBytes(r.bytes)},
            {title: "4xx / 5xx", render: r => fmt(r.errors_4xx) + " / " + fmt(r.errors_5xx)},
            {title: "操作", width: "95px", render: r => '<button type="button" class="btn btn-sm btn-plain" data-wr-open="' + esc(r.id) + '">查看报表</button>'},
          ], list, "暂无站点", "globe");
          qsa("[data-wr-open]", view).forEach(btn => btn.onclick = () => {
            site = btn.dataset.wrOpen;
            sitesSelect.value = site;
            tab = "overview";
            resetLogs();
            load();
          });
          break;
        }
        case "ip":
          view.innerHTML = '<div class="wr-section-head wr-geo"><div><p class="help" data-wr-geo-status role="status">' +
            (data.geo_ready ? "使用本地 MMDB 地区库统计" : "下载后直接导入 .mmdb 文件，即可统计公网 IP 地区。") + '</p>' +
            '<div class="wr-geo-downloads help"><span>OpenGeoIP 免注册下载</span>' +
            `<a href="${openGeoIPRelease}/download/opengeoip-city.mmdb" target="_blank" rel="noopener noreferrer">City 城市库</a>` +
            `<a href="${openGeoIPRelease}/download/opengeoip-country.mmdb" target="_blank" rel="noopener noreferrer">Country 国家库</a>` +
            `<a href="${openGeoIPRelease}" target="_blank" rel="noopener noreferrer">发布页与校验文件</a></div></div>` +
            '<label class="btn btn-sm btn-plain">' + (data.geo_ready ? "更新地区库" : "导入地区库") +
            '<input type="file" accept=".mmdb" data-wr-geo aria-label="导入 MMDB 地区库"></label></div>' +
            '<div class="wr-grid">' + rankTable("地区排行", report.regions, "地区") +
            '<section class="wr-card"><h4>IP 排行</h4>' + tableHTML([
              {title: "IP", render: r => textCell(r.ip)}, {title: "地区", render: r => textCell(r.region)},
              {title: "请求", render: r => fmt(r.count)}, {title: "发送流量", render: r => fmtBytes(r.bytes)},
            ], report.ips, "暂无访问记录") + '</section></div>';
          qs("[data-wr-geo]", view).onchange = async function() {
            if (!this.files.length) return;
            const form = new FormData();
            form.set("file", this.files[0]);
            const hint = qs("[data-wr-geo-status]", view);
            this.disabled = true;
            hint.textContent = "正在导入地区库…";
            try {
              await api("/websites/report/geoip", {method: "POST", body: form, timeout: 180000});
              cached.clear();
              toast("地区库已导入");
              if (panel.isConnected) load();
            } catch (err) {
              toast(err.message, "error");
              if (panel.isConnected) load();
            }
          };
          break;
        case "clients":
          view.innerHTML = '<div class="wr-grid">' + rankTable("浏览器", report.browsers, "浏览器") +
            rankTable("操作系统", report.systems, "系统") + rankTable("设备", report.devices, "设备") + '</div>';
          break;
        case "traffic":
          view.innerHTML = '<div class="wr-grid">' + rankTable("访问路径", report.uris, "URI") +
            rankTable("访问来源", report.referers, "来源域名") + '</div>';
          break;
      }
      if (data.shared_history) {
        view.insertAdjacentHTML("afterbegin", '<p class="help wr-note">多个站点共用的旧日志无法按站点归属，因此未计入报表。</p>');
      }
    }

    async function load() {
      const id = ++sequence;
      activeCall?.abort();
      const logView = tab === "error" || tab === "access";
      stopChart();
      stopChart = () => {};
      qsa("[data-wr-tab]", panel).forEach(btn => {
        const chosen = btn.dataset.wrTab === tab;
        btn.classList.toggle("active", chosen);
        btn.setAttribute("aria-selected", String(chosen));
      });
      sitesSelect.disabled = tab === "sites";
      const params = parameters(tab === "sites" ? "" : site);
      const key = params.toString();
      const cachedReport = logView ? null : cached.get(key);
      if (cachedReport && Date.now() - cachedReport.at < 15000) {
        view.removeAttribute("aria-busy");
        drawReport(cachedReport.data);
        return;
      }
      view.innerHTML = skeletonTable(6, 4);
      view.setAttribute("aria-busy", "true");
      const controller = new AbortController();
      activeCall = controller;
      try {
        if (logView) {
          params.set("kind", tab);
          if (filters.search) params.set("search", filters.search);
          if (filters.status) params.set("status", filters.status);
          if (cursors.at(-1)) params.set("before", cursors.at(-1));
          const response = await api("/websites/report/logs?" + params, {timeout: 50000, signal: controller.signal});
          if (id === sequence && panel.isConnected) drawLogs(response);
        } else {
          const response = await api("/websites/report?" + params, {timeout: 50000, signal: controller.signal});
          if (id !== sequence || !panel.isConnected) return;
          if (cached.size >= 12) cached.delete(cached.keys().next().value);
          cached.set(key, {data: response, at: Date.now()});
          updateSites(response.sites);
          if (!from.value || period !== "custom") {
            from.value = response.from;
            to.value = response.to;
          }
          drawReport(response);
        }
      } catch (err) {
        if (id === sequence && panel.isConnected) view.innerHTML = emptyState("warn", "加载报表失败", err.message);
      } finally {
        if (activeCall === controller) activeCall = null;
        if (id === sequence) view.removeAttribute("aria-busy");
      }
    }

    sitesSelect.onchange = () => { site = sitesSelect.value; resetLogs(); load(); };
    periodSelect.onchange = () => {
      custom.hidden = periodSelect.value !== "custom";
      if (!custom.hidden) return;
      period = periodSelect.value;
      resetLogs();
      load();
    };
    qs("[data-wr-apply]", panel).onclick = () => {
      if (!from.value || !to.value || from.value > to.value) {
        toast("请选择有效的开始和结束日期", "error");
        return;
      }
      period = "custom";
      range = {from: from.value, to: to.value};
      resetLogs();
      load();
    };
    qsa("[data-wr-tab]", panel).forEach(btn => btn.onclick = () => {
      if (tab === btn.dataset.wrTab) return;
      tab = btn.dataset.wrTab;
      resetLogs();
      load();
    });
    qs("[data-wr-refresh]", m.el).onclick = () => { cached.clear(); cursors = [""]; load(); };
    qs("[data-wr-close]", m.el).onclick = m.close;
    load();
  }

  return {open};
})();
