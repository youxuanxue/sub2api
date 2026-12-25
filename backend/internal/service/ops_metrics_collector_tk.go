package service

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readCgroupMemoryWorkingSetFromRoot reads container memory working set
// (usage minus kernel-reclaimable inactive page cache) and limit from root
// (typically "/sys/fs/cgroup"). Subtracting inactive_file / total_inactive_file
// matches docker stats / cAdvisor working-set semantics and prevents harmless
// kernel page cache from triggering false >90% memory usage alerts.
func readCgroupMemoryWorkingSetFromRoot(root string) (usedBytes uint64, totalBytes uint64, ok bool) {
	// cgroup v2 (most common in modern containers)
	if used, ok1 := readUintFile(filepath.Join(root, "memory.current")); ok1 {
		inactiveFile, _ := readCgroupMemoryStatValue(filepath.Join(root, "memory.stat"), "inactive_file")
		usedBytes = subtractReclaimableCgroupMemory(used, inactiveFile)
		rawMax, err := os.ReadFile(filepath.Join(root, "memory.max"))
		if err == nil {
			s := strings.TrimSpace(string(rawMax))
			if s != "" && s != "max" {
				if v, err := strconv.ParseUint(s, 10, 64); err == nil {
					totalBytes = v
				}
			}
		}
		return usedBytes, totalBytes, true
	}

	// cgroup v1 fallback
	v1Dir := filepath.Join(root, "memory")
	if used, ok1 := readUintFile(filepath.Join(v1Dir, "memory.usage_in_bytes")); ok1 {
		v1Stat := filepath.Join(v1Dir, "memory.stat")
		inactiveFile, found := readCgroupMemoryStatValue(v1Stat, "total_inactive_file")
		if !found {
			inactiveFile, _ = readCgroupMemoryStatValue(v1Stat, "inactive_file")
		}
		usedBytes = subtractReclaimableCgroupMemory(used, inactiveFile)
		if limit, ok2 := readUintFile(filepath.Join(v1Dir, "memory.limit_in_bytes")); ok2 {
			// Some environments report a very large number when unlimited.
			if limit > 0 && limit < (1<<60) {
				totalBytes = limit
			}
		}
		return usedBytes, totalBytes, true
	}

	return 0, 0, false
}

func readCgroupMemoryStatValue(path, key string) (uint64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != key {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

func subtractReclaimableCgroupMemory(used, reclaimable uint64) uint64 {
	if reclaimable >= used {
		return 0
	}
	return used - reclaimable
}
