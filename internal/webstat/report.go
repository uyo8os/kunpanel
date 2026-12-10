package webstat

import (
	"context"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type SiteTraffic struct {
	SiteID    string `json:"site_id"`
	Requests  int    `json:"requests"`
	UniqueIPs int    `json:"unique_ips"`
	Bytes     int64  `json:"bytes"`
	Errors4xx int    `json:"errors_4xx"`
	Errors5xx int    `json:"errors_5xx"`
}

type ReportPeriod struct {
	Time      time.Time `json:"time"`
	Requests  int       `json:"requests"`
	Bytes     int64     `json:"bytes"`
	Errors4xx int       `json:"errors_4xx"`
	Errors5xx int       `json:"errors_5xx"`
}

type ReportIP struct {
	IP     string `json:"ip"`
	Region string `json:"region"`
	Count  int    `json:"count"`
	Bytes  int64  `json:"bytes"`
}

type SiteReport struct {
	Total       SiteTraffic    `json:"total"`
	Sites       []SiteTraffic  `json:"sites"`
	Trend       []ReportPeriod `json:"trend"`
	Status      []Rank         `json:"status"`
	IPs         []ReportIP     `json:"ips"`
	Regions     []Rank         `json:"regions"`
	Browsers    []Rank         `json:"browsers"`
	Systems     []Rank         `json:"systems"`
	Devices     []Rank         `json:"devices"`
	URIs        []Rank         `json:"uris"`
	Referers    []Rank         `json:"referers"`
	FirstRecord *time.Time     `json:"first_record"`
	LastRecord  *time.Time     `json:"last_record"`
}

var combinedReportLog = regexp.MustCompile(`^(\S+) \S+ \S+ \[([^\]]+)\] "([^"]*)" (\d{3}) (\d+|-)(?: "([^"]*)" "([^"]*)")?`)

type ReportLogEntry struct {
	Time    time.Time `json:"time"`
	SiteID  string    `json:"site_id"`
	IP      string    `json:"ip,omitempty"`
	Method  string    `json:"method,omitempty"`
	URI     string    `json:"uri,omitempty"`
	Status  int       `json:"status,omitempty"`
	Bytes   int64     `json:"bytes"`
	Referer string    `json:"referer,omitempty"`
	Agent   string    `json:"agent,omitempty"`
	Level   string    `json:"level,omitempty"`
	Message string    `json:"message,omitempty"`
}

func parseReportAccess(line string) (ReportLogEntry, bool) {
	fields := combinedReportLog.FindStringSubmatch(line)
	if fields == nil {
		return ReportLogEntry{}, false
	}
	stamp, err := time.Parse("02/Jan/2006:15:04:05 -0700", fields[2])
	if err != nil {
		return ReportLogEntry{}, false
	}
	status, _ := strconv.Atoi(fields[4])
	bytes, _ := strconv.ParseInt(fields[5], 10, 64)
	method, target, _ := strings.Cut(fields[3], " ")
	uri, _, _ := strings.Cut(target, " ")
	if method == "-" {
		method = ""
	}
	if ip := net.ParseIP(fields[1]); ip != nil {
		fields[1] = ip.String()
	} else {
		fields[1] = ""
	}
	return ReportLogEntry{Time: stamp, IP: fields[1], Method: method, URI: uri, Status: status, Bytes: bytes,
		Referer: fields[6], Agent: fields[7]}, true
}

func reportContains(window ReportWindow, stamp time.Time) bool {
	return !stamp.Before(window.Start) && stamp.Before(window.End)
}

func addTraffic(t *SiteTraffic, entry ReportLogEntry) {
	t.Requests++
	t.Bytes += entry.Bytes
	switch entry.Status / 100 {
	case 4:
		t.Errors4xx++
	case 5:
		t.Errors5xx++
	}
}

func countRank(ranks map[string]Rank, name string, count int, bytes int64) {
	r := ranks[name]
	r.Key = name
	r.Count += count
	r.Bytes += bytes
	ranks[name] = r
}

func sortRanks(ranks map[string]Rank, limit int) []Rank {
	list := make([]Rank, 0, len(ranks))
	for _, row := range ranks {
		list = append(list, row)
	}
	sort.Slice(list, func(a, b int) bool {
		if list[a].Count == list[b].Count {
			return list[a].Key < list[b].Key
		}
		return list[a].Count > list[b].Count
	})
	return list[:min(len(list), limit)]
}

func reportURI(uri string) string {
	if strings.HasPrefix(uri, "https://") || strings.HasPrefix(uri, "http://") {
		if u, err := url.Parse(uri); err == nil {
			uri = u.EscapedPath()
		}
	}
	uri, _, _ = strings.Cut(uri, "?")
	if uri == "" {
		return "—"
	}
	return uri
}

func reportReferer(raw string) string {
	if raw == "" || raw == "-" {
		return "无来源"
	}
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		return strings.ToLower(u.Hostname())
	}
	return "其他来源"
}

