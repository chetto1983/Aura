package ingestsupervisor

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	// runMemory is what one run is sized at. Four runs peaked at 778-786 MiB together, about
	// 200 MiB each, on notes (docs/superpowers/verification/2026-12-26-ingest-pool-changes-runs.md);
	// the rest is room for a large PDF or office file in one run.
	runMemory = 512 << 20
	// maxHostWorkers caps the default: past 8 runs, the embedder and ArcadeDB they share are
	// the queue, not the pool.
	maxHostWorkers = 8
	// cgroup v1 reports "no limit" as the largest page-aligned int64; v2 writes "max", read as this.
	cgroupUnlimited = 1 << 62
)

// HostSize is how the pool was sized when AURA_INGEST_WORKERS is unset.
type HostSize struct {
	Cores     int
	Available uint64 // bytes, when Measured
	Measured  bool
	Workers   int
}

// SizeHost is the default pool: min(cores, available memory / 512 MiB, 8), at least 1. Cores
// are GOMAXPROCS, which follows a container's CPU limit rounded up, and is never below 2 on a
// host with two cores or more (Go 1.25+). Available memory is the smaller of
// /proc/meminfo's MemAvailable and what the container's memory cgroup has left; when neither
// can be read, memory does not limit the pool. root is "/" outside tests.
func SizeHost(root string) HostSize {
	size := HostSize{Cores: runtime.GOMAXPROCS(0)}
	size.Available, size.Measured = availableMemory(root)
	size.Workers = hostWorkers(size.Cores, size.Available, size.Measured)
	return size
}

func hostWorkers(cores int, available uint64, measured bool) int {
	workers := min(cores, maxHostWorkers)
	if measured {
		workers = min(workers, int(available/runMemory))
	}
	return max(workers, 1)
}

func availableMemory(root string) (uint64, bool) {
	available, measured := memAvailable(filepath.Join(root, "proc", "meminfo"))
	if left, ok := cgroupMemoryLeft(root); ok && (!measured || left < available) {
		return left, true
	}
	return available, measured
}

func memAvailable(path string) (uint64, bool) {
	file, err := os.Open(path) //nolint:gosec // a fixed /proc path under the test root.
	if err != nil {
		return 0, false
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] == "MemAvailable:" {
			kib, err := strconv.ParseUint(fields[1], 10, 64)
			return kib << 10, err == nil
		}
	}
	return 0, false
}

// cgroupMemoryLeft is the memory limit minus the usage, from cgroup v2 or else v1. No limit,
// or no memory controller, is not a value.
func cgroupMemoryLeft(root string) (uint64, bool) {
	cgroup := filepath.Join(root, "sys", "fs", "cgroup")
	for _, files := range [][2]string{
		{"memory.max", "memory.current"},
		{filepath.Join("memory", "memory.limit_in_bytes"), filepath.Join("memory", "memory.usage_in_bytes")},
	} {
		limit, ok := readBytes(filepath.Join(cgroup, files[0]))
		if !ok {
			continue
		}
		if limit >= cgroupUnlimited {
			return 0, false
		}
		usage, _ := readBytes(filepath.Join(cgroup, files[1]))
		if usage >= limit {
			return 0, true
		}
		return limit - usage, true
	}
	return 0, false
}

// readBytes reads one number of bytes.
func readBytes(path string) (uint64, bool) {
	raw, err := os.ReadFile(path) //nolint:gosec // a fixed cgroup path under the test root.
	if err != nil {
		return 0, false
	}
	text := string(bytes.TrimSpace(raw))
	if text == "max" {
		return cgroupUnlimited, true
	}
	value, err := strconv.ParseUint(text, 10, 64)
	return value, err == nil
}
