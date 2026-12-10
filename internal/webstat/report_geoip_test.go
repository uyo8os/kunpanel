package webstat

import (
	"path/filepath"
	"testing"
)

func TestStoreReportGeoChecksIndexedRecordsAfterUnusedData(t *testing.T) {
	const unusedRecord = "\xe1\x47country\xe1\x48iso_code\x42CA"
	const metadata = "\xab\xcd\xefMaxMind.com\xe9" +
		"\x5bbinary_format_major_version\xa1\x02" +
		"\x5bbinary_format_minor_version\xa0" +
		"\x4bbuild_epoch\x01\x02\x01" +
		"\x4ddatabase_type\x52Regression-Country" +
		"\x4bdescription\xe1\x42en\x56Synthetic country data" +
		"\x4aip_version\xa1\x04" +
		"\x49languages\x01\x04\x42en" +
		"\x4anode_count\xc1\x01" +
		"\x4brecord_size\xa1\x18"

	// A single 24-bit node points past the unused record for the first half
	// of IPv4 and has no data for the second half.
	tree := []byte{0, 0, byte(17 + len(unusedRecord)), 0, 0, 1}
	database := func(indexedRecord string) []byte {
		return append(append(tree, make([]byte, 16)...), []byte(unusedRecord+indexedRecord+metadata)...)
	}
	path := filepath.Join(t.TempDir(), "geoip.mmdb")
	if err := StoreReportGeo(t.Context(), path, database("\xe1\x47country\xe1\x48iso_code\x42US")); err != nil {
		t.Fatalf("import database with unused record: %v", err)
	}
	if err := StoreReportGeo(t.Context(), path, database("\x46broken")); err == nil {
		t.Fatal("import accepted an indexed record that cannot be decoded as a map")
	}
	reader, err := OpenReportGeo(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if got := ReportRegion(reader, "8.8.8.8"); got != "US" {
		t.Errorf("region after rejected import = %q, want US", got)
	}
}
