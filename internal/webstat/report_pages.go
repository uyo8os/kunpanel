package webstat

import (
	"container/heap"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ReportLogQuery struct {
	Kind, Search, Status, Before string
}

type ReportLogPage struct {
	Items []ReportLogEntry `json:"items"`
	Total int              `json:"total"`
	Next  string           `json:"next,omitempty"`
}

type reportLogKey struct {
	Time int64
	File string
	Line int64
}

func (a reportLogKey) olderThan(b reportLogKey) bool {
	if a.Time != b.Time {
		return a.Time < b.Time
	}
	if a.File != b.File {
		return a.File < b.File
	}
	return a.Line < b.Line
}

type reportLogRow struct {
	key   reportLogKey
	entry ReportLogEntry
}

type reportLogHeap []reportLogRow

func (h reportLogHeap) Len() int           { return len(h) }
func (h reportLogHeap) Less(i, j int) bool { return h[i].key.olderThan(h[j].key) }
func (h reportLogHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *reportLogHeap) Push(x any)        { *h = append(*h, x.(reportLogRow)) }
func (h *reportLogHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

func parseReportError(line string, location *time.Location) (ReportLogEntry, bool) {
	if len(line) < 23 || line[19:21] != " [" {
		return ReportLogEntry{}, false
	}
	t, err := time.ParseInLocation("2006/01/02 15:04:05", line[:19], location)
	level, message, ok := strings.Cut(line[21:], "]")
	if err != nil || !ok {
		return ReportLogEntry{}, false
	}
	return ReportLogEntry{Time: t, Level: level, Message: strings.TrimSpace(message)}, true
}

var ErrReportCursor = errors.New("日志页码已失效，请返回第一页")

func BuildReportLogPage(ctx context.Context, archive string, window ReportWindow, feeds []ReportFeed, query ReportLogQuery) (ReportLogPage, error) {
	const pageSize = 100
	var before reportLogKey
	if query.Before != "" {
		if len(query.Before) > 2048 {
			return ReportLogPage{}, ErrReportCursor
		}
		data, err := base64.RawURLEncoding.DecodeString(query.Before)
		if err != nil || json.Unmarshal(data, &before) != nil || before.File == "" || before.Line < 0 {
			return ReportLogPage{}, ErrReportCursor
		}
	}
	var rows reportLogHeap
	page := ReportLogPage{Items: []ReportLogEntry{}}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	err := walkReportLines(ctx, archive, window, feeds, func(feed ReportFeed, file string, line int64, raw string) {
		var entry ReportLogEntry
		var ok bool
		if query.Kind == "error" {
			entry, ok = parseReportError(raw, window.Start.Location())
		} else {
			entry, ok = parseReportAccess(raw)
		}
		if !ok || !reportContains(window, entry.Time) || search != "" && !strings.Contains(strings.ToLower(raw), search) {
			return
		}
		if query.Status != "" {
			code := strconv.Itoa(entry.Status)
			if query.Status != code && query.Status != strconv.Itoa(entry.Status/100)+"xx" {
				return
			}
		}
		entry.SiteID = feed.SiteID
		page.Total++
		key := reportLogKey{Time: entry.Time.UnixNano(), File: feed.SiteID + "/" + file, Line: line}
		if query.Before != "" && !key.olderThan(before) {
			return
		}
		row := reportLogRow{key: key, entry: entry}
		if len(rows) < pageSize+1 {
			heap.Push(&rows, row)
		} else if rows[0].key.olderThan(key) {
			rows[0] = row
			heap.Fix(&rows, 0)
		}
	})
	if err != nil {
		return ReportLogPage{}, err
	}
	slices.SortFunc(rows, func(a, b reportLogRow) int {
		if a.key.olderThan(b.key) {
			return 1
		}
		if b.key.olderThan(a.key) {
			return -1
		}
		return 0
	})
	if len(rows) > pageSize {
		raw, _ := json.Marshal(rows[pageSize-1].key)
		page.Next = base64.RawURLEncoding.EncodeToString(raw)
		rows = rows[:pageSize]
	}
	for _, row := range rows {
		page.Items = append(page.Items, row.entry)
	}
	return page, nil
}
