package webstat

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/oschwald/maxminddb-golang/v2"

	"kunpanel/internal/util"
)

const MaxReportGeoFile = 96 << 20

type reportPlace struct {
	Names map[string]string `maxminddb:"names"`
	ISO   string            `maxminddb:"iso_code"`
}

func (p reportPlace) name() string {
	for _, lang := range []string{"zh-CN", "en"} {
		if name := p.Names[lang]; name != "" {
			return name
		}
	}
	return p.ISO
}

func ReportRegion(reader *maxminddb.Reader, addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Zone() != "" {
		return "未知地区"
	}
	ip = ip.Unmap()
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return "内网 / 本机"
	}
	if reader == nil {
		return "未知地区"
	}
	var record struct {
		Country      reportPlace   `maxminddb:"country"`
		Subdivisions []reportPlace `maxminddb:"subdivisions"`
		City         reportPlace   `maxminddb:"city"`
	}
	if err := reader.Lookup(ip).Decode(&record); err != nil {
		return "未知地区"
	}
	places := []string{}
	for _, name := range []string{record.Country.name(), firstSubdivision(record.Subdivisions), record.City.name()} {
		if name != "" && (len(places) == 0 || places[len(places)-1] != name) {
			places = append(places, name)
		}
	}
	if len(places) == 0 {
		return "未知地区"
	}
	return strings.Join(places, " · ")
}

func firstSubdivision(places []reportPlace) string {
	if len(places) == 0 {
		return ""
	}
	return places[0].name()
}

func OpenReportGeo(path string) (*maxminddb.Reader, error) {
	return maxminddb.Open(path)
}

func StoreReportGeo(ctx context.Context, path string, data []byte) error {
	reader, err := maxminddb.OpenBytes(data)
	if err != nil {
		return fmt.Errorf("无法读取 MMDB 地区库")
	}
	defer reader.Close()
	switch {
	case strings.HasSuffix(reader.Metadata.DatabaseType, "-City"),
		strings.HasSuffix(reader.Metadata.DatabaseType, "-Country"),
		strings.HasSuffix(reader.Metadata.DatabaseType, "-Enterprise"):
	default:
		return fmt.Errorf("请使用 City 或 Country 类型的 MMDB 地区库")
	}
	if err := verifyReportGeo(ctx, reader); err != nil {
		return fmt.Errorf("MMDB 地区库校验失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return util.AtomicWrite(path, data, 0o600)
}

func verifyReportGeo(ctx context.Context, reader *maxminddb.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := reader.Verify(); err != nil {
		if !strings.HasSuffix(err.Error(), " that the search tree does not point to") {
			return err
		}
		// OpenGeoIP can contain records the search tree never uses. Verify has
		// checked the metadata and tree already, but stopped at the first unused
		// record. Decode each indexed record before allowing the import.
		checked := make(map[uintptr]struct{})
		for result := range reader.Networks(maxminddb.IncludeNetworksWithoutData()) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := result.Err(); err != nil {
				return err
			}
			if !result.Found() {
				continue
			}
			offset := result.Offset()
			if _, ok := checked[offset]; ok {
				continue
			}
			var record map[string]any
			if err := result.Decode(&record); err != nil {
				return err
			}
			checked[offset] = struct{}{}
		}
	}
	return ctx.Err()
}
