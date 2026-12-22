package plugins

import (
	"bufio"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Only timestamp and IP are needed for automatic bans. These hourly files
// are outside the WAF log filename pattern, including in the cleanup tool.
func hitHour(name string) (time.Time, bool) {
	if len(name) != len("hits-2006010215.cnt") || !strings.HasPrefix(name, "hits-") || !strings.HasSuffix(name, ".cnt") {
		return time.Time{}, false
	}
	h, err := time.Parse("2006010215", name[5:15])
	return h, err == nil
}

func pruneHits(now time.Time) error {
	dir := filepath.Dir(wafLogPath())
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := now.UTC().Add(-24 * time.Hour).Truncate(time.Hour)
	for _, e := range entries {
		if h, ok := hitHour(e.Name()); ok && h.Before(cutoff) && e.Type().IsRegular() {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func publicBanIP(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(s)
	ip = ip.Unmap()
	return ip, err == nil && ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.IsPrivate()
}

// Protected by wafSettingsMu. Retain at most 25 hourly aggregates. A restart
// rebuilds them from the compact files. Never cache a partial trailing record.
type hitBucket struct {
	future bool
	file   os.FileInfo
	offset int64
	counts map[netip.Addr]int
}

var hitBuckets = map[string]*hitBucket{}

func readHitCounts(now time.Time, reset map[string]int64) (map[string]int, error) {
	result := make(map[string]int)
	dir := filepath.Dir(wafLogPath())
	start := now.UTC().Add(-24 * time.Hour)
	current := make(map[string]*hitBucket)
	for h := start.Truncate(time.Hour); !h.After(now); h = h.Add(time.Hour) {
		path := filepath.Join(dir, "hits-"+h.Format("2006010215")+".cnt")
		f, err := openWafLog(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		bucket, err := readHitBucket(f, hitBuckets[path], h, start, now, reset)
		f.Close()
		if err != nil {
			return nil, err
		}
		if !h.Before(start) && !bucket.future {
			current[path] = bucket
		}
		for ip, n := range bucket.counts {
			result[ip.String()] += n
		}
	}
	hitBuckets = current
	return result, nil
}

func readHitBucket(f *os.File, b *hitBucket, h, cutoff, now time.Time, reset map[string]int64) (*hitBucket, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if b == nil || h.Before(cutoff) || !os.SameFile(info, b.file) || info.Size() < b.offset {
		b = &hitBucket{file: info, counts: make(map[netip.Addr]int)}
	}
	if info.Size() == b.offset {
		return b, nil
	}
	reader := bufio.NewReaderSize(io.NewSectionReader(f, b.offset, info.Size()-b.offset), 32<<10)
	var skipped int64
	for {
		line, err := reader.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			// A counter is at most a timestamp and a single IP. Discard an
			// oversized record, including its tail, without losing the next IP.
			skipped += int64(len(line))
			continue
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取 WAF 计数失败: %w", err)
		}
		b.offset += skipped + int64(len(line))
		if skipped != 0 {
			skipped = 0
			continue
		}
		when, raw, ok := strings.Cut(string(line[:len(line)-1]), " ")
		ts, parseErr := strconv.ParseInt(when, 10, 64)
		if ok && parseErr == nil && ts >= h.Unix() && ts < h.Unix()+3600 && ts >= cutoff.Unix() {
			// Concurrent workers can append out of timestamp order. Continue
			// scanning and rebuild this hour next time to include deferred hits.
			if ts > now.Unix() {
				b.future = true
				continue
			}
			if ip, valid := publicBanIP(raw); valid && ts > reset[ip.String()] {
				b.counts[ip]++
			}
		}
	}
	return b, nil
}

func (c *wafConfigFile) resetHits(ip string, at int64) {
	if c.AutoReset == nil {
		c.AutoReset = make(map[string]int64)
	}
	c.AutoReset[ip] = at
	if addr, ok := publicBanIP(ip); ok {
		for _, bucket := range hitBuckets {
			delete(bucket.counts, addr)
		}
	}
}