func clientReport(agent string) (browser, system, device string) {
	ua := strings.ToLower(agent)
	browser, system, device = "其他", "其他", "未知设备"
	if ua == "" || ua == "-" {
		return
	}
	switch {
	case strings.Contains(ua, "ipad") || strings.Contains(ua, "iphone") || strings.Contains(ua, "ipod"):
		system, device = "iOS", "移动设备"
		if strings.Contains(ua, "ipad") {
			device = "平板"
		}
	case strings.Contains(ua, "android"):
		system, device = "Android", "平板"
		if strings.Contains(ua, "mobile") {
			device = "移动设备"
		}
	case strings.Contains(ua, "windows"):
		system, device = "Windows", "桌面"
	case strings.Contains(ua, "macintosh") || strings.Contains(ua, "mac os"):
		system, device = "macOS", "桌面"
	case strings.Contains(ua, "cros"):
		system, device = "ChromeOS", "桌面"
	case strings.Contains(ua, "linux"):
		system, device = "Linux", "桌面"
	}
	switch {
	case strings.Contains(ua, "bot") || strings.Contains(ua, "spider") || strings.Contains(ua, "crawler"):
		browser, device = "爬虫", "爬虫"
	case strings.Contains(ua, "micromessenger/"):
		browser = "微信"
	case strings.Contains(ua, "edg/") || strings.Contains(ua, "edga/") || strings.Contains(ua, "edgios/") || strings.Contains(ua, "edge/"):
		browser = "Edge"
	case strings.Contains(ua, "opr/") || strings.Contains(ua, "opera/"):
		browser = "Opera"
	case strings.Contains(ua, "firefox/") || strings.Contains(ua, "fxios/"):
		browser = "Firefox"
	case strings.Contains(ua, "chrome/") || strings.Contains(ua, "crios/"):
		browser = "Chrome"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	case strings.Contains(ua, "msie ") || strings.Contains(ua, "trident/"):
		browser = "Internet Explorer"
	}
	return
}

func reportPeriodStart(t time.Time, daily bool) time.Time {
	y, m, d := t.Date()
	if daily {
		return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	}
	return t.Add(-time.Duration(t.Minute())*time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
}

func BuildSiteReport(ctx context.Context, archive string, window ReportWindow, feeds []ReportFeed, lookup func(string) string) (SiteReport, error) {
	var out SiteReport
	ips := make(map[string]Rank)
	status, uris, referers := make(map[string]Rank), make(map[string]Rank), make(map[string]Rank)
	browsers, systems, devices := make(map[string]Rank), make(map[string]Rank), make(map[string]Rank)
	sites := make(map[string]*SiteTraffic)
	siteIPs := make(map[string]map[string]bool)
	times := make(map[time.Time]int)
	daily := window.End.Sub(window.Start) > 48*time.Hour
	for t := reportPeriodStart(window.Start, daily); t.Before(window.End); {
		times[t] = len(out.Trend)
		out.Trend = append(out.Trend, ReportPeriod{Time: t})
		if daily {
			t = t.AddDate(0, 0, 1)
		} else {
			t = t.Add(time.Hour)
		}
	}
	err := walkReportLines(ctx, archive, window, feeds, func(feed ReportFeed, _ string, _ int64, line string) {
		entry, ok := parseReportAccess(line)
		if !ok || !reportContains(window, entry.Time) {
			return
		}
		if out.FirstRecord == nil || entry.Time.Before(*out.FirstRecord) {
			out.FirstRecord = &entry.Time
		}
		if out.LastRecord == nil || entry.Time.After(*out.LastRecord) {
			out.LastRecord = &entry.Time
		}
		addTraffic(&out.Total, entry)
		site := sites[feed.SiteID]
		if site == nil {
			site = &SiteTraffic{SiteID: feed.SiteID}
			sites[feed.SiteID] = site
			siteIPs[feed.SiteID] = make(map[string]bool)
		}
		addTraffic(site, entry)
		if entry.IP != "" {
			countRank(ips, entry.IP, 1, entry.Bytes)
			siteIPs[feed.SiteID][entry.IP] = true
		}
		bucket := reportPeriodStart(entry.Time.In(window.Start.Location()), daily)
		if i, ok := times[bucket]; ok {
			out.Trend[i].Requests++
			out.Trend[i].Bytes += entry.Bytes
			switch entry.Status / 100 {
			case 4:
				out.Trend[i].Errors4xx++
			case 5:
				out.Trend[i].Errors5xx++
			}
		}
		countRank(status, strconv.Itoa(entry.Status), 1, entry.Bytes)
		countRank(uris, reportURI(entry.URI), 1, entry.Bytes)
		countRank(referers, reportReferer(entry.Referer), 1, entry.Bytes)
		browser, system, device := clientReport(entry.Agent)
		countRank(browsers, browser, 1, entry.Bytes)
		countRank(systems, system, 1, entry.Bytes)
		countRank(devices, device, 1, entry.Bytes)
	})
	if err != nil {
		return SiteReport{}, err
	}
	out.Total.UniqueIPs = len(ips)
	out.Sites = make([]SiteTraffic, 0, len(sites))
	for _, site := range sites {
		site.UniqueIPs = len(siteIPs[site.SiteID])
		out.Sites = append(out.Sites, *site)
	}
	regions := make(map[string]Rank)
	rankedIPs := sortRanks(ips, len(ips))
	out.IPs = make([]ReportIP, 0, min(len(rankedIPs), 100))
	for _, ip := range rankedIPs {
		if err := ctx.Err(); err != nil {
			return SiteReport{}, err
		}
		region := lookup(ip.Key)
		countRank(regions, region, ip.Count, ip.Bytes)
		if len(out.IPs) < 100 {
			out.IPs = append(out.IPs, ReportIP{IP: ip.Key, Region: region, Count: ip.Count, Bytes: ip.Bytes})
		}
	}
	out.Status = sortRanks(status, len(status))
	out.Regions = sortRanks(regions, 100)
	out.Browsers, out.Systems, out.Devices = sortRanks(browsers, 30), sortRanks(systems, 30), sortRanks(devices, 30)
	out.URIs, out.Referers = sortRanks(uris, 100), sortRanks(referers, 100)
	return out, nil
}
