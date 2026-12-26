package hostlimits

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const gib = int64(1) << 30

func fakeRoot(t *testing.T, files map[string]string) fs.FS {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return os.DirFS(root)
}

const meminfo16 = "MemTotal:       16777216 kB\nMemFree:         1000 kB\n"

func TestReadMemory(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  Memory
	}{
		{"cgroup v2 limit", map[string]string{"proc/meminfo": meminfo16, "sys/fs/cgroup/memory.max": "805306368\n"}, Memory{Bytes: 768 << 20, Limited: true}},
		{"cgroup v2 without a limit", map[string]string{"proc/meminfo": meminfo16, "sys/fs/cgroup/memory.max": "max\n"}, Memory{Bytes: 16 * gib}},
		{"cgroup v1 limit", map[string]string{"proc/meminfo": meminfo16, "sys/fs/cgroup/memory/memory.limit_in_bytes": "3221225472\n"}, Memory{Bytes: 3 * gib, Limited: true}},
		{"cgroup v1 without a limit", map[string]string{"proc/meminfo": meminfo16, "sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712\n"}, Memory{Bytes: 16 * gib}},
		{"no cgroup", map[string]string{"proc/meminfo": meminfo16}, Memory{Bytes: 16 * gib}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadMemory(fakeRoot(t, tc.files))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("ReadMemory = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestReadMemoryFailsWithoutTheHostsMemory(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no meminfo":     {"sys/fs/cgroup/memory.max": "805306368"},
		"no MemTotal":    {"proc/meminfo": "MemFree: 1 kB\n"},
		"a broken limit": {"proc/meminfo": meminfo16, "sys/fs/cgroup/memory.max": "lots"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadMemory(fakeRoot(t, files)); err == nil {
				t.Fatal("ReadMemory succeeded, want an error")
			}
		})
	}
}
