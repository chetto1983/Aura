// Package hostlimits reads the memory Aura may use: its container's limit, which the installer
// or compose sets, or the host's memory when no limit is set.
package hostlimits

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// Memory is what the process may use, in bytes.
type Memory struct {
	Bytes int64
	// Limited says the bytes are the container's limit, not the host's memory.
	Limited bool
}

// ReadMemory reads the cgroup v2 limit, then the v1 one, from root (os.DirFS("/") in
// production); a limit of "max", or a v1 limit at or above the host's memory, means none. A host
// whose memory cannot be read is an error.
func ReadMemory(root fs.FS) (Memory, error) {
	host, err := hostMemory(root)
	if err != nil {
		return Memory{}, err
	}
	for _, file := range []string{"sys/fs/cgroup/memory.max", "sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		raw, err := fs.ReadFile(root, file)
		if err != nil {
			continue
		}
		value := strings.TrimSpace(string(raw))
		if value == "max" {
			break
		}
		limit, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return Memory{}, fmt.Errorf("read %s: %w", file, err)
		}
		if limit > 0 && limit < host {
			return Memory{Bytes: limit, Limited: true}, nil
		}
		break
	}
	return Memory{Bytes: host}, nil
}

func hostMemory(root fs.FS) (int64, error) {
	const path = "proc/meminfo"
	f, err := root.Open(path)
	if err != nil {
		return 0, fmt.Errorf("read host memory: %w", err)
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 3 && fields[0] == "MemTotal:" && fields[2] == "kB" {
			kib, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("read host memory: %w", err)
			}
			return kib * 1024, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("read host memory: %w", err)
	}
	return 0, errors.New("read host memory: no MemTotal in " + path)
}
