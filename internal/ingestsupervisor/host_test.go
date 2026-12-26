package ingestsupervisor

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestHostWorkersIsTheSmallestOfCoresMemoryAndEight(t *testing.T) {
	const mib = 1 << 20
	for _, c := range []struct {
		name      string
		cores     int
		available uint64
		measured  bool
		want      int
	}{
		{"cores", 4, 16 << 30, true, 4},
		{"memory", 16, 1536 * mib, true, 3},
		{"eight", 32, 64 << 30, true, 8},
		{"less than one run of memory", 4, 100 * mib, true, 1},
		{"a full cgroup", 4, 0, true, 1},
		{"memory not measured", 6, 0, false, 6},
		{"one core", 1, 16 << 30, true, 1},
	} {
		if got := hostWorkers(c.cores, c.available, c.measured); got != c.want {
			t.Errorf("%s: hostWorkers(%d, %d, %v) = %d, want %d", c.name, c.cores, c.available, c.measured, got, c.want)
		}
	}
}

func TestAvailableMemoryTakesTheSmallerOfTheHostAndTheCgroup(t *testing.T) {
	const meminfo = "MemTotal:       16384000 kB\nMemFree:         1000 kB\nMemAvailable:    8388608 kB\n"
	for _, c := range []struct {
		name         string
		files        map[string]string
		want         uint64
		wantMeasured bool
	}{
		{"host only", map[string]string{"proc/meminfo": meminfo}, 8 << 30, true},
		{"cgroup v2 limit", map[string]string{"proc/meminfo": meminfo,
			"sys/fs/cgroup/memory.max": "3221225472\n", "sys/fs/cgroup/memory.current": "1073741824\n"}, 2 << 30, true},
		{"cgroup v2 max", map[string]string{"proc/meminfo": meminfo,
			"sys/fs/cgroup/memory.max": "max\n", "sys/fs/cgroup/memory.current": "1073741824\n"}, 8 << 30, true},
		{"cgroup v1 limit", map[string]string{"proc/meminfo": meminfo,
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "2147483648\n",
			"sys/fs/cgroup/memory/memory.usage_in_bytes": "1073741824\n"}, 1 << 30, true},
		{"cgroup v1 unlimited", map[string]string{"proc/meminfo": meminfo,
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712\n"}, 8 << 30, true},
		{"cgroup above the host", map[string]string{"proc/meminfo": meminfo,
			"sys/fs/cgroup/memory.max": "68719476736\n", "sys/fs/cgroup/memory.current": "0\n"}, 8 << 30, true},
		{"cgroup used up", map[string]string{"proc/meminfo": meminfo,
			"sys/fs/cgroup/memory.max": "1073741824\n", "sys/fs/cgroup/memory.current": "2147483648\n"}, 0, true},
		{"cgroup without meminfo", map[string]string{
			"sys/fs/cgroup/memory.max": "1073741824\n", "sys/fs/cgroup/memory.current": "0\n"}, 1 << 30, true},
		{"nothing readable", map[string]string{"proc/meminfo": "MemTotal: 1 kB\n",
			"sys/fs/cgroup/memory.max": "lots\n"}, 0, false},
	} {
		root := t.TempDir()
		for name, body := range c.files {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, measured := availableMemory(root)
		if got != c.want || measured != c.wantMeasured {
			t.Errorf("%s: availableMemory = %d, %v; want %d, %v", c.name, got, measured, c.want, c.wantMeasured)
		}
	}
}

func TestSizeHostCountsTheCoresGoRunsOn(t *testing.T) {
	size := SizeHost(t.TempDir())
	if size.Cores != runtime.GOMAXPROCS(0) || size.Measured || size.Workers != min(size.Cores, maxHostWorkers) {
		t.Fatalf("SizeHost on an empty root = %+v", size)
	}
}

func TestNewLogsHowThePoolWasSized(t *testing.T) {
	for name, c := range map[string]struct {
		workers int
		want    string
	}{
		"from the host":       {0, "ingest pool sized from the host"},
		"AURA_INGEST_WORKERS": {3, `ingest pool sized by AURA_INGEST_WORKERS" workers=3`},
	} {
		var logs bytes.Buffer
		s := New(nil, nil, nil, nil, nil, Options{Workers: c.workers, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
		if !strings.Contains(logs.String(), c.want) || s.options.Workers < 1 {
			t.Errorf("%s: workers %d, log %q", name, s.options.Workers, logs.String())
		}
	}
}
