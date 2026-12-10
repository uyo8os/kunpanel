package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"kunpanel/internal/websites"
)

type WafLogQuery struct {
	Page, PageSize int
	Before         int64
	IP, Rule       string
	SiteID         string
}

type WafLogType struct {
	Rule  string `json:"rule"`
	Label string `json:"label"`
}

type WafLogPage struct {
	Items    []WafLogEntry `json:"items"`
	Types    []WafLogType  `json:"types"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
	Before   int64         `json:"before"`
}

// QueryWafLogs counts all matching records in the retention window and decodes
// full request details only for the requested page.
func QueryWafLogs(ctx context.Context, query WafLogQuery) (WafLogPage, error) {
	var legacyHostMatches func(string) bool
	if query.SiteID != "" {
		sites, err := websites.List()
		if err != nil {
			return WafLogPage{}, err
		}
		legacyHostMatches = matchLegacyWafSite(query.SiteID, sites)
	}
	return queryWafLogs(ctx, query, time.Now(), legacyHostMatches)
}

func queryWafLogs(ctx context.Context, query WafLogQuery, now time.Time, legacyHostMatches func(string) bool) (WafLogPage, error) {
	pageSize := query.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	pageSize = min(pageSize, 200)
	page := min(max(query.Page, 1), math.MaxInt/pageSize)
	offset := (page - 1) * pageSize
	cutoff := now.Add(-24 * time.Hour)
	// An exclusive second keeps concurrent log appends out of later pages.
	before := query.Before
	if before <= cutoff.Unix() || before > now.Unix() {
		before = now.Unix()
	}
	result := WafLogPage{
		Items: make([]WafLogEntry, 0, pageSize), Types: []WafLogType{},
		Page: page, PageSize: pageSize, Before: before,
	}
	ip := strings.ToLower(strings.TrimSpace(query.IP))
	types := make(map[string]bool)
	buf := make([]byte, 64<<10)
	err := walkWafLogFiles(func(file *os.File, size int64) error {
		return reverseWafLogLines(ctx, file, size, buf, func(line []byte) {
			var event wafLogEvent
			if len(line) == 0 || json.Unmarshal(line, &event) != nil || event.Rule == "" {
				return
			}
			t := wafLogTime(event.Time)
			if t.Before(cutoff) || t.Unix() >= before {
				return
			}
			if query.SiteID != "" && event.SiteID != query.SiteID &&
				(event.SiteID != "" || legacyHostMatches == nil || !legacyHostMatches(event.Host)) {
				return
			}
			if !types[event.Rule] {
				label := event.Label
				if label == "" {
					label = event.Rule
				}
				result.Types = append(result.Types, WafLogType{Rule: event.Rule, Label: label})
				types[event.Rule] = true
			}
			if query.Rule != "" && event.Rule != query.Rule || ip != "" && !strings.Contains(strings.ToLower(event.IP), ip) {
				return
			}
			if result.Total >= offset && len(result.Items) < pageSize {
				var entry WafLogEntry
				if json.Unmarshal(line, &entry) == nil {
					result.Items = append(result.Items, entry)
				}
			}
			result.Total++
		})
	})
	slices.SortFunc(result.Types, func(a, b WafLogType) int {
		if order := strings.Compare(a.Label, b.Label); order != 0 {
			return order
		}
		return strings.Compare(a.Rule, b.Rule)
	})
	return result, err
}

// Read each file newest-first with at most a chunk and one partial line in memory.
func reverseWafLogLines(ctx context.Context, file *os.File, end int64, buf []byte, visit func([]byte)) error {
	var suffix []byte
	for end > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(end, int64(len(buf)))
		end -= n
		chunk := buf[:n]
		if _, err := file.ReadAt(chunk, end); err != nil {
			if err == io.EOF {
				return nil // the file was truncated while the query was running
			}
			return err
		}
		for i := bytes.LastIndexByte(chunk, '\n'); i >= 0; i = bytes.LastIndexByte(chunk, '\n') {
			line := chunk[i+1:]
			if len(suffix) > 0 {
				line = append(slices.Clone(line), suffix...)
				suffix = nil
			}
			visit(line)
			chunk = chunk[:i]
		}
		suffix = append(slices.Clone(chunk), suffix...)
	}
	if len(suffix) > 0 {
		visit(suffix)
	}
	return nil
}

// Old entries identify only the host. Keep shared hostnames in the global view
// when a historic entry cannot be assigned to one managed website.
func matchLegacyWafSite(siteID string, sites []websites.Site) func(string) bool {
	var own, other []string
	for _, site := range sites {
		domains := strings.Fields(site.Domain)
		for _, sub := range site.Subs {
			domains = append(domains, sub.SubDomain)
		}
		for i, domain := range domains {
			domains[i] = strings.TrimSuffix(strings.ToLower(domain), ".")
		}
		if site.ID == siteID {
			own = append(own, domains...)
		} else {
			other = append(other, domains...)
		}
	}
	return func(host string) bool {
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		matches := func(domain string) bool {
			if host == "" || domain == "" {
				return false
			}
			if host == domain {
				return true
			}
			if suffix, ok := strings.CutPrefix(domain, "*"); ok && strings.HasPrefix(suffix, ".") {
				return strings.HasSuffix(host, suffix)
			}
			if strings.HasPrefix(domain, ".") {
				return host == domain[1:] || strings.HasSuffix(host, domain)
			}
			if prefix, ok := strings.CutSuffix(domain, ".*"); ok {
				return strings.HasPrefix(host, prefix+".")
			}
			return false
		}
		return slices.ContainsFunc(own, matches) && !slices.ContainsFunc(other, matches)
	}
}
