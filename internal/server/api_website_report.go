package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"kunpanel/internal/config"
	"kunpanel/internal/websites"
	"kunpanel/internal/webstat"
)

type websiteReportSite struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
	Port   int    `json:"port"`
}

func websiteReportWindow(values url.Values, now time.Time) (webstat.ReportWindow, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	window := webstat.ReportWindow{Start: today, End: today.AddDate(0, 0, 1)}
	switch values.Get("period") {
	case "", "today":
	case "yesterday":
		window.Start, window.End = today.AddDate(0, 0, -1), today
	case "7d":
		window.Start = today.AddDate(0, 0, -6)
	case "30d":
		window.Start = today.AddDate(0, 0, -29)
	case "custom":
		start, startErr := time.ParseInLocation(time.DateOnly, values.Get("from"), now.Location())
		end, endErr := time.ParseInLocation(time.DateOnly, values.Get("to"), now.Location())
		if startErr != nil || endErr != nil || end.Before(start) || end.After(today) || end.After(start.AddDate(0, 0, 365)) {
			return window, fmt.Errorf("请选择有效日期，查询范围最多 366 天")
		}
		window.Start, window.End = start, end.AddDate(0, 0, 1)
	default:
		return window, fmt.Errorf("不支持的统计周期")
	}
	return window, nil
}

func websiteReportArchive() string {
	return filepath.Join(config.DataDir(), "websites", "logs", "archive")
}

func websiteReportGeoFile() string {
	return filepath.Join(config.DataDir(), "websites", "report", "geoip.mmdb")
}

func reportFeeds(sites []websites.ReportSite, selected, kind string) []webstat.ReportFeed {
	var out []webstat.ReportFeed
	for _, site := range sites {
		if selected != "" && site.ID != selected {
			continue
		}
		paths := site.Access
		if kind == "error" {
			paths = site.Errors
		}
		for _, path := range paths {
			out = append(out, webstat.ReportFeed{SiteID: site.ID, Path: path})
		}
	}
	return out
}

var websiteReportSlots = make(chan struct{}, 2)

func websiteReportQuery(w http.ResponseWriter, r *http.Request) ([]websites.ReportSite, string, webstat.ReportWindow, bool) {
	window, err := websiteReportWindow(r.URL.Query(), time.Now())
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return nil, "", window, false
	}
	selected := r.URL.Query().Get("site_id")
	if selected != "" {
		if _, ok := safeID(selected); !ok {
			Fail(w, http.StatusBadRequest, "网站标识无效")
			return nil, "", window, false
		}
	}
	sites, err := websites.ReportSites()
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return nil, "", window, false
	}
	if selected != "" && !slices.ContainsFunc(sites, func(site websites.ReportSite) bool { return site.ID == selected }) {
		Fail(w, http.StatusNotFound, "站点不存在")
		return nil, "", window, false
	}
	return sites, selected, window, true
}

func (s *Server) handleWebsiteReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sites, selected, window, ok := websiteReportQuery(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	select {
	case websiteReportSlots <- struct{}{}:
		defer func() { <-websiteReportSlots }()
	case <-ctx.Done():
		Fail(w, http.StatusServiceUnavailable, "统计查询超时，请缩短日期范围")
		return
	}
	geo, _ := webstat.OpenReportGeo(websiteReportGeoFile())
	if geo != nil {
		defer geo.Close()
	}
	report, err := webstat.BuildSiteReport(ctx, websiteReportArchive(), window, reportFeeds(sites, selected, "access"), func(ip string) string {
		return webstat.ReportRegion(geo, ip)
	})
	if err != nil {
		writeWebsiteReportError(w, err)
		return
	}
	options := make([]websiteReportSite, 0, len(sites))
	shared := false
	for _, site := range sites {
		options = append(options, websiteReportSite{ID: site.ID, Name: site.Alias, Domain: site.Domain, Port: site.Port})
		if selected == "" || selected == site.ID {
			shared = shared || site.SharedHistory
		}
	}
	OK(w, map[string]any{
		"report": report, "sites": options, "geo_ready": geo != nil, "shared_history": shared,
		"from": window.Start.Format(time.DateOnly), "to": window.End.AddDate(0, 0, -1).Format(time.DateOnly),
	})
}

var reportHTTPStatus = regexp.MustCompile(`^[1-5](?:[0-9]{2}|xx)$`)

func (s *Server) handleWebsiteReportLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	values := r.URL.Query()
	query := webstat.ReportLogQuery{Kind: values.Get("kind"), Search: values.Get("search"), Status: values.Get("status"), Before: values.Get("before")}
	if (query.Kind != "access" && query.Kind != "error") || len(query.Search) > 256 ||
		(query.Status != "" && (query.Kind == "error" || !reportHTTPStatus.MatchString(query.Status))) {
		Fail(w, http.StatusBadRequest, "日志筛选参数无效")
		return
	}
	sites, selected, window, ok := websiteReportQuery(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	select {
	case websiteReportSlots <- struct{}{}:
		defer func() { <-websiteReportSlots }()
	case <-ctx.Done():
		Fail(w, http.StatusServiceUnavailable, "日志查询超时，请缩短日期范围")
		return
	}
	page, err := webstat.BuildReportLogPage(ctx, websiteReportArchive(), window, reportFeeds(sites, selected, query.Kind), query)
	if err != nil {
		writeWebsiteReportError(w, err)
		return
	}
	OK(w, page)
}

func writeWebsiteReportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, webstat.ErrReportCursor):
		Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		Fail(w, http.StatusServiceUnavailable, "查询超时，请缩短日期范围")
	default:
		Fail(w, http.StatusInternalServerError, "读取网站日志失败: "+err.Error())
	}
}

func (s *Server) handleWebsiteReportGeo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, webstat.MaxReportGeoFile+(1<<20))
	file, _, err := r.FormFile("file")
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, "请选择 MMDB 地区库，文件最大 96 MiB")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, webstat.MaxReportGeoFile+1))
	if err != nil || len(data) > webstat.MaxReportGeoFile {
		Fail(w, http.StatusBadRequest, "无法读取 MMDB 地区库，文件最大 96 MiB")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := webstat.StoreReportGeo(ctx, websiteReportGeoFile(), data); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]bool{"geo_ready": true})
}
