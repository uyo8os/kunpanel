package system

import (
	"testing"

	"github.com/shirou/gopsutil/v3/mem"
)

func TestSnapshotMemory(t *testing.T) {
	for _, tc := range []struct {
		name, os string
		vm       mem.VirtualMemoryStat
		used     uint64
		percent  float64
	}{
		{"shared memory", "linux", mem.VirtualMemoryStat{Total: 991170 << 10, Available: 427970 << 10, Used: 251024 << 10}, 550 << 20, 56.8},
		{"fully used", "linux", mem.VirtualMemoryStat{Total: 1024, Available: 0, Used: 200}, 1024, 100},
		{"fully available", "linux", mem.VirtualMemoryStat{Total: 1024, Available: 1024}, 0, 0},
		{"invalid available", "linux", mem.VirtualMemoryStat{Total: 100, Available: 101, Used: 70}, 70, 70},
		{"missing total", "linux", mem.VirtualMemoryStat{Used: 1}, 0, 0},
		{"platform used", "darwin", mem.VirtualMemoryStat{Total: 100, Available: 25, Used: 50}, 50, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Snapshot{OS: tc.os}
			s.setMemory(&tc.vm)
			if s.MemTotal != tc.vm.Total || s.MemUsed != tc.used || s.MemUsageP != tc.percent {
				t.Fatalf("got %d/%d (%.1f%%), want %d/%d (%.1f%%)", s.MemUsed, s.MemTotal, s.MemUsageP, tc.used, tc.vm.Total, tc.percent)
			}
		})
	}
}
